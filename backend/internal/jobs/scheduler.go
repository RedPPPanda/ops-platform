package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	TaskPrometheusStatusSync   = "prometheus_status_sync"
	TaskMonitoringCacheWarm    = "monitoring_cache_warmup"
	TaskPlatformVariableSample = "platform_variable_sampling"
)

var runningTasks sync.Map

var metricVariablePattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

type TaskUpdateRequest struct {
	Key             string       `json:"key"`
	Name            string       `json:"name"`
	Type            string       `json:"type"`
	Enabled         bool         `json:"enabled"`
	IntervalSeconds int          `json:"interval_seconds"`
	Config          models.JSONB `json:"config"`
}

type taskRunResult struct {
	Message string
}

type prometheusQueryResponse struct {
	Status string `json:"status"`
	Data   struct {
		Result []prometheusQueryResult `json:"result"`
	} `json:"data"`
	Error string `json:"error"`
}

type prometheusQueryResult struct {
	Metric map[string]string `json:"metric"`
	Value  []any             `json:"value"`
}

func EnsureDefaultTasks() error {
	defaults := []models.ScheduledTask{
		{
			Key:             "prometheus_status_sync",
			Name:            "Prometheus 状态同步",
			Type:            TaskPrometheusStatusSync,
			Enabled:         true,
			IntervalSeconds: 60,
			Config:          defaultTaskConfig(TaskPrometheusStatusSync),
			Status:          "idle",
		},
		{
			Key:             "monitoring_cache_warmup",
			Name:            "监控缓存预热",
			Type:            TaskMonitoringCacheWarm,
			Enabled:         true,
			IntervalSeconds: 60,
			Config:          defaultTaskConfig(TaskMonitoringCacheWarm),
			Status:          "idle",
		},
		{
			Key:             "platform_variable_sampling",
			Name:            "平台变量采样",
			Type:            TaskPlatformVariableSample,
			Enabled:         true,
			IntervalSeconds: 60,
			Config:          defaultTaskConfig(TaskPlatformVariableSample),
			Status:          "idle",
		},
	}

	for _, item := range defaults {
		var existing models.ScheduledTask
		err := database.DB.Where("key = ?", item.Key).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if err := database.DB.Create(&item).Error; err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		changed := false
		if existing.Name == "" {
			existing.Name = item.Name
			changed = true
		}
		if existing.Type == "" {
			existing.Type = item.Type
			changed = true
		}
		if existing.IntervalSeconds <= 0 {
			existing.IntervalSeconds = item.IntervalSeconds
			changed = true
		}
		if existing.Status == "" || existing.Status == "running" {
			existing.Status = "idle"
			changed = true
		}
		if len(existing.Config) == 0 {
			existing.Config = item.Config
			changed = true
		}
		if changed {
			if err := database.DB.Save(&existing).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func StartScheduler(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	runDueTasks(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runDueTasks(ctx)
		}
	}
}

func ListTasks(c *gin.Context) {
	var items []models.ScheduledTask
	if err := database.DB.Order("id ASC").Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list scheduled tasks failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func CreateTask(c *gin.Context) {
	var req TaskUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	task, err := taskFromRequest(req, nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	desiredEnabled := task.Enabled
	if err := database.DB.Select("*").Create(&task).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create scheduled task failed"})
		return
	}
	if !desiredEnabled {
		if err := database.DB.Model(&models.ScheduledTask{}).Where("id = ?", task.ID).UpdateColumn("enabled", false).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "create scheduled task failed"})
			return
		}
		task.Enabled = false
	}
	c.JSON(http.StatusCreated, task)
}

func UpdateTask(c *gin.Context) {
	var task models.ScheduledTask
	if err := database.DB.Where("id = ?", c.Param("id")).First(&task).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "scheduled task not found"})
		return
	}
	var req TaskUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	next, err := taskFromRequest(req, &task)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := database.DB.Save(&next).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update scheduled task failed"})
		return
	}
	c.JSON(http.StatusOK, next)
}

