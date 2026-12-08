package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/ausiankin1/music-bot/internal/model"
)

// FileIDCache — кэш Telegram file_id: Redis (горячий слой) поверх PostgreSQL
// (источник правды). Ищется по URL трека и по нормализованному ключу artist+title.
// Ошибки Redis не критичны — деградируем до чистого Postgres.
type FileIDCache struct {
	pg  *AudioCacheRepository
	rdb *redis.Client
	ttl time.Duration // 0 — Redis-слой отключён
}

func NewFileIDCache(pg *AudioCacheRepository, rdb *redis.Client, ttl time.Duration) *FileIDCache {
	return &FileIDCache{pg: pg, rdb: rdb, ttl: ttl}
}

func urlKey(u string) string   { return "fileid:url:" + u }
func trackKey(k string) string { return "fileid:key:" + k }

func (c *FileIDCache) redisGet(ctx context.Context, key string) *model.AudioCache {
	if c.ttl <= 0 || c.rdb == nil {
		return nil
	}
	data, err := c.rdb.Get(ctx, key).Bytes()
	if err != nil {
		return nil
	}
	var ac model.AudioCache
	if json.Unmarshal(data, &ac) != nil || ac.FileID == "" {
		return nil
	}
	return &ac
}

func (c *FileIDCache) redisSet(ctx context.Context, ac *model.AudioCache) {
	if c.ttl <= 0 || c.rdb == nil {
		return
	}
	data, err := json.Marshal(ac)
	if err != nil {
		return
	}
	pipe := c.rdb.Pipeline()
	pipe.Set(ctx, urlKey(ac.TrackURL), data, c.ttl)
	if ac.TrackKey != "" {
		pipe.Set(ctx, trackKey(ac.TrackKey), data, c.ttl)
	}
	_, _ = pipe.Exec(ctx)
}

func (c *FileIDCache) GetByURL(ctx context.Context, trackURL string) (*model.AudioCache, error) {
	if ac := c.redisGet(ctx, urlKey(trackURL)); ac != nil {
		return ac, nil
	}
	ac, err := c.pg.Get(ctx, trackURL)
	if err == nil {
		c.redisSet(ctx, ac)
	}
	return ac, err
}

func (c *FileIDCache) GetByKey(ctx context.Context, key string) (*model.AudioCache, error) {
	if key == "" {
		return nil, ErrNotFound
	}
	if ac := c.redisGet(ctx, trackKey(key)); ac != nil {
		return ac, nil
	}
	ac, err := c.pg.GetByKey(ctx, key)
	if err == nil {
		c.redisSet(ctx, ac)
	}
	return ac, err
}

func (c *FileIDCache) Save(ctx context.Context, ac *model.AudioCache) error {
	if err := c.pg.Save(ctx, ac); err != nil {
		return err
	}
	c.redisSet(ctx, ac)
	return nil
}

// Invalidate удаляет протухший file_id из обоих слоёв.
func (c *FileIDCache) Invalidate(ctx context.Context, ac *model.AudioCache) error {
	var errs []error
	if c.rdb != nil {
		keys := []string{urlKey(ac.TrackURL)}
		if ac.TrackKey != "" {
			keys = append(keys, trackKey(ac.TrackKey))
		}
		errs = append(errs, c.rdb.Del(ctx, keys...).Err())
	}
	errs = append(errs, c.pg.DeleteByFileID(ctx, ac.FileID))
	return errors.Join(errs...)
}

// ---- Результаты распознавания (для кнопки «Скачать») ----

type RecognitionStore struct {
	client *redis.Client
	ttl    time.Duration
}

func NewRecognitionStore(client *redis.Client, ttl time.Duration) *RecognitionStore {
	return &RecognitionStore{client: client, ttl: ttl}
}

func (s *RecognitionStore) Put(ctx context.Context, id string, r model.Recognition) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.client.Set(ctx, "recog:"+id, data, s.ttl).Err()
}

func (s *RecognitionStore) Get(ctx context.Context, id string) (*model.Recognition, error) {
	data, err := s.client.Get(ctx, "recog:"+id).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var r model.Recognition
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}
