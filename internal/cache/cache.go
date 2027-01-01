package cache

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"bsip-backend/internal/config"

	"github.com/redis/go-redis/v9"
)

// Store defines a minimal key-value cache with TTL, shared across lockout,
// dashboard/public stats caching, and health probes.
type Store interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key string, val string, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	Ping(ctx context.Context) error
}

// NewFromConfig returns a Redis-backed store when REDIS_HOST is configured
// and reachable, automatically falling back to an in-memory TTL store otherwise.
func NewFromConfig(cfg *config.Config) Store {
	if cfg.RedisHost == "" {
		return NewMemoryStore()
	}

	client := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%s", cfg.RedisHost, cfg.RedisPort),
		Password: cfg.RedisPass,
		DB:       cfg.RedisDB,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		slog.Warn("redis unreachable, falling back to in-memory cache", "error", err)
		_ = client.Close()
		return NewMemoryStore()
	}

	return &RedisStore{client: client}
}

type RedisStore struct {
	client *redis.Client
}

func (r *RedisStore) Get(ctx context.Context, key string) (string, bool, error) {
	val, err := r.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (r *RedisStore) Set(ctx context.Context, key string, val string, ttl time.Duration) error {
	return r.client.Set(ctx, key, val, ttl).Err()
}

func (r *RedisStore) Delete(ctx context.Context, key string) error {
	return r.client.Del(ctx, key).Err()
}

func (r *RedisStore) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

type memEntry struct {
	val       string
	expiresAt time.Time
}

type MemoryStore struct {
	mu    sync.RWMutex
	items map[string]memEntry
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{items: make(map[string]memEntry)}
}

func (m *MemoryStore) Get(_ context.Context, key string) (string, bool, error) {
	m.mu.RLock()
	entry, ok := m.items[key]
	m.mu.RUnlock()
	if !ok {
		return "", false, nil
	}
	if !entry.expiresAt.IsZero() && time.Now().After(entry.expiresAt) {
		m.mu.Lock()
		delete(m.items, key)
		m.mu.Unlock()
		return "", false, nil
	}
	return entry.val, true, nil
}

func (m *MemoryStore) Set(_ context.Context, key string, val string, ttl time.Duration) error {
	m.mu.Lock()
	var exp time.Time
	if ttl > 0 {
		exp = time.Now().Add(ttl)
	}
	m.items[key] = memEntry{val: val, expiresAt: exp}
	m.mu.Unlock()
	return nil
}

func (m *MemoryStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.items, key)
	m.mu.Unlock()
	return nil
}

func (m *MemoryStore) Ping(_ context.Context) error {
	return nil
}

const (
	KeyPublicStatsLanding = "go:public_stats_landing"
	KeyPublicBSUMap       = "go:public_bsu_map"
	keyPublicLandingEpoch = "go:public_landing_epoch"
)

// PublicStatsCacheKey returns a cache key scoped by invalidation epoch and optional year
// so InvalidatePublicLanding invalidates both default and ?tahun=YYYY responses in O(1).
func PublicStatsCacheKey(ctx context.Context, store Store, tahun int) string {
	epoch := "0"
	if store != nil {
		if v, ok, err := store.Get(ctx, keyPublicLandingEpoch); err == nil && ok && v != "" {
			epoch = v
		}
	}
	if tahun > 0 {
		return fmt.Sprintf("%s:%s:%d", KeyPublicStatsLanding, epoch, tahun)
	}
	if epoch == "0" {
		return KeyPublicStatsLanding
	}
	return fmt.Sprintf("%s:%s", KeyPublicStatsLanding, epoch)
}

// InvalidatePublicLanding clears cached landing-page stats, map points, and
// dashboard aggregates so external consumers (bsi-patriot.id) immediately
// observe fresh database state after any BSU/penyetoran/master mutation.
func InvalidatePublicLanding(ctx context.Context, store Store) {
	if store == nil {
		return
	}
	_ = store.Set(ctx, keyPublicLandingEpoch, fmt.Sprintf("%d", time.Now().UnixNano()), 24*time.Hour)
	todayKey := time.Now().Format("2006-01-02")
	keys := []string{
		KeyPublicStatsLanding,
		KeyPublicBSUMap,
		"public_stats_landing",
		"public_bsu_map",
		"dashboard_overview_counts",
		"dashboard_total_berat",
		"dashboard_aktivitas_counts",
		"dashboard_bulanan_" + todayKey,
		"dashboard_perbandingan_" + todayKey,
	}
	for _, k := range keys {
		_ = store.Delete(ctx, k)
	}
}