func DeleteTask(c *gin.Context) {
	var task models.ScheduledTask
	if err := database.DB.Where("id = ?", c.Param("id")).First(&task).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "scheduled task not found"})
		return
	}
	if _, running := runningTasks.Load(task.ID); running {
		c.JSON(http.StatusBadRequest, gin.H{"error": "scheduled task is running"})
		return
	}
	if err := database.DB.Delete(&task).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete scheduled task failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func RunTaskNow(c *gin.Context) {
	var task models.ScheduledTask
	if err := database.DB.Where("id = ?", c.Param("id")).First(&task).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "scheduled task not found"})
		return
	}
	result, err := RunTask(c.Request.Context(), task)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"task": task, "status": "error", "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"task": task, "status": "ok", "message": result.Message})
}

func runDueTasks(ctx context.Context) {
	var tasks []models.ScheduledTask
	if err := database.DB.Where("enabled = ?", true).Find(&tasks).Error; err != nil {
		log.Printf("load scheduled tasks failed: %v", err)
		return
	}
	now := time.Now()
	for _, task := range tasks {
		if task.IntervalSeconds < 30 {
			task.IntervalSeconds = 30
		}
		if task.LastStartedAt != nil && now.Sub(*task.LastStartedAt) < time.Duration(task.IntervalSeconds)*time.Second {
			continue
		}
		task := task
		go func() {
			if _, err := RunTask(ctx, task); err != nil {
				log.Printf("scheduled task %s failed: %v", task.Key, err)
			}
		}()
	}
}

func RunTask(ctx context.Context, task models.ScheduledTask) (taskRunResult, error) {
	if _, loaded := runningTasks.LoadOrStore(task.ID, struct{}{}); loaded {
		return taskRunResult{}, fmt.Errorf("task is already running")
	}
	defer runningTasks.Delete(task.ID)

	startedAt := time.Now()
	_ = database.DB.Model(&models.ScheduledTask{}).Where("id = ?", task.ID).Updates(map[string]any{
		"status":          "running",
		"last_started_at": &startedAt,
		"last_error":      "",
	}).Error

	result, err := executeTask(ctx, task)
	finishedAt := time.Now()
	updates := map[string]any{
		"status":           "success",
		"last_finished_at": &finishedAt,
		"last_duration_ms": finishedAt.Sub(startedAt).Milliseconds(),
		"last_message":     truncateTaskMessage(result.Message),
		"run_count":        gorm.Expr("run_count + 1"),
	}
	if err != nil {
		updates["status"] = "failed"
		updates["last_error"] = truncateTaskMessage(err.Error())
		updates["fail_count"] = gorm.Expr("fail_count + 1")
	}
	_ = database.DB.Model(&models.ScheduledTask{}).Where("id = ?", task.ID).Updates(updates).Error
	return result, err
}

func executeTask(ctx context.Context, task models.ScheduledTask) (taskRunResult, error) {
	switch task.Type {
	case TaskPrometheusStatusSync:
		return syncPrometheusStatus(ctx, task.Config)
	case TaskMonitoringCacheWarm:
		return warmMonitoringCache(ctx, task.Config)
	case TaskPlatformVariableSample:
		return samplePlatformVariables(ctx, task.Config)
	default:
		return taskRunResult{}, fmt.Errorf("unsupported task type: %s", task.Type)
	}
}

