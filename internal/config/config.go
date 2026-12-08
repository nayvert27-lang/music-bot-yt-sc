package config

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"
)

type Config struct {
	BotToken      string `env:"BOT_TOKEN,required"`
	PostgresDSN   string `env:"POSTGRES_DSN,required"`
	RedisAddr     string `env:"REDIS_ADDR" envDefault:"localhost:6379"`
	RedisPassword string `env:"REDIS_PASSWORD" envDefault:""`
	RedisDB       int    `env:"REDIS_DB" envDefault:"0"`
	BotUsername   string `env:"BOT_USERNAME" envDefault:"youtube_spotify_sc_music_bot"`
	LogLevel      string `env:"LOG_LEVEL" envDefault:"info"`

	WorkerCount     int           `env:"WORKER_COUNT" envDefault:"3"`
	WorkerQueueSize int           `env:"WORKER_QUEUE_SIZE" envDefault:"32"`
	SearchTimeout   time.Duration `env:"SEARCH_TIMEOUT" envDefault:"15s"`
	DownloadTimeout time.Duration `env:"DOWNLOAD_TIMEOUT" envDefault:"2m"`
	SearchResultTTL time.Duration `env:"SEARCH_RESULT_TTL" envDefault:"15m"`
	TempDir         string        `env:"TEMP_DIR" envDefault:"/tmp/music_bot"`

	// Python Media Worker (Shazam + Yandex Music). Пусто — функции отключены.
	MediaWorkerURL     string        `env:"MEDIA_WORKER_URL" envDefault:""`
	MediaWorkerTimeout time.Duration `env:"MEDIA_WORKER_TIMEOUT" envDefault:"45s"`
	RecognitionTTL     time.Duration `env:"RECOGNITION_TTL" envDefault:"1h"`
	// Redis-слой поверх Postgres для file_id (0 — отключить).
	FileIDRedisTTL time.Duration `env:"FILE_ID_REDIS_TTL" envDefault:"24h"`
}

func Load() (*Config, error) {
	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, fmt.Errorf("parse env: %w", err)
	}
	return cfg, nil
}

func (c *Config) SlogLevel() slog.Level {
	switch c.LogLevel {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
