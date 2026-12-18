package cache

import (
	"context"
	"fmt"
	"strconv"

	"github.com/redis/go-redis/v9"
)

const maxFeedSize = 500

// TimelineCache stores per-user ordered post IDs scored by unix millisecond timestamp.
type TimelineCache interface {
	AddToFeed(ctx context.Context, userID, postID string, scoreMs int64) error
	GetFeedRange(ctx context.Context, userID string, maxScoreExclusive string, count int64) ([]string, error)
}

// RedisTimelineCache implements TimelineCache using Redis sorted sets.
type RedisTimelineCache struct {
	client *redis.Client
}

// NewRedisTimelineCache constructs a RedisTimelineCache.
func NewRedisTimelineCache(client *redis.Client) *RedisTimelineCache {
	return &RedisTimelineCache{client: client}
}

func feedKey(userID string) string {
	return "feed:" + userID
}

func (r *RedisTimelineCache) AddToFeed(ctx context.Context, userID, postID string, scoreMs int64) error {
	key := feedKey(userID)
	pipe := r.client.Pipeline()
	pipe.ZAdd(ctx, key, redis.Z{
		Score:  float64(scoreMs),
		Member: postID,
	})
	pipe.ZRemRangeByRank(ctx, key, 0, -(maxFeedSize + 1))
	_, err := pipe.Exec(ctx)
	return err
}

func (r *RedisTimelineCache) GetFeedRange(ctx context.Context, userID string, maxScoreExclusive string, count int64) ([]string, error) {
	maxOpt := "+inf"
	if maxScoreExclusive != "" {
		if _, err := strconv.ParseInt(maxScoreExclusive, 10, 64); err != nil {
			return nil, fmt.Errorf("invalid cursor: %w", err)
		}
		maxOpt = "(" + maxScoreExclusive
	}
	return r.client.ZRevRangeByScore(ctx, feedKey(userID), &redis.ZRangeBy{
		Max:    maxOpt,
		Min:    "-inf",
		Offset: 0,
		Count:  count,
	}).Result()
}
