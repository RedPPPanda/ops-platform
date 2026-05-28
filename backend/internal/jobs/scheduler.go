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

type TaskConfigPackage struct {
	Items []TaskUpdateRequest `json:"items"`
}

type ScheduledTaskView struct {
	ID              uint         `json:"id"`
	Key             string       `json:"key"`
	Name            string       `json:"name"`
	Type            string       `json:"type"`
	Enabled         bool         `json:"enabled"`
	IntervalSeconds int          `json:"interval_seconds"`
	Config          models.JSONB `json:"config"`
	Status          string       `json:"status"`
	LastStartedAt   *time.Time   `json:"last_started_at"`
	LastFinishedAt  *time.Time   `json:"last_finished_at"`
	LastDurationMS  int64        `json:"last_duration_ms"`
	LastMessage     string       `json:"last_message"`
	LastError       string       `json:"last_error"`
	RunCount        int64        `json:"run_count"`
	FailCount       int64        `json:"fail_count"`
	CreatedAt       time.Time    `json:"created_at"`
	UpdatedAt       time.Time    `json:"updated_at"`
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
	items, err := loadScheduledTaskViews()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list scheduled tasks failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func ExportTasks(c *gin.Context) {
	items, err := loadScheduledTaskPackageFile()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "export scheduled tasks failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func ImportTasks(c *gin.Context) {
	body, err := c.GetRawData()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	var payload TaskConfigPackage
	if err := json.Unmarshal(body, &payload); err != nil {
		var items []TaskUpdateRequest
		if err := json.Unmarshal(body, &items); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
			return
		}
		payload.Items = items
	}
	imported, err := importScheduledTaskPackage(payload.Items)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"imported": imported})
}

