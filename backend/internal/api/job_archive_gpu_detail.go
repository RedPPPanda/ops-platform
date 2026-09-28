package api

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type JobArchiveGPUDetailResponse struct {
	ClusterID uint                              `json:"cluster_id"`
	JobID     string                            `json:"job_id"`
	From      string                            `json:"from"`
	To        string                            `json:"to"`
	Step      string                            `json:"step"`
	Columns   []JobMonitoringNodeDetailColumn   `json:"columns"`
	Rows      []JobArchiveGPUDetailRow          `json:"rows"`
	Queries   []JobArchiveGPUDetailQuerySummary `json:"queries"`
	Message   string                            `json:"message,omitempty"`
}

type JobArchiveGPUDetailQuerySummary struct {
	Key           string `json:"key"`
	Title         string `json:"title"`
	RenderedQuery string `json:"rendered_query"`
	Status        string `json:"status"`
	Message       string `json:"message,omitempty"`
}

type JobArchiveGPUDetailRow struct {
	Key        string                        `json:"key"`
	Node       string                        `json:"node"`
	Instance   string                        `json:"instance"`
	UUID       string                        `json:"uuid"`
	Labels     map[string]string             `json:"labels"`
	Values     map[string]JobNodeDetailValue `json:"values"`
	ObservedAt *time.Time                    `json:"observed_at,omitempty"`
}