func taskFromRequest(req TaskUpdateRequest, existing *models.ScheduledTask) (models.ScheduledTask, error) {
	task := models.ScheduledTask{
		Status: "idle",
	}
	if existing != nil {
		task = *existing
	}

	key := strings.TrimSpace(req.Key)
	if key == "" && existing != nil {
		key = existing.Key
	}
	if key == "" {
		return models.ScheduledTask{}, fmt.Errorf("task key is required")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" && existing != nil {
		name = existing.Name
	}
	if name == "" {
		return models.ScheduledTask{}, fmt.Errorf("task name is required")
	}
	taskType := strings.TrimSpace(req.Type)
	if taskType == "" && existing != nil {
		taskType = existing.Type
	}
	if !supportedTaskType(taskType) {
		return models.ScheduledTask{}, fmt.Errorf("unsupported task type")
	}
	interval := req.IntervalSeconds
	if interval < 30 {
		interval = 30
	}
	config := req.Config
	if len(config) == 0 {
		config = defaultTaskConfig(taskType)
	}

	task.Key = key
	task.Name = name
	task.Type = taskType
	task.Enabled = req.Enabled
	task.IntervalSeconds = interval
	task.Config = config
	if task.Status == "" || task.Status == "running" {
		task.Status = "idle"
	}
	return task, nil
}

func supportedTaskType(taskType string) bool {
	switch taskType {
	case TaskPrometheusStatusSync, TaskMonitoringCacheWarm, TaskPlatformVariableSample:
		return true
	default:
		return false
	}
}

func defaultTaskConfig(taskType string) models.JSONB {
	switch taskType {
	case TaskPrometheusStatusSync:
		return models.JSONB{
			"data_source_ids":     []any{},
			"cluster_ids":         []any{},
			"sync_cluster_status": true,
			"cache_ttl_seconds":   120,
		}
	case TaskMonitoringCacheWarm:
		return models.JSONB{
			"cluster_ids":                []any{},
			"warm_cluster_monitoring":    true,
			"warm_node_table_metrics":    false,
			"use_template_cache_ttl":     true,
			"fallback_cache_ttl_seconds": 120,
		}
	case TaskPlatformVariableSample:
		return models.JSONB{
			"cluster_ids":              []any{},
			"variable_ids":             []any{},
			"source_types":             []any{},
			"max_samples_per_variable": 1000,
			"respect_variable_refresh": true,
			"cleanup_expired_samples":  true,
			"cleanup_batch_size":       5000,
		}
	default:
		return models.JSONB{}
	}
}

func syncPrometheusStatus(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	if !configBool(config, "sync_cluster_status", true) {
		return taskRunResult{Message: "cluster status sync disabled by config"}, nil
	}
	var dataSources []models.DataSource
	query := database.DB.Preload("Clusters").Where("type = ?", "prometheus")
	if ids := configUintSet(config, "data_source_ids"); len(ids) > 0 {
		query = query.Where("id IN ?", mapKeys(ids))
	}
	if err := query.Find(&dataSources).Error; err != nil {
		return taskRunResult{}, err
	}

	now := time.Now()
	clusterIDs := configUintSet(config, "cluster_ids")
	cacheTTL := time.Duration(configInt(config, "cache_ttl_seconds", 120)) * time.Second
	if cacheTTL < 30*time.Second {
		cacheTTL = 30 * time.Second
	}
	var clusters int
	var targets int64
	for _, dataSource := range dataSources {
		for _, cluster := range dataSource.Clusters {
			if len(clusterIDs) > 0 {
				if _, ok := clusterIDs[cluster.ID]; !ok {
					continue
				}
			}
			query := prometheusClusterQuery(dataSource.Config, cluster.Code)
			if strings.TrimSpace(query) == "" {
				return taskRunResult{}, fmt.Errorf("%s: datasource discovery query is not configured", cluster.Code)
			}
			result, err := queryPrometheus(ctx, dataSource, query)
			if err != nil {
				return taskRunResult{}, fmt.Errorf("%s: %w", cluster.Code, err)
			}
			statusCounts := map[string]int64{"online": 0, "stale": 0, "offline": 0}
			for _, item := range result.Data.Result {
				status := observedTargetStatus(sampleValue(item), sampleTimestamp(item), now, 300*time.Second, 900*time.Second)
				statusCounts[status]++
			}
			total := statusCounts["online"] + statusCounts["stale"] + statusCounts["offline"]
			targets += total
			summary := map[string]any{
				"cluster_id":    cluster.ID,
				"source":        "scheduled",
				"observed_at":   now,
				"status_counts": clusterStatusCounts(statusCounts),
				"metrics": map[string]any{
					"target_count": total,
					"query":        query,
				},
			}
			_ = cache.SetJSON(ctx, cache.ClusterSummaryKey(cluster.ID), summary, cacheTTL)
			clusters++
		}
	}
	return taskRunResult{Message: fmt.Sprintf("synced %d clusters, %d targets, ttl=%s", clusters, targets, cacheTTL)}, nil
}

