package api

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	maxJobArchivePageSize         = 500
	jobArchiveFineSampleRetention = 7 * 24 * time.Hour
)

func ListJobArchiveCurrent(c *gin.Context) {
	page, pageSize, offset := jobArchivePagination(c)
	scope, ok := resolveJobAccessScope(c, "job_read_archive_current")
	if !ok {
		return
	}

	query := database.DB.Model(&models.JobCurrent{}).Preload("Cluster")
	query = applyJobArchiveCommonFilters(query, c, scope)
	query = applyExactFilter(query, "state", c.Query("state"))
	if raw := strings.TrimSpace(c.Query("active")); raw != "" {
		query = query.Where("active = ?", raw == "true" || raw == "1")
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count job archive current: " + err.Error()})
		return
	}

	var items []models.JobCurrent
	query = applyJobArchiveSort(query, c, "last_seen_at DESC", jobArchiveCurrentSortFields())
	if err := query.Limit(pageSize).Offset(offset).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list job archive current: " + err.Error()})
		return
	}
	sanitizeJobArchiveCurrentReasons(items)
	enrichJobArchiveCurrentRecordTypes(items)

	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func ListJobArchiveHistory(c *gin.Context) {
	page, pageSize, offset := jobArchivePagination(c)
	scope, ok := resolveJobAccessScope(c, "job_read_archive_history")
	if !ok {
		return
	}

	query := database.DB.Model(&models.JobHistory{}).Preload("Cluster")
	query = applyJobArchiveCommonFilters(query, c, scope)
	query = applyJobArchiveTerminalHistoryFilter(query)
	query = applyExactFilter(query, "final_state", c.Query("final_state"))

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count job archive history: " + err.Error()})
		return
	}

	var items []models.JobHistory
	query = applyJobArchiveSort(query, c, "last_seen_at DESC", jobArchiveHistorySortFields())
	if err := query.Limit(pageSize).Offset(offset).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list job archive history: " + err.Error()})
		return
	}
	sanitizeJobArchiveHistoryReasons(items)
	normalizeJobArchiveHistoryHealth(items)
	enrichJobArchiveHistoryRecordTypes(items)

	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

// applyJobArchiveTerminalHistoryFilter keeps the history view strictly limited
// to completed job lifecycles.  JobCurrent is the source for queued and running
// jobs; this extra guard also hides any legacy rows written before that boundary
// was enforced at ingestion time.
func applyJobArchiveTerminalHistoryFilter(query *gorm.DB) *gorm.DB {
	return query.Where("UPPER(final_state) IN ?", terminalJobStates())
}

