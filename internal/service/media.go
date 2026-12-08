package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var yandexTrackRe = regexp.MustCompile(`https?://music\.yandex\.(?:ru|com|by|kz|uz)/(?:album/\d+/)?track/\d+`)

// ParseYandexTrackLink находит ссылку на трек Яндекс.Музыки в тексте.
func ParseYandexTrackLink(text string) (string, bool) {
	m := yandexTrackRe.FindString(text)
	return m, m != ""
}

// ErrMediaDisabled — MEDIA_WORKER_URL не задан.
var ErrMediaDisabled = errors.New("media worker disabled")

// MediaClient — HTTP-клиент внутреннего Python Media Worker.
type MediaClient struct {
	baseURL string
	http    *http.Client
}

func NewMediaClient(baseURL string, timeout time.Duration) *MediaClient {
	return &MediaClient{baseURL: strings.TrimRight(baseURL, "/"), http: &http.Client{Timeout: timeout}}
}

// Enabled безопасен для nil-получателя.
func (m *MediaClient) Enabled() bool { return m != nil && m.baseURL != "" }

type RecognizeResult struct {
	Found  bool   `json:"found"`
	Artist string `json:"artist"`
	Title  string `json:"title"`
}

// Recognize отправляет голосовое/кружок воркеру (ffmpeg + shazamio).
func (m *MediaClient) Recognize(ctx context.Context, name string, r io.Reader) (*RecognizeResult, error) {
	if !m.Enabled() {
		return nil, ErrMediaDisabled
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", name)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(part, r); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	var out RecognizeResult
	if err := m.do(ctx, "/recognize", w.FormDataContentType(), &body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type YandexTrack struct {
	Artist string `json:"artist"`
	Title  string `json:"title"`
	Query  string `json:"query"`
}

// ResolveYandex достаёт artist/title со страницы трека Яндекс.Музыки.
func (m *MediaClient) ResolveYandex(ctx context.Context, link string) (*YandexTrack, error) {
	if !m.Enabled() {
		return nil, ErrMediaDisabled
	}
	payload, _ := json.Marshal(map[string]string{"url": link})
	var out YandexTrack
	if err := m.do(ctx, "/resolve/yandex", "application/json", bytes.NewReader(payload), &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.Query) == "" {
		return nil, errors.New("yandex: empty query")
	}
	return &out, nil
}

func (m *MediaClient) do(ctx context.Context, path, contentType string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := m.http.Do(req)
	if err != nil {
		return fmt.Errorf("media worker: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("media worker %s: status %d: %s", path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return json.Unmarshal(data, out)
}