func warmMonitoringCache(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	if !configBool(config, "warm_cluster_monitoring", true) && !configBool(config, "warm_node_table_metrics", false) {
		return taskRunResult{Message: "cache warmup disabled by config"}, nil
	}
	var clusters []models.Cluster
	query := database.DB
	if ids := configUintSet(config, "cluster_ids"); len(ids) > 0 {
		query = query.Where("id IN ?", mapKeys(ids))
	}
	if err := query.Find(&clusters).Error; err != nil {
		return taskRunResult{}, err
	}
	fallbackTTL := time.Duration(configInt(config, "fallback_cache_ttl_seconds", 120)) * time.Second
	if fallbackTTL < 30*time.Second {
		fallbackTTL = 30 * time.Second
	}
	var warmedClusterMonitoring int
	for _, cluster := range clusters {
		if configBool(config, "warm_cluster_monitoring", true) {
			response, ttl, err := api.BuildClusterMonitoringSummary(ctx, cluster)
			if err != nil {
				return taskRunResult{}, err
			}
			if !configBool(config, "use_template_cache_ttl", true) || ttl <= 0 {
				ttl = fallbackTTL
			}
			response.CacheKey = cache.ClusterMonitoringKey(cluster.ID)
			cachedAt := time.Now()
			response.CachedAt = &cachedAt
			_ = cache.SetJSON(ctx, cache.ClusterMonitoringKey(cluster.ID), response, ttl)
			warmedClusterMonitoring++
		}
	}
	return taskRunResult{Message: fmt.Sprintf("warmed cluster_monitoring=%d, node_table_metrics=%t", warmedClusterMonitoring, configBool(config, "warm_node_table_metrics", false))}, nil
}

