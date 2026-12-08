package search

import (
	"sort"
	"strings"
	"unicode"
)

// Norm приводит строку к виду для сравнения: нижний регистр, ё→е,
// всё кроме букв и цифр заменено пробелом, пробелы схлопнуты.
func Norm(s string) string {
	var b strings.Builder
	space := true
	for _, r := range strings.ToLower(s) {
		if r == 'ё' {
			r = 'е'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteRune(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

func levenshtein(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// Ratio — похожесть двух строк по Левенштейну, 0..100.
func Ratio(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 && len(rb) == 0 {
		return 100
	}
	m := max(len(ra), len(rb))
	return 100 * (1 - float64(levenshtein(ra, rb))/float64(m))
}

// TokenSortRatio игнорирует порядок слов.
func TokenSortRatio(a, b string) float64 {
	return Ratio(sortTokens(a), sortTokens(b))
}

func sortTokens(s string) string {
	t := strings.Fields(s)
	sort.Strings(t)
	return strings.Join(t, " ")
}

// PartialRatio — лучшее совпадение короткой строки внутри длинной.
func PartialRatio(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	if len(ra) > len(rb) {
		ra, rb = rb, ra
	}
	if len(ra) == 0 {
		return 0
	}
	best := 0.0
	for i := 0; i+len(ra) <= len(rb); i++ {
		if r := Ratio(string(ra), string(rb[i:i+len(ra)])); r > best {
			best = r
		}
	}
	return best
}

// WRatio — взвешенная оценка (в духе RapidFuzz WRatio), 0..100.
func WRatio(a, b string) float64 {
	a, b = Norm(a), Norm(b)
	if a == "" || b == "" {
		return 0
	}
	best := Ratio(a, b)
	best = max(best, 0.95*TokenSortRatio(a, b))
	scale := 0.9
	la, lb := float64(len([]rune(a))), float64(len([]rune(b)))
	if la/lb >= 8 || lb/la >= 8 {
		scale = 0.6
	}
	return max(best, scale*PartialRatio(a, b))
}

// Similarity сравнивает строки независимо от алфавита:
// кириллица и латиница сводятся к латинице.
func Similarity(a, b string) float64 {
	s := WRatio(a, b)
	if l := WRatio(ToLatin(a), ToLatin(b)); l > s {
		s = l
	}
	return s
}

// ExtractOne возвращает лучшее совпадение из choices (аналог rapidfuzz.process.extractOne).
// Сравнивается целая строка (без partial), чтобы "abba dancing queen" не схлопывалось в "abba".
func ExtractOne(query string, choices []string) (string, float64) {
	nq := Norm(query)
	lq := Norm(ToLatin(query))
	best, bestScore := "", 0.0
	for _, c := range choices {
		nc := Norm(c)
		s := max(Ratio(nq, nc), 0.95*TokenSortRatio(nq, nc),
			Ratio(lq, Norm(ToLatin(c))))
		if s > bestScore {
			best, bestScore = c, s
		}
	}
	return best, bestScore
}
