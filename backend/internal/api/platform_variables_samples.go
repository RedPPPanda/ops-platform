package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func ListPlatformVariableSamples(c *gin.Context) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variable config failed"})
		return
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND id = ?", platformVariableDefinitionSource, c.Param("id")).First(&variable).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "platform variable not found"})
		return
	}

	page, pageSize := pagination(c)
	query := database.DB.Model(&models.PlatformVariableSample{}).
		Preload("Variable").
		Preload("Cluster").
		Preload("Node").
		Where("variable_id = ?", variable.ID)
	if clusterID, ok := parseUintQuery(c.Query("cluster_id")); ok {
		query = query.Where("cluster_id = ?", clusterID)
	}
	if nodeID, ok := parseUintQuery(c.Query("node_id")); ok {
		query = query.Where("node_id = ?", nodeID)
	}
	if subjectType := strings.TrimSpace(c.Query("subject_type")); subjectType != "" {
		query = query.Where("subject_type = ?", subjectType)
	}
	if subjectKey := strings.TrimSpace(c.Query("subject_key")); subjectKey != "" {
		query = query.Where("subject_key = ?", subjectKey)
	}
	if since := strings.TrimSpace(c.Query("since")); since != "" {
		if parsed, err := time.Parse(time.RFC3339, since); err == nil {
			query = query.Where("observed_at >= ?", parsed)
		}
	}
	if latest := strings.TrimSpace(c.Query("latest")); latest == "true" || latest == "1" {
		limit := pageSize
		if limit <= 0 || limit > 1000 {
			limit = 200
		}
		items, err := latestPlatformVariableSamplePage(variable.ID, c, limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "list platform variable samples failed"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items), "page": 1, "page_size": limit})
		return
	}

	var items []models.PlatformVariableSample
	limit := pageSize + 1
	if limit <= 1 {
		limit = 21
	}
	offset := (page - 1) * pageSize
	if err := query.Order("observed_at DESC, id DESC").Limit(limit).Offset(offset).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list platform variable samples failed"})
		return
	}
	hasMore := len(items) > pageSize
	if hasMore {
		items = items[:pageSize]
	}
	total := int64(offset + len(items))
	if hasMore {
		total++
	}
	if includeTotal := strings.TrimSpace(c.Query("include_total")); includeTotal == "true" || includeTotal == "1" {
		if err := query.Count(&total).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "count platform variable samples failed"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func latestPlatformVariableSamplePage(variableID uint, c *gin.Context, limit int) ([]models.PlatformVariableSample, error) {
	query := database.DB.Model(&models.PlatformVariableLatestSample{}).
		Preload("Variable").
		Preload("Cluster").
		Preload("Node").
		Where("variable_id = ?", variableID)
	if clusterID, ok := parseUintQuery(c.Query("cluster_id")); ok {
		query = query.Where("cluster_id = ?", clusterID)
	}
	if nodeID, ok := parseUintQuery(c.Query("node_id")); ok {
		query = query.Where("node_id = ?", nodeID)
	}
	if subjectType := strings.TrimSpace(c.Query("subject_type")); subjectType != "" {
		query = query.Where("subject_type = ?", subjectType)
	}
	if subjectKey := strings.TrimSpace(c.Query("subject_key")); subjectKey != "" {
		query = query.Where("subject_key = ?", subjectKey)
	}
	if since := strings.TrimSpace(c.Query("since")); since != "" {
		if parsed, err := time.Parse(time.RFC3339, since); err == nil {
			query = query.Where("observed_at >= ?", parsed)
		}
	}
	var rows []models.PlatformVariableLatestSample
	if err := query.Order("observed_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	return platformVariableLatestSamplesToSamples(rows), nil
}

func latestPlatformVariableSamples(items []models.PlatformVariableSample) []models.PlatformVariableSample {
	seen := map[string]struct{}{}
	result := make([]models.PlatformVariableSample, 0, len(items))
	for _, item := range items {
		key := platformVariableSampleIdentity(item)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, item)
	}
	return result
}

func parseUintQuery(value string) (uint, bool) {
	parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil || parsed == 0 {
		return 0, false
	}
	return uint(parsed), true
}

func platformVariableLatestSamplesToSamples(items []models.PlatformVariableLatestSample) []models.PlatformVariableSample {
	samples := make([]models.PlatformVariableSample, 0, len(items))
	for _, item := range items {
		samples = append(samples, platformVariableLatestSampleToSample(item))
	}
	return samples
}

func platformVariableLatestSampleToSample(item models.PlatformVariableLatestSample) models.PlatformVariableSample {
	return models.PlatformVariableSample{
		ID:          item.SampleID,
		VariableID:  item.VariableID,
		Variable:    item.Variable,
		ClusterID:   item.ClusterID,
		Cluster:     item.Cluster,
		NodeID:      item.NodeID,
		Node:        item.Node,
		SubjectType: item.SubjectType,
		SubjectKey:  item.SubjectKey,
		Labels:      item.Labels,
		ValueNumber: item.ValueNumber,
		ValueString: item.ValueString,
		ValueBool:   item.ValueBool,
		Status:      item.Status,
		ObservedAt:  item.ObservedAt,
		ExpiresAt:   item.ExpiresAt,
		CreatedAt:   item.CreatedAt,
	}
}
