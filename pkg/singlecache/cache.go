package singlecache

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

// Outcome describes how a read-through cache request was satisfied.
const (
	OutcomeHit       = "HIT"
	OutcomeMiss      = "MISS"
	OutcomeCoalesced = "COALESCED"
	OutcomeBypass    = "BYPASS"
)

type cachedEnvelope struct {
	StoredAtUnixMs int64           `json:"stored_at_unix_ms"`
	Payload        json.RawMessage `json:"payload"`
}

// Cache provides Redis read-through caching with singleflight stampede coalescing.
type Cache struct {
	rdb     *redis.Client
	softTTL time.Duration
	hardTTL time.Duration
	group   singleflight.Group
}

// New creates a stampede-safe read-through cache. When rdb is nil, singleflight coalescing still operates in-process.
func New(rdb *redis.Client, softTTL, hardTTL time.Duration) *Cache {
	if softTTL <= 0 {
		softTTL = 5 * time.Second
	}
	if hardTTL < softTTL {
		hardTTL = 60 * time.Second
	}
	return &Cache{rdb: rdb, softTTL: softTTL, hardTTL: hardTTL}
}

// GetOrLoad returns JSON bytes from Redis or executes loader once across concurrent callers.
func (c *Cache) GetOrLoad(ctx context.Context, key string, loader func(context.Context) ([]byte, error)) ([]byte, string, error) {
	if c.rdb != nil {
		rCtx, cancel := context.WithTimeout(ctx, 120*time.Millisecond)
		raw, err := c.rdb.Get(rCtx, key).Bytes()
		cancel()
		if err == nil {
			var env cachedEnvelope
			if json.Unmarshal(raw, &env) == nil && len(env.Payload) > 0 {
				age := time.Since(time.UnixMilli(env.StoredAtUnixMs))
				if age > c.softTTL {
					// Background stale-while-revalidate refresh via singleflight
					go func() {
						bgCtx, bgCancel := context.WithTimeout(context.Background(), 2*time.Second)
						defer bgCancel()
						_, _, _ = c.loadSingleflight(bgCtx, key, loader)
					}()
				}
				return env.Payload, OutcomeHit, nil
			}
		}
	}

	data, shared, err := c.loadSingleflight(ctx, key, loader)
	if err != nil {
		return nil, OutcomeBypass, err
	}
	if c.rdb == nil {
		if shared {
			return data, OutcomeCoalesced, nil
		}
		return data, OutcomeBypass, nil
	}
	if shared {
		return data, OutcomeCoalesced, nil
	}
	return data, OutcomeMiss, nil
}

func (c *Cache) loadSingleflight(ctx context.Context, key string, loader func(context.Context) ([]byte, error)) ([]byte, bool, error) {
	val, err, shared := c.group.Do(key, func() (any, error) {
		payload, loadErr := loader(ctx)
		if loadErr != nil {
			return nil, loadErr
		}
		if c.rdb != nil {
			envBytes, mErr := json.Marshal(cachedEnvelope{
				StoredAtUnixMs: time.Now().UnixMilli(),
				Payload:        payload,
			})
			if mErr == nil {
				wCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
				_ = c.rdb.Set(wCtx, key, envBytes, c.hardTTL).Err()
				cancel()
			}
		}
		return payload, nil
	})
	if err != nil {
		return nil, shared, err
	}
	return val.([]byte), shared, nil
}