func samplePlatformVariables(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	var variables []models.PlatformVariable
	query := database.DB.Where("enabled = ?", true).Order("priority ASC, id ASC")
	if ids := configUintSet(config, "variable_ids"); len(ids) > 0 {
		query = query.Where("id IN ?", mapKeys(ids))
	}
	if sourceTypes := configStringSet(config, "source_types"); len(sourceTypes) > 0 {
		query = query.Where("source_type IN ?", mapStringKeys(sourceTypes))
	}
	if err := query.Find(&variables).Error; err != nil {
		return taskRunResult{}, err
	}
	if len(variables) == 0 {
		return taskRunResult{Message: "no enabled platform variables matched"}, nil
	}

	var clusters []models.Cluster
	clusterQuery := database.DB.Order("id ASC")
	if ids := configUintSet(config, "cluster_ids"); len(ids) > 0 {
		clusterQuery = clusterQuery.Where("id IN ?", mapKeys(ids))
	}
	if err := clusterQuery.Find(&clusters).Error; err != nil {
		return taskRunResult{}, err
	}

	maxSamples := configInt(config, "max_samples_per_variable", 1000)
	if maxSamples <= 0 {
		maxSamples = 1000
	}
	if maxSamples > 5000 {
		maxSamples = 5000
	}
	respectRefresh := configBool(config, "respect_variable_refresh", true)
	now := time.Now()
	var sampledVariables int
	var insertedSamples int
	var skippedVariables int
	var errorsCount int

	latestObservedAt, err := latestPlatformVariableObservedAt(variables, now)
	if err != nil {
		return taskRunResult{}, err
	}
	dueVariables := make([]models.PlatformVariable, 0, len(variables))
	for _, variable := range variables {
		if respectRefresh && !platformVariableDue(variable, now, latestObservedAt) {
			skippedVariables++
			continue
		}
		dueVariables = append(dueVariables, variable)
	}
	targetClusters := clusters
	if len(targetClusters) == 0 {
		targetClusters = []models.Cluster{{}}
	}
	for _, cluster := range targetClusters {
		var clusterID *uint
		if cluster.ID > 0 {
			id := cluster.ID
			clusterID = &id
		}
		clusterVariables := platformVariablesForCluster(dueVariables, clusterID)
		if len(clusterVariables) == 0 {
			continue
		}
		rawVariables, transformVariables := splitTransformVariables(clusterVariables)
		for _, batch := range [][]models.PlatformVariable{rawVariables, transformVariables} {
			if len(batch) == 0 {
				continue
			}
			samples, err := api.CollectPlatformVariablesSamples(ctx, batch, clusterID, maxSamples)
			if err != nil {
				errorsCount++
			}
			if len(samples) == 0 {
				continue
			}
			if err := database.DB.CreateInBatches(samples, 500).Error; err != nil {
				errorsCount++
				continue
			}
			insertedSamples += len(samples)
			sampledVariables += countUniqueSampledVariables(samples)
		}
	}

	var deleted int64
	if configBool(config, "cleanup_expired_samples", true) {
		batchSize := configInt(config, "cleanup_batch_size", 5000)
		if batchSize <= 0 {
			batchSize = 5000
		}
		result := database.DB.Where("expires_at IS NOT NULL AND expires_at < ?", now).Limit(batchSize).Delete(&models.PlatformVariableSample{})
		if result.Error != nil {
			return taskRunResult{}, result.Error
		}
		deleted = result.RowsAffected
	}

	message := fmt.Sprintf("sampled variables=%d, samples=%d, skipped=%d, errors=%d, cleaned=%d", sampledVariables, insertedSamples, skippedVariables, errorsCount, deleted)
	if errorsCount > 0 && insertedSamples == 0 {
		return taskRunResult{Message: message}, errors.New(message)
	}
	return taskRunResult{Message: message}, nil
}

func splitTransformVariables(variables []models.PlatformVariable) ([]models.PlatformVariable, []models.PlatformVariable) {
	rawVariables := make([]models.PlatformVariable, 0, len(variables))
	transformVariables := []models.PlatformVariable{}
	for _, variable := range variables {
		if variable.SourceType == "transform" {
			transformVariables = append(transformVariables, variable)
			continue
		}
		rawVariables = append(rawVariables, variable)
	}
	return rawVariables, transformVariables
}

func mapPlatformVariableIDs(variables []models.PlatformVariable) []uint {
	ids := make([]uint, 0, len(variables))
	for _, variable := range variables {
		if variable.ID > 0 {
			ids = append(ids, variable.ID)
		}
	}
	return ids
}

func latestPlatformVariableObservedAt(variables []models.PlatformVariable, now time.Time) (map[uint]time.Time, error) {
	latest := map[uint]time.Time{}
	variableIDs := mapPlatformVariableIDs(variables)
	if len(variableIDs) == 0 {
		return latest, nil
	}
	maxRefreshSeconds := 60
	for _, variable := range variables {
		refreshSeconds := variable.RefreshSeconds
		if refreshSeconds <= 0 {
			refreshSeconds = 60
		}
		if refreshSeconds > maxRefreshSeconds {
			maxRefreshSeconds = refreshSeconds
		}
	}
	since := now.Add(-time.Duration(maxRefreshSeconds) * time.Second)
	type latestRow struct {
		VariableID uint
		ObservedAt time.Time
	}
	var rows []latestRow
	if err := database.DB.
		Raw(
			`SELECT DISTINCT ON (variable_id) variable_id, observed_at
			FROM platform_variable_samples
			WHERE variable_id IN ?
			  AND observed_at >= ?
			ORDER BY variable_id, observed_at DESC`,
			variableIDs,
			since,
		).
		Scan(&rows).Error; err != nil {
		return latest, err
	}
	for _, row := range rows {
		if row.VariableID > 0 && !row.ObservedAt.IsZero() {
			latest[row.VariableID] = row.ObservedAt
		}
	}
	return latest, nil
}