func ListJobArchiveEvents(c *gin.Context) {
	page, pageSize, offset := jobArchivePagination(c)
	scope, ok := resolveJobAccessScope(c, "job_read_archive_event")
	if !ok {
		return
	}

	query := database.DB.Model(&models.JobEvent{}).Preload("Cluster")
	query = applyJobArchiveEventFilters(query, c, scope)
	query = applyExactFilter(query, "event_type", c.Query("event_type"))
	query = applyExactFilter(query, "to_state", c.Query("to_state"))

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count job archive events: " + err.Error()})
		return
	}

	var items []models.JobEvent
	query = applyJobArchiveSort(query, c, "observed_at DESC", jobArchiveEventSortFields())
	if err := query.Limit(pageSize).Offset(offset).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list job archive events: " + err.Error()})
		return
	}
	sanitizeJobArchiveEventReasons(items)

	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func ListJobArchiveSamples(c *gin.Context) {
	scope, ok := resolveJobAccessScope(c, "job_read_archive_sample")
	if !ok {
		return
	}
	limit := queryInt(c, "limit", 2000)
	if limit < 1 {
		limit = 2000
	}
	if limit > 10000 {
		limit = 10000
	}
	stepSeconds := jobArchiveSampleStepSeconds(c.Query("step"))
	rawCutoff := time.Now().Add(-jobArchiveFineSampleRetention)
	query := database.DB.Model(&models.JobHistorySample{}).Where(`job_history_samples.observed_at >= ? OR NOT EXISTS (
		SELECT 1 FROM job_resource_hourly_rollups rollup
		WHERE rollup.cluster_id = job_history_samples.cluster_id
		  AND rollup.job_id = job_history_samples.job_id
		  AND rollup.window_start = date_trunc('hour', job_history_samples.observed_at)
	)`, rawCutoff)
	query = applyJobArchiveCommonFilters(query, c, scope)
	query = applyJobArchiveTimeRange(query, c, "observed_at")
	query = applyJobArchiveTerminalSampleBoundary(query, c, scope, "observed_at")
	if stepSeconds > 0 {
		stepText := strconv.Itoa(stepSeconds)
		bucketExpr := "FLOOR(EXTRACT(EPOCH FROM observed_at) / " + stepText + ")"
		query = query.Select(`DISTINCT ON (cluster_id, job_id, ` + bucketExpr + `) *`).
			Order("cluster_id ASC, job_id ASC, " + bucketExpr + " ASC, observed_at DESC, id DESC")
	} else {
		query = query.Order("observed_at ASC")
	}

	var items []models.JobHistorySample
	if err := query.Limit(limit + 1).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list job archive samples: " + err.Error()})
		return
	}
	rawCount := len(items)
	rollupQuery := database.DB.Model(&models.JobResourceHourlyRollup{}).Where("window_start < ?", rawCutoff)
	rollupQuery = applyJobArchiveCommonFilters(rollupQuery, c, scope)
	rollupQuery = applyJobArchiveTimeRange(rollupQuery, c, "window_start")
	rollupQuery = applyJobArchiveTerminalSampleBoundary(rollupQuery, c, scope, "window_start")
	var rollups []models.JobResourceHourlyRollup
	if err := rollupQuery.Order("window_start ASC").Limit(limit + 1).Find(&rollups).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list job archive hourly samples: " + err.Error()})
		return
	}
	for _, rollup := range rollups {
		items = append(items, jobResourceRollupAsSample(rollup))
	}
	sortJobArchiveSamplesByObservedAt(items)
	truncated := len(items) > limit
	if truncated {
		items = items[len(items)-limit:]
	}
	enrichJobArchiveSampleGPUUsage(items)
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items), "limit": limit, "truncated": truncated, "step_seconds": stepSeconds, "resolutions": jobArchiveSampleResolutions(len(rollups), rawCount)})
}

func ListJobArchiveNodeSamples(c *gin.Context) {
	scope, ok := resolveJobAccessScope(c, "job_read_archive_node_sample")
	if !ok {
		return
	}
	rawCutoff := time.Now().Add(-jobArchiveFineSampleRetention)
	query := database.DB.Model(&models.JobNodeHistorySample{}).Where(`job_node_history_samples.observed_at >= ? OR NOT EXISTS (
		SELECT 1 FROM job_node_resource_hourly_rollups rollup
		WHERE rollup.cluster_id = job_node_history_samples.cluster_id
		  AND rollup.job_id = job_node_history_samples.job_id
		  AND rollup.node = job_node_history_samples.node
		  AND rollup.window_start = date_trunc('hour', job_node_history_samples.observed_at)
	)`, rawCutoff)
	query = applyJobArchiveCommonFilters(query, c, scope)
	query = applyLikeFilter(query, "node", c.Query("node"))
	query = applyJobArchiveTimeRange(query, c, "observed_at")

	limit := queryInt(c, "limit", 5000)
	if limit < 1 {
		limit = 5000
	}
	if limit > 20000 {
		limit = 20000
	}

	var items []models.JobNodeHistorySample
	if err := query.Order("observed_at ASC, node ASC").Limit(limit + 1).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list job archive node samples: " + err.Error()})
		return
	}
	rawCount := len(items)
	rollupQuery := database.DB.Model(&models.JobNodeResourceHourlyRollup{}).Where("window_start < ?", rawCutoff)
	rollupQuery = applyJobArchiveCommonFilters(rollupQuery, c, scope)
	rollupQuery = applyLikeFilter(rollupQuery, "node", c.Query("node"))
	rollupQuery = applyJobArchiveTimeRange(rollupQuery, c, "window_start")
	var rollups []models.JobNodeResourceHourlyRollup
	if err := rollupQuery.Order("window_start ASC, node ASC").Limit(limit + 1).Find(&rollups).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list job archive hourly node samples: " + err.Error()})
		return
	}
	for _, rollup := range rollups {
		items = append(items, jobNodeResourceRollupAsSample(rollup))
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].ObservedAt.Equal(items[j].ObservedAt) {
			return items[i].Node < items[j].Node
		}
		return items[i].ObservedAt.Before(items[j].ObservedAt)
	})
	truncated := len(items) > limit
	if truncated {
		items = items[len(items)-limit:]
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items), "limit": limit, "truncated": truncated, "resolutions": jobArchiveSampleResolutions(len(rollups), rawCount)})
}

