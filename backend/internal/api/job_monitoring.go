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

type JobMonitoringSummary struct {
	RunningJobs    int     `json:"running_jobs"`
	ActiveUsers    int     `json:"active_users"`
	TotalCPU       float64 `json:"total_cpu"`
	TotalMemory    float64 `json:"total_memory"`
	TotalReadBPS   float64 `json:"total_read_bps"`
	TotalWriteBPS  float64 `json:"total_write_bps"`
	TotalProcesses float64 `json:"total_processes"`
}

type JobMonitoringItem struct {
	JobID      string     `json:"job_id"`
	User       string     `json:"user"`
	Nodes      []string   `json:"nodes"`
	Roles      []string   `json:"roles"`
	CPU        float64    `json:"cpu"`
	Memory     float64    `json:"memory"`
	ReadBPS    float64    `json:"read_bps"`
	WriteBPS   float64    `json:"write_bps"`
	Processes  float64    `json:"processes"`
	ObservedAt *time.Time `json:"observed_at"`
}

type JobMonitoringResponse struct {
	ClusterID  uint                 `json:"cluster_id"`
	Source     string               `json:"source"`
	CacheKey   string               `json:"cache_key"`
	CacheHit   bool                 `json:"cache_hit"`
	ObservedAt *time.Time           `json:"observed_at"`
	RateWindow string               `json:"rate_window"`
	Summary    JobMonitoringSummary `json:"summary"`
	Items      []JobMonitoringItem  `json:"items"`
	TopCPU     []JobMonitoringItem  `json:"top_cpu"`
	TopMemory  []JobMonitoringItem  `json:"top_memory"`
	TopIO      []JobMonitoringItem  `json:"top_io"`
	Message    string               `json:"message"`
}

type jobMetricConfig struct {
	JobIDLabel string
	UserLabel  string
	NodeLabel  string
	RoleLabel  string
	RateWindow string
	CacheTTL   time.Duration
}

type jobAggregation struct {
	item    JobMonitoringItem
	nodes   map[string]struct{}
	roles   map[string]struct{}
	touched bool
}

func GetJobMonitoring(c *gin.Context) {
	cluster, dataSource, config, ok, err := jobMonitoringDataSource(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster monitoring data source not found"})
		return
	}
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}

	jobConfig := parseJobMetricConfig(config)
	user := strings.TrimSpace(c.Query("user"))
	node := strings.TrimSpace(c.Query("node"))
	sortBy := strings.TrimSpace(c.Query("sort"))
	if sortBy == "" {
		sortBy = "cpu"
	}
	limit := queryInt(c, "limit", 50)
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}

	cacheKey := jobMonitoringCacheKey(cluster.ID, user, node, sortBy, limit, jobConfig.RateWindow)
	var cached JobMonitoringResponse
	if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load job monitoring cache failed"})
		return
	} else if ok {
		cached.CacheKey = cacheKey
		cached.CacheHit = true
		c.JSON(http.StatusOK, cached)
		return
	}

	response := JobMonitoringResponse{
		ClusterID:  cluster.ID,
		Source:     dataSource.Name,
		CacheKey:   cacheKey,
		RateWindow: jobConfig.RateWindow,
		Items:      []JobMonitoringItem{},
		TopCPU:     []JobMonitoringItem{},
		TopMemory:  []JobMonitoringItem{},
		TopIO:      []JobMonitoringItem{},
	}
	if err := fillJobMonitoringResponse(c, dataSource, cluster, jobConfig, user, node, sortBy, limit, &response); err != nil {
		response.Message = err.Error()
		c.JSON(http.StatusOK, response)
		return
	}
	if len(response.Items) == 0 {
		response.Message = "no hpc_job_* metrics found for current filters"
	}

	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, jobConfig.CacheTTL); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache job monitoring failed"})
		return
	}
	response.CacheHit = false
	c.JSON(http.StatusOK, response)
}

