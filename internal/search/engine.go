package search

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sort"
	"strings"

	"github.com/ausiankin1/music-bot/internal/model"
)

const (
	historyThreshold  = 80.0 // порог совпадения с историей
	fallbackThreshold = 65.0 // ниже — пробуем варианты запроса
	maxVariants       = 4
)

// ErrNothingFound возвращается, если ни один вариант запроса не дал результатов.
var ErrNothingFound = errors.New("ничего не найдено")

// Searcher — низкоуровневый поиск (yt-dlp).
type Searcher interface {
	Search(ctx context.Context, query string, source model.Source) ([]model.Track, error)
}

// Result — итог умного поиска.
type Result struct {
	Tracks    []model.Track
	Query     string // запрос, по которому реально показаны результаты
	Corrected bool   // true, если Query отличается от введённого
}

type Engine struct {
	searcher  Searcher
	suggester Suggester
	history   History
	logger    *slog.Logger
}

func NewEngine(s Searcher, sg Suggester, h History, logger *slog.Logger) *Engine {
	return &Engine{searcher: s, suggester: sg, history: h, logger: logger}
}

// RecordNames запоминает имена для будущей автокоррекции.
func (e *Engine) RecordNames(ctx context.Context, names ...string) {
	if e.history != nil {
		e.history.Add(ctx, names...)
	}
}

// correct возвращает основной запрос: исправление по истории или подсказкам.
func (e *Engine) correct(ctx context.Context, orig string) string {
	if e.history != nil {
		if best, score := ExtractOne(orig, e.history.Names(ctx)); score >= historyThreshold && Norm(best) != Norm(orig) {
			return best
		}
	}
	if e.suggester != nil {
		if s, ok := pickSuggestion(orig, e.suggester.Suggest(ctx, orig)); ok {
			return s
		}
	}
	return orig
}

// variants — альтернативные формулировки запроса (без дублей и без primary).
func variants(orig, primary string) []string {
	cands := []string{orig, FixLayout(orig)}
	lat, cyr := scripts(orig)
	if cyr {
		cands = append(cands, ToLatin(orig))
	}
	if lat {
		cands = append(cands, ToCyrillic(orig))
	}
	if fixed := FixLayout(orig); fixed != orig {
		if l, c := scripts(fixed); c && !l {
			cands = append(cands, ToLatin(fixed))
		}
	}
	seen := map[string]bool{Norm(primary): true}
	var out []string
	for _, c := range cands {
		c = Clean(c)
		if k := Norm(c); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, c)
		}
	}
	if len(out) > maxVariants {
		out = out[:maxVariants]
	}
	return out
}

// topScore — похожесть первого результата на запрос.
func topScore(query string, tracks []model.Track) float64 {
	if len(tracks) == 0 {
		return 0
	}
	return trackSimilarity(query, tracks[0])
}

func trackSimilarity(query string, t model.Track) float64 {
	return max(
		Similarity(query, t.Uploader+" "+t.Title),
		Similarity(query, t.Title),
	)
}

// Search выполняет каскадный умный поиск.
func (e *Engine) Search(ctx context.Context, raw string, source model.Source) (*Result, error) {
	orig := Clean(raw)
	primary := e.correct(ctx, orig)

	tracks, err := e.searcher.Search(ctx, primary, source)
	if err != nil {
		e.logger.Debug("primary search failed", "query", primary, "err", err)
		tracks = nil
	}
	used := primary
	pool := tracks

	if len(tracks) == 0 || topScore(primary, tracks) < fallbackThreshold {
		bestScore := topScore(primary, tracks)
		for _, v := range variants(orig, primary) {
			ts, err := e.searcher.Search(ctx, v, source)
			if err != nil || len(ts) == 0 {
				continue
			}
			pool = merge(pool, ts)
			if sc := topScore(v, ts); sc > bestScore {
				bestScore, used = sc, v
			}
			if bestScore >= fallbackThreshold {
				break
			}
		}
	}
	if len(pool) == 0 {
		return nil, ErrNothingFound
	}

	pool = rank(pool, used, orig)
	if len(pool) > 30 {
		pool = pool[:30]
	}
	return &Result{
		Tracks:    pool,
		Query:     used,
		Corrected: Norm(used) != Norm(orig),
	}, nil
}

// merge объединяет списки, убирая дубли по URL и по "артист+название".
func merge(a, b []model.Track) []model.Track {
	seenURL := map[string]bool{}
	seenKey := map[string]bool{}
	out := make([]model.Track, 0, len(a)+len(b))
	for _, t := range append(append([]model.Track{}, a...), b...) {
		key := Norm(t.Uploader + " " + t.Title)
		if seenURL[t.URL] || seenKey[key] {
			continue
		}
		seenURL[t.URL], seenKey[key] = true, true
		out = append(out, t)
	}
	return out
}

func isOfficial(t model.Track) bool {
	u, ti := strings.ToLower(t.Uploader), strings.ToLower(t.Title)
	return strings.Contains(u, "official") || strings.HasSuffix(u, "- topic") ||
		strings.Contains(ti, "official")
}

// rank сортирует по взвешенной оценке: 70% похожесть, 30% популярность, +бонус официальным.
func rank(tracks []model.Track, queries ...string) []model.Track {
	var maxViews float64
	for _, t := range tracks {
		maxViews = math.Max(maxViews, math.Log10(1+float64(t.Views)))
	}
	type scored struct {
		t model.Track
		s float64
	}
	items := make([]scored, len(tracks))
	for i, t := range tracks {
		sim := 0.0
		for _, q := range queries {
			sim = math.Max(sim, trackSimilarity(q, t))
		}
		pop := 0.0
		if maxViews > 0 {
			pop = 100 * math.Log10(1+float64(t.Views)) / maxViews
		}
		s := 0.7*sim + 0.3*pop
		if isOfficial(t) {
			s += 5
		}
		items[i] = scored{t, s}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].s > items[j].s })
	out := make([]model.Track, len(items))
	for i, it := range items {
		out[i] = it.t
	}
	return out
}