type JobArchiveNodeUtilizationResponse struct {
	ClusterID uint                              `json:"cluster_id"`
	JobID     string                            `json:"job_id"`
	Nodes     []string                          `json:"nodes"`
	From      string                            `json:"from"`
	To        string                            `json:"to"`
	Step      string                            `json:"step"`
	Metrics   []JobArchiveNodeUtilizationMetric `json:"metrics"`
	Message   string                            `json:"message"`
	Truncated bool                              `json:"truncated"`
}

type JobArchiveNodeUtilizationMetric struct {
	Key           string                  `json:"key"`
	Title         string                  `json:"title"`
	Unit          string                  `json:"unit"`
	RenderedQuery string                  `json:"rendered_query"`
	Status        string                  `json:"status"`
	Message       string                  `json:"message,omitempty"`
	Series        []MonitoringRangeSeries `json:"series"`
}

func GetJobArchiveNodeUtilization(c *gin.Context) {
	clusterID := queryInt(c, "cluster_id", 0)
	jobID := strings.TrimSpace(c.Query("job_id"))
	if clusterID <= 0 || jobID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster_id and job_id are required"})
		return
	}
	scope, ok := resolveJobAccessScope(c, "job_read_archive_node_utilization")
	if !ok {
		return
	}
	if !requireJobOwnershipForScope(c, scope, uint(clusterID), jobID) {
		return
	}

	var cluster models.Cluster
	if err := database.DB.First(&cluster, clusterID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	from, fromOK := parseArchiveTime(c.Query("from"))
	to, toOK := parseArchiveTime(c.Query("to"))
	if !toOK {
		to = time.Now()
	}
	if !fromOK {
		from = to.Add(-time.Hour)
	}
	step := strings.TrimSpace(c.Query("step"))
	if step == "" {
		step = archiveNodeUtilizationStep(from, to)
	}

	nodes := jobArchiveNodesInRange(uint(clusterID), jobID, from, to)
	nodes = uniqueJobNodeStringsByRelation(nodes, defaultJobMonitoringNodeRelationConfig())
	response := JobArchiveNodeUtilizationResponse{
		ClusterID: uint(clusterID),
		JobID:     jobID,
		Nodes:     nodes,
		From:      from.Format(time.RFC3339),
		To:        to.Format(time.RFC3339),
		Step:      step,
		Metrics:   []JobArchiveNodeUtilizationMetric{},
	}
	if len(nodes) == 0 {
		response.Message = "no job nodes found in current range"
		c.JSON(http.StatusOK, response)
		return
	}

	samples, truncated, err := loadJobArchiveNodeSamplesForJob(uint(clusterID), jobID, from, to, 20000)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load archived node utilization failed"})
		return
	}
	response.Metrics = archivedJobNodeUtilizationMetrics(samples)
	response.Truncated = truncated
	response.Message = "数据来自作业节点历史采样；较早区间使用小时汇总"
	if truncated {
		response.Message += "；所选范围数据量超过上限，当前仅展示最近部分"
	}
	c.JSON(http.StatusOK, response)
}