func fillJobMonitoringResponse(c *gin.Context, dataSource models.DataSource, cluster models.Cluster, config jobMetricConfig, user string, node string, sortBy string, limit int, response *JobMonitoringResponse) error {
	selector := jobMetricSelector(cluster.Code, config, user, node)
	groups := map[string]*jobAggregation{}

	queries := []struct {
		kind  string
		query string
	}{
		{"cpu", fmt.Sprintf("sum by (%s,%s) (rate(hpc_job_cpu_seconds_total{%s}[%s]))", config.JobIDLabel, config.UserLabel, selector, config.RateWindow)},
		{"memory", fmt.Sprintf("sum by (%s,%s) (hpc_job_memory_rss_bytes{%s})", config.JobIDLabel, config.UserLabel, selector)},
		{"read", fmt.Sprintf("sum by (%s,%s) (rate(hpc_job_io_read_bytes_total{%s}[%s]))", config.JobIDLabel, config.UserLabel, selector, config.RateWindow)},
		{"write", fmt.Sprintf("sum by (%s,%s) (rate(hpc_job_io_write_bytes_total{%s}[%s]))", config.JobIDLabel, config.UserLabel, selector, config.RateWindow)},
		{"processes", fmt.Sprintf("sum by (%s,%s) (hpc_job_processes{%s})", config.JobIDLabel, config.UserLabel, selector)},
		{"nodes", fmt.Sprintf("max by (%s,%s,%s,%s) (hpc_job_processes{%s})", config.JobIDLabel, config.UserLabel, config.NodeLabel, config.RoleLabel, selector)},
	}

	for _, item := range queries {
		result, err := queryPrometheus(c.Request.Context(), dataSource, item.query)
		if err != nil {
			return err
		}
		for _, sample := range result.Data.Result {
			applyJobMetricSample(groups, config, item.kind, sample)
			if observedAt := prometheusSampleTimestamp(sample); observedAt != nil {
				if response.ObservedAt == nil || observedAt.After(*response.ObservedAt) {
					response.ObservedAt = observedAt
				}
			}
		}
	}

	items := make([]JobMonitoringItem, 0, len(groups))
	users := map[string]struct{}{}
	for _, group := range groups {
		if group.item.JobID == "" || !group.touched {
			continue
		}
		if group.item.Processes <= 0 && len(group.nodes) == 0 {
			continue
		}
		group.item.Nodes = sortedSet(group.nodes)
		group.item.Roles = sortedSet(group.roles)
		items = append(items, group.item)
		if group.item.User != "" {
			users[group.item.User] = struct{}{}
		}
		response.Summary.TotalCPU += group.item.CPU
		response.Summary.TotalMemory += group.item.Memory
		response.Summary.TotalReadBPS += group.item.ReadBPS
		response.Summary.TotalWriteBPS += group.item.WriteBPS
		response.Summary.TotalProcesses += group.item.Processes
	}
	response.Summary.RunningJobs = len(items)
	response.Summary.ActiveUsers = len(users)
	response.TopCPU = topJobs(items, "cpu", 5)
	response.TopMemory = topJobs(items, "memory", 5)
	response.TopIO = topJobs(items, "io", 5)
	response.Items = topJobs(items, sortBy, limit)
	return nil
}

func applyJobMetricSample(groups map[string]*jobAggregation, config jobMetricConfig, kind string, sample PrometheusQueryResult) {
	jobID := strings.TrimSpace(sample.Metric[config.JobIDLabel])
	user := strings.TrimSpace(sample.Metric[config.UserLabel])
	if jobID == "" {
		return
	}
	key := jobID + "\x00" + user
	group := groups[key]
	if group == nil {
		group = &jobAggregation{
			item: JobMonitoringItem{
				JobID: jobID,
				User:  user,
			},
			nodes: map[string]struct{}{},
			roles: map[string]struct{}{},
		}
		groups[key] = group
	}

	value := prometheusSampleValue(sample)
	switch kind {
	case "cpu":
		group.item.CPU = value
		group.touched = true
	case "memory":
		group.item.Memory = value
		group.touched = true
	case "read":
		group.item.ReadBPS = value
		group.touched = true
	case "write":
		group.item.WriteBPS = value
		group.touched = true
	case "processes":
		group.item.Processes = value
		group.touched = true
	case "nodes":
		if node := strings.TrimSpace(sample.Metric[config.NodeLabel]); node != "" {
			group.nodes[node] = struct{}{}
		}
		if role := strings.TrimSpace(sample.Metric[config.RoleLabel]); role != "" {
			group.roles[role] = struct{}{}
		}
		if observedAt := prometheusSampleTimestamp(sample); observedAt != nil {
			if group.item.ObservedAt == nil || observedAt.After(*group.item.ObservedAt) {
				group.item.ObservedAt = observedAt
			}
		}
	}
}

