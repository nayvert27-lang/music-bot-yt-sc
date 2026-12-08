package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFixLayout(t *testing.T) {
	cases := map[string]string{
		"ghbdtn": "привет",
		"руддщ":  "hello",
	}
	for in, want := range cases {
		if got := FixLayout(in); got != want {
			t.Errorf("FixLayout(%q) = %q, want %q", in, got, want)
		}
	}
	if got := FixLayout("abba тест"); got != "abba тест" {
		t.Errorf("mixed script must stay untouched, got %q", got)
	}
}

func TestTransliteration(t *testing.T) {
	cases := map[string]string{
		"моргенштерн": "morgenshtern",
		"щука":        "shchuka",
		"чай":         "chay",
		"юля":         "yulya",
	}
	for in, want := range cases {
		if got := ToLatin(in); got != want {
			t.Errorf("ToLatin(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ToCyrillic("shchuka"); got != "щука" {
		t.Errorf("ToCyrillic(shchuka) = %q", got)
	}
}

func TestMisspelledTranslitMatches(t *testing.T) {
	// "моргенштурн" должно быть близко к "morgenshtern" при сравнении между алфавитами.
	if s := Similarity("моргенштурн", "Morgenshtern"); s < 80 {
		t.Errorf("similarity = %.1f, want >= 80", s)
	}
}

func TestTypoCorrectionViaSuggest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`["тмный принц",["темный принц","темный принц клип","темный принц песня"]]`))
	}))
	defer srv.Close()

	s := &YouTubeSuggester{Client: srv.Client(), BaseURL: srv.URL}
	got, ok := pickSuggestion("тмный принц", s.Suggest(context.Background(), "тмный принц"))
	if !ok || got != "темный принц" {
		t.Fatalf("got %q ok=%v, want \"темный принц\"", got, ok)
	}
}

func TestSuggestionRejectedWhenUnrelated(t *testing.T) {
	if got, ok := pickSuggestion("abba", []string{"minecraft", "roblox"}); ok {
		t.Fatalf("unrelated suggestion accepted: %q", got)
	}
}

func TestHistoryFuzzyMatch(t *testing.T) {
	h := NewMemoryHistory(100)
	h.Add(context.Background(), "Morgenshtern", "Темный принц")
	best, score := ExtractOne("моргенштурн", h.Names(context.Background()))
	if best != "Morgenshtern" || score < 80 {
		t.Fatalf("got %q %.1f", best, score)
	}
	best, score = ExtractOne("тмный принц", h.Names(context.Background()))
	if best != "Темный принц" || score < 80 {
		t.Fatalf("got %q %.1f", best, score)
	}
	// длинный запрос с артистом не должен схлопываться в имя артиста
	if _, score := ExtractOne("morgenshtern cadillac", h.Names(context.Background())); score >= 80 {
		t.Fatalf("long query collapsed into history name, score %.1f", score)
	}
}