func archivedJobNodeUtilizationMetrics(samples []models.JobNodeHistorySample) []JobArchiveNodeUtilizationMetric {
	definitions := []struct {
		key   string
		title string
		unit  string
		value func(models.JobNodeHistorySample) float64
	}{
		{key: "job_node_cpu", title: "作业 CPU", unit: "cores", value: func(row models.JobNodeHistorySample) float64 { return row.CPU }},
		{key: "job_node_memory", title: "作业内存", unit: "B", value: func(row models.JobNodeHistorySample) float64 { return row.Memory }},
		{key: "job_node_gpu_memory", title: "作业 GPU 显存", unit: "B", value: func(row models.JobNodeHistorySample) float64 { return row.GPUMemory }},
		{key: "job_node_gpu_processes", title: "作业 GPU 进程", unit: "count", value: func(row models.JobNodeHistorySample) float64 { return row.GPUProcesses }},
	}
	metrics := make([]JobArchiveNodeUtilizationMetric, 0, len(definitions))
	for _, definition := range definitions {
		seriesByNode := map[string]*MonitoringRangeSeries{}
		for _, sample := range samples {
			series := seriesByNode[sample.Node]
			if series == nil {
				series = &MonitoringRangeSeries{Metric: map[string]string{"node": sample.Node}, Points: []MonitoringRangePoint{}}
				seriesByNode[sample.Node] = series
			}
			series.Points = append(series.Points, MonitoringRangePoint{Timestamp: sample.ObservedAt, Value: definition.value(sample)})
		}
		nodeNames := make([]string, 0, len(seriesByNode))
		for node := range seriesByNode {
			nodeNames = append(nodeNames, node)
		}
		sort.Strings(nodeNames)
		series := make([]MonitoringRangeSeries, 0, len(nodeNames))
		for _, node := range nodeNames {
			series = append(series, *seriesByNode[node])
		}
		status := "normal"
		message := ""
		if len(series) == 0 {
			status = "no_data"
			message = "暂无作业节点历史采样"
		}
		metrics = append(metrics, JobArchiveNodeUtilizationMetric{Key: definition.key, Title: definition.title, Unit: definition.unit, RenderedQuery: "database:job_node_history_samples." + definition.key, Status: status, Message: message, Series: series})
	}
	return metrics
}

func jobArchivePagination(c *gin.Context) (int, int, int) {
	page := queryInt(c, "page", 1)
	if page < 1 {
		page = 1
	}
	pageSize := queryInt(c, "page_size", 50)
	if pageSize < 1 {
		pageSize = 50
	}
	if pageSize > maxJobArchivePageSize {
		pageSize = maxJobArchivePageSize
	}
	return page, pageSize, (page - 1) * pageSize
}

func applyJobArchiveCommonFilters(query *gorm.DB, c *gin.Context, scope jobAccessScope) *gorm.DB {
	if clusterID := queryInt(c, "cluster_id", 0); clusterID > 0 {
		query = query.Where("cluster_id = ?", clusterID)
	}
	query = applyJobIDFilter(query, "job_id", c.Query("job_id"))
	if username, exact := jobArchiveUserFilter(c, scope); username != "" {
		if exact {
			query = query.Where("\"user\" = ?", username)
		} else {
			query = applyLikeFilter(query, "\"user\"", username)
		}
	}
	query = applyLikeFilter(query, "partition", c.Query("partition"))
	return query
}

func applyJobArchiveEventFilters(query *gorm.DB, c *gin.Context, scope jobAccessScope) *gorm.DB {
	if clusterID := queryInt(c, "cluster_id", 0); clusterID > 0 {
		query = query.Where("job_events.cluster_id = ?", clusterID)
	}
	query = applyJobIDFilter(query, "job_events.job_id", c.Query("job_id"))
	username, _ := jobArchiveUserFilter(c, scope)
	if username != "" {
		query = query.Where(`(EXISTS (
			SELECT 1 FROM job_currents
			WHERE job_currents.cluster_id = job_events.cluster_id
			  AND job_currents.job_id = job_events.job_id
			  AND job_currents."user" = ?
		) OR EXISTS (
			SELECT 1 FROM job_histories
			WHERE job_histories.cluster_id = job_events.cluster_id
			  AND job_histories.job_id = job_events.job_id
			  AND job_histories."user" = ?
		) OR EXISTS (
			SELECT 1 FROM job_history_samples
			WHERE job_history_samples.cluster_id = job_events.cluster_id
			  AND job_history_samples.job_id = job_events.job_id
			  AND job_history_samples."user" = ?
		) OR EXISTS (
			SELECT 1 FROM job_node_history_samples
			WHERE job_node_history_samples.cluster_id = job_events.cluster_id
			  AND job_node_history_samples.job_id = job_events.job_id
			  AND job_node_history_samples."user" = ?
		))`, username, username, username, username)
	}
	return query
}

