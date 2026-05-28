package api

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type AlertRuleRequest struct {
	Name          string       `json:"name" binding:"required"`
	Key           string       `json:"key" binding:"required"`
	RuleType      string       `json:"rule_type"`
	DataSourceKey string       `json:"data_source_key"`
	VariableKey   string       `json:"variable_key"`
	ScopeType     string       `json:"scope_type"`
	ClusterCode   string       `json:"cluster_code"`
	NodeHostname  string       `json:"node_hostname"`
	Selector      models.JSONB `json:"selector"`
	Query         string       `json:"query"`
	Operator      string       `json:"operator"`
	Threshold     float64      `json:"threshold"`
	ValueString   string       `json:"value_string"`
	ForSeconds    int          `json:"for_seconds"`
	GroupBy       models.JSONB `json:"group_by"`
	Severity      string       `json:"severity"`
	Unit          string       `json:"unit"`
	Limit         int          `json:"limit"`
	Priority      int          `json:"priority"`
	Enabled       *bool        `json:"enabled"`
	Description   string       `json:"description"`
}

type AlertEvaluationResult struct {
	Evaluated int `json:"evaluated"`
	Firing    int `json:"firing"`
	Resolved  int `json:"resolved"`
	Errors    int `json:"errors"`
}

func ListAlertRules(c *gin.Context) {
	if err := syncAlertRuleConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rule config failed"})
		return
	}
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.AlertRule{}).Preload("DataSource").Preload("Variable").Preload("Cluster").Preload("Node").
		Where("definition_source = ?", alertRuleDefinitionSource)

	if dataSourceID := strings.TrimSpace(c.Query("data_source_id")); dataSourceID != "" {
		query = query.Where("data_source_id = ?", dataSourceID)
	}
	if variableID := strings.TrimSpace(c.Query("variable_id")); variableID != "" {
		query = query.Where("variable_id = ?", variableID)
	}
	if ruleType := strings.TrimSpace(c.Query("rule_type")); ruleType != "" {
		query = query.Where("rule_type = ?", ruleType)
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

	c.JSON(http.StatusOK, gin.H{
		"items":         items,
		"total":         total,
		"page":          page,
		"page_size":     pageSize,
		"config_status": configStatusForDir("alert rule", alertRuleConfigDir),
	})
}

func CreateAlertRule(c *gin.Context) {
	if err := syncAlertRuleConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rule config failed"})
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
	requestedEnabled := item.Enabled
	item.DefinitionSource = alertRuleDefinitionSource
	item.DefinitionKey = alertRuleConfigKey(item.Key, 0)
	if item.DefinitionKey == "" || item.DefinitionKey == "alert-rule-0" {
		item.DefinitionKey = alertRuleConfigKey(item.Name, 0)
	}
	var existingCount int64
	if err := database.DB.Model(&models.AlertRule{}).Where("definition_source = ? AND definition_key = ?", alertRuleDefinitionSource, item.DefinitionKey).Count(&existingCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "check alert rule config failed"})
		return
	}
	if existingCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "alert rule config key already exists"})
		return
	}
	if err := database.DB.Select("*").Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create alert rule failed"})
		return
	}
	if !requestedEnabled {
		item.Enabled = false
		_ = database.DB.Model(&item).Update("enabled", false).Error
	}
	if item.DefinitionKey == "" || item.DefinitionKey == "alert-rule-0" {
		item.DefinitionKey = alertRuleConfigKey(item.Name, item.ID)
		_ = database.DB.Model(&item).Updates(map[string]any{"definition_source": alertRuleDefinitionSource, "definition_key": item.DefinitionKey}).Error
	}
	if err := writeAlertRuleConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write alert rule config failed"})
		return
	}

	c.JSON(http.StatusCreated, item)
}

func UpdateAlertRule(c *gin.Context) {
	if err := syncAlertRuleConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rule config failed"})
		return
	}
	var existing models.AlertRule
	if err := database.DB.Where("definition_source = ? AND id = ?", alertRuleDefinitionSource, c.Param("id")).First(&existing).Error; err != nil {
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
	item.CreatedAt = existing.CreatedAt
	item.DefinitionSource = alertRuleDefinitionSource
	item.DefinitionKey = defaultString(existing.DefinitionKey, alertRuleConfigKey(item.Key, item.ID))
	if err := database.DB.Session(&gorm.Session{FullSaveAssociations: false}).Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update alert rule failed"})
		return
	}
	if err := writeAlertRuleConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write alert rule config failed"})
		return
	}

	c.JSON(http.StatusOK, item)
}

