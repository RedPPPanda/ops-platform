package api

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

const storageQuotaAlertThreshold = 0.8

type StorageAlertItem struct {
	EventID      uint         `json:"event_id,omitempty"`
	ClusterID    uint         `json:"cluster_id"`
	Cluster      string       `json:"cluster"`
	Provider     string       `json:"provider"`
	Filesystem   string       `json:"filesystem"`
	Fileset      string       `json:"fileset"`
	ObjectType   string       `json:"object_type"`
	ObjectName   string       `json:"object_name"`
	Node         string       `json:"node"`
	Metric       string       `json:"metric"`
	CurrentValue *float64     `json:"current_value"`
	Unit         string       `json:"unit"`
	Threshold    *float64     `json:"threshold"`
	Severity     string       `json:"severity"`
	Status       string       `json:"status"`
	FirstFiredAt *time.Time   `json:"first_fired_at,omitempty"`
	LastFiredAt  *time.Time   `json:"last_fired_at,omitempty"`
	Evidence     models.JSONB `json:"evidence"`
}

type StorageAlertsResponse struct {
	Status   string             `json:"status"`
	Reason   string             `json:"reason,omitempty"`
	Items    []StorageAlertItem `json:"items"`
	Total    int                `json:"total"`
	Page     int                `json:"page"`
	PageSize int                `json:"page_size"`
}

func ListStorageAlerts(c *gin.Context) {
	page, pageSize := pagination(c)
	provider := strings.ToLower(strings.TrimSpace(c.Query("provider")))
	if provider == "lustre" {
		c.JSON(http.StatusOK, StorageAlertsResponse{
			Status:   "unavailable",
			Reason:   "collector_not_configured",
			Items:    []StorageAlertItem{},
			Page:     page,
			PageSize: pageSize,
		})
		return
	}

	clusterID, err := storageOptionalUintQuery(c.Query("cluster_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cluster_id"})
		return
	}
	status := strings.TrimSpace(c.Query("status"))
	severity := strings.TrimSpace(c.Query("severity"))
	items := make([]StorageAlertItem, 0)

	if provider == "" || provider == "gpfs" {
		items, err = appendStorageQuotaAlerts(items, clusterID, status, severity)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "load storage quota alerts failed"})
			return
		}
	}

	var events []models.AlertEvent
	query := database.DB.Preload("AlertRule").Preload("Cluster").Preload("Node")
	if clusterID != nil {
		query = query.Where("cluster_id = ?", *clusterID)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if severity != "" {
		query = query.Where("severity = ?", severity)
	}
	if err := query.Order("last_fired_at DESC, id DESC").Find(&events).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load storage alert events failed"})
		return
	}
	for _, event := range events {
		if item, ok := storageAlertItemFromEvent(event); ok {
			if provider != "" && provider != item.Provider {
				continue
			}
			items = append(items, item)
		}
	}

	sort.SliceStable(items, func(i, j int) bool {
		return storageAlertTime(items[i].LastFiredAt) > storageAlertTime(items[j].LastFiredAt)
	})
	start := (page - 1) * pageSize
	if start > len(items) {
		start = len(items)
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	result := StorageAlertsResponse{
		Status:   "ok",
		Items:    items[start:end],
		Total:    len(items),
		Page:     page,
		PageSize: pageSize,
	}
	if len(items) == 0 {
		result.Status = "no_data"
	}
	c.JSON(http.StatusOK, result)
}