func jobArchiveUserFilter(c *gin.Context, scope jobAccessScope) (string, bool) {
	if scope.SelfOnly {
		return strings.TrimSpace(scope.Username), true
	}
	return strings.TrimSpace(c.Query("user")), false
}

func normalizeJobArchiveHistoryHealth(items []models.JobHistory) {
	for i := range items {
		items[i].Health = normalizeTerminalJobHealth(items[i].FinalState, items[i].Health)
		items[i].Values = syncJobHistoryHealthValues(items[i].Values, items[i].Health)
	}
}

func applyJobArchiveSort(query *gorm.DB, c *gin.Context, defaultOrder string, fields map[string]string) *gorm.DB {
	sortBy := strings.TrimSpace(c.Query("sort_by"))
	column := fields[sortBy]
	if column == "" {
		return query.Order(defaultOrder)
	}
	direction := "DESC"
	switch strings.ToLower(strings.TrimSpace(c.Query("sort_order"))) {
	case "asc", "ascending":
		direction = "ASC"
	case "desc", "descending":
		direction = "DESC"
	}
	return query.Order(column + " " + direction).Order("id DESC")
}

func jobArchiveCurrentSortFields() map[string]string {
	return map[string]string{
		"job_id":            "job_id",
		"user":              "\"user\"",
		"job_name":          "job_name",
		"partition":         "partition",
		"state":             "state",
		"health":            "health",
		"reason":            "reason",
		"submit_time":       "submit_time",
		"start_time":        "start_time",
		"first_observed_at": "first_observed_at",
		"last_observed_at":  "last_observed_at",
		"last_seen_at":      "last_seen_at",
		"active":            "active",
	}
}

func jobArchiveHistorySortFields() map[string]string {
	return map[string]string{
		"job_id":            "job_id",
		"user":              "\"user\"",
		"job_name":          "job_name",
		"partition":         "partition",
		"final_state":       "final_state",
		"health":            "health",
		"reason":            "reason",
		"submit_time":       "submit_time",
		"start_time":        "start_time",
		"end_observed_at":   "end_observed_at",
		"first_observed_at": "first_observed_at",
		"last_seen_at":      "last_seen_at",
	}
}

func jobArchiveEventSortFields() map[string]string {
	return map[string]string{
		"observed_at": "observed_at",
		"job_id":      "job_id",
		"event_type":  "event_type",
		"from_state":  "from_state",
		"to_state":    "to_state",
		"health":      "health",
		"reason":      "reason",
		"message":     "message",
	}
}

func jobArchiveNodesInRange(clusterID uint, jobID string, from time.Time, to time.Time) []string {
	var rows []models.JobNodeHistorySample
	if err := database.DB.
		Where("cluster_id = ? AND job_id = ? AND observed_at >= ? AND observed_at <= ?", clusterID, jobID, from, to).
		Order("observed_at ASC").
		Find(&rows).Error; err != nil {
		return nil
	}
	nodes := make([]string, 0, len(rows))
	for _, row := range rows {
		nodes = append(nodes, row.Node)
	}
	var rollups []models.JobNodeResourceHourlyRollup
	if err := database.DB.
		Where("cluster_id = ? AND job_id = ? AND window_start >= ? AND window_start <= ?", clusterID, jobID, from, to).
		Order("window_start ASC").
		Find(&rollups).Error; err == nil {
		for _, row := range rollups {
			nodes = append(nodes, row.Node)
		}
	}
	return uniqueJobNodeStrings(nodes)
}

