package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var (
	spotifyURLRe    = regexp.MustCompile(`https?://open\.spotify\.com/(?:intl-[a-z]+/)?(track|album|playlist|artist)/[A-Za-z0-9]+`)
	metaTagRe       = regexp.MustCompile(`<meta[^>]+(?:property|name)="(og:title|og:description)"[^>]+content="([^"]*)"`)
	ErrSpotifyOther = errors.New("unsupported spotify link type")
)

// ParseSpotifyLink находит ссылку Spotify в тексте. kind — track/album/...
func ParseSpotifyLink(text string) (link, kind string, ok bool) {
	m := spotifyURLRe.FindStringSubmatch(text)
	if m == nil {
		return "", "", false
	}
	return m[0], m[1], true
}

// SpotifyQuery читает название и исполнителя трека со страницы Spotify
// (Open Graph теги, без авторизации) и возвращает поисковый запрос "Artist Title".
func SpotifyQuery(ctx context.Context, link string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; MusicBot/1.0)")
	req.Header.Set("Accept-Language", "en")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("spotify status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}

	tags := map[string]string{}
	for _, m := range metaTagRe.FindAllStringSubmatch(string(body), -1) {
		tags[m[1]] = html.UnescapeString(m[2])
	}
	title := strings.TrimSpace(tags["og:title"])
	if title == "" {
		return "", errors.New("spotify: no title")
	}
	// og:description: "Artist · Song · 2019" (или "Song - song by Artist | Spotify")
	artist := ""
	if parts := strings.Split(tags["og:description"], "·"); len(parts) >= 2 {
		artist = strings.TrimSpace(parts[0])
	}
	return strings.TrimSpace(artist + " " + title), nil
}
