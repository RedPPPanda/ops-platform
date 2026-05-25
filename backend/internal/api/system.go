package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type CacheEntry struct {
	Key         string `json:"key"`
	Kind        string `json:"kind"`
	Purpose     string `json:"purpose"`
	TTLSeconds  int64  `json:"ttl_seconds"`
	SizeBytes   int    `json:"size_bytes"`
	Preview     any    `json:"preview"`
	PreviewText string `json:"preview_text"`
}

type SystemOverview struct {
	Source       string               `json:"source"`
	ObservedAt   time.Time            `json:"observed_at"`
	ClusterCount int64                `json:"cluster_count"`
	Capacity     ClusterCapacity      `json:"capacity"`
	StatusCounts []ClusterStatusCount `json:"status_counts"`
}

func GetSystemOverview(c *gin.Context) {
	var clusterCount int64
	if err := database.DB.Model(&models.Cluster{}).Count(&clusterCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count clusters failed"})
		return
	}

	var capacity ClusterCapacity
	if err := database.DB.Model(&models.Node{}).
		Select("COUNT(*) AS node_count, COALESCE(SUM(cpu_core_count), 0) AS cpu_core, COALESCE(SUM(memory_gb), 0) AS memory_gb, COALESCE(SUM(gpu_count), 0) AS gpu_count").
		Scan(&capacity).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform capacity failed"})
		return
	}

	var statusCounts []ClusterStatusCount
	if err := database.DB.Model(&models.Node{}).
		Select("status, COUNT(*) AS count").
		Group("status").
		Order("status ASC").
		Scan(&statusCounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node status counts failed"})
		return
	}

	c.JSON(http.StatusOK, SystemOverview{
		Source:       "database",
		ObservedAt:   time.Now(),
		ClusterCount: clusterCount,
		Capacity:     capacity,
		StatusCounts: statusCounts,
	})
}

func ListCacheEntries(c *gin.Context) {
	if database.RDB == nil {
		c.JSON(http.StatusOK, gin.H{"items": []CacheEntry{}, "total": 0, "status": "not_initialized"})
		return
	}

	pattern := strings.TrimSpace(c.DefaultQuery("pattern", "ops:*"))
	if pattern == "" || !strings.HasPrefix(pattern, "ops:") {
		pattern = "ops:*"
	}

	limit := parsePositiveInt(c.Query("limit"), 100)
	if limit > 500 {
		limit = 500
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()

	keys, err := scanRedisKeys(ctx, pattern, limit)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"items": []CacheEntry{}, "total": 0, "status": "error", "error": "redis unavailable"})
		return
	}
	sort.Strings(keys)

	items := make([]CacheEntry, 0, len(keys))
	for _, key := range keys {
		entry, err := cacheEntry(ctx, key)
		if err != nil {
			continue
		}
		items = append(items, entry)
	}

	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items), "status": "ok"})
}

func scanRedisKeys(ctx context.Context, pattern string, limit int) ([]string, error) {
	keys := make([]string, 0, limit)
	var cursor uint64
	for {
		batch, next, err := database.RDB.Scan(ctx, cursor, pattern, 100).Result()
		if err != nil {
			return nil, err
		}
		keys = append(keys, batch...)
		if len(keys) >= limit {
			keys = keys[:limit]
			break
		}
		if next == 0 {
			break
		}
		cursor = next
	}
	return keys, nil
}

func cacheEntry(ctx context.Context, key string) (CacheEntry, error) {
	value, err := database.RDB.Get(ctx, key).Result()
	if err == redis.Nil {
		return CacheEntry{}, err
	}
	if err != nil {
		return CacheEntry{}, err
	}

	ttl, err := database.RDB.TTL(ctx, key).Result()
	if err != nil {
		return CacheEntry{}, err
	}

	entry := CacheEntry{
		Key:        key,
		Kind:       cacheKind(key),
		Purpose:    cachePurpose(key),
		TTLSeconds: ttlSeconds(ttl),
		SizeBytes:  len(value),
	}

	var decoded any
	if err := json.Unmarshal([]byte(value), &decoded); err == nil {
		entry.Preview = trimPreview(decoded, 3)
	} else {
		entry.PreviewText = trimString(value, 500)
	}

	return entry, nil
}

func cacheKind(key string) string {
	switch {
	case strings.HasPrefix(key, "ops:cluster:summary:"):
		return "cluster_summary"
	case strings.HasPrefix(key, "ops:cluster:metrics:"):
		return "cluster_metrics"
	case strings.HasPrefix(key, "ops:node:status:"):
		return "node_status"
	case strings.HasPrefix(key, "ops:node:metrics:"):
		return "node_metrics"
	case strings.HasPrefix(key, "ops:monitoring:range:"):
		return "monitoring_range"
	case strings.HasPrefix(key, "ops:monitoring:instant:"):
		return "monitoring_instant"
	default:
		return "unknown"
	}
}

func cachePurpose(key string) string {
	switch cacheKind(key) {
	case "cluster_summary":
		return "集群在线状态摘要"
	case "cluster_metrics":
		return "集群运行概览指标"
	case "node_status":
		return "节点状态快照"
	case "node_metrics":
		return "节点指标面板"
	case "monitoring_range":
		return "监控趋势查询结果"
	case "monitoring_instant":
		return "监控即时查询结果"
	default:
		return "平台运行缓存"
	}
}

func ttlSeconds(value time.Duration) int64 {
	if value < 0 {
		return int64(value / time.Second)
	}
	return int64(value.Seconds())
}

func trimPreview(value any, depth int) any {
	if depth <= 0 {
		return "..."
	}

	switch typed := value.(type) {
	case map[string]any:
		result := map[string]any{}
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if len(keys) > 12 {
			keys = keys[:12]
		}
		for _, key := range keys {
			result[key] = trimPreview(typed[key], depth-1)
		}
		return result
	case []any:
		limit := len(typed)
		if limit > 5 {
			limit = 5
		}
		result := make([]any, 0, limit)
		for index := 0; index < limit; index++ {
			result = append(result, trimPreview(typed[index], depth-1))
		}
		return result
	case string:
		return trimString(typed, 200)
	default:
		return typed
	}
}

func trimString(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "...(" + strconv.Itoa(len(value)) + " bytes)"
}