func DeleteAlertRule(c *gin.Context) {
	if err := syncAlertRuleConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rule config failed"})
		return
	}
	var item models.AlertRule
	if err := database.DB.Where("definition_source = ? AND id = ?", alertRuleDefinitionSource, c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert rule not found"})
		return
	}
	if err := deleteAlertRuleConfigFile(item.DefinitionKey); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete alert rule config failed"})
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
	if err := syncAlertRuleConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rule config failed"})
		return
	}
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
	variableResult := evaluateVariableAlertRules(now, activeFingerprints, evaluatedRuleIDs)
	result.Evaluated += variableResult.Evaluated
	result.Firing += variableResult.Firing
	result.Errors += variableResult.Errors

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
	ruleType := defaultString(strings.TrimSpace(req.RuleType), "promql")
	if ruleType != "promql" && ruleType != "variable" {
		return models.AlertRule{}, fmt.Errorf("invalid rule type")
	}
	scopeType := defaultString(req.ScopeType, "global")
	if scopeType != "global" && scopeType != "cluster" && scopeType != "node" && scopeType != "label" {
		return models.AlertRule{}, fmt.Errorf("invalid scope type")
	}
	query := strings.TrimSpace(req.Query)
	dataSourceID, err := dataSourceIDByKey(req.DataSourceKey)
	if err != nil {
		return models.AlertRule{}, err
	}
	variableID, err := platformVariableIDByKey(req.VariableKey)
	if err != nil {
		return models.AlertRule{}, err
	}
	clusterID, err := clusterIDByCode(req.ClusterCode)
	if err != nil {
		return models.AlertRule{}, err
	}
	nodeID, err := nodeIDByHostname(req.NodeHostname)
	if err != nil {
		return models.AlertRule{}, err
	}
	if ruleType == "promql" {
		if dataSourceID == nil {
			return models.AlertRule{}, fmt.Errorf("data_source_key is required")
		}
		if query == "" {
			return models.AlertRule{}, fmt.Errorf("query is required")
		}
	}
	if ruleType == "variable" {
		if variableID == nil {
			return models.AlertRule{}, fmt.Errorf("variable_key is required")
		}
	}
	if scopeType == "cluster" && clusterID == nil {
		return models.AlertRule{}, fmt.Errorf("cluster_code is required")
	}
	if scopeType == "node" && nodeID == nil {
		return models.AlertRule{}, fmt.Errorf("node_hostname is required")
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	priority := req.Priority
	if priority <= 0 {
		priority = 100
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	return models.AlertRule{
		Name:         strings.TrimSpace(req.Name),
		Key:          strings.TrimSpace(req.Key),
		RuleType:     ruleType,
		DataSourceID: dataSourceID,
		VariableID:   variableID,
		ScopeType:    scopeType,
		ClusterID:    clusterID,
		NodeID:       nodeID,
		Selector:     ensureJSONB(req.Selector),
		Query:        query,
		Operator:     defaultString(req.Operator, ">"),
		Threshold:    req.Threshold,
		ValueString:  strings.TrimSpace(req.ValueString),
		ForSeconds:   req.ForSeconds,
		GroupBy:      ensureJSONB(req.GroupBy),
		Severity:     defaultString(req.Severity, "warning"),
		Unit:         strings.TrimSpace(req.Unit),
		Limit:        limit,
		Priority:     priority,
		Enabled:      enabled,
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
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND rule_type = ? AND data_source_id IN (?)", alertRuleDefinitionSource, true, "promql", clusterAlertDataSourceIDs(cluster.ID)).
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

func evaluateVariableAlertRules(now time.Time, activeFingerprints map[string]struct{}, evaluatedRuleIDs map[uint]struct{}) AlertEvaluationResult {
	result := AlertEvaluationResult{}
	var rules []models.AlertRule
	if err := database.DB.Preload("Variable").
		Where("definition_source = ? AND enabled = ? AND rule_type = ? AND variable_id IS NOT NULL", alertRuleDefinitionSource, true, "variable").
		Order("priority ASC, id ASC").
		Find(&rules).Error; err != nil {
		result.Errors++
		return result
	}

	for _, rule := range rules {
		evaluatedRuleIDs[rule.ID] = struct{}{}
		result.Evaluated++
		if rule.Variable == nil {
			result.Errors++
			continue
		}
		samples, err := latestSamplesForVariableRule(rule)
		if err != nil {
			result.Errors++
			continue
		}
		for _, sample := range samples {
			if !sampleMatchesAlertRuleScope(sample, rule) {
				continue
			}
			matched, numericValue, textValue := variableAlertRuleMatched(rule, *rule.Variable, sample)
			fingerprint := variableAlertFingerprint(rule, sample)
			state, firing, err := updateAlertRuleState(rule, sample, fingerprint, matched, now)
			if err != nil {
				result.Errors++
				continue
			}
			if !firing {
				continue
			}
			if sample.ClusterID == nil {
				continue
			}
			hostname := variableAlertHostname(sample)
			activeFingerprints[fingerprint] = struct{}{}
			if state.FiredAt == nil {
				firedAt := now
				state.FiredAt = &firedAt
				_ = database.DB.Save(&state).Error
			}
			message := variableAlertEventMessage(rule, *rule.Variable, sample, textValue)
			if err := upsertAlertEventWithMessage(rule, *sample.ClusterID, sample.NodeID, hostname, fingerprint, numericValue, textValue, message, now); err == nil {
				result.Firing++
			} else {
				result.Errors++
			}
		}
	}
	return result
}

func latestSamplesForVariableRule(rule models.AlertRule) ([]models.PlatformVariableSample, error) {
	if rule.VariableID == nil {
		return []models.PlatformVariableSample{}, nil
	}
	query := database.DB.Preload("Cluster").Preload("Node").Where("variable_id = ?", *rule.VariableID)
	switch rule.ScopeType {
	case "cluster":
		if rule.ClusterID != nil {
			query = query.Where("cluster_id = ?", *rule.ClusterID)
		}
	case "node":
		if rule.NodeID != nil {
			query = query.Where("node_id = ?", *rule.NodeID)
		}
	}
	var samples []models.PlatformVariableSample
	if err := query.Order("observed_at DESC, id DESC").Limit(5000).Find(&samples).Error; err != nil {
		return nil, err
	}
	latest := map[string]models.PlatformVariableSample{}
	for _, sample := range samples {
		key := platformVariableSampleIdentity(sample)
		if _, ok := latest[key]; !ok {
			latest[key] = sample
		}
	}
	result := make([]models.PlatformVariableSample, 0, len(latest))
	for _, sample := range latest {
		result = append(result, sample)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].ObservedAt.After(result[j].ObservedAt)
	})
	if rule.Limit > 0 && len(result) > rule.Limit {
		return result[:rule.Limit], nil
	}
	return result, nil
}

func sampleMatchesAlertRuleScope(sample models.PlatformVariableSample, rule models.AlertRule) bool {
	switch rule.ScopeType {
	case "global":
		return true
	case "cluster":
		return rule.ClusterID != nil && sample.ClusterID != nil && *rule.ClusterID == *sample.ClusterID
	case "node":
		return rule.NodeID != nil && sample.NodeID != nil && *rule.NodeID == *sample.NodeID
	case "label":
		for key, expected := range rule.Selector {
			if fmt.Sprint(sample.Labels[key]) != fmt.Sprint(expected) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func variableAlertRuleMatched(rule models.AlertRule, variable models.PlatformVariable, sample models.PlatformVariableSample) (bool, float64, string) {
	switch variable.ValueType {
	case "number":
		if sample.ValueNumber == nil {
			return false, 0, ""
		}
		value := normalizeMetricValue(rule.Unit, *sample.ValueNumber)
		return monitoringRuleMatched(value, rule.Operator, rule.Threshold), value, fmt.Sprintf("%.4f", value)
	case "bool":
		value := ""
		if sample.ValueBool != nil {
			value = fmt.Sprint(*sample.ValueBool)
		}
		return stringRuleMatched(value, rule.Operator, rule.ValueString), 0, value
	default:
		value := sample.ValueString
		if value == "" {
			value = sample.Status
		}
		return stringRuleMatched(value, rule.Operator, rule.ValueString), 0, value
	}
}

func stringRuleMatched(value string, operator string, expected string) bool {
	switch defaultString(operator, "==") {
	case "==", "=":
		return value == expected
	case "!=":
		return value != expected
	case "contains":
		return strings.Contains(value, expected)
	case "!contains":
		return !strings.Contains(value, expected)
	case "regex":
		matched, err := regexp.MatchString(expected, value)
		return err == nil && matched
	case "!regex":
		matched, err := regexp.MatchString(expected, value)
		return err == nil && !matched
	default:
		return value == expected
	}
}

func updateAlertRuleState(rule models.AlertRule, sample models.PlatformVariableSample, fingerprint string, matched bool, now time.Time) (models.AlertRuleState, bool, error) {
	var state models.AlertRuleState
	err := database.DB.Where("fingerprint = ?", fingerprint).First(&state).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return state, false, err
	}
	if err == gorm.ErrRecordNotFound {
		state = models.AlertRuleState{
			AlertRuleID: rule.ID,
			VariableID:  rule.VariableID,
			Fingerprint: fingerprint,
			ClusterID:   sample.ClusterID,
			NodeID:      sample.NodeID,
			SubjectType: sample.SubjectType,
			SubjectKey:  sample.SubjectKey,
			Labels:      ensureJSONB(sample.Labels),
		}
	}
	state.LastEvaluatedAt = &now
	state.ClusterID = sample.ClusterID
	state.NodeID = sample.NodeID
	state.SubjectType = sample.SubjectType
	state.SubjectKey = sample.SubjectKey
	state.Labels = ensureJSONB(sample.Labels)
	if matched {
		if !state.ConditionMet || state.PendingSince == nil {
			pendingSince := now
			state.PendingSince = &pendingSince
		}
		if state.FirstMatchedAt == nil {
			firstMatchedAt := now
			state.FirstMatchedAt = &firstMatchedAt
		}
		state.ConditionMet = true
		state.LastMatchedAt = &now
		state.ResolvedAt = nil
	} else {
		state.ConditionMet = false
		state.PendingSince = nil
		state.FiredAt = nil
		state.ResolvedAt = &now
	}
	if state.ID == 0 {
		if err := database.DB.Create(&state).Error; err != nil {
			return state, false, err
		}
	} else if err := database.DB.Save(&state).Error; err != nil {
		return state, false, err
	}
	if !matched || state.PendingSince == nil {
		return state, false, nil
	}
	return state, rule.ForSeconds <= 0 || now.Sub(*state.PendingSince) >= time.Duration(rule.ForSeconds)*time.Second, nil
}

func variableAlertFingerprint(rule models.AlertRule, sample models.PlatformVariableSample) string {
	clusterID := uint(0)
	if sample.ClusterID != nil {
		clusterID = *sample.ClusterID
	} else if rule.ClusterID != nil {
		clusterID = *rule.ClusterID
	}
	return fmt.Sprintf("%d:%d:%s:%s:%s", rule.ID, clusterID, sample.SubjectType, sample.SubjectKey, rule.Key)
}

func platformVariableSampleIdentity(sample models.PlatformVariableSample) string {
	clusterID := ""
	nodeID := ""
	if sample.ClusterID != nil {
		clusterID = fmt.Sprint(*sample.ClusterID)
	}
	if sample.NodeID != nil {
		nodeID = fmt.Sprint(*sample.NodeID)
	}
	return fmt.Sprintf("%d:%s:%s:%s:%s", sample.VariableID, clusterID, nodeID, sample.SubjectType, sample.SubjectKey)
}

func variableAlertHostname(sample models.PlatformVariableSample) string {
	if sample.Node != nil && sample.Node.Hostname != "" {
		return sample.Node.Hostname
	}
	if value, ok := sample.Labels["hostname"]; ok {
		return fmt.Sprint(value)
	}
	if value, ok := sample.Labels["node"]; ok {
		return fmt.Sprint(value)
	}
	return sample.SubjectKey
}

func variableAlertEventMessage(rule models.AlertRule, variable models.PlatformVariable, sample models.PlatformVariableSample, textValue string) string {
	target := sample.SubjectKey
	if target == "" {
		target = variableAlertHostname(sample)
	}
	if variable.ValueType == "number" {
		return fmt.Sprintf("%s %s %.2f%s，%s 当前 %s%s", rule.Name, rule.Operator, rule.Threshold, rule.Unit, target, textValue, rule.Unit)
	}
	return fmt.Sprintf("%s %s %s，%s 当前 %s", rule.Name, rule.Operator, rule.ValueString, target, textValue)
}

func upsertAlertEvent(rule models.AlertRule, clusterID uint, nodeID *uint, hostname string, fingerprint string, value float64, now time.Time) error {
	return upsertAlertEventWithMessage(rule, clusterID, nodeID, hostname, fingerprint, value, "", alertEventMessage(rule, value), now)
}

func upsertAlertEventWithMessage(rule models.AlertRule, clusterID uint, nodeID *uint, hostname string, fingerprint string, value float64, valueText string, message string, now time.Time) error {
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
			ValueText:    valueText,
			Unit:         rule.Unit,
			Message:      message,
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
	event.ValueText = valueText
	event.Severity = defaultString(rule.Severity, "warning")
	event.Unit = rule.Unit
	event.Message = message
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