func loadJobArchiveNodeSamplesForJob(clusterID uint, jobID string, from time.Time, to time.Time, limit int) ([]models.JobNodeHistorySample, bool, error) {
	if limit <= 0 {
		limit = 20000
	}
	rawCutoff := time.Now().Add(-jobArchiveFineSampleRetention)
	var items []models.JobNodeHistorySample
	err := database.DB.Where(`cluster_id = ? AND job_id = ? AND observed_at >= ? AND observed_at <= ? AND (
		observed_at >= ? OR NOT EXISTS (
			SELECT 1 FROM job_node_resource_hourly_rollups rollup
			WHERE rollup.cluster_id = job_node_history_samples.cluster_id
			  AND rollup.job_id = job_node_history_samples.job_id
			  AND rollup.node = job_node_history_samples.node
			  AND rollup.window_start = date_trunc('hour', job_node_history_samples.observed_at)
		)
	)`, clusterID, jobID, from, to, rawCutoff).Order("observed_at ASC, node ASC").Limit(limit + 1).Find(&items).Error
	if err != nil {
		return nil, false, err
	}
	var rollups []models.JobNodeResourceHourlyRollup
	if err := database.DB.Where("cluster_id = ? AND job_id = ? AND window_start >= ? AND window_start <= ? AND window_start < ?", clusterID, jobID, from, to, rawCutoff).
		Order("window_start ASC, node ASC").Limit(limit + 1).Find(&rollups).Error; err != nil {
		return nil, false, err
	}
	for _, rollup := range rollups {
		items = append(items, jobNodeResourceRollupAsSample(rollup))
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].ObservedAt.Equal(items[j].ObservedAt) {
			return items[i].Node < items[j].Node
		}
		return items[i].ObservedAt.Before(items[j].ObservedAt)
	})
	truncated := len(items) > limit
	if truncated {
		items = items[len(items)-limit:]
	}
	return items, truncated, nil
}

func jobResourceRollupAsSample(row models.JobResourceHourlyRollup) models.JobHistorySample {
	return models.JobHistorySample{
		ID: row.ID, ClusterID: row.ClusterID, JobID: row.JobID, User: row.User, JobName: row.JobName,
		State: row.State, Reason: row.Reason, Partition: row.Partition, Health: row.Health,
		HealthMessage: row.HealthMessage, CPU: row.CPU, AllocatedCPU: row.AllocatedCPU,
		Memory: row.Memory, AllocatedMemory: row.AllocatedMemory, ReadBPS: row.ReadBPS,
		WriteBPS: row.WriteBPS, Processes: row.Processes, AllocatedGPU: row.AllocatedGPU,
		GPUMemory: row.GPUMemory, GPUProcesses: row.GPUProcesses, GPUUsagePercent: row.GPUUsagePercent,
		ElapsedSeconds: row.ElapsedSeconds, QueueSeconds: row.QueueSeconds, Labels: row.Labels,
		Values: withJobArchiveRollupMetadata(row.Values, row.SampleCount), ObservedAt: row.WindowStart,
		CreatedAt: row.CreatedAt,
	}
}

func jobNodeResourceRollupAsSample(row models.JobNodeResourceHourlyRollup) models.JobNodeHistorySample {
	return models.JobNodeHistorySample{
		ID: row.ID, ClusterID: row.ClusterID, JobID: row.JobID, Node: row.Node, User: row.User,
		Partition: row.Partition, State: row.State, AllocatedCPU: row.AllocatedCPU,
		AllocatedMemory: row.AllocatedMemory, AllocatedGPU: row.AllocatedGPU, CPU: row.CPU,
		Memory: row.Memory, GPUMemory: row.GPUMemory, GPUProcesses: row.GPUProcesses,
		GRES: row.GRES, Estimated: row.Estimated, MatchedAsset: row.MatchedAsset, Labels: row.Labels,
		Values: withJobArchiveRollupMetadata(row.Values, row.SampleCount), ObservedAt: row.WindowStart,
		CreatedAt: row.CreatedAt,
	}
}

func withJobArchiveRollupMetadata(values models.JSONB, sampleCount int) models.JSONB {
	result := make(models.JSONB, len(values)+2)
	for key, value := range values {
		result[key] = value
	}
	result["rollup.resolution"] = "1h"
	result["rollup.sample_count"] = sampleCount
	return result
}

func jobArchiveSampleResolutions(rollupCount int, rawCount int) []string {
	result := make([]string, 0, 2)
	if rollupCount > 0 {
		result = append(result, "1h")
	}
	if rawCount > 0 {
		result = append(result, "raw")
	}
	return result
}

func archiveNodeUtilizationQuery(query JobMonitoringNodeDetailQuery) bool {
	key := strings.TrimSpace(query.Key)
	if key == "" || strings.TrimSpace(query.Query) == "" {
		return false
	}
	if strings.HasPrefix(key, "job_node_") {
		return false
	}
	return strings.HasPrefix(key, "node_")
}