func GetJobArchiveGPUDetail(c *gin.Context) {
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

	cluster, dataSource, dataSourceConfig, ok, err := jobArchiveMonitoringDataSource(uint(clusterID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster data source failed"})
		return
	}
	if !ok || dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster prometheus data source not found"})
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

	templateConfig, _ := jobMonitoringTemplateConfig(cluster)
	config := parseJobMetricConfigForCluster(cluster, dataSourceConfig, templateConfig)
	gpuConfig := config.View.GPUDetail
	response := JobArchiveGPUDetailResponse{
		ClusterID: uint(clusterID),
		JobID:     jobID,
		From:      from.Format(time.RFC3339),
		To:        to.Format(time.RFC3339),
		Step:      step,
		Columns:   gpuConfig.Columns,
		Rows:      []JobArchiveGPUDetailRow{},
		Queries:   []JobArchiveGPUDetailQuerySummary{},
	}
	if !gpuConfig.Enabled {
		response.Message = "job gpu detail is disabled"
		c.JSON(http.StatusOK, response)
		return
	}

	nodes := jobArchiveNodesInRange(uint(clusterID), jobID, from, to)
	nodes = uniqueJobNodeStringsByRelation(nodes, defaultJobMonitoringNodeRelationConfig())
	nodeRows := make([]JobNodeDetailRow, 0, len(nodes))
	for _, node := range nodes {
		nodeRows = append(nodeRows, JobNodeDetailRow{Name: node, Node: models.Node{Hostname: node}})
	}

	rowMap := map[string]*JobArchiveGPUDetailRow{}
	for _, query := range gpuConfig.Queries {
		rendered := renderJobNodeDetailQuery(query.Query, cluster.Code, config, jobID, nodeRows)
		summary := JobArchiveGPUDetailQuerySummary{
			Key:           query.Key,
			Title:         defaultString(query.Title, query.Key),
			RenderedQuery: rendered,
			Status:        "normal",
		}
		if strings.TrimSpace(rendered) == "" {
			summary.Status = "error"
			summary.Message = "query is empty"
			response.Queries = append(response.Queries, summary)
			continue
		}

		rangeResponse := MonitoringRangeResponse{Series: []MonitoringRangeSeries{}, Status: "normal"}
		if err := fillMonitoringRangeResponse(c.Request.Context(), dataSource, rendered, from.Format(time.RFC3339), to.Format(time.RFC3339), step, query.Unit, &rangeResponse); err != nil {
			summary.Status = "error"
			summary.Message = safeMetricErrorMessage(err.Error())
			response.Queries = append(response.Queries, summary)
			continue
		}
		if len(rangeResponse.Series) == 0 {
			summary.Status = "no_data"
			summary.Message = "暂无 GPU 占用数据"
			response.Queries = append(response.Queries, summary)
			continue
		}
		for _, series := range rangeResponse.Series {
			point, ok := latestRangePoint(series.Points)
			if !ok {
				continue
			}
			row, ok := gpuDetailRow(rowMap, series.Metric, strings.TrimSpace(query.Type) == "lookup")
			if !ok {
				continue
			}
			mergeGPUDetailLabels(row, series.Metric)
			value := JobNodeDetailValue{Status: "normal", ObservedAt: &point.Timestamp}
			if label := strings.TrimSpace(query.ValueLabel); label != "" {
				value.Text = strings.TrimSpace(series.Metric[label])
			} else {
				number := normalizeMetricValue(query.Unit, point.Value)
				value.Value = &number
			}
			row.Values[query.Key] = value
			if row.ObservedAt == nil || point.Timestamp.After(*row.ObservedAt) {
				observedAt := point.Timestamp
				row.ObservedAt = &observedAt
			}
		}
		response.Queries = append(response.Queries, summary)
	}

	response.Rows = sortedGPUDetailRows(rowMap)
	if len(response.Rows) == 0 && response.Message == "" {
		response.Message = "no gpu allocation data found in current range"
	}
	c.JSON(http.StatusOK, response)
}

func jobArchiveMonitoringDataSource(clusterID uint) (models.Cluster, models.DataSource, models.JSONB, bool, error) {
	var cluster models.Cluster
	if err := databaseFirstCluster(clusterID, &cluster); err != nil {
		return cluster, models.DataSource{}, nil, false, err
	}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	return cluster, dataSource, config, ok, err
}

func databaseFirstCluster(clusterID uint, cluster *models.Cluster) error {
	return database.DB.First(cluster, clusterID).Error
}

func latestRangePoint(points []MonitoringRangePoint) (MonitoringRangePoint, bool) {
	if len(points) == 0 {
		return MonitoringRangePoint{}, false
	}
	latest := points[0]
	for _, point := range points[1:] {
		if point.Timestamp.After(latest.Timestamp) {
			latest = point
		}
	}
	return latest, true
}

func gpuDetailRow(rowMap map[string]*JobArchiveGPUDetailRow, labels map[string]string, lookupOnly bool) (*JobArchiveGPUDetailRow, bool) {
	instance := strings.TrimSpace(labels["instance"])
	node := strings.TrimSpace(labels["node"])
	if node == "" {
		node = hostnameFromInstance(instance)
	}
	uuid := strings.TrimSpace(labels["uuid"])
	keyParts := []string{node, uuid}
	if uuid == "" {
		keyParts = append(keyParts, strings.TrimSpace(labels["gres"]), strings.TrimSpace(labels["index"]))
	}
	key := strings.Join(keyParts, "|")
	if row, ok := rowMap[key]; ok {
		return row, true
	}
	if lookupOnly {
		return nil, false
	}
	row := &JobArchiveGPUDetailRow{
		Key:      key,
		Node:     node,
		Instance: instance,
		UUID:     uuid,
		Labels:   map[string]string{},
		Values:   map[string]JobNodeDetailValue{},
	}
	rowMap[key] = row
	return row, true
}

func mergeGPUDetailLabels(row *JobArchiveGPUDetailRow, labels map[string]string) {
	for key, value := range labels {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || value == "" || key == "__name__" {
			continue
		}
		if key == "instance" && row.Instance == "" {
			row.Instance = value
		}
		if key == "node" && row.Node == "" {
			row.Node = value
		}
		if key == "uuid" && row.UUID == "" {
			row.UUID = value
		}
		row.Labels[key] = mergeCSVValue(row.Labels[key], value)
	}
	if row.Labels["node"] == "" && row.Node != "" {
		row.Labels["node"] = row.Node
	}
	if row.Labels["uuid"] == "" && row.UUID != "" {
		row.Labels["uuid"] = row.UUID
	}
}

func mergeCSVValue(existing string, value string) string {
	if existing == "" {
		return value
	}
	for _, item := range strings.Split(existing, ", ") {
		if item == value {
			return existing
		}
	}
	return existing + ", " + value
}

func sortedGPUDetailRows(rowMap map[string]*JobArchiveGPUDetailRow) []JobArchiveGPUDetailRow {
	rows := make([]JobArchiveGPUDetailRow, 0, len(rowMap))
	for _, row := range rowMap {
		rows = append(rows, *row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Node != rows[j].Node {
			return rows[i].Node < rows[j].Node
		}
		left := firstGPUDetailSortValue(rows[i])
		right := firstGPUDetailSortValue(rows[j])
		return left < right
	})
	return rows
}

func firstGPUDetailSortValue(row JobArchiveGPUDetailRow) string {
	for _, value := range []string{row.Labels["index"], row.Labels["slurm_job_gpus"], row.Labels["slurm_step_gpus"], row.UUID} {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
