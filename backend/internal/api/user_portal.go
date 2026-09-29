package api

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

const userStorageQuotaCacheTTL = 10 * time.Minute

type UserStorageQuotaRow struct {
	ClusterID       uint       `json:"cluster_id"`
	ClusterName     string     `json:"cluster_name"`
	ClusterCode     string     `json:"cluster_code"`
	Filesystem      string     `json:"filesystem"`
	Fileset         string     `json:"fileset"`
	QuotaScope      string     `json:"quota_scope"`
	ObjectName      string     `json:"object_name"`
	ObjectID        string     `json:"object_id"`
	BlockUsageBytes *float64   `json:"block_usage_bytes"`
	BlockQuotaBytes *float64   `json:"block_quota_bytes"`
	BlockLimitBytes *float64   `json:"block_limit_bytes"`
	BlockUsageRatio *float64   `json:"block_usage_ratio"`
	FilesUsage      *float64   `json:"files_usage"`
	FilesQuota      *float64   `json:"files_quota"`
	FilesLimit      *float64   `json:"files_limit"`
	FilesUsageRatio *float64   `json:"files_usage_ratio"`
	ObservedAt      *time.Time `json:"observed_at"`
}

type UserStorageQuotaResponse struct {
	Items    []UserStorageQuotaRow `json:"items"`
	Total    int                   `json:"total"`
	Status   string                `json:"status"`
	Message  string                `json:"message"`
	Source   string                `json:"source"`
	CacheKey string                `json:"cache_key,omitempty"`
	CacheHit bool                  `json:"cache_hit"`
	CachedAt *time.Time            `json:"cached_at,omitempty"`
}

func ListMyStorageQuotas(c *gin.Context) {
	username := strings.TrimSpace(currentUsername(c))
	if username == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing current user"})
		return
	}
	clusterID := parseOptionalUint(c.Query("cluster_id"))
	cacheClusterID := uint(0)
	if clusterID != nil {
		cacheClusterID = *clusterID
	}
	cacheKey := cache.UserStorageQuotaKey(username, cacheClusterID)
	var cached UserStorageQuotaResponse
	forceRefresh := requestBool(c.Query("refresh"))
	if !forceRefresh {
		if ok, _ := cache.GetJSON(c.Request.Context(), cacheKey, &cached); ok {
			cached.CacheKey = cacheKey
			cached.CacheHit = true
			if strings.TrimSpace(cached.Source) == "" {
				cached.Source = "redis"
			}
			c.JSON(http.StatusOK, cached)
			return
		}
	}

	rows, err := listUserStorageQuotasFromDB(username, clusterID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list user storage quotas failed"})
		return
	}
	sort.Slice(rows, func(i, j int) bool {
		left := fmt.Sprintf("%s/%s/%s", rows[i].ClusterCode, rows[i].Filesystem, rows[i].Fileset)
		right := fmt.Sprintf("%s/%s/%s", rows[j].ClusterCode, rows[j].Filesystem, rows[j].Fileset)
		return left < right
	})
	status := "normal"
	message := ""
	if len(rows) == 0 && message == "" {
		status = "no_data"
		message = "no cached storage quota found for current user"
	}
	cachedAt := time.Now()
	response := UserStorageQuotaResponse{
		Items:    rows,
		Total:    len(rows),
		Status:   status,
		Message:  message,
		Source:   "database",
		CacheKey: cacheKey,
		CacheHit: false,
		CachedAt: &cachedAt,
	}
	_ = cache.SetJSON(c.Request.Context(), cacheKey, response, userStorageQuotaCacheTTL)
	c.JSON(http.StatusOK, response)
}

// ListStorageQuotas exposes the existing storage_quota_samples read model to
// the administrator storage page. It deliberately does not query Prometheus or
// create a second quota projection.
func ListStorageQuotas(c *gin.Context) {
	clusterID := parseOptionalUint(c.Query("cluster_id"))
	if clusterID == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster_id is required"})
		return
	}
	var items []models.StorageQuotaSample
	if err := database.DB.Model(&models.StorageQuotaSample{}).
		Where("cluster_id = ? AND object_type = ?", *clusterID, "user").
		Where("last_collected_at >= ?", time.Now().Add(-15*time.Minute)).
		Order("filesystem ASC, fileset ASC, object_name ASC").
		Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list storage quotas failed"})
		return
	}
	rows := make([]UserStorageQuotaRow, 0, len(items))
	for _, item := range items {
		rows = append(rows, storageQuotaRow(item))
	}
	status := "normal"
	message := ""
	if len(rows) == 0 {
		status = "no_data"
		message = "数据库中暂无 15 分钟内的存储配额快照"
	}
	c.JSON(http.StatusOK, UserStorageQuotaResponse{
		Items: rows, Total: len(rows), Status: status, Message: message, Source: "database",
	})
}

func requestBool(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "y", "on":
		return true
	default:
		return false
	}
}

func parseOptionalUint(value string) *uint {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parsed, err := strconv.ParseUint(value, 10, 64)
	if err != nil || parsed == 0 {
		return nil
	}
	result := uint(parsed)
	return &result
}

func listUserStorageQuotasFromDB(username string, clusterID *uint) ([]UserStorageQuotaRow, error) {
	var items []models.StorageQuotaSample
	query := database.DB.Model(&models.StorageQuotaSample{}).Preload("Cluster").Where("object_type = ? AND object_name = ?", "user", username)
	if clusterID != nil {
		query = query.Where("cluster_id = ?", *clusterID)
	}
	if err := query.Order("cluster_id ASC, filesystem ASC, fileset ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	rows := make([]UserStorageQuotaRow, 0, len(items))
	for _, item := range items {
		rows = append(rows, storageQuotaRow(item))
	}
	return rows, nil
}

func storageQuotaRow(item models.StorageQuotaSample) UserStorageQuotaRow {
	observedAt := item.ObservedAt
	return UserStorageQuotaRow{
		ClusterID:       item.ClusterID,
		ClusterName:     item.Cluster.Name,
		ClusterCode:     item.Cluster.Code,
		Filesystem:      item.Filesystem,
		Fileset:         item.Fileset,
		QuotaScope:      item.QuotaScope,
		ObjectName:      item.ObjectName,
		ObjectID:        item.ObjectID,
		BlockUsageBytes: nonNegativeFloatPtr(item.BlockUsageBytes),
		BlockQuotaBytes: item.BlockQuotaBytes,
		BlockLimitBytes: item.BlockLimitBytes,
		BlockUsageRatio: nonNegativeFloatPtr(item.BlockUsageRatio),
		FilesUsage:      nonNegativeFloatPtr(item.FilesUsage),
		FilesQuota:      item.FilesQuota,
		FilesLimit:      item.FilesLimit,
		FilesUsageRatio: nonNegativeFloatPtr(item.FilesUsageRatio),
		ObservedAt:      &observedAt,
	}
}

func nonNegativeFloatPtr(value *float64) *float64 {
	if value == nil || *value >= 0 {
		return value
	}
	zero := 0.0
	return &zero
}
