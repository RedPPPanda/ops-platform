package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type AlertRuleRequest struct {
	Name         string       `json:"name" binding:"required"`
	Key          string       `json:"key" binding:"required"`
	DataSourceID uint         `json:"data_source_id" binding:"required"`
	ScopeType    string       `json:"scope_type"`
	ClusterID    *uint        `json:"cluster_id"`
	NodeID       *uint        `json:"node_id"`
	Selector     models.JSONB `json:"selector"`
	Query        string       `json:"query" binding:"required"`
	Operator     string       `json:"operator"`
	Threshold    float64      `json:"threshold"`
	Severity     string       `json:"severity"`
	Unit         string       `json:"unit"`
	Limit        int          `json:"limit"`
	Priority     int          `json:"priority"`
	Enabled      bool         `json:"enabled"`
	Description  string       `json:"description"`
}

type AlertEvaluationResult struct {
	Evaluated int `json:"evaluated"`
	Firing    int `json:"firing"`
	Resolved  int `json:"resolved"`
	Errors    int `json:"errors"`
}

func ListAlertRules(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.AlertRule{}).Preload("DataSource").Preload("Cluster").Preload("Node")

	if dataSourceID := strings.TrimSpace(c.Query("data_source_id")); dataSourceID != "" {
		query = query.Where("data_source_id = ?", dataSourceID)
	}
	if scopeType := strings.TrimSpace(c.Query("scope_type")); scopeType != "" {
		query = query.Where("scope_type = ?", scopeType)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name ILIKE ? OR key ILIKE ?", like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count alert rules failed"})
		return
	}

	var items []models.AlertRule
	if err := query.Order("priority ASC, id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list alert rules failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func CreateAlertRule(c *gin.Context) {
	var req AlertRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	item, err := alertRuleFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := database.DB.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create alert rule failed"})
		return
	}

	c.JSON(http.StatusCreated, item)
}

func UpdateAlertRule(c *gin.Context) {
	var existing models.AlertRule
	if err := database.DB.Where("id = ?", c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert rule not found"})
		return
	}

	var req AlertRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	item, err := alertRuleFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.ID = existing.ID
	if err := database.DB.Session(&gorm.Session{FullSaveAssociations: false}).Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update alert rule failed"})
		return
	}

	c.JSON(http.StatusOK, item)
}

func DeleteAlertRule(c *gin.Context) {
	var item models.AlertRule
	if err := database.DB.Where("id = ?", c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert rule not found"})
		return
	}
	if err := database.DB.Delete(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete alert rule failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func ListAlertEvents(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.AlertEvent{}).Preload("AlertRule").Preload("Cluster").Preload("Node")

	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if severity := strings.TrimSpace(c.Query("severity")); severity != "" {
		query = query.Where("severity = ?", severity)
	}
	if clusterID := strings.TrimSpace(c.Query("cluster_id")); clusterID != "" {
		query = query.Where("cluster_id = ?", clusterID)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("title ILIKE ? OR hostname ILIKE ? OR message ILIKE ?", like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count alert events failed"})
		return
	}

	var items []models.AlertEvent
	if err := query.Order("last_fired_at DESC, id DESC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list alert events failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func AcknowledgeAlertEvent(c *gin.Context) {
	var event models.AlertEvent
	if err := database.DB.Where("id = ?", c.Param("id")).First(&event).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert event not found"})
		return
	}

	now := time.Now()
	event.Status = "acknowledged"
	event.AcknowledgedAt = &now
	event.AcknowledgedBy = currentUsername(c)
	if err := database.DB.Save(&event).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "acknowledge alert event failed"})
		return
	}
	c.JSON(http.StatusOK, event)
}

func EvaluateAlertRules(c *gin.Context) {
	result := AlertEvaluationResult{}

	var clusters []models.Cluster
	if err := database.DB.Find(&clusters).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load clusters failed"})
		return
	}

	now := time.Now()
	activeFingerprints := map[string]struct{}{}
	evaluatedRuleIDs := map[uint]struct{}{}
	for _, cluster := range clusters {
		clusterResult := evaluateClusterAlertRules(c.Request.Context(), cluster, now, activeFingerprints, evaluatedRuleIDs)
		result.Evaluated += clusterResult.Evaluated
		result.Firing += clusterResult.Firing
		result.Errors += clusterResult.Errors
	}

	var activeEvents []models.AlertEvent
	if err := database.DB.Where("status IN ?", []string{"firing", "acknowledged"}).Find(&activeEvents).Error; err == nil {
		for _, event := range activeEvents {
			if _, evaluated := evaluatedRuleIDs[event.AlertRuleID]; !evaluated {
				continue
			}
			if _, ok := activeFingerprints[event.Fingerprint]; ok {
				continue
			}
			event.Status = "resolved"
			event.ResolvedAt = &now
			if err := database.DB.Save(&event).Error; err == nil {
				result.Resolved++
			}
		}
	}

	c.JSON(http.StatusOK, result)
}