func platformVariableDue(variable models.PlatformVariable, now time.Time, latestObservedAt map[uint]time.Time) bool {
	refreshSeconds := variable.RefreshSeconds
	if refreshSeconds <= 0 {
		refreshSeconds = 60
	}
	latest, ok := latestObservedAt[variable.ID]
	if !ok || latest.IsZero() {
		return true
	}
	return now.Sub(latest) >= time.Duration(refreshSeconds)*time.Second
}

func platformVariablesForCluster(variables []models.PlatformVariable, clusterID *uint) []models.PlatformVariable {
	result := make([]models.PlatformVariable, 0, len(variables))
	for _, variable := range variables {
		if clusterID != nil {
			result = append(result, variable)
			continue
		}
		if variable.SourceType == "promql" && variable.DataSourceID != nil && !strings.Contains(fmt.Sprint(variable.Config["query"]), "$cluster") {
			result = append(result, variable)
		}
	}
	return result
}

func countUniqueSampledVariables(samples []models.PlatformVariableSample) int {
	seen := map[uint]struct{}{}
	for _, sample := range samples {
		seen[sample.VariableID] = struct{}{}
	}
	return len(seen)
}

func queryPrometheus(ctx context.Context, dataSource models.DataSource, query string) (prometheusQueryResponse, error) {
	var decoded prometheusQueryResponse
	timeout := time.Duration(dataSource.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	endpoint := dataSource.URL + "/api/v1/query?query=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return decoded, err
	}
	switch dataSource.AuthType {
	case "basic":
		req.SetBasicAuth(dataSource.Username, dataSource.Password)
	case "bearer":
		if dataSource.Token != "" {
			req.Header.Set("Authorization", "Bearer "+dataSource.Token)
		}
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return decoded, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return decoded, fmt.Errorf("prometheus returned status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return decoded, err
	}
	if decoded.Status != "success" {
		if decoded.Error != "" {
			return decoded, errors.New(decoded.Error)
		}
		return decoded, fmt.Errorf("prometheus query failed")
	}
	return decoded, nil
}

func prometheusClusterQuery(config models.JSONB, clusterCode string) string {
	if status, ok := configMap(config, "status"); ok {
		if value, ok := status["query"].(string); ok && strings.TrimSpace(value) != "" {
			return strings.ReplaceAll(strings.TrimSpace(value), "$cluster", clusterCode)
		}
	}
	clusterLabel := configString(config, "cluster_label", "cluster")
	return prometheusDiscoveryQueryFromVariables(clusterCode, clusterLabel)
}

func prometheusDiscoveryQueryFromVariables(clusterCode string, clusterLabel string) string {
	var variables []models.PlatformVariable
	err := database.DB.
		Where("enabled = ? AND source_type = ? AND config->>'display_section' = ?", true, "datasource", "datasource_discovery").
		Order("(config->>'display_order')::int ASC, priority ASC, id ASC").
		Find(&variables).Error
	if err != nil || len(variables) == 0 {
		return ""
	}
	selector := fmt.Sprintf(`%s="%s"`, clusterLabel, escapePrometheusLabelValue(clusterCode))
	parts := make([]string, 0, len(variables))
	for _, variable := range variables {
		query := configString(variable.Config, "query", "")
		if query == "" || !configBool(variable.Config, "display_enabled", true) {
			continue
		}
		rendered := renderMetricQueryWithVariables(query, map[string]string{
			"cluster":       clusterCode,
			"cluster_label": clusterLabel,
			"selector":      selector,
		})
		if strings.TrimSpace(rendered) != "" {
			parts = append(parts, "("+rendered+")")
		}
	}
	return strings.Join(parts, " or ")
}

func renderMetricQueryWithVariables(query string, variables map[string]string) string {
	return metricVariablePattern.ReplaceAllStringFunc(query, func(match string) string {
		name := strings.TrimPrefix(match, "$")
		name = strings.TrimPrefix(strings.TrimSuffix(name, "}"), "{")
		if value, ok := variables[name]; ok {
			return value
		}
		return match
	})
}

func escapePrometheusLabelValue(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	return value
}

func configMap(config models.JSONB, key string) (models.JSONB, bool) {
	if config == nil {
		return nil, false
	}
	value, ok := config[key]
	if !ok || value == nil {
		return nil, false
	}
	switch typed := value.(type) {
	case models.JSONB:
		return typed, true
	case map[string]any:
		return models.JSONB(typed), true
	default:
		return nil, false
	}
}

func configBool(config models.JSONB, key string, fallback bool) bool {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(typed, "true") || typed == "1"
	default:
		return fallback
	}
}