func appendStorageQuotaAlerts(items []StorageAlertItem, clusterID *uint, status string, severity string) ([]StorageAlertItem, error) {
	if status != "" && status != "firing" {
		return items, nil
	}
	if severity != "" && severity != "warning" {
		return items, nil
	}
	query := database.DB.Model(&models.StorageQuotaAlertState{}).Where("armed = ? AND last_usage_ratio >= ?", false, storageQuotaAlertThreshold)
	if clusterID != nil {
		query = query.Where("cluster_id = ?", *clusterID)
	}
	var states []models.StorageQuotaAlertState
	if err := query.Find(&states).Error; err != nil {
		return items, err
	}
	clusterCodes := map[uint]string{}
	if len(states) > 0 {
		ids := make([]uint, 0, len(states))
		for _, state := range states {
			ids = append(ids, state.ClusterID)
		}
		var clusters []models.Cluster
		if err := database.DB.Where("id IN ?", ids).Find(&clusters).Error; err != nil {
			return items, err
		}
		for _, cluster := range clusters {
			clusterCodes[cluster.ID] = cluster.Code
		}
	}
	for _, state := range states {
		item := StorageAlertItem{
			ClusterID:    state.ClusterID,
			Cluster:      clusterCodes[state.ClusterID],
			Provider:     "gpfs",
			Filesystem:   state.Filesystem,
			Fileset:      state.Fileset,
			ObjectType:   state.ObjectType,
			ObjectName:   state.ObjectName,
			Metric:       "block_usage_ratio",
			CurrentValue: state.LastUsageRatio,
			Threshold:    storageFloat64Pointer(storageQuotaAlertThreshold),
			Severity:     "warning",
			Status:       "firing",
			LastFiredAt:  state.LastObservedAt,
			Evidence: models.JSONB{
				"object_id":          state.ObjectID,
				"last_usage_ratio":   state.LastUsageRatio,
				"last_alert_sent_at": state.LastAlertSentAt,
			},
		}
		items = append(items, item)
	}
	return items, nil
}

func storageAlertItemFromEvent(event models.AlertEvent) (StorageAlertItem, bool) {
	labels := ensureJSONB(event.Labels)
	ruleKey := strings.ToLower(strings.TrimSpace(event.AlertRule.Key))
	metricKey := strings.ToLower(strings.TrimSpace(event.MetricKey))
	provider := strings.ToLower(strings.TrimSpace(jsonStringValue(labels, "provider", "storage_provider")))
	haystack := strings.ToLower(strings.Join([]string{ruleKey, metricKey, jsonStringValue(labels, "object_type"), jsonStringValue(labels, "filesystem"), jsonStringValue(labels, "fileset")}, " "))
	if provider == "" {
		switch {
		case strings.Contains(haystack, "lustre"), strings.Contains(haystack, "ost"), strings.Contains(haystack, "mdt"):
			provider = "lustre"
		case strings.Contains(haystack, "gpfs"), strings.Contains(haystack, "pdisk"), strings.Contains(haystack, "quota"):
			provider = "gpfs"
		default:
			return StorageAlertItem{}, false
		}
	}
	evidence := models.JSONB{}
	for key, value := range labels {
		evidence[key] = value
	}
	evidence["message"] = event.Message
	evidence["value_text"] = event.ValueText
	item := StorageAlertItem{
		EventID:      event.ID,
		ClusterID:    event.ClusterID,
		Cluster:      event.Cluster.Code,
		Provider:     provider,
		Filesystem:   jsonStringValue(labels, "filesystem"),
		Fileset:      jsonStringValue(labels, "fileset"),
		ObjectType:   firstNonEmpty(jsonStringValue(labels, "object_type"), event.MetricKey),
		ObjectName:   firstNonEmpty(jsonStringValue(labels, "object_name"), jsonStringValue(labels, "object_id"), event.Hostname),
		Node:         event.Hostname,
		Metric:       event.MetricKey,
		CurrentValue: storageFloat64Pointer(event.Value),
		Unit:         event.Unit,
		Threshold:    storageFloat64Pointer(event.AlertRule.Threshold),
		Severity:     event.Severity,
		Status:       event.Status,
		FirstFiredAt: storageTimePointer(event.FirstFiredAt),
		LastFiredAt:  storageTimePointer(event.LastFiredAt),
		Evidence:     evidence,
	}
	return item, true
}

func storageOptionalUintQuery(value string) (*uint, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseUint(value, 10, 64)
	if err != nil || parsed == 0 {
		return nil, err
	}
	result := uint(parsed)
	return &result, nil
}

func jsonStringValue(values models.JSONB, keys ...string) string {
	for _, key := range keys {
		if value, ok := values[key]; ok {
			if text := strings.TrimSpace(fmt.Sprint(value)); text != "" && text != "<nil>" {
				return text
			}
		}
	}
	return ""
}

func storageAlertTime(value *time.Time) int64 {
	if value == nil {
		return 0
	}
	return value.UnixNano()
}

func storageFloat64Pointer(value float64) *float64 {
	return &value
}

func storageTimePointer(value time.Time) *time.Time {
	return &value
}
