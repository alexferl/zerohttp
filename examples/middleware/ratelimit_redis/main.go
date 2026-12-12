package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"
	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/ratelimit"
)

// RedisStore implements config.RateLimitStore using Redis for distributed
// rate limiting across multiple server instances.
type RedisStore struct {
	client    *redis.Client
	keyPrefix string
}

// NewRedisStore creates a new Redis-backed rate limit store.
// This allows rate limiting to work across multiple server instances.
func NewRedisStore(client *redis.Client) *RedisStore {
	return &RedisStore{
		client:    client,
		keyPrefix: "ratelimit:",
	}
}

// CheckAndRecord implements ratelimit.Store using Redis.
// Uses sliding window algorithm with Redis sorted sets.
func (s *RedisStore) CheckAndRecord(ctx context.Context, key string, now time.Time, limit ratelimit.Limit) (bool, int, time.Time, error) {
	windowStart := now.Add(-limit.Window)
	redisKey := s.keyPrefix + key

	// Remove old entries outside the window
	s.client.ZRemRangeByScore(ctx, redisKey, "0", fmt.Sprintf("%d", windowStart.UnixMilli()))

	// Count current entries in window
	count, err := s.client.ZCard(ctx, redisKey).Result()
	if err != nil {
		return false, 0, time.Time{}, err
	}

	if int(count) >= limit.Rate {
		// Rate limit exceeded
		oldest, _ := s.client.ZRangeWithScores(ctx, redisKey, 0, 0).Result()
		resetTime := now.Add(limit.Window)
		if len(oldest) > 0 {
			resetTime = time.UnixMilli(int64(oldest[0].Score)).Add(limit.Window)
		}
		return false, 0, resetTime, nil
	}

	// Add current request to the window
	err = s.client.ZAdd(ctx, redisKey, redis.Z{
		Score:  float64(now.UnixMilli()),
		Member: now.UnixNano(),
	}).Err()
	if err != nil {
		return false, 0, time.Time{}, err
	}

	// Set expiry on the key to auto-cleanup
	s.client.Expire(ctx, redisKey, limit.Window)

	remaining := limit.Rate - int(count) - 1
	resetTime := now.Add(limit.Window)

	return true, remaining, resetTime, nil
}

// Close releases resources associated with the store.
func (s *RedisStore) Close() error {
	return s.client.Close()
}

func main() {
	// Create Redis client
	client := redis.NewClient(&redis.Options{
		Addr: "localhost:6379",
	})

	// Test Redis connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		log.Fatalf("Failed to connect to Redis: %v\nMake sure Redis is running: docker run -d --name redis -p 6379:6379 redis:7-alpine", err)
	}

	// Create Redis-backed rate limit store
	rate := 10
	window := time.Minute
	store := NewRedisStore(client)

	// Configure the server with Redis store. FailOpen keeps serving if Redis
	// is unavailable.
	app := zh.New()
	app.Use(ratelimit.New(ratelimit.Config{
		Store:          store,
		Rate:           rate,
		Window:         window,
		Algorithm:      ratelimit.SlidingWindow,
		IncludeHeaders: new(true),
		FailOpen:       new(true),
	}))

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		limit := w.Header().Get(httpx.HeaderXRateLimitLimit)
		remaining := w.Header().Get(httpx.HeaderXRateLimitRemaining)
		reset := w.Header().Get(httpx.HeaderXRateLimitReset)

		return zh.R.JSON(w, http.StatusOK, zh.M{
			"message":   "Hello with Redis rate limiting!",
			"limit":     limit,
			"remaining": remaining,
			"reset":     reset,
		})
	}))

	log.Fatal(app.Start(context.Background()))
}