func configString(config models.JSONB, key string, fallback string) string {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	typed, ok := value.(string)
	if !ok || strings.TrimSpace(typed) == "" {
		return fallback
	}
	return strings.TrimSpace(typed)
}

func configInt(config models.JSONB, key string, fallback int) int {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		var parsed int
		if _, err := fmt.Sscanf(typed, "%d", &parsed); err == nil {
			return parsed
		}
		return fallback
	default:
		return fallback
	}
}

func configUintSet(config models.JSONB, key string) map[uint]struct{} {
	result := map[uint]struct{}{}
	if config == nil {
		return result
	}
	value, ok := config[key]
	if !ok || value == nil {
		return result
	}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if id, ok := numberToUint(item); ok && id > 0 {
				result[id] = struct{}{}
			}
		}
	case []uint:
		for _, id := range typed {
			if id > 0 {
				result[id] = struct{}{}
			}
		}
	}
	return result
}

func configStringSet(config models.JSONB, key string) map[string]struct{} {
	result := map[string]struct{}{}
	raw, ok := config[key]
	if !ok || raw == nil {
		return result
	}
	values, ok := raw.([]any)
	if !ok {
		return result
	}
	for _, item := range values {
		value := strings.TrimSpace(fmt.Sprint(item))
		if value != "" {
			result[value] = struct{}{}
		}
	}
	return result
}

func numberToUint(value any) (uint, bool) {
	switch typed := value.(type) {
	case uint:
		return typed, true
	case int:
		return uint(typed), typed > 0
	case int64:
		return uint(typed), typed > 0
	case float64:
		return uint(typed), typed > 0
	default:
		return 0, false
	}
}

func mapKeys(values map[uint]struct{}) []uint {
	result := make([]uint, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	return result
}

func mapStringKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

func observedTargetStatus(value float64, observedAt *time.Time, now time.Time, staleAfter time.Duration, offlineAfter time.Duration) string {
	if value <= 0 {
		return "offline"
	}
	if observedAt == nil {
		return "stale"
	}
	age := now.Sub(*observedAt)
	if age > offlineAfter {
		return "offline"
	}
	if age > staleAfter {
		return "stale"
	}
	return "online"
}

func sampleValue(item prometheusQueryResult) float64 {
	if len(item.Value) < 2 {
		return 0
	}
	switch value := item.Value[1].(type) {
	case string:
		var parsed float64
		_, _ = fmt.Sscanf(value, "%f", &parsed)
		return parsed
	case float64:
		return value
	default:
		return 0
	}
}

func sampleTimestamp(item prometheusQueryResult) *time.Time {
	if len(item.Value) < 1 {
		return nil
	}
	var seconds float64
	switch value := item.Value[0].(type) {
	case float64:
		seconds = value
	default:
		return nil
	}
	timestamp := time.Unix(int64(seconds), int64((seconds-float64(int64(seconds)))*1e9))
	return &timestamp
}

func clusterStatusCounts(values map[string]int64) []map[string]any {
	return []map[string]any{
		{"status": "online", "count": values["online"]},
		{"status": "stale", "count": values["stale"]},
		{"status": "offline", "count": values["offline"]},
	}
}

func truncateTaskMessage(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= 1000 {
		return value
	}
	return value[:1000]
}
