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
	Truncated bool                              `json:"truncated"`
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

	var cluster models.Cluster
	if err := databaseFirstCluster(uint(clusterID), &cluster); err != nil {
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

	response := JobArchiveGPUDetailResponse{
		ClusterID: uint(clusterID),
		JobID:     jobID,
		From:      from.Format(time.RFC3339),
		To:        to.Format(time.RFC3339),
		Step:      step,
		Columns: []JobMonitoringNodeDetailColumn{
			{Key: "node", Title: "节点", Type: "label", Width: 140},
			{Key: "gres", Title: "GRES", Type: "label", MinWidth: 150},
			{Key: "allocated_gpu", Title: "分配 GPU", Type: "value", Unit: "count", Width: 110},
			{Key: "gpu_memory_used", Title: "作业显存", Type: "value", Unit: "B", Width: 120},
			{Key: "gpu_processes", Title: "GPU 进程", Type: "value", Unit: "count", Width: 105},
		},
		Rows:    []JobArchiveGPUDetailRow{},
		Queries: []JobArchiveGPUDetailQuerySummary{},
	}
	samples, truncated, err := loadJobArchiveNodeSamplesForJob(uint(clusterID), jobID, from, to, 20000)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load archived GPU detail failed"})
		return
	}
	response.Truncated = truncated
	if truncated {
		response.Message = "所选范围数据量超过上限，当前仅展示最近部分"
	}
	latest := map[string]models.JobNodeHistorySample{}
	for _, sample := range samples {
		previous, exists := latest[sample.Node]
		if !exists || sample.ObservedAt.After(previous.ObservedAt) {
			latest[sample.Node] = sample
		}
	}
	nodes := make([]string, 0, len(latest))
	for node := range latest {
		nodes = append(nodes, node)
	}
	sort.Strings(nodes)
	for _, node := range nodes {
		sample := latest[node]
		if sample.AllocatedGPU == nil && sample.GPUMemory <= 0 && sample.GPUProcesses <= 0 && !strings.Contains(strings.ToLower(sample.GRES), "gpu") {
			continue
		}
		observedAt := sample.ObservedAt
		row := JobArchiveGPUDetailRow{Key: node, Node: node, Labels: map[string]string{"node": node, "gres": sample.GRES}, Values: map[string]JobNodeDetailValue{}, ObservedAt: &observedAt}
		if sample.AllocatedGPU != nil {
			value := *sample.AllocatedGPU
			row.Values["allocated_gpu"] = JobNodeDetailValue{Value: &value, Status: "normal", ObservedAt: &observedAt}
		}
		memory := sample.GPUMemory
		processes := sample.GPUProcesses
		row.Values["gpu_memory_used"] = JobNodeDetailValue{Value: &memory, Status: "normal", ObservedAt: &observedAt}
		row.Values["gpu_processes"] = JobNodeDetailValue{Value: &processes, Status: "normal", ObservedAt: &observedAt}
		response.Rows = append(response.Rows, row)
	}
	status := "normal"
	message := "数据库作业节点采样"
	if len(response.Rows) == 0 {
		status = "no_data"
		message = "数据库中暂无该作业 GPU 占用数据"
	}
	response.Queries = append(response.Queries, JobArchiveGPUDetailQuerySummary{Key: "job_node_gpu_archive", Title: "作业 GPU 节点汇总", RenderedQuery: "database:job_node_history_samples", Status: status, Message: message})
	if len(response.Rows) == 0 && response.Message == "" {
		response.Message = message
	} else if len(response.Rows) > 0 {
		response.Message = "按节点展示数据库中保存的 GPU 汇总；不臆造未采集的 UUID、PID 或进程绑定信息"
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
