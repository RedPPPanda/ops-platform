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
		return false, nil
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

	if err := database.RDB.Set(ctx, key, bytes, ttl).Err(); err != nil {
		return nil
	}
	return nil
}

func TTL(ctx context.Context, key string) (time.Duration, bool, error) {
	if database.RDB == nil {
		return 0, false, nil
	}

	ttl, err := database.RDB.TTL(ctx, key).Result()
	if err != nil {
		return 0, false, err
	}
	if ttl < 0 {
		return ttl, false, nil
	}
	return ttl, true, nil
}

func TryLock(ctx context.Context, key string, ttl time.Duration) bool {
	if database.RDB == nil {
		return true
	}

	ok, err := database.RDB.SetNX(ctx, key, "1", ttl).Result()
	return err == nil && ok
}

func Delete(ctx context.Context, key string) error {
	if database.RDB == nil {
		return nil
	}

	if err := database.RDB.Del(ctx, key).Err(); err != nil {
		return nil
	}
	return nil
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

func ClusterMonitoringKey(id uint) string {
	return fmt.Sprintf("ops:cluster:monitoring:%d", id)
}

func ClusterNodeTableMetricsKey(clusterID uint, signature string) string {
	return fmt.Sprintf("ops:cluster:node-table-metrics:%d:%s", clusterID, signature)
}

func ClusterNodeTableMetricValueKey(clusterID uint, nodeID uint, columnKey string) string {
	return fmt.Sprintf("ops:cluster:node-table-metric-value:%d:%d:%s", clusterID, nodeID, columnKey)
}

func AnalysisDashboardKey(templateKey string, clusterID uint, analysisRange string, signature string) string {
	return fmt.Sprintf("ops:analysis:dashboard:%s:%d:%s:%s", templateKey, clusterID, analysisRange, signature)
}

func UserStorageQuotaKey(username string, clusterID uint) string {
	return fmt.Sprintf("ops:user:storage-quota:%s:%d", username, clusterID)
}

func UserLoginAuditKey(clusterID uint) string {
	return fmt.Sprintf("ops:user-login-audit:%d", clusterID)
}

func MonitoringRangeKey(dataSourceID uint, scope string, queryHash string, start string, end string, step string, unit string) string {
	return fmt.Sprintf("ops:monitoring:range:%d:%s:%s:%s:%s:%s:%s", dataSourceID, scope, queryHash, start, end, step, unit)
}

func MonitoringInstantKey(dataSourceID uint, scope string, queryHash string, unit string) string {
	return fmt.Sprintf("ops:monitoring:instant:%d:%s:%s:%s", dataSourceID, scope, queryHash, unit)
}

func RefreshAheadLockKey(key string) string {
	return fmt.Sprintf("ops:refresh-ahead-lock:%s", key)
}
