package coordinator

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Limiter is a per-key token bucket, keyed by client IP. Allow consumes one
// token and reports whether the request may proceed. Dev mode uses
// MemoryLimiter; production uses RedisLimiter when REDIS_URL is set.
type Limiter interface {
	Allow(ctx context.Context, key string) (bool, error)
	Close() error
}

const bucketTTLBuffer = 60 * time.Second

// MemoryLimiter is the in-process token bucket for dev and tests. State is
// lost on restart, which is fine: the point here is exercising the same
// limit semantics as Redis locally.
type MemoryLimiter struct {
	mu    sync.Mutex
	rate  float64 // tokens per second
	burst float64
	byKey map[string]bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func NewMemoryLimiter(rpm, burst int) *MemoryLimiter {
	return &MemoryLimiter{
		rate:  float64(rpm) / 60.0,
		burst: float64(burst),
		byKey: make(map[string]bucket),
	}
}

func (m *MemoryLimiter) Allow(_ context.Context, key string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	b := m.byKey[key]
	b.tokens = math.Min(m.burst, b.tokens+now.Sub(b.last).Seconds()*m.rate)
	b.last = now
	if b.tokens < 1 {
		m.byKey[key] = b
		return false, nil
	}
	b.tokens--
	m.byKey[key] = b
	return true, nil
}

func (m *MemoryLimiter) Close() error { return nil }

// RedisLimiter is the multi-instance token bucket. The script is the single
// source of truth for the algorithm; the Go side only marshals arguments, so
// every coordinator replica enforces the same limits per IP.
type RedisLimiter struct {
	rdb    *redis.Client
	script *redis.Script
	rate   float64 // tokens per second
	burst  float64
}

func NewRedisLimiter(redisURL string, rpm, burst int) (*RedisLimiter, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}
	rdb := redis.NewClient(opts)
	pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rdb.Ping(pingCtx).Err(); err != nil {
		rdb.Close()
		return nil, fmt.Errorf("connect to redis: %w", err)
	}
	return &RedisLimiter{
		rdb:    rdb,
		script: redis.NewScript(tokenBucketScript),
		rate:   float64(rpm) / 60.0,
		burst:  float64(burst),
	}, nil
}

// tokenBucketScript args: now (float seconds), rate (tokens/s), burst,
// cost, ttl (seconds). Keys: the bucket and its timestamp; the TTL stops
// unused IPs from accumulating keys forever.
const tokenBucketScript = `
local tokens = tonumber(redis.call('get', KEYS[1]))
if not tokens then tokens = ARGV[3] end
local last = tonumber(redis.call('get', KEYS[1] .. ':ts'))
if not last then last = ARGV[1] end
local now = tonumber(ARGV[1])
local elapsed = math.max(0, now - last)
tokens = math.min(ARGV[3], tokens + elapsed * tonumber(ARGV[2]))
local ttl = ARGV[5]
if tokens >= tonumber(ARGV[4]) then
  redis.call('set', KEYS[1], tokens - ARGV[4])
  redis.call('set', KEYS[1] .. ':ts', ARGV[1])
  redis.call('expire', KEYS[1], ttl)
  redis.call('expire', KEYS[1] .. ':ts', ttl)
  return 1
end
redis.call('set', KEYS[1], tokens)
redis.call('set', KEYS[1] .. ':ts', ARGV[1])
redis.call('expire', KEYS[1], ttl)
redis.call('expire', KEYS[1] .. ':ts', ttl)
return 0`

func (r *RedisLimiter) Allow(ctx context.Context, key string) (bool, error) {
	now := float64(time.Now().UnixNano()) / 1e9
	ttl := int((time.Duration(r.burst/r.rate*1e9) + bucketTTLBuffer).Seconds())
	res, err := r.script.Run(ctx, r.rdb,
		[]string{"ratelimit:" + key},
		now, r.rate, r.burst, 1, ttl,
	).Int()
	if err != nil {
		return false, fmt.Errorf("redis token bucket: %w", err)
	}
	return res == 1, nil
}

func (r *RedisLimiter) Close() error {
	return r.rdb.Close()
}
