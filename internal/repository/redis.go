package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/ausiankin1/music-bot/internal/model"
)

// SearchCache — временное хранение результатов поиска в Redis.
type SearchCache struct {
	client *redis.Client
	ttl    time.Duration
}

func NewSearchCache(client *redis.Client, ttl time.Duration) *SearchCache {
	return &SearchCache{client: client, ttl: ttl}
}

// StoreList сохраняет все результаты поиска под ключом search:{id}.
func (c *SearchCache) StoreList(ctx context.Context, searchID string, res model.SearchResult) error {
	data, err := json.Marshal(res)
	if err != nil {
		return fmt.Errorf("marshal tracks: %w", err)
	}
	return c.client.Set(ctx, "search:"+searchID, data, c.ttl).Err()
}

func (c *SearchCache) GetList(ctx context.Context, searchID string) (*model.SearchResult, error) {
	data, err := c.client.Get(ctx, "search:"+searchID).Bytes()
	if err == redis.Nil {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("redis get: %w", err)
	}
	var res model.SearchResult
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("unmarshal search result: %w", err)
	}
	return &res, nil
}

// NewRedisClient создаёт клиент go-redis v9.
func NewRedisClient(addr, password string, db int) *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       db,
	})
}

// HistoryStore хранит имена артистов/треков для автокоррекции запросов
// (реализует search.History). Новые имена вытесняют самые старые.
type HistoryStore struct {
	client *redis.Client
	limit  int64
}

const historyKey = "search:history"

func NewHistoryStore(client *redis.Client, limit int64) *HistoryStore {
	return &HistoryStore{client: client, limit: limit}
}

func (h *HistoryStore) Names(ctx context.Context) []string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	names, err := h.client.ZRevRange(ctx, historyKey, 0, h.limit-1).Result()
	if err != nil {
		return nil
	}
	return names
}

func (h *HistoryStore) Add(ctx context.Context, names ...string) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	now := float64(time.Now().Unix())
	members := make([]redis.Z, 0, len(names))
	for _, n := range names {
		if n = strings.Join(strings.Fields(n), " "); n != "" {
			members = append(members, redis.Z{Score: now, Member: n})
		}
	}
	if len(members) == 0 {
		return
	}
	pipe := h.client.Pipeline()
	pipe.ZAdd(ctx, historyKey, members...)
	pipe.ZRemRangeByRank(ctx, historyKey, 0, -h.limit-1)
	_, _ = pipe.Exec(ctx)
}