func CreateTask(c *gin.Context) {
	var req TaskUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	_, err := mutateScheduledTaskPackage(func(items []TaskUpdateRequest) ([]TaskUpdateRequest, error) {
		for _, item := range items {
			if strings.TrimSpace(item.Key) == strings.TrimSpace(req.Key) {
				return nil, fmt.Errorf("task key already exists")
			}
		}
		task, err := taskFromRequest(req, nil)
		if err != nil {
			return nil, err
		}
		return append(items, taskPackageItem(task)), nil
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := syncScheduledTaskStateFromFile(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create scheduled task failed"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"created": true})
}

func UpdateTask(c *gin.Context) {
	task, ok, err := scheduledTaskViewByID(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load scheduled task failed"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "scheduled task not found"})
		return
	}
	var req TaskUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	_, err = mutateScheduledTaskPackage(func(items []TaskUpdateRequest) ([]TaskUpdateRequest, error) {
		next, err := taskFromRequest(req, &task)
		if err != nil {
			return nil, err
		}
		index := -1
		for i, item := range items {
			if item.Key == task.Key {
				index = i
				break
			}
		}
		if index < 0 {
			return nil, fmt.Errorf("scheduled task not found")
		}
		items[index] = taskPackageItem(next)
		return items, nil
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := syncScheduledTaskStateFromFile(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update scheduled task failed"})
		return
	}
	c.JSON(http.StatusOK, task)
}

func DeleteTask(c *gin.Context) {
	task, ok, err := scheduledTaskViewByID(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load scheduled task failed"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "scheduled task not found"})
		return
	}
	if _, running := runningTasks.Load(task.Key); running {
		c.JSON(http.StatusBadRequest, gin.H{"error": "scheduled task is running"})
		return
	}
	_, err = mutateScheduledTaskPackage(func(items []TaskUpdateRequest) ([]TaskUpdateRequest, error) {
		next := make([]TaskUpdateRequest, 0, len(items))
		for _, item := range items {
			if item.Key == task.Key {
				continue
			}
			next = append(next, item)
		}
		return next, nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete scheduled task failed"})
		return
	}
	if err := syncScheduledTaskStateFromFile(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete scheduled task failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func RunTaskNow(c *gin.Context) {
	if err := syncScheduledTaskStateFromFile(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "sync scheduled tasks failed"})
		return
	}
	task, ok, err := scheduledTaskViewByID(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load scheduled task failed"})
		return
	}
	if !ok {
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
	if err := syncScheduledTaskStateFromFile(); err != nil {
		log.Printf("sync scheduled tasks failed: %v", err)
		return
	}
	tasks, err := loadScheduledTaskViews()
	if err != nil {
		log.Printf("load scheduled tasks failed: %v", err)
		return
	}
	now := time.Now()
	for _, task := range tasks {
		if !task.Enabled {
			continue
		}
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

func scheduledTaskViewByID(id string) (ScheduledTaskView, bool, error) {
	items, err := loadScheduledTaskViews()
	if err != nil {
		return ScheduledTaskView{}, false, err
	}
	for _, item := range items {
		if fmt.Sprint(item.ID) == strings.TrimSpace(id) {
			return item, true, nil
		}
	}
	return ScheduledTaskView{}, false, nil
}

func RunTask(ctx context.Context, task ScheduledTaskView) (taskRunResult, error) {
	if _, loaded := runningTasks.LoadOrStore(task.Key, struct{}{}); loaded {
		return taskRunResult{}, fmt.Errorf("task is already running")
	}
	defer runningTasks.Delete(task.Key)

	startedAt := time.Now()
	_ = database.DB.Model(&models.ScheduledTaskState{}).Where("key = ?", task.Key).Updates(map[string]any{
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
	_ = database.DB.Model(&models.ScheduledTaskState{}).Where("key = ?", task.Key).Updates(updates).Error
	return result, err
}

func executeTask(ctx context.Context, task ScheduledTaskView) (taskRunResult, error) {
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

func taskFromRequest(req TaskUpdateRequest, existing *ScheduledTaskView) (ScheduledTaskView, error) {
	task := ScheduledTaskView{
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
		return ScheduledTaskView{}, fmt.Errorf("task key is required")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" && existing != nil {
		name = existing.Name
	}
	if name == "" {
		return ScheduledTaskView{}, fmt.Errorf("task name is required")
	}
	taskType := strings.TrimSpace(req.Type)
	if taskType == "" && existing != nil {
		taskType = existing.Type
	}
	if !supportedTaskType(taskType) {
		return ScheduledTaskView{}, fmt.Errorf("unsupported task type")
	}
	interval := req.IntervalSeconds
	if interval < 30 {
		interval = 30
	}
	config, err := normalizeTaskConfig(taskType, req.Config)
	if err != nil {
		return ScheduledTaskView{}, err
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

func taskPackageItem(task ScheduledTaskView) TaskUpdateRequest {
	return TaskUpdateRequest{
		Key:             task.Key,
		Name:            task.Name,
		Type:            task.Type,
		Enabled:         task.Enabled,
		IntervalSeconds: task.IntervalSeconds,
		Config:          task.Config,
	}
}

func importScheduledTaskPackage(items []TaskUpdateRequest) (int, error) {
	normalized := make([]TaskUpdateRequest, 0, len(items))
	seen := map[string]struct{}{}
	for _, item := range items {
		task, err := taskFromRequest(item, nil)
		if err != nil {
			return len(normalized), fmt.Errorf("%s: %w", strings.TrimSpace(item.Key), err)
		}
		if _, exists := seen[task.Key]; exists {
			return len(normalized), fmt.Errorf("duplicate task key: %s", task.Key)
		}
		seen[task.Key] = struct{}{}
		normalized = append(normalized, taskPackageItem(task))
	}

	scheduledTaskConfigMu.Lock()
	defer scheduledTaskConfigMu.Unlock()

	if err := saveScheduledTaskPackageFile(normalized); err != nil {
		return len(normalized), err
	}
	if err := syncScheduledTaskStateFromPackage(normalized); err != nil {
		return len(normalized), err
	}
	return len(normalized), nil
}

func syncScheduledTaskStateFromFile() error {
	items, err := loadScheduledTaskPackageFile()
	if err != nil {
		return err
	}
	return syncScheduledTaskStateFromPackage(items)
}

func loadScheduledTaskViews() ([]ScheduledTaskView, error) {
	items, err := loadScheduledTaskPackageFile()
	if err != nil {
		return nil, err
	}
	if err := syncScheduledTaskStateFromPackage(items); err != nil {
		return nil, err
	}
	var states []models.ScheduledTaskState
	if err := database.DB.Order("id ASC").Find(&states).Error; err != nil {
		return nil, err
	}
	stateByKey := make(map[string]models.ScheduledTaskState, len(states))
	for _, item := range states {
		stateByKey[item.Key] = item
	}
	views := make([]ScheduledTaskView, 0, len(items))
	for _, item := range items {
		task, err := taskFromRequest(item, nil)
		if err != nil {
			return nil, err
		}
		applyScheduledTaskState(&task, stateByKey[item.Key])
		views = append(views, task)
	}
	return views, nil
}

func syncScheduledTaskStateFromPackage(items []TaskUpdateRequest) error {
	var states []models.ScheduledTaskState
	if err := database.DB.Order("id ASC").Find(&states).Error; err != nil {
		return err
	}
	stateByKey := make(map[string]models.ScheduledTaskState, len(states))
	for _, item := range states {
		stateByKey[item.Key] = item
	}
	desiredKeys := map[string]struct{}{}

	for _, item := range items {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			return fmt.Errorf("task key is required")
		}
		if _, err := taskFromRequest(item, nil); err != nil {
			return err
		}
		desiredKeys[key] = struct{}{}
		if _, ok := stateByKey[key]; !ok {
			state := models.ScheduledTaskState{
				Key:    key,
				Status: "idle",
			}
			if err := database.DB.Create(&state).Error; err != nil {
				return err
			}
		}
	}

	for _, state := range states {
		if _, ok := desiredKeys[state.Key]; ok {
			continue
		}
		if err := database.DB.Delete(&state).Error; err != nil {
			return err
		}
	}
	return nil
}

func applyScheduledTaskState(task *ScheduledTaskView, state models.ScheduledTaskState) {
	task.ID = state.ID
	task.Status = state.Status
	if task.Status == "" || task.Status == "running" {
		task.Status = "idle"
	}
	task.LastStartedAt = state.LastStartedAt
	task.LastFinishedAt = state.LastFinishedAt
	task.LastDurationMS = state.LastDurationMS
	task.LastMessage = state.LastMessage
	task.LastError = state.LastError
	task.RunCount = state.RunCount
	task.FailCount = state.FailCount
	task.CreatedAt = state.CreatedAt
	task.UpdatedAt = state.UpdatedAt
}

func normalizeTaskConfig(taskType string, config models.JSONB) (models.JSONB, error) {
	switch taskType {
	case TaskPrometheusStatusSync:
		return normalizePrometheusStatusSyncConfig(config)
	case TaskMonitoringCacheWarm:
		return normalizeMonitoringCacheWarmConfig(config)
	case TaskPlatformVariableSample:
		return normalizePlatformVariableSampleConfig(config)
	default:
		return config, fmt.Errorf("unsupported task type")
	}
}

func normalizePrometheusStatusSyncConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "template"); err != nil {
		return nil, err
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	if err := requireTaskBool(policy, "sync_cluster_status"); err != nil {
		return nil, err
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func normalizeMonitoringCacheWarmConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	if _, ok := query["template"]; !ok {
		return nil, fmt.Errorf("task config query.template is required")
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	for _, key := range []string{"warm_cluster_monitoring", "warm_node_table_metrics", "use_template_cache_ttl"} {
		if err := requireTaskBool(policy, key); err != nil {
			return nil, err
		}
	}
	if err := requireTaskInt(policy, "fallback_cache_ttl_seconds"); err != nil {
		return nil, err
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func normalizePlatformVariableSampleConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	for _, key := range []string{"template", "variable_keys", "source_types", "parameter_kinds", "runtime_types", "subject_types", "availability_contexts"} {
		if _, ok := query[key]; !ok {
			return nil, fmt.Errorf("task config query.%s is required", key)
		}
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	for _, key := range []string{"cleanup_expired_samples"} {
		if err := requireTaskBool(sink, key); err != nil {
			return nil, err
		}
	}
	if err := requireTaskInt(sink, "cleanup_batch_size"); err != nil {
		return nil, err
	}
	if err := requireTaskInt(policy, "max_samples_per_variable"); err != nil {
		return nil, err
	}
	for _, key := range []string{"respect_variable_refresh", "cleanup_expired_samples"} {
		if err := requireTaskBool(policy, key); err != nil {
			return nil, err
		}
	}
	if err := requireTaskInt(policy, "cleanup_batch_size"); err != nil {
		return nil, err
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func requireTaskConfigSections(config models.JSONB) (models.JSONB, models.JSONB, models.JSONB, models.JSONB, models.JSONB, error) {
	if config == nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config is required")
	}
	source, ok := configMap(config, "source")
	if !ok {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config source is required")
	}
	query, ok := configMap(config, "query")
	if !ok {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config query is required")
	}
	transform, ok := configMap(config, "transform")
	if !ok {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config transform is required")
	}
	sink, ok := configMap(config, "sink")
	if !ok {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config sink is required")
	}
	policy, ok := configMap(config, "policy")
	if !ok {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config policy is required")
	}
	return source, query, transform, sink, policy, nil
}

func requireTaskSource(source models.JSONB) error {
	if err := requireTaskString(source, "kind"); err != nil {
		return err
	}
	if _, ok := source["data_source_keys"]; !ok {
		return fmt.Errorf("task config source.data_source_keys is required")
	}
	if _, ok := source["cluster_codes"]; !ok {
		return fmt.Errorf("task config source.cluster_codes is required")
	}
	return nil
}

func requireTaskSink(sink models.JSONB) error {
	if err := requireTaskString(sink, "kind"); err != nil {
		return err
	}
	if err := requireTaskString(sink, "target"); err != nil {
		return err
	}
	return requireTaskInt(sink, "ttl_seconds")
}

func requireTaskString(section models.JSONB, key string) error {
	value, ok := section[key]
	if !ok || strings.TrimSpace(fmt.Sprint(value)) == "" {
		return fmt.Errorf("task config %s is required", key)
	}
	return nil
}

func requireTaskBool(section models.JSONB, key string) error {
	value, ok := section[key]
	if !ok {
		return fmt.Errorf("task config %s is required", key)
	}
	switch value.(type) {
	case bool:
		return nil
	default:
		return fmt.Errorf("task config %s must be boolean", key)
	}
}

func requireTaskInt(section models.JSONB, key string) error {
	value, ok := section[key]
	if !ok {
		return fmt.Errorf("task config %s is required", key)
	}
	switch typed := value.(type) {
	case int:
		if typed > 0 {
			return nil
		}
	case int64:
		if typed > 0 {
			return nil
		}
	case float64:
		if typed > 0 {
			return nil
		}
	}
	return fmt.Errorf("task config %s must be positive number", key)
}

func syncPrometheusStatus(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	policyConfig := taskSection(config, "policy")
	if !taskSectionBool(policyConfig, "sync_cluster_status", true) {
		return taskRunResult{Message: "cluster status sync disabled by config"}, nil
	}
	sourceConfig := taskSection(config, "source")
	queryConfig := taskSection(config, "query")
	sinkConfig := taskSection(config, "sink")
	if err := api.SyncDataSourceConfigProjection(); err != nil {
		return taskRunResult{}, err
	}
	var dataSources []models.DataSource
	query := database.DB.Preload("Clusters").Where("definition_source = ? AND type = ?", "config_file", "prometheus")
	if keys := taskSectionStringSet(sourceConfig, "data_source_keys"); len(keys) > 0 {
		query = query.Where("definition_key IN ?", mapStringKeys(keys))
	}
	if err := query.Find(&dataSources).Error; err != nil {
		return taskRunResult{}, err
	}
	if len(dataSources) == 0 {
		return taskRunResult{}, fmt.Errorf("no prometheus data sources matched for status sync")
	}

	now := time.Now()
	clusterCodes := taskSectionStringSet(sourceConfig, "cluster_codes")
	cacheTTL := time.Duration(taskSectionInt(sinkConfig, "ttl_seconds", 120)) * time.Second
	if cacheTTL < 30*time.Second {
		cacheTTL = 30 * time.Second
	}
	var clusters int
	var targets int64
	for _, dataSource := range dataSources {
		for _, cluster := range dataSource.Clusters {
			if len(clusterCodes) > 0 {
				if _, ok := clusterCodes[cluster.Code]; !ok {
					continue
				}
			}
			queryText := taskSectionString(queryConfig, "template", "")
			query := queryText
			if strings.TrimSpace(query) == "" {
				query = prometheusClusterQuery(dataSource.Config, cluster.Code)
			} else {
				query = renderMetricQueryWithVariables(query, map[string]string{
					"cluster":       cluster.Code,
					"cluster_label": configString(dataSource.Config, "cluster_label", "cluster"),
				})
			}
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
				"sink": map[string]any{
					"kind":        taskSectionString(sinkConfig, "kind", "cache"),
					"target":      taskSectionString(sinkConfig, "target", "cluster_summary"),
					"ttl_seconds": taskSectionInt(sinkConfig, "ttl_seconds", 120),
				},
			}
			_ = cache.SetJSON(ctx, cache.ClusterSummaryKey(cluster.ID), summary, cacheTTL)
			clusters++
		}
	}
	return taskRunResult{Message: fmt.Sprintf("synced %d clusters, %d targets, ttl=%s", clusters, targets, cacheTTL)}, nil
}

func warmMonitoringCache(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	policyConfig := taskSection(config, "policy")
	if !taskSectionBool(policyConfig, "warm_cluster_monitoring", true) &&
		!taskSectionBool(policyConfig, "warm_node_table_metrics", false) {
		return taskRunResult{Message: "cache warmup disabled by config"}, nil
	}
	sourceConfig := taskSection(config, "source")
	queryConfig := taskSection(config, "query")
	sinkConfig := taskSection(config, "sink")
	if err := api.SyncDataSourceConfigProjection(); err != nil {
		return taskRunResult{}, err
	}
	var dataSourceCount int64
	if err := database.DB.Model(&models.DataSource{}).Where("definition_source = ? AND type = ?", "config_file", "prometheus").Count(&dataSourceCount).Error; err != nil {
		return taskRunResult{}, err
	}
	if dataSourceCount == 0 {
		return taskRunResult{}, fmt.Errorf("no prometheus data sources configured for cache warmup")
	}
	var clusters []models.Cluster
	if keys := taskSectionStringSet(sourceConfig, "data_source_keys"); len(keys) > 0 {
		var dataSources []models.DataSource
		query := database.DB.Preload("Clusters").Where("definition_source = ? AND type = ?", "config_file", "prometheus").Where("definition_key IN ?", mapStringKeys(keys))
		if err := query.Find(&dataSources).Error; err != nil {
			return taskRunResult{}, err
		}
		if len(dataSources) == 0 {
			return taskRunResult{}, fmt.Errorf("no prometheus data sources matched for cache warmup")
		}
		seen := map[uint]struct{}{}
		for _, dataSource := range dataSources {
			for _, cluster := range dataSource.Clusters {
				if _, ok := seen[cluster.ID]; ok {
					continue
				}
				seen[cluster.ID] = struct{}{}
				clusters = append(clusters, cluster)
			}
		}
	} else {
		query := database.DB
		if codes := taskSectionStringSet(sourceConfig, "cluster_codes"); len(codes) > 0 {
			query = query.Where("code IN ?", mapStringKeys(codes))
		}
		if err := query.Find(&clusters).Error; err != nil {
			return taskRunResult{}, err
		}
	}
	if len(clusters) == 0 {
		return taskRunResult{}, fmt.Errorf("no prometheus data sources or clusters matched for cache warmup")
	}
	_ = queryConfig
	fallbackTTL := time.Duration(taskSectionInt(policyConfig, "fallback_cache_ttl_seconds", 120)) * time.Second
	if fallbackTTL < 30*time.Second {
		fallbackTTL = 30 * time.Second
	}
	var warmedClusterMonitoring int
	for _, cluster := range clusters {
		if taskSectionBool(policyConfig, "warm_cluster_monitoring", true) {
			response, ttl, err := api.BuildClusterMonitoringSummary(ctx, cluster)
			if err != nil {
				return taskRunResult{}, err
			}
			if !taskSectionBool(policyConfig, "use_template_cache_ttl", true) || ttl <= 0 {
				ttl = fallbackTTL
			}
			response.CacheKey = cache.ClusterMonitoringKey(cluster.ID)
			cachedAt := time.Now()
			response.CachedAt = &cachedAt
			_ = cache.SetJSON(ctx, cache.ClusterMonitoringKey(cluster.ID), response, ttl)
			warmedClusterMonitoring++
		}
	}
	_ = sinkConfig
	return taskRunResult{Message: fmt.Sprintf("warmed cluster_monitoring=%d, node_table_metrics=%t", warmedClusterMonitoring, taskSectionBool(policyConfig, "warm_node_table_metrics", false))}, nil
}

func samplePlatformVariables(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	policyConfig := taskSection(config, "policy")
	sourceConfig := taskSection(config, "source")
	queryConfig := taskSection(config, "query")
	sinkConfig := taskSection(config, "sink")
	if err := api.SyncDataSourceConfigProjection(); err != nil {
		return taskRunResult{}, err
	}
	var dataSourceCount int64
	if err := database.DB.Model(&models.DataSource{}).Where("definition_source = ? AND type = ?", "config_file", "prometheus").Count(&dataSourceCount).Error; err != nil {
		return taskRunResult{}, err
	}
	if dataSourceCount == 0 {
		return taskRunResult{}, fmt.Errorf("no prometheus data sources configured for platform variable sampling")
	}
	if err := api.SyncPlatformVariableConfigProjection(); err != nil {
		return taskRunResult{}, err
	}
	var variables []models.PlatformVariable
	query := database.DB.Model(&models.PlatformVariable{}).Where("platform_variables.definition_source = ? AND platform_variables.enabled = ?", "config_file", true).Order("platform_variables.priority ASC, platform_variables.id ASC")
	if keys := taskSectionStringSet(sourceConfig, "data_source_keys"); len(keys) > 0 {
		query = query.Joins("JOIN data_sources ON data_sources.id = platform_variables.data_source_id").
			Where("data_sources.definition_source = ? AND data_sources.definition_key IN ?", "config_file", mapStringKeys(keys))
	}
	if keys := taskSectionStringSet(queryConfig, "variable_keys"); len(keys) > 0 {
		query = query.Where("platform_variables.key IN ?", mapStringKeys(keys))
	}
	if err := query.Find(&variables).Error; err != nil {
		return taskRunResult{}, err
	}
	variables = filterPlatformVariablesForSampling(variables, queryConfig)
	if len(variables) == 0 {
		return taskRunResult{Message: "no enabled platform variables matched"}, nil
	}

	var clusters []models.Cluster
	clusterQuery := database.DB.Order("id ASC")
	if codes := taskSectionStringSet(sourceConfig, "cluster_codes"); len(codes) > 0 {
		clusterQuery = clusterQuery.Where("code IN ?", mapStringKeys(codes))
	}
	if err := clusterQuery.Find(&clusters).Error; err != nil {
		return taskRunResult{}, err
	}

	maxSamples := taskSectionInt(policyConfig, "max_samples_per_variable", 1000)
	if maxSamples <= 0 {
		maxSamples = 1000
	}
	if maxSamples > 5000 {
		maxSamples = 5000
	}
	respectRefresh := taskSectionBool(policyConfig, "respect_variable_refresh", true)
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
	if taskSectionBool(sinkConfig, "cleanup_expired_samples", taskSectionBool(policyConfig, "cleanup_expired_samples", true)) {
		batchSize := taskSectionInt(sinkConfig, "cleanup_batch_size", taskSectionInt(policyConfig, "cleanup_batch_size", 5000))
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
		if schedulerPlatformVariableSourceKind(variable) == "variable" {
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
			`SELECT variable_id, MAX(observed_at) AS observed_at
			FROM platform_variable_samples
			WHERE variable_id IN ?
			  AND observed_at >= ?
			GROUP BY variable_id`,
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
		if schedulerPlatformVariableSourceKind(variable) == "prometheus" && variable.DataSourceID != nil && !strings.Contains(fmt.Sprint(variable.Config["query"]), "$cluster") {
			result = append(result, variable)
		}
	}
	return result
}

func filterPlatformVariablesForSampling(variables []models.PlatformVariable, config models.JSONB) []models.PlatformVariable {
	sourceKinds := schedulerVariableKindFilter(taskSectionStringSet(config, "source_types"))
	parameterKinds := taskSectionStringSet(config, "parameter_kinds")
	runtimeTypes := taskSectionStringSet(config, "runtime_types")
	subjectTypes := taskSectionStringSet(config, "subject_types")
	availabilityContexts := taskSectionStringSet(config, "availability_contexts")
	if len(sourceKinds) == 0 && len(parameterKinds) == 0 && len(runtimeTypes) == 0 && len(subjectTypes) == 0 && len(availabilityContexts) == 0 {
		return variables
	}
	result := make([]models.PlatformVariable, 0, len(variables))
	for _, variable := range variables {
		if len(sourceKinds) > 0 {
			if _, ok := sourceKinds[schedulerPlatformVariableSourceKind(variable)]; !ok {
				continue
			}
		}
		if len(parameterKinds) > 0 {
			if _, ok := parameterKinds[strings.TrimSpace(configString(variable.Config, "parameter_kind", ""))]; !ok {
				continue
			}
		}
		if len(runtimeTypes) > 0 {
			if _, ok := runtimeTypes[strings.TrimSpace(configString(variable.Config, "runtime_type", ""))]; !ok {
				continue
			}
		}
		if len(subjectTypes) > 0 {
			subjectType := strings.TrimSpace(configString(variable.Config, "subject_type", ""))
			if subjectType == "" {
				subjectType = strings.TrimSpace(variable.ScopeType)
			}
			if _, ok := subjectTypes[subjectType]; !ok {
				continue
			}
		}
		if len(availabilityContexts) > 0 {
			if !schedulerPlatformVariableHasAvailabilityContext(variable, availabilityContexts) {
				continue
			}
		}
		result = append(result, variable)
	}
	return result
}

func schedulerVariableKindFilter(values map[string]struct{}) map[string]struct{} {
	result := map[string]struct{}{}
	for value := range values {
		switch strings.TrimSpace(value) {
		case "prometheus":
			result["prometheus"] = struct{}{}
		case "variable":
			result["variable"] = struct{}{}
		}
	}
	return result
}

func taskSection(config models.JSONB, key string) models.JSONB {
	section, ok := configMap(config, key)
	if !ok {
		return models.JSONB{}
	}
	return section
}

func taskSectionString(section models.JSONB, key string, fallback string) string {
	return configString(section, key, fallback)
}

func taskSectionInt(section models.JSONB, key string, fallback int) int {
	return configInt(section, key, fallback)
}

func taskSectionBool(section models.JSONB, key string, fallback bool) bool {
	return configBool(section, key, fallback)
}

func taskSectionUintSet(section models.JSONB, key string) map[uint]struct{} {
	return configUintSet(section, key)
}

func taskSectionStringSet(section models.JSONB, key string) map[string]struct{} {
	return configStringSet(section, key)
}

func schedulerPlatformVariableSourceKind(variable models.PlatformVariable) string {
	sourceKind := strings.TrimSpace(configString(variable.Config, "source_kind", ""))
	if sourceKind == "prometheus" || sourceKind == "variable" {
		return sourceKind
	}
	return variable.SourceType
}

func schedulerPlatformVariableHasAvailabilityContext(variable models.PlatformVariable, contexts map[string]struct{}) bool {
	availability, ok := configMap(variable.Config, "availability")
	if !ok {
		return false
	}
	items, ok := availability["contexts"].([]any)
	if !ok {
		return false
	}
	for _, item := range items {
		if _, ok := contexts[strings.TrimSpace(fmt.Sprint(item))]; ok {
			return true
		}
	}
	return false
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
	if err := api.SyncPlatformVariableConfigProjection(); err != nil {
		return ""
	}
	var variables []models.PlatformVariable
	err := database.DB.
		Where("definition_source = ? AND enabled = ?", "config_file", true).
		Where("config->>'parameter_kind' = ?", "discovery_rule").
		Where("config->>'runtime_type' = ?", "datasource").
		Where("config->>'source_kind' = ?", "prometheus").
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
