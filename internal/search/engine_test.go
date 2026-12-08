package search

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/ausiankin1/music-bot/internal/model"
)

type fakeSearcher struct {
	data  map[string][]model.Track
	calls []string
}

func (f *fakeSearcher) Search(_ context.Context, q string, _ model.Source) ([]model.Track, error) {
	f.calls = append(f.calls, q)
	if r, ok := f.data[q]; ok {
		return r, nil
	}
	return nil, errors.New("ничего не найдено")
}

type fakeSuggester map[string][]string

func (f fakeSuggester) Suggest(_ context.Context, q string) []string { return f[q] }

func newEngine(s Searcher, sg Suggester, h History) *Engine {
	return NewEngine(s, sg, h, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestEngineTypoCorrectionShowsNote(t *testing.T) {
	fs := &fakeSearcher{data: map[string][]model.Track{
		"темный принц": {{URL: "u1", Title: "Темный принц", Uploader: "Кукрыниксы", Views: 1000}},
	}}
	sg := fakeSuggester{"тмный принц": {"темный принц клип"}}
	res, err := newEngine(fs, sg, nil).Search(context.Background(), "тмный принц", model.SourceYouTube)
	if err != nil {
		t.Fatal(err)
	}
	if res.Query != "темный принц" || !res.Corrected {
		t.Fatalf("query=%q corrected=%v", res.Query, res.Corrected)
	}
	if len(fs.calls) != 1 {
		t.Fatalf("expected a single search, got %v", fs.calls)
	}
}

func TestEngineFallbackToTransliteration(t *testing.T) {
	fs := &fakeSearcher{data: map[string][]model.Track{
		// по кириллице ничего нет, по латинице — есть
		"morgenshtern": {{URL: "u1", Title: "Cadillac", Uploader: "MORGENSHTERN", Views: 5_000_000}},
	}}
	res, err := newEngine(fs, nil, nil).Search(context.Background(), "моргенштерн", model.SourceYouTube)
	if err != nil {
		t.Fatal(err)
	}
	if res.Query != "morgenshtern" || !res.Corrected || len(res.Tracks) != 1 {
		t.Fatalf("query=%q corrected=%v tracks=%d (calls %v)", res.Query, res.Corrected, len(res.Tracks), fs.calls)
	}
}

func TestEngineFallbackOnLayoutMistake(t *testing.T) {
	fs := &fakeSearcher{data: map[string][]model.Track{
		"привет": {{URL: "u1", Title: "Привет", Uploader: "Artist"}},
	}}
	res, err := newEngine(fs, nil, nil).Search(context.Background(), "ghbdtn", model.SourceSoundCloud)
	if err != nil {
		t.Fatal(err)
	}
	if res.Query != "привет" {
		t.Fatalf("query=%q, calls %v", res.Query, fs.calls)
	}
}

func TestEngineFallbackOnLowSimilarity(t *testing.T) {
	fs := &fakeSearcher{data: map[string][]model.Track{
		"моргенштурн":  {{URL: "bad", Title: "Совсем другая песня", Uploader: "Кто-то"}},
		"morgenshturn": {{URL: "good", Title: "Cadillac", Uploader: "Morgenshtern"}},
	}}
	res, err := newEngine(fs, nil, nil).Search(context.Background(), "моргенштурн", model.SourceYouTube)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tracks[0].URL != "good" {
		t.Fatalf("expected good result first, got %+v (calls %v)", res.Tracks, fs.calls)
	}
}

func TestEngineNoFallbackWhenTopResultGood(t *testing.T) {
	fs := &fakeSearcher{data: map[string][]model.Track{
		"abba": {{URL: "u1", Title: "Dancing Queen", Uploader: "ABBA"}},
	}}
	res, err := newEngine(fs, nil, nil).Search(context.Background(), "abba", model.SourceYouTube)
	if err != nil || res.Corrected || len(fs.calls) != 1 {
		t.Fatalf("err=%v corrected=%v calls=%v", err, res != nil && res.Corrected, fs.calls)
	}
}

func TestEngineNothingFound(t *testing.T) {
	_, err := newEngine(&fakeSearcher{}, nil, nil).Search(context.Background(), "qqqq", model.SourceYouTube)
	if !errors.Is(err, ErrNothingFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestMergeDeduplicates(t *testing.T) {
	a := []model.Track{{URL: "1", Title: "Song", Uploader: "A"}}
	b := []model.Track{{URL: "1", Title: "Song", Uploader: "A"}, {URL: "2", Title: "SONG!", Uploader: "a"}, {URL: "3", Title: "Other", Uploader: "A"}}
	if got := merge(a, b); len(got) != 2 {
		t.Fatalf("got %d tracks, want 2: %+v", len(got), got)
	}
}

func TestRankPrefersOfficialAndPopular(t *testing.T) {
	tracks := []model.Track{
		{URL: "cover", Title: "Dancing Queen (cover)", Uploader: "randomguy", Views: 1_000},
		{URL: "official", Title: "Dancing Queen", Uploader: "ABBA - Topic", Views: 900_000_000},
	}
	got := rank(tracks, "abba dancing queen")
	if got[0].URL != "official" {
		t.Fatalf("official track should be first: %+v", got)
	}
}