func alertRuleFromRequest(req AlertRuleRequest) (models.AlertRule, error) {
	scopeType := defaultString(req.ScopeType, "global")
	if scopeType != "global" && scopeType != "cluster" && scopeType != "node" && scopeType != "label" {
		return models.AlertRule{}, fmt.Errorf("invalid scope type")
	}
	if !dataSourceExists(req.DataSourceID) {
		return models.AlertRule{}, fmt.Errorf("data source not found")
	}
	if scopeType == "cluster" && (req.ClusterID == nil || !clusterExists(*req.ClusterID)) {
		return models.AlertRule{}, fmt.Errorf("cluster not found")
	}
	if scopeType == "node" && (req.NodeID == nil || !nodeExists(*req.NodeID)) {
		return models.AlertRule{}, fmt.Errorf("node not found")
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	priority := req.Priority
	if priority <= 0 {
		priority = 100
	}

	return models.AlertRule{
		Name:         strings.TrimSpace(req.Name),
		Key:          strings.TrimSpace(req.Key),
		DataSourceID: req.DataSourceID,
		ScopeType:    scopeType,
		ClusterID:    req.ClusterID,
		NodeID:       req.NodeID,
		Selector:     ensureJSONB(req.Selector),
		Query:        strings.TrimSpace(req.Query),
		Operator:     defaultString(req.Operator, ">"),
		Threshold:    req.Threshold,
		Severity:     defaultString(req.Severity, "warning"),
		Unit:         strings.TrimSpace(req.Unit),
		Limit:        limit,
		Priority:     priority,
		Enabled:      req.Enabled,
		Description:  strings.TrimSpace(req.Description),
	}, nil
}

func evaluateClusterAlertRules(ctx context.Context, cluster models.Cluster, now time.Time, activeFingerprints map[string]struct{}, evaluatedRuleIDs map[uint]struct{}) AlertEvaluationResult {
	result := AlertEvaluationResult{}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil || !ok {
		result.Errors++
		return result
	}

	var dbRules []models.AlertRule
	if err := database.DB.Where("enabled = ? AND data_source_id IN (?)", true, clusterAlertDataSourceIDs(cluster.ID)).
		Order("priority ASC, id ASC").
		Find(&dbRules).Error; err != nil {
		result.Errors++
		return result
	}

	var nodes []models.Node
	_ = database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error
	nodeByHostname := map[string]models.Node{}
	for _, node := range nodes {
		nodeByHostname[node.Hostname] = node
	}

	instanceLabel := metricLabelName(config, "instance", "instance")
	for _, dbRule := range dbRules {
		rule, applies := alertRuleForCluster(dbRule, cluster, nodes)
		if !applies {
			continue
		}
		result.Evaluated++

		query := renderMetricQuery(rule.Query, cluster.Code, "", "")
		queryResult, err := queryPrometheus(ctx, dataSource, query)
		if err != nil {
			result.Errors++
			continue
		}
		evaluatedRuleIDs[dbRule.ID] = struct{}{}

		for _, item := range queryResult.Data.Result {
			value := normalizeMetricValue(rule.Unit, prometheusSampleValue(item))
			if !monitoringRuleMatched(value, rule.Operator, rule.Threshold) {
				continue
			}
			hostname := hostnameFromInstance(item.Metric[instanceLabel])
			if hostname == "" {
				hostname = item.Metric["hostname"]
			}
			if len(rule.Hostnames) > 0 {
				if _, ok := rule.Hostnames[hostname]; !ok {
					continue
				}
			}

			var nodeID *uint
			if node, ok := nodeByHostname[hostname]; ok {
				id := node.ID
				nodeID = &id
			}
			fingerprint := alertFingerprint(dbRule.ID, cluster.ID, hostname, rule.Key)
			activeFingerprints[fingerprint] = struct{}{}
			if err := upsertAlertEvent(dbRule, cluster.ID, nodeID, hostname, fingerprint, value, now); err == nil {
				result.Firing++
			} else {
				result.Errors++
			}
		}
	}
	return result
}

func upsertAlertEvent(rule models.AlertRule, clusterID uint, nodeID *uint, hostname string, fingerprint string, value float64, now time.Time) error {
	var event models.AlertEvent
	err := database.DB.Where("fingerprint = ?", fingerprint).First(&event).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return err
	}
	if err == gorm.ErrRecordNotFound {
		event = models.AlertEvent{
			AlertRuleID:  rule.ID,
			ClusterID:    clusterID,
			NodeID:       nodeID,
			Fingerprint:  fingerprint,
			Hostname:     hostname,
			MetricKey:    rule.Key,
			Title:        rule.Name,
			Severity:     defaultString(rule.Severity, "warning"),
			Status:       "firing",
			Value:        value,
			Unit:         rule.Unit,
			Message:      alertEventMessage(rule, value),
			FirstFiredAt: now,
			LastFiredAt:  now,
		}
		return database.DB.Create(&event).Error
	}

	if event.Status == "resolved" {
		event.FirstFiredAt = now
		event.ResolvedAt = nil
		event.AcknowledgedAt = nil
		event.AcknowledgedBy = ""
	}
	if event.Status != "acknowledged" {
		event.Status = "firing"
	}
	event.NodeID = nodeID
	event.Hostname = hostname
	event.Value = value
	event.Severity = defaultString(rule.Severity, "warning")
	event.Unit = rule.Unit
	event.Message = alertEventMessage(rule, value)
	event.LastFiredAt = now
	return database.DB.Save(&event).Error
}

func alertFingerprint(ruleID uint, clusterID uint, hostname string, key string) string {
	return fmt.Sprintf("%d:%d:%s:%s", ruleID, clusterID, hostname, key)
}

func alertEventMessage(rule models.AlertRule, value float64) string {
	return fmt.Sprintf("%s %s %.2f%s，当前 %.2f%s", rule.Name, rule.Operator, rule.Threshold, rule.Unit, value, rule.Unit)
}

func currentUsername(c *gin.Context) string {
	if value, exists := c.Get("username"); exists {
		if username, ok := value.(string); ok {
			return username
		}
	}
	return ""
}
