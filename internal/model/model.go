package model

import "time"

// Source — источник поиска треков.
type Source string

const (
	SourceSoundCloud Source = "soundcloud"
	SourceYouTube    Source = "youtube"
)

func (s Source) Label() string {
	if s == SourceYouTube {
		return "🔴 YouTube"
	}
	return "🟠 SoundCloud"
}

func (s Source) Toggle() Source {
	if s == SourceYouTube {
		return SourceSoundCloud
	}
	return SourceYouTube
}

// Track — метаданные найденного трека.
type Track struct {
	ID       string
	Title    string
	Uploader string
	Duration int
	URL      string
	Views    int64
}

// User — настройки пользователя.
type User struct {
	ID        int64
	Source    Source
	Lang      string
	CreatedAt time.Time
}

// AudioCache — закэшированный file_id трека.
type AudioCache struct {
	TrackURL  string
	TrackKey  string // нормализованный ключ artist+title (см. search.TrackKey)
	FileID    string
	Title     string
	Performer string
	Duration  int
	CreatedAt time.Time
}

// DownloadTask — задача для Worker Pool.
type DownloadTask struct {
	ChatID    int64
	Lang      string
	TrackURL  string
	TrackKey  string // если задан — сохраняется в кэше вместо ключа из title/performer
	Title     string
	Performer string
	Duration  int
}

// SearchResult — сохранённая выдача поиска (с пометкой об автокоррекции).
type SearchResult struct {
	Tracks         []Track `json:"tracks"`
	CorrectedQuery string  `json:"corrected_query,omitempty"`
}

// Recognition — результат распознавания голосового/кружка (хранится в Redis).
type Recognition struct {
	Artist string `json:"artist"`
	Title  string `json:"title"`
}