func archiveNodeUtilizationStep(from time.Time, to time.Time) string {
	duration := to.Sub(from)
	switch {
	case duration <= 2*time.Hour:
		return "1m"
	case duration <= 12*time.Hour:
		return "5m"
	case duration <= 48*time.Hour:
		return "15m"
	default:
		return "1h"
	}
}

func applyJobArchiveTimeRange(query *gorm.DB, c *gin.Context, field string) *gorm.DB {
	if from, ok := parseArchiveTime(c.Query("from")); ok {
		query = query.Where(field+" >= ?", from)
	}
	if to, ok := parseArchiveTime(c.Query("to")); ok {
		query = query.Where(field+" <= ?", to)
	}
	return query
}

func applyJobArchiveTerminalSampleBoundary(query *gorm.DB, c *gin.Context, scope jobAccessScope, field string) *gorm.DB {
	clusterID := queryInt(c, "cluster_id", 0)
	jobID := strings.TrimSpace(c.Query("job_id"))
	if clusterID <= 0 || jobID == "" || strings.ContainsAny(jobID, "%*?") {
		return query
	}
	historyQuery := database.DB.Model(&models.JobHistory{}).
		Where("cluster_id = ? AND job_id = ?", clusterID, jobID)
	if scope.SelfOnly {
		historyQuery = historyQuery.Where("\"user\" = ?", scope.Username)
	}
	var history models.JobHistory
	if err := historyQuery.Limit(1).Find(&history).Error; err != nil || history.ID == 0 || history.EndObservedAt.IsZero() {
		return query
	}
	return query.Where(field+" <= ?", history.EndObservedAt)
}

func parseArchiveTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, true
	}
	if parsed, err := time.Parse("2006-01-02 15:04:05", value); err == nil {
		return parsed, true
	}
	if parsed, err := time.Parse("2006-01-02", value); err == nil {
		return parsed, true
	}
	return time.Time{}, false
}

func jobArchiveSampleStepSeconds(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return 0
	}
	if duration < time.Minute {
		duration = time.Minute
	}
	if duration > 24*time.Hour {
		duration = 24 * time.Hour
	}
	return int(duration.Seconds())
}

func sortJobArchiveSamplesByObservedAt(items []models.JobHistorySample) {
	sort.SliceStable(items, func(i, j int) bool {
		left := items[i].ObservedAt
		right := items[j].ObservedAt
		if left.Equal(right) {
			return items[i].ID < items[j].ID
		}
		return left.Before(right)
	})
}

func enrichJobArchiveSampleGPUUsage(items []models.JobHistorySample) {
	for index := range items {
		if items[index].GPUUsagePercent != nil {
			continue
		}
		if value, ok := jsonFloatFromArchiveValues(items[index].Values, "job.gpu_usage_percent", "gpu_usage_percent"); ok {
			items[index].GPUUsagePercent = &value
		}
	}
}

func jsonFloatFromArchiveValues(values models.JSONB, keys ...string) (float64, bool) {
	for _, key := range keys {
		raw, ok := values[key]
		if !ok {
			continue
		}
		switch value := raw.(type) {
		case float64:
			return value, true
		case int:
			return float64(value), true
		case int64:
			return float64(value), true
		case string:
			parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err == nil {
				return parsed, true
			}
		}
	}
	return 0, false
}

func applyExactFilter(query *gorm.DB, field string, value string) *gorm.DB {
	value = strings.TrimSpace(value)
	if value == "" {
		return query
	}
	return query.Where(field+" = ?", value)
}

func applyJobIDFilter(query *gorm.DB, field string, value string) *gorm.DB {
	value = strings.TrimSpace(value)
	if value == "" {
		return query
	}
	if strings.ContainsAny(value, "%*?") {
		value = strings.ReplaceAll(value, "*", "%")
		value = strings.ReplaceAll(value, "?", "_")
		return query.Where(field+" ILIKE ?", value)
	}
	return applyExactFilter(query, field, value)
}

func applyLikeFilter(query *gorm.DB, field string, value string) *gorm.DB {
	value = strings.TrimSpace(value)
	if value == "" {
		return query
	}
	return query.Where(field+" ILIKE ?", "%"+value+"%")
}
