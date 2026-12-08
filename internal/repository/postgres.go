package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ausiankin1/music-bot/internal/model"
)

var ErrNotFound = errors.New("not found")

type UserRepository struct {
	pool *pgxpool.Pool
}

func NewUserRepository(pool *pgxpool.Pool) *UserRepository {
	return &UserRepository{pool: pool}
}

// Upsert создаёт пользователя с дефолтными настройками, если его нет.
func (r *UserRepository) Upsert(ctx context.Context, userID int64, lang string) error {
	_, err := r.pool.Exec(ctx, `
        INSERT INTO users (user_id, source, lang)
        VALUES ($1, 'soundcloud', $2)
        ON CONFLICT (user_id) DO NOTHING
    `, userID, lang)
	return err
}

func (r *UserRepository) Get(ctx context.Context, userID int64) (*model.User, error) {
	u := &model.User{ID: userID}
	var src string
	err := r.pool.QueryRow(ctx, `SELECT source, lang FROM users WHERE user_id = $1`, userID).Scan(&src, &u.Lang)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	u.Source = model.Source(src)
	return u, nil
}

func (r *UserRepository) UpdateLang(ctx context.Context, userID int64, lang string) error {
	tag, err := r.pool.Exec(ctx, `UPDATE users SET lang = $1 WHERE user_id = $2`, lang, userID)
	if err != nil {
		return fmt.Errorf("update lang: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *UserRepository) UpdateSource(ctx context.Context, userID int64, src model.Source) error {
	tag, err := r.pool.Exec(ctx, `UPDATE users SET source = $1 WHERE user_id = $2`, src, userID)
	if err != nil {
		return fmt.Errorf("update source: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// AudioCacheRepository — кэш file_id.
type AudioCacheRepository struct {
	pool *pgxpool.Pool
}

func NewAudioCacheRepository(pool *pgxpool.Pool) *AudioCacheRepository {
	return &AudioCacheRepository{pool: pool}
}

func (r *AudioCacheRepository) Get(ctx context.Context, trackURL string) (*model.AudioCache, error) {
	var c model.AudioCache
	err := r.pool.QueryRow(ctx, `
        SELECT track_url, track_key, file_id, title, performer, duration, created_at
        FROM audio_cache WHERE track_url = $1
    `, trackURL).Scan(&c.TrackURL, &c.TrackKey, &c.FileID, &c.Title, &c.Performer, &c.Duration, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get audio cache: %w", err)
	}
	return &c, nil
}

// GetByKey ищет самый свежий файл по нормализованному ключу трека.
func (r *AudioCacheRepository) GetByKey(ctx context.Context, key string) (*model.AudioCache, error) {
	if key == "" {
		return nil, ErrNotFound
	}
	var c model.AudioCache
	err := r.pool.QueryRow(ctx, `
        SELECT track_url, track_key, file_id, title, performer, duration, created_at
        FROM audio_cache WHERE track_key = $1
        ORDER BY created_at DESC LIMIT 1
    `, key).Scan(&c.TrackURL, &c.TrackKey, &c.FileID, &c.Title, &c.Performer, &c.Duration, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get audio cache by key: %w", err)
	}
	return &c, nil
}

func (r *AudioCacheRepository) Save(ctx context.Context, c *model.AudioCache) error {
	_, err := r.pool.Exec(ctx, `
        INSERT INTO audio_cache (track_url, track_key, file_id, title, performer, duration)
        VALUES ($1, $2, $3, $4, $5, $6)
        ON CONFLICT (track_url) DO UPDATE SET
            track_key = EXCLUDED.track_key,
            file_id = EXCLUDED.file_id,
            title = EXCLUDED.title,
            performer = EXCLUDED.performer,
            duration = EXCLUDED.duration
    `, c.TrackURL, c.TrackKey, c.FileID, c.Title, c.Performer, c.Duration)
	return err
}

func (r *AudioCacheRepository) Delete(ctx context.Context, trackURL string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM audio_cache WHERE track_url = $1`, trackURL)
	return err
}

// DeleteByFileID удаляет все записи с протухшим file_id (при отказе Telegram).
func (r *AudioCacheRepository) DeleteByFileID(ctx context.Context, fileID string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM audio_cache WHERE file_id = $1`, fileID)
	return err
}

// NewPool создаёт пул соединений pgx.
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	cfg.MaxConns = 10
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping db: %w", err)
	}
	return pool, nil
}
