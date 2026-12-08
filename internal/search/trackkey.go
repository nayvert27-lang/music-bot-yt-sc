package search

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

var (
	bracketsRe = regexp.MustCompile(`[\(\[\{][^\)\]\}]*[\)\]\}]`)
	featRe     = regexp.MustCompile(`(?i)\b(?:feat|ft|featuring)\b\.?.*$`)
	noiseRe    = regexp.MustCompile(`(?i)\b(?:official|video|audio|lyrics?|lyric video|hd|hq|remastered|клип|текст)\b`)
)

// TrackKey строит нормализованный ключ трека для кэша file_id.
//
// Ключ не зависит от регистра, пунктуации, скобочных пометок "(Official Video)",
// "feat. ..." и порядка слов, поэтому "Artist - Title" и "Title — Artist"
// (разный порядок отдают Shazam и Яндекс.Музыка) дают один и тот же ключ.
// Пустая строка означает, что ключ построить нельзя.
func TrackKey(artist, title string) string {
	s := strings.ToLower(artist + " " + title)
	s = bracketsRe.ReplaceAllString(s, " ")
	s = featRe.ReplaceAllString(s, " ")
	s = noiseRe.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "ё", "е")

	words := strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) < 2 {
		return ""
	}
	sort.Strings(words)
	return strings.Join(words, " ")
}
