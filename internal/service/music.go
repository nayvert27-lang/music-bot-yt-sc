package service

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ausiankin1/music-bot/internal/i18n"
	"github.com/ausiankin1/music-bot/internal/model"
	"github.com/ausiankin1/music-bot/internal/repository"
	"github.com/ausiankin1/music-bot/internal/search"
)

type YTDLP struct {
	searchTimeout time.Duration
	logger        *slog.Logger
}

func NewYTDLP(searchTimeout time.Duration, logger *slog.Logger) *YTDLP {
	return &YTDLP{searchTimeout: searchTimeout, logger: logger}
}

type ytdlpEntry struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Uploader string  `json:"uploader"`
	Artist   string  `json:"artist"`
	Channel  string  `json:"channel"`
	Duration float64 `json:"duration"`
	URL      string  `json:"url"`
	Webpage  string  `json:"webpage_url"`
	Views    float64 `json:"view_count"`
	Plays    float64 `json:"playback_count"`
}

// MaxResults — сколько результатов запрашиваем у yt-dlp (3 страницы по 10).
const MaxResults = 30

// Search выполняет поиск через yt-dlp и возвращает не более 10 треков.
func (y *YTDLP) Search(ctx context.Context, query string, source model.Source) ([]model.Track, error) {
	prefix := "scsearch"
	if source == model.SourceYouTube {
		prefix = "ytsearch"
	}
	searchURL := fmt.Sprintf("%s%d:%s", prefix, MaxResults, query)

	ctx, cancel := context.WithTimeout(ctx, y.searchTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "yt-dlp",
		"--dump-json",
		"--flat-playlist",
		"--no-warnings",
		"--skip-download",
		searchURL,
	)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start yt-dlp: %w", err)
	}

	tracks := make([]model.Track, 0, MaxResults)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for scanner.Scan() && len(tracks) < MaxResults {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var e ytdlpEntry
		if err := json.Unmarshal(line, &e); err != nil {
			y.logger.Warn("skip malformed yt-dlp line", "err", err)
			continue
		}
		url := e.Webpage
		if url == "" {
			url = e.URL
		}
		if url == "" {
			continue
		}
		performer := e.Artist
		if performer == "" {
			performer = e.Uploader
		}
		if performer == "" {
			performer = e.Channel
		}
		if performer == "" {
			performer = "Unknown"
		}
		tracks = append(tracks, model.Track{
			ID:       e.ID,
			Title:    strings.TrimSpace(e.Title),
			Uploader: strings.TrimSpace(performer),
			Duration: int(e.Duration),
			URL:      url,
			Views:    int64(max(e.Views, e.Plays)),
		})
	}

	if err := scanner.Err(); err != nil {
		y.logger.Warn("scanner error", "err", err)
	}
	_ = cmd.Wait()

	if ctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("поиск превысил таймаут %s", y.searchTimeout)
	}
	if len(tracks) == 0 {
		return nil, fmt.Errorf("ничего не найдено")
	}
	return tracks, nil
}

// MusicService — бизнес-логика поиска и выдачи треков.
type MusicService struct {
	engine     *search.Engine
	users      *repository.UserRepository
	cache      *repository.FileIDCache
	searchRepo *repository.SearchCache
	recog      *repository.RecognitionStore
	logger     *slog.Logger
}

func NewMusicService(
	engine *search.Engine,
	users *repository.UserRepository,
	cache *repository.FileIDCache,
	searchRepo *repository.SearchCache,
	recog *repository.RecognitionStore,
	logger *slog.Logger,
) *MusicService {
	return &MusicService{
		engine:     engine,
		users:      users,
		cache:      cache,
		searchRepo: searchRepo,
		recog:      recog,
		logger:     logger,
	}
}