func jobMonitoringDataSource(c *gin.Context) (models.Cluster, models.DataSource, models.JSONB, bool, error) {
	rawClusterID := strings.TrimSpace(c.Query("cluster_id"))
	if rawClusterID == "" {
		return models.Cluster{}, models.DataSource{}, models.JSONB{}, false, errInvalidQuery("cluster_id is required")
	}
	id, err := strconv.ParseUint(rawClusterID, 10, 64)
	if err != nil || id == 0 {
		return models.Cluster{}, models.DataSource{}, models.JSONB{}, false, errInvalidQuery("invalid cluster_id")
	}
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", uint(id)).First(&cluster).Error; err != nil {
		return models.Cluster{}, models.DataSource{}, models.JSONB{}, false, errInvalidQuery("cluster not found")
	}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	return cluster, dataSource, config, ok, err
}

func parseJobMetricConfig(config models.JSONB) jobMetricConfig {
	jobConfig := configObjectFromJSONB(config, "job_monitoring")
	rateWindow := configString(jobConfig, "rate_window", "5m")
	if _, err := time.ParseDuration(rateWindow); err != nil {
		rateWindow = "1m"
	}
	ttlSeconds := configInt(jobConfig, "cache_ttl_seconds", 30)
	if ttlSeconds < 10 {
		ttlSeconds = 10
	}
	return jobMetricConfig{
		JobIDLabel: configString(jobConfig, "job_id_label", "jobid"),
		UserLabel:  configString(jobConfig, "user_label", "user"),
		NodeLabel:  configString(jobConfig, "node_label", "node"),
		RoleLabel:  configString(jobConfig, "role_label", "role"),
		RateWindow: rateWindow,
		CacheTTL:   time.Duration(ttlSeconds) * time.Second,
	}
}

func jobMetricSelector(clusterCode string, config jobMetricConfig, user string, node string) string {
	matchers := []string{`cluster="` + escapePrometheusLabelValue(clusterCode) + `"`}
	if user != "" {
		matchers = append(matchers, config.UserLabel+`="`+escapePrometheusLabelValue(user)+`"`)
	}
	if node != "" {
		matchers = append(matchers, config.NodeLabel+`="`+escapePrometheusLabelValue(node)+`"`)
	}
	return strings.Join(matchers, ",")
}

func escapePrometheusLabelValue(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	return value
}

func jobMonitoringCacheKey(clusterID uint, user string, node string, sortBy string, limit int, rateWindow string) string {
	parts := []string{
		fmt.Sprintf("ops:jobs:monitoring:%d", clusterID),
		strings.ReplaceAll(user, ":", "_"),
		strings.ReplaceAll(node, ":", "_"),
		strings.ReplaceAll(sortBy, ":", "_"),
		strconv.Itoa(limit),
		strings.ReplaceAll(rateWindow, ":", "_"),
	}
	return strings.Join(parts, ":")
}

func topJobs(items []JobMonitoringItem, sortBy string, limit int) []JobMonitoringItem {
	copied := append([]JobMonitoringItem{}, items...)
	sort.SliceStable(copied, func(i, j int) bool {
		left := jobSortValue(copied[i], sortBy)
		right := jobSortValue(copied[j], sortBy)
		if left == right {
			return copied[i].JobID < copied[j].JobID
		}
		return left > right
	})
	if limit > 0 && len(copied) > limit {
		copied = copied[:limit]
	}
	return copied
}

func jobSortValue(item JobMonitoringItem, sortBy string) float64 {
	switch sortBy {
	case "memory":
		return item.Memory
	case "read":
		return item.ReadBPS
	case "write":
		return item.WriteBPS
	case "io":
		return item.ReadBPS + item.WriteBPS
	case "processes":
		return item.Processes
	default:
		return item.CPU
	}
}

func sortedSet(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func queryInt(c *gin.Context, key string, fallback int) int {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}
