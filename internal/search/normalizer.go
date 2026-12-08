package search

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
)

// ---- Раскладка клавиатуры ----

const (
	layoutEN = "`qwertyuiop[]asdfghjkl;'zxcvbnm,."
	layoutRU = "ёйцукенгшщзхъфывапролджэячсмитьбю"
)

var enToRu, ruToEn = buildLayout()

func buildLayout() (map[rune]rune, map[rune]rune) {
	en, ru := []rune(layoutEN), []rune(layoutRU)
	a, b := make(map[rune]rune, len(en)), make(map[rune]rune, len(en))
	for i := range en {
		a[en[i]] = ru[i]
		b[ru[i]] = en[i]
	}
	return a, b
}

func scripts(s string) (lat, cyr bool) {
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			lat = true
		case unicode.Is(unicode.Cyrillic, r):
			cyr = true
		}
	}
	return
}

// FixLayout исправляет ввод в неверной раскладке: "ghbdtn" → "привет", "руддщ" → "hello".
// Строка со смешанными алфавитами не трогается.
func FixLayout(s string) string {
	lat, cyr := scripts(s)
	var m map[rune]rune
	switch {
	case lat && !cyr:
		m = enToRu
	case cyr && !lat:
		m = ruToEn
	default:
		return s
	}
	out := []rune(strings.ToLower(s))
	for i, r := range out {
		if t, ok := m[r]; ok {
			out[i] = t
		}
	}
	return string(out)
}

// ---- Транслитерация ----

var cyrToLat = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "yo",
	'ж': "zh", 'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m",
	'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u",
	'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch",
	'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
}

// Порядок важен: длинные сочетания раньше коротких.
var latToCyrMulti = []struct{ lat, cyr string }{
	{"shch", "щ"}, {"sch", "щ"}, {"sh", "ш"}, {"ch", "ч"}, {"zh", "ж"},
	{"kh", "х"}, {"ts", "ц"}, {"yu", "ю"}, {"ya", "я"}, {"yo", "ё"}, {"ye", "е"},
	{"ph", "ф"}, {"ck", "к"}, {"ee", "и"}, {"oo", "у"},
}

var latToCyrSingle = map[rune]string{
	'a': "а", 'b': "б", 'c': "к", 'd': "д", 'e': "е", 'f': "ф", 'g': "г",
	'h': "х", 'i': "и", 'j': "дж", 'k': "к", 'l': "л", 'm': "м", 'n': "н",
	'o': "о", 'p': "п", 'q': "к", 'r': "р", 's': "с", 't': "т", 'u': "у",
	'v': "в", 'w': "в", 'x': "кс", 'y': "й", 'z': "з",
}

// ToLatin переводит кириллицу в латиницу: "моргенштерн" → "morgenshtern".
func ToLatin(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if t, ok := cyrToLat[r]; ok {
			b.WriteString(t)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ToCyrillic переводит латиницу в кириллицу: "temnyy princ" → "темный принц"-подобный вид.
func ToCyrillic(s string) string {
	in := []rune(strings.ToLower(s))
	var b strings.Builder
outer:
	for i := 0; i < len(in); {
		rest := string(in[i:])
		for _, p := range latToCyrMulti {
			if strings.HasPrefix(rest, p.lat) {
				b.WriteString(p.cyr)
				i += len([]rune(p.lat))
				continue outer
			}
		}
		if t, ok := latToCyrSingle[in[i]]; ok {
			b.WriteString(t)
		} else {
			b.WriteRune(in[i])
		}
		i++
	}
	return b.String()
}

// Clean обрезает пробелы и схлопывает повторные.
func Clean(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// ---- Подсказки (спеллчекер) ----

// Suggester возвращает варианты автодополнения для запроса.
type Suggester interface {
	Suggest(ctx context.Context, q string) []string
}

// YouTubeSuggester использует публичный endpoint подсказок YouTube.
type YouTubeSuggester struct {
	Client  *http.Client
	BaseURL string // для тестов; по умолчанию suggestqueries.google.com
}

func NewYouTubeSuggester() *YouTubeSuggester {
	return &YouTubeSuggester{Client: &http.Client{Timeout: 2 * time.Second}}
}

func (y *YouTubeSuggester) Suggest(ctx context.Context, q string) []string {
	base := y.BaseURL
	if base == "" {
		base = "https://suggestqueries.google.com/complete/search"
	}
	u := base + "?client=firefox&ds=yt&q=" + url.QueryEscape(q)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	resp, err := y.Client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	// Формат: ["query", ["s1", "s2", ...]]
	var raw []json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil || len(raw) < 2 {
		return nil
	}
	var out []string
	_ = json.Unmarshal(raw[1], &out)
	return out
}

// pickSuggestion выбирает исправление: подсказка обрезается до числа слов запроса
// (чтобы не превращать "тмный принц" в "темный принц клип"), и принимается
// только если она достаточно близка и отличается от запроса.
func pickSuggestion(query string, suggestions []string) (string, bool) {
	nq := Norm(query)
	words := len(strings.Fields(nq))
	best, bestScore := "", 0.0
	for _, s := range suggestions {
		f := strings.Fields(Clean(s))
		if len(f) > words {
			f = f[:words]
		}
		cand := strings.Join(f, " ")
		nc := Norm(cand)
		if nc == "" || nc == nq {
			continue
		}
		if sc := Ratio(nq, nc); sc > bestScore {
			best, bestScore = cand, sc
		}
	}
	if bestScore >= 80 {
		return best, true
	}
	return "", false
}

// ---- История имён ----

// History хранит имена артистов и треков, которые пользователи искали/скачивали.
type History interface {
	Names(ctx context.Context) []string
	Add(ctx context.Context, names ...string)
}

// MemoryHistory — потокобезопасная in-memory история с ограничением размера.
type MemoryHistory struct {
	mu    sync.RWMutex
	names []string
	set   map[string]struct{}
	limit int
}

func NewMemoryHistory(limit int) *MemoryHistory {
	return &MemoryHistory{set: map[string]struct{}{}, limit: limit}
}

func (h *MemoryHistory) Names(context.Context) []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return append([]string(nil), h.names...)
}

func (h *MemoryHistory) Add(_ context.Context, names ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, n := range names {
		n = Clean(n)
		key := Norm(n)
		if key == "" {
			continue
		}
		if _, ok := h.set[key]; ok {
			continue
		}
		h.set[key] = struct{}{}
		h.names = append(h.names, n)
		if h.limit > 0 && len(h.names) > h.limit {
			delete(h.set, Norm(h.names[0]))
			h.names = h.names[1:]
		}
	}
}
