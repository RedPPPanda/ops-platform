package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"ops-platform/backend/internal/database"

	"github.com/redis/go-redis/v9"
)

func GetJSON(ctx context.Context, key string, target any) (bool, error) {
	if database.RDB == nil {
		return false, nil
	}

	value, err := database.RDB.Get(ctx, key).Result()
	if err == redis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	if err := json.Unmarshal([]byte(value), target); err != nil {
		return false, err
	}

	return true, nil
}

func SetJSON(ctx context.Context, key string, value any, ttl time.Duration) error {
	if database.RDB == nil {
		return nil
	}

	bytes, err := json.Marshal(value)
	if err != nil {
		return err
	}

	return database.RDB.Set(ctx, key, bytes, ttl).Err()
}

func Delete(ctx context.Context, key string) error {
	if database.RDB == nil {
		return nil
	}

	return database.RDB.Del(ctx, key).Err()
}

func NodeStatusKey(id uint) string {
	return fmt.Sprintf("ops:node:status:%d", id)
}

func NodeMetricsKey(id uint) string {
	return fmt.Sprintf("ops:node:metrics:%d", id)
}

func ClusterSummaryKey(id uint) string {
	return fmt.Sprintf("ops:cluster:summary:%d", id)
}

func ClusterMetricsKey(id uint) string {
	return fmt.Sprintf("ops:cluster:metrics:%d", id)
}