// SearchAndStore выполняет умный поиск и сохраняет выдачу в Redis.
// Возвращает id поиска и результат (с пометкой об автокоррекции).
func (s *MusicService) SearchAndStore(ctx context.Context, source model.Source, query string) (string, *model.SearchResult, error) {
	res, err := s.engine.Search(ctx, query, source)
	if err != nil {
		return "", nil, err
	}
	out := &model.SearchResult{Tracks: res.Tracks}
	if res.Corrected {
		out.CorrectedQuery = res.Query
	}
	searchID := uuid.NewString()
	if err := s.searchRepo.StoreList(ctx, searchID, *out); err != nil {
		return "", nil, fmt.Errorf("не удалось сохранить результаты поиска: %w", err)
	}
	return searchID, out, nil
}

func (s *MusicService) GetSearch(ctx context.Context, searchID string) (*model.SearchResult, error) {
	return s.searchRepo.GetList(ctx, searchID)
}

// RecordHistory запоминает имена скачанного трека для автокоррекции будущих запросов.
func (s *MusicService) RecordHistory(ctx context.Context, names ...string) {
	s.engine.RecordNames(ctx, names...)
}

func (s *MusicService) GetTrack(ctx context.Context, searchID string, idx int) (*model.Track, error) {
	res, err := s.searchRepo.GetList(ctx, searchID)
	if err != nil {
		return nil, err
	}
	if idx < 0 || idx >= len(res.Tracks) {
		return nil, repository.ErrNotFound
	}
	return &res.Tracks[idx], nil
}

// GetCached ищет file_id по URL трека.
func (s *MusicService) GetCached(ctx context.Context, trackURL string) (*model.AudioCache, error) {
	return s.cache.GetByURL(ctx, trackURL)
}

// GetCachedByKey ищет file_id по нормализованному ключу artist+title.
func (s *MusicService) GetCachedByKey(ctx context.Context, artist, title string) (*model.AudioCache, error) {
	return s.cache.GetByKey(ctx, search.TrackKey(artist, title))
}

// SaveCache сохраняет file_id; ключ строится из title/performer, если не задан.
func (s *MusicService) SaveCache(ctx context.Context, c *model.AudioCache) error {
	if c.TrackKey == "" {
		c.TrackKey = search.TrackKey(c.Performer, c.Title)
	}
	return s.cache.Save(ctx, c)
}

func (s *MusicService) InvalidateCache(ctx context.Context, c *model.AudioCache) error {
	return s.cache.Invalidate(ctx, c)
}

func (s *MusicService) StoreRecognition(ctx context.Context, r model.Recognition) (string, error) {
	id := uuid.NewString()[:8]
	return id, s.recog.Put(ctx, id, r)
}

func (s *MusicService) GetRecognition(ctx context.Context, id string) (*model.Recognition, error) {
	return s.recog.Get(ctx, id)
}

// SearchTop возвращает лучший результат поиска по запросу.
func (s *MusicService) SearchTop(ctx context.Context, source model.Source, query string) (*model.Track, error) {
	res, err := s.engine.Search(ctx, query, source)
	if err != nil {
		return nil, err
	}
	if len(res.Tracks) == 0 {
		return nil, search.ErrNothingFound
	}
	return &res.Tracks[0], nil
}

// GetUser возвращает пользователя, создавая его при первом обращении.
func (s *MusicService) GetUser(ctx context.Context, userID int64, defaultLang string) (*model.User, error) {
	if err := s.users.Upsert(ctx, userID, defaultLang); err != nil {
		return nil, err
	}
	return s.users.Get(ctx, userID)
}

func (s *MusicService) ToggleUserSource(ctx context.Context, userID int64, defaultLang string) (model.Source, error) {
	u, err := s.GetUser(ctx, userID, defaultLang)
	if err != nil {
		return "", err
	}
	next := u.Source.Toggle()
	if err := s.users.UpdateSource(ctx, userID, next); err != nil {
		return "", err
	}
	return next, nil
}

func (s *MusicService) ToggleUserLang(ctx context.Context, userID int64, defaultLang string) (string, error) {
	u, err := s.GetUser(ctx, userID, defaultLang)
	if err != nil {
		return "", err
	}
	next := i18n.Toggle(u.Lang)
	if err := s.users.UpdateLang(ctx, userID, next); err != nil {
		return "", err
	}
	return next, nil
}
