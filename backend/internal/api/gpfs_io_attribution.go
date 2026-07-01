package api

import (
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type GPFSIOAttributionResponse struct {
	DataSourceID  uint         `json:"data_source_id"`
	ClusterID     uint         `json:"cluster_id"`
	ClusterCode   string       `json:"cluster_code"`
	Metric        string       `json:"metric"`
	Start         time.Time    `json:"start"`
	End           time.Time    `json:"end"`
	Step          string       `json:"step"`
	RenderedQuery string       `json:"rendered_query"`
	Peaks         []GPFSIOPeak `json:"peaks"`
	Status        string       `json:"status"`
	Message       string       `json:"message"`
}

type GPFSIOPeak struct {
	ID           string              `json:"id"`
	Kind         string              `json:"kind"`
	Start        time.Time           `json:"start"`
	End          time.Time           `json:"end"`
	PeakTime     time.Time           `json:"peak_time"`
	PeakValue    float64             `json:"peak_value"`
	Average      float64             `json:"average"`
	DurationSec  int64               `json:"duration_seconds"`
	Baseline     float64             `json:"baseline"`
	Nodes        []GPFSIOPeakNode    `json:"nodes"`
	ParallelJobs []GPFSIOParallelJob `json:"parallel_jobs,omitempty"`
	Confidence   string              `json:"confidence"`
	Reason       string              `json:"reason"`
	Annotations  []GPFSIOAnnotation  `json:"annotations,omitempty"`
}

type GPFSIOPeakNode struct {
	Node            string          `json:"node"`
	Role            string          `json:"role"`
	GPFSValue       float64         `json:"gpfs_value"`
	GPFSShare       float64         `json:"gpfs_share"`
	IBValue         float64         `json:"ib_value"`
	IBDirection     string          `json:"ib_direction"`
	IBMatched       bool            `json:"ib_matched"`
	IBGPFSRatio     float64         `json:"ib_gpfs_ratio"`
	ActiveJobs      int             `json:"active_jobs"`
	ActiveProcesses int             `json:"active_processes"`
	ParallelRisk    bool            `json:"parallel_risk"`
	ParallelJobIDs  []string        `json:"parallel_job_ids,omitempty"`
	Jobs            []GPFSIOPeakJob `json:"jobs"`
	Confidence      string          `json:"confidence"`
	Reason          string          `json:"reason"`
}

type GPFSIOPeakJob struct{}

type GPFSIOParallelJob struct {
	JobID      string   `json:"job_id"`
	User       string   `json:"user"`
	Nodes      []string `json:"nodes"`
	NodeCount  int      `json:"node_count"`
	Processes  int      `json:"processes"`
	IBValue    float64  `json:"ib_value"`
	Confidence string   `json:"confidence"`
	Reason     string   `json:"reason"`
}

type GPFSIOAnnotation struct {
	Type     string    `json:"type"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	PeakTime time.Time `json:"peak_time"`
	Value    float64   `json:"value"`
	Label    string    `json:"label"`
	PeakID   string    `json:"peak_id"`
	TopNode  string    `json:"top_node"`
	Severity string    `json:"severity"`
	Tooltip  string    `json:"tooltip"`
}

type gpfsIOPoint struct {
	Timestamp time.Time
	Value     float64
}

type gpfsIOSeries struct {
	Metric map[string]string
	Points []gpfsIOPoint
}

type gpfsIONodeValue struct {
	node  string
	value float64
}

type gpfsIOPeakEvent struct {
	startIndex int
	endIndex   int
	peakIndex  int
}

func GetGPFSIOAttribution(c *gin.Context) {
	cluster, dataSource, config, ok, err := gpfsAttributionContext(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !ok || dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster prometheus data source not found"})
		return
	}

	metric := strings.TrimSpace(c.Query("metric"))
	if metric == "" {
		metric = "read_bps"
	}
	metricConfig, ok := gpfsAttributionMetricConfig(metric)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported metric"})
		return
	}
	start, end, step, stepDuration := gpfsAttributionTimeRange(c)
	peakLimit := boundedQueryInt(c, "peak_limit", 8, 1, 30)
	topNodes := boundedQueryInt(c, "top_nodes", 5, 1, 20)

	variables := monitoringRangeVariables(&cluster.ID, nil, config)
	clusterQuery := renderMetricQueryWithVariables(metricConfig.clusterQuery, variables)
	nodeQuery := renderMetricQueryWithVariables(metricConfig.nodeQuery, variables)
	ibQuery := renderMetricQueryWithVariables(metricConfig.ibQuery, variables)
	workloadJobQuery := renderMetricQueryWithVariables(`count by (node) (label_replace(node_ext_slurm_job_processes{site="$cluster"} > 0, "node", "$1", "instance", "([^:]+).*"))`, variables)
	workloadProcessQuery := renderMetricQueryWithVariables(`sum by (node) (label_replace(node_ext_slurm_job_processes{site="$cluster"}, "node", "$1", "instance", "([^:]+).*"))`, variables)
	workloadDetailQuery := renderMetricQueryWithVariables(`sum by (node,job_id,user) (label_replace(node_ext_slurm_job_processes{site="$cluster"}, "node", "$1", "instance", "([^:]+).*"))`, variables)

	clusterSeries, err := gpfsRangeSeries(c, dataSource, clusterQuery, start, end, step)
	if err != nil {
		c.JSON(http.StatusOK, GPFSIOAttributionResponse{DataSourceID: dataSource.ID, ClusterID: cluster.ID, ClusterCode: cluster.Code, Metric: metric, Start: start, End: end, Step: step, RenderedQuery: clusterQuery, Status: "error", Message: err.Error(), Peaks: []GPFSIOPeak{}})
		return
	}
	nodeSeries, _ := gpfsRangeSeries(c, dataSource, nodeQuery, start, end, step)
	ibSeries, _ := gpfsRangeSeries(c, dataSource, ibQuery, start, end, step)
	workloadJobSeries, _ := gpfsRangeSeries(c, dataSource, workloadJobQuery, start, end, step)
	workloadProcessSeries, _ := gpfsRangeSeries(c, dataSource, workloadProcessQuery, start, end, step)
	workloadDetailSeries, _ := gpfsRangeSeries(c, dataSource, workloadDetailQuery, start, end, step)

	allowedNodes := gpfsClusterNodeSet(cluster.ID)
	nodeIndex := filterGPFSSeriesByAllowedNodes(gpfsSeriesByNode(nodeSeries), allowedNodes)
	clusterPoints := sumGPFSPointSeries(clusterSeries)
	peaks := detectGPFSIOPeaks(metric, clusterPoints, peakLimit, stepDuration)
	ibIndex := filterGPFSSeriesByAllowedNodes(gpfsSeriesByNode(ibSeries), allowedNodes)
	workloadJobIndex := gpfsSeriesByNode(workloadJobSeries)
	workloadProcessIndex := gpfsSeriesByNode(workloadProcessSeries)

	for i := range peaks {
		peaks[i].ParallelJobs = buildGPFSIOParallelJobs(peaks[i], ibIndex, workloadDetailSeries, gpfsIOParallelScanNodeLimit(topNodes), stepDuration)
		peaks[i].Nodes = buildGPFSIOPeakNodes(peaks[i], nodeIndex, ibIndex, workloadJobIndex, workloadProcessIndex, peaks[i].ParallelJobs, metricConfig, topNodes, stepDuration)
		peaks[i].Confidence, peaks[i].Reason = summarizeGPFSIOPeak(peaks[i])
		peaks[i].Annotations = []GPFSIOAnnotation{gpfsIOAnnotation(peaks[i], metricConfig)}
	}

	status := "normal"
	message := ""
	if len(peaks) == 0 {
		status = "no_data"
		message = "当前时间范围未识别到非零或突增 GPFS IO 峰段"
	}
	c.JSON(http.StatusOK, GPFSIOAttributionResponse{
		DataSourceID:  dataSource.ID,
		ClusterID:     cluster.ID,
		ClusterCode:   cluster.Code,
		Metric:        metric,
		Start:         start,
		End:           end,
		Step:          step,
		RenderedQuery: clusterQuery,
		Peaks:         peaks,
		Status:        status,
		Message:       message,
	})
}

func gpfsAttributionContext(c *gin.Context) (models.Cluster, models.DataSource, models.JSONB, bool, error) {
	rawClusterID := strings.TrimSpace(c.Query("cluster_id"))
	if rawClusterID == "" {
		return models.Cluster{}, models.DataSource{}, nil, false, errInvalidQuery("cluster_id is required")
	}
	id, err := strconv.ParseUint(rawClusterID, 10, 64)
	if err != nil || id == 0 {
		return models.Cluster{}, models.DataSource{}, nil, false, errInvalidQuery("invalid cluster_id")
	}
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", uint(id)).First(&cluster).Error; err != nil {
		return models.Cluster{}, models.DataSource{}, nil, false, errInvalidQuery("cluster not found")
	}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	return cluster, dataSource, config, ok, err
}

type gpfsAttributionMetric struct {
	clusterQuery string
	nodeQuery    string
	ibQuery      string
	direction    string
	unit         string
	title        string
	reference    string
}

func gpfsAttributionMetricConfig(metric string) (gpfsAttributionMetric, bool) {
	switch metric {
	case "read_bps":
		return gpfsAttributionMetric{
			clusterQuery: `sum by (site) (cluster_ext_gpfs_api_cluster_read_bps{site="$cluster"})`,
			nodeQuery:    gpfsFSNodeQuery("read_bytes_per_second"),
			ibQuery:      gpfsPhysicalIBQuery("rx"),
			direction:    "receive",
			unit:         "B/s",
			title:        "读吞吐",
			reference:    "读吞吐",
		}, true
	case "write_bps":
		return gpfsAttributionMetric{
			clusterQuery: `sum by (site) (cluster_ext_gpfs_api_cluster_write_bps{site="$cluster"})`,
			nodeQuery:    gpfsFSNodeQuery("write_bytes_per_second"),
			ibQuery:      gpfsPhysicalIBQuery("tx"),
			direction:    "transmit",
			unit:         "B/s",
			title:        "写吞吐",
			reference:    "写吞吐",
		}, true
	case "read_iops":
		return gpfsAttributionMetric{
			clusterQuery: `sum by (site) (cluster_ext_gpfs_api_cluster_read_iops{site="$cluster"})`,
			nodeQuery:    gpfsFSNodeQuery("read_iops"),
			ibQuery:      gpfsPhysicalIBQuery("rx"),
			direction:    "receive",
			unit:         "IOPS",
			title:        "读 IOPS",
			reference:    "读 IOPS",
		}, true
	case "write_iops":
		return gpfsAttributionMetric{
			clusterQuery: `sum by (site) (cluster_ext_gpfs_api_cluster_write_iops{site="$cluster"})`,
			nodeQuery:    gpfsFSNodeQuery("write_iops"),
			ibQuery:      gpfsPhysicalIBQuery("tx"),
			direction:    "transmit",
			unit:         "IOPS",
			title:        "写 IOPS",
			reference:    "写 IOPS",
		}, true
	default:
		return gpfsAttributionMetric{}, false
	}
}

func gpfsFSNodeQuery(metric string) string {
	return `sum by (node) (label_replace(node_ext_gpfs_fs_` + metric + `{filesystem="gpfs",site="$cluster",instance!~"io[0-9]+(:.*)?",role!~"io|storage|mgmt"}, "node", "$1", "instance", "([^:]+).*"))`
}

func gpfsPhysicalIBQuery(direction string) string {
	switch direction {
	case "rx":
		return `sum by (node) (cluster_ext_ib_physical_rx_bytes_per_second{node!=""}) or sum by (node) (label_replace(node_ext_ib_port_rcv_bytes_per_second{site="$cluster"}, "node", "$1", "instance", "([^:]+).*") or label_replace(rate(node_ext_ib_port_rcv_bytes_total{site="$cluster"}[5m]), "node", "$1", "instance", "([^:]+).*"))`
	case "tx":
		return `sum by (node) (cluster_ext_ib_physical_tx_bytes_per_second{node!=""}) or sum by (node) (label_replace(node_ext_ib_port_xmit_bytes_per_second{site="$cluster"}, "node", "$1", "instance", "([^:]+).*") or label_replace(rate(node_ext_ib_port_xmit_bytes_total{site="$cluster"}[5m]), "node", "$1", "instance", "([^:]+).*"))`
	default:
		return ""
	}
}

func gpfsAttributionTimeRange(c *gin.Context) (time.Time, time.Time, string, time.Duration) {
	now := time.Now()
	end := parseQueryTime(c.Query("end"), now)
	start := parseQueryTime(c.Query("start"), end.Add(-time.Hour))
	if !start.Before(end) {
		start = end.Add(-time.Hour)
	}
	step := strings.TrimSpace(c.Query("step"))
	if step == "" {
		step = "5m"
	}
	stepDuration, err := time.ParseDuration(step)
	if err != nil || stepDuration <= 0 {
		stepDuration = 5 * time.Minute
		step = "5m"
	}
	return start, end, step, stepDuration
}

func parseQueryTime(raw string, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return fallback
	}
	return parsed
}

func boundedQueryInt(c *gin.Context, key string, fallback int, min int, max int) int {
	value, err := strconv.Atoi(strings.TrimSpace(c.Query(key)))
	if err != nil {
		return fallback
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

func gpfsRangeSeries(c *gin.Context, dataSource models.DataSource, query string, start time.Time, end time.Time, step string) ([]gpfsIOSeries, error) {
	result, err := queryPrometheusRange(c.Request.Context(), dataSource, query, start.Format(time.RFC3339), end.Format(time.RFC3339), step)
	if err != nil {
		return nil, err
	}
	series := make([]gpfsIOSeries, 0, len(result.Data.Result))
	for _, item := range result.Data.Result {
		next := gpfsIOSeries{Metric: item.Metric, Points: []gpfsIOPoint{}}
		for _, rawPoint := range item.Values {
			if len(rawPoint) < 2 {
				continue
			}
			timestamp, ok := prometheusRangeTimestamp(rawPoint[0])
			if !ok {
				continue
			}
			value, ok := prometheusRangeValue(rawPoint[1])
			if !ok || !isFinitePositiveOrZero(value) {
				continue
			}
			next.Points = append(next.Points, gpfsIOPoint{Timestamp: timestamp, Value: value})
		}
		if len(next.Points) > 0 {
			series = append(series, next)
		}
	}
	return series, nil
}

func sumGPFSPointSeries(series []gpfsIOSeries) []gpfsIOPoint {
	values := map[int64]float64{}
	times := map[int64]time.Time{}
	for _, item := range series {
		for _, point := range item.Points {
			key := point.Timestamp.Unix()
			values[key] += point.Value
			times[key] = point.Timestamp
		}
	}
	keys := make([]int64, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	points := make([]gpfsIOPoint, 0, len(keys))
	for _, key := range keys {
		points = append(points, gpfsIOPoint{Timestamp: times[key], Value: values[key]})
	}
	return points
}

func detectGPFSIOPeaks(kind string, points []gpfsIOPoint, limit int, step time.Duration) []GPFSIOPeak {
	if len(points) == 0 {
		return []GPFSIOPeak{}
	}
	baseline := nonZeroMedian(points)
	peakIndexes := candidateGPFSIOPeakIndexes(points, baseline)
	events := mergeGPFSIOPeakEvents(points, peakIndexes, baseline, step)
	sort.Slice(events, func(i, j int) bool {
		left := points[events[i].peakIndex]
		right := points[events[j].peakIndex]
		if left.Value == right.Value {
			return left.Timestamp.Before(right.Timestamp)
		}
		return left.Value > right.Value
	})

	segments := []GPFSIOPeak{}
	used := make([]bool, len(points))
	for _, event := range events {
		peakIndex := event.peakIndex
		if used[peakIndex] || points[peakIndex].Value <= 0 {
			continue
		}
		if isGPFSIOSubPeak(points[peakIndex], segments, step) {
			continue
		}
		overlap := false
		for index := event.startIndex; index <= event.endIndex; index++ {
			if used[index] {
				overlap = true
				break
			}
		}
		if overlap {
			continue
		}
		for index := event.startIndex; index <= event.endIndex; index++ {
			used[index] = true
		}
		segment := append([]gpfsIOPoint(nil), points[event.startIndex:event.endIndex+1]...)
		peak := gpfsIOPeakFromSegment(kind, segment, baseline, len(segments)+1, step)
		if peak.PeakValue > 0 {
			segments = append(segments, peak)
		}
		if len(segments) >= limit {
			break
		}
	}
	sort.Slice(segments, func(i, j int) bool {
		return segments[i].PeakTime.Before(segments[j].PeakTime)
	})
	return segments
}

func candidateGPFSIOPeakIndexes(points []gpfsIOPoint, baseline float64) []int {
	indexes := []int{}
	for index, point := range points {
		if point.Value <= 0 {
			continue
		}
		if !isLocalPeak(points, index) {
			continue
		}
		if !hasGPFSIOPeakShape(points, index) {
			continue
		}
		indexes = append(indexes, index)
	}
	if len(indexes) == 0 && len(points) <= 2 {
		return positiveMaxGPFSIOIndexes(points)
	}
	return indexes
}

func mergeGPFSIOPeakEvents(points []gpfsIOPoint, peakIndexes []int, baseline float64, step time.Duration) []gpfsIOPeakEvent {
	if len(peakIndexes) == 0 {
		return []gpfsIOPeakEvent{}
	}
	sort.Slice(peakIndexes, func(i, j int) bool {
		return points[peakIndexes[i]].Timestamp.Before(points[peakIndexes[j]].Timestamp)
	})
	events := []gpfsIOPeakEvent{}
	current := gpfsIOEventForPeak(points, peakIndexes[0], baseline)
	for _, peakIndex := range peakIndexes[1:] {
		next := gpfsIOEventForPeak(points, peakIndex, baseline)
		if shouldMergeGPFSIOPeakEvents(points, current, next, step) {
			current = mergeGPFSIOPeakEventPair(points, current, next)
			continue
		}
		events = append(events, current)
		current = next
	}
	events = append(events, current)
	return events
}

func gpfsIOEventForPeak(points []gpfsIOPoint, peakIndex int, baseline float64) gpfsIOPeakEvent {
	startIndex, endIndex := expandGPFSIOPeakSegment(points, peakIndex, baseline)
	return gpfsIOPeakEvent{startIndex: startIndex, endIndex: endIndex, peakIndex: peakIndex}
}

func shouldMergeGPFSIOPeakEvents(points []gpfsIOPoint, left gpfsIOPeakEvent, right gpfsIOPeakEvent, step time.Duration) bool {
	if right.peakIndex <= left.peakIndex {
		return false
	}
	if right.startIndex <= left.endIndex+1 {
		return true
	}
	maxGap := 3 * time.Minute
	if step > 0 && step*3 > maxGap {
		maxGap = step * 3
	}
	if points[right.peakIndex].Timestamp.Sub(points[left.peakIndex].Timestamp) > maxGap {
		return false
	}
	lowerPeak := math.Min(points[left.peakIndex].Value, points[right.peakIndex].Value)
	if lowerPeak <= 0 {
		return false
	}
	valley := minGPFSIOValueBetween(points, left.peakIndex, right.peakIndex)
	return valley >= lowerPeak*0.5
}

func mergeGPFSIOPeakEventPair(points []gpfsIOPoint, left gpfsIOPeakEvent, right gpfsIOPeakEvent) gpfsIOPeakEvent {
	merged := gpfsIOPeakEvent{
		startIndex: minInt(left.startIndex, right.startIndex),
		endIndex:   maxInt(left.endIndex, right.endIndex),
		peakIndex:  left.peakIndex,
	}
	if points[right.peakIndex].Value > points[merged.peakIndex].Value {
		merged.peakIndex = right.peakIndex
	}
	return merged
}

func minGPFSIOValueBetween(points []gpfsIOPoint, leftIndex int, rightIndex int) float64 {
	if leftIndex > rightIndex {
		leftIndex, rightIndex = rightIndex, leftIndex
	}
	minValue := points[leftIndex].Value
	for index := leftIndex; index <= rightIndex; index++ {
		if points[index].Value < minValue {
			minValue = points[index].Value
		}
	}
	return minValue
}

func minInt(left int, right int) int {
	if left < right {
		return left
	}
	return right
}

func isGPFSIOSubPeak(candidate gpfsIOPoint, accepted []GPFSIOPeak, step time.Duration) bool {
	window := 25 * time.Minute
	if step > 0 && step*3 > window {
		window = step * 3
	}
	for _, peak := range accepted {
		if !candidate.Timestamp.After(peak.PeakTime) {
			continue
		}
		if absDuration(candidate.Timestamp.Sub(peak.PeakTime)) > window {
			continue
		}
		if peak.PeakValue > 0 && candidate.Value < peak.PeakValue*0.5 {
			return true
		}
	}
	return false
}

func hasGPFSIOPeakShape(points []gpfsIOPoint, index int) bool {
	value := points[index].Value
	if value <= 0 {
		return false
	}
	leftValley := nearestGPFSIOValley(points, index, -1)
	rightValley := nearestGPFSIOValley(points, index, 1)
	leftDrop := value - leftValley
	rightDrop := value - rightValley
	if leftDrop <= 0 || rightDrop <= 0 {
		return false
	}
	minDrop := math.Min(leftDrop, rightDrop)
	return minDrop >= value*0.2
}

func nearestGPFSIOValley(points []gpfsIOPoint, peakIndex int, direction int) float64 {
	valley := points[peakIndex].Value
	previous := points[peakIndex].Value
	for index := peakIndex + direction; index >= 0 && index < len(points); index += direction {
		value := points[index].Value
		if value < valley {
			valley = value
		}
		if value > previous {
			break
		}
		previous = value
	}
	return valley
}

func isLocalPeak(points []gpfsIOPoint, index int) bool {
	if len(points) == 1 {
		return points[index].Value > 0
	}
	if index <= 0 || index >= len(points)-1 {
		return false
	}
	value := points[index].Value
	left := points[index-1].Value
	right := points[index+1].Value
	return value >= left && value >= right && (value > left || value > right)
}

func positiveMaxGPFSIOIndexes(points []gpfsIOPoint) []int {
	maxIndex := -1
	maxValue := 0.0
	for index, point := range points {
		if point.Value > maxValue {
			maxValue = point.Value
			maxIndex = index
		}
	}
	if maxIndex < 0 || maxValue <= 0 {
		return []int{}
	}
	return []int{maxIndex}
}

func expandGPFSIOPeakSegment(points []gpfsIOPoint, peakIndex int, baseline float64) (int, int) {
	peakValue := points[peakIndex].Value
	threshold := peakValue * 0.5
	if baseline > 0 {
		threshold = math.Max(threshold, baseline+(peakValue-baseline)*0.5)
	}
	if threshold <= 0 {
		threshold = peakValue
	}
	start := peakIndex
	for start > 0 && points[start-1].Value > 0 && points[start-1].Value >= threshold {
		start--
	}
	end := peakIndex
	for end < len(points)-1 && points[end+1].Value > 0 && points[end+1].Value >= threshold {
		end++
	}
	return start, end
}

func gpfsIOPeakFromSegment(kind string, points []gpfsIOPoint, baseline float64, ordinal int, step time.Duration) GPFSIOPeak {
	peak := points[0]
	total := 0.0
	for _, point := range points {
		total += point.Value
		if point.Value > peak.Value {
			peak = point
		}
	}
	start := points[0].Timestamp
	end := points[len(points)-1].Timestamp
	if step > 0 {
		halfStep := step / 2
		start = start.Add(-halfStep)
		end = end.Add(halfStep)
	}
	return GPFSIOPeak{
		ID:          kind + "-" + strconv.Itoa(ordinal),
		Kind:        kind,
		Start:       start,
		End:         end,
		PeakTime:    peak.Timestamp,
		PeakValue:   peak.Value,
		Average:     total / float64(len(points)),
		DurationSec: int64(end.Sub(start).Seconds()),
		Baseline:    baseline,
		Nodes:       []GPFSIOPeakNode{},
	}
}

func nonZeroMedian(points []gpfsIOPoint) float64 {
	values := []float64{}
	for _, point := range points {
		if point.Value > 0 && isFinitePositiveOrZero(point.Value) {
			values = append(values, point.Value)
		}
	}
	if len(values) == 0 {
		return 0
	}
	sort.Float64s(values)
	mid := len(values) / 2
	if len(values)%2 == 1 {
		return values[mid]
	}
	return (values[mid-1] + values[mid]) / 2
}

func isLocalProminence(point gpfsIOPoint, points []gpfsIOPoint, step time.Duration, baseline float64) bool {
	if baseline <= 0 || point.Value <= baseline*1.5 {
		return false
	}
	window := step * 3
	nearValues := []float64{}
	for _, candidate := range points {
		if candidate.Timestamp.Equal(point.Timestamp) {
			continue
		}
		if absDuration(candidate.Timestamp.Sub(point.Timestamp)) <= window {
			nearValues = append(nearValues, candidate.Value)
		}
	}
	if len(nearValues) == 0 {
		return false
	}
	sort.Float64s(nearValues)
	local := nearValues[len(nearValues)/2]
	return local <= 0 || point.Value >= local*2
}

func gpfsSeriesByNode(series []gpfsIOSeries) map[string][]gpfsIOPoint {
	index := map[string][]gpfsIOPoint{}
	for _, item := range series {
		node := gpfsSeriesNode(item.Metric)
		if node == "" {
			continue
		}
		index[node] = append(index[node], item.Points...)
	}
	for node := range index {
		sort.Slice(index[node], func(i, j int) bool { return index[node][i].Timestamp.Before(index[node][j].Timestamp) })
	}
	return index
}

func gpfsClusterNodeSet(clusterID uint) map[string]struct{} {
	nodes := []models.Node{}
	if err := database.DB.Select("hostname").Where("cluster_id = ?", clusterID).Find(&nodes).Error; err != nil {
		return nil
	}
	allowed := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		hostname := strings.TrimSpace(node.Hostname)
		if hostname == "" {
			continue
		}
		allowed[strings.Split(hostname, ":")[0]] = struct{}{}
	}
	if len(allowed) == 0 {
		return nil
	}
	return allowed
}

func filterGPFSSeriesByAllowedNodes(series map[string][]gpfsIOPoint, allowed map[string]struct{}) map[string][]gpfsIOPoint {
	if len(allowed) == 0 {
		return series
	}
	filtered := map[string][]gpfsIOPoint{}
	for node, points := range series {
		if _, ok := allowed[node]; !ok {
			continue
		}
		filtered[node] = points
	}
	return filtered
}

func gpfsSeriesNode(metric map[string]string) string {
	for _, key := range []string{"node", "hostname", "host"} {
		if value := strings.TrimSpace(metric[key]); value != "" {
			return strings.Split(value, ":")[0]
		}
	}
	if value := strings.TrimSpace(metric["instance"]); value != "" {
		return strings.Split(value, ":")[0]
	}
	return ""
}

func buildGPFSIOPeakNodes(peak GPFSIOPeak, nodeSeries map[string][]gpfsIOPoint, ibSeries map[string][]gpfsIOPoint, workloadJobSeries map[string][]gpfsIOPoint, workloadProcessSeries map[string][]gpfsIOPoint, parallelJobs []GPFSIOParallelJob, metricConfig gpfsAttributionMetric, topNodes int, step time.Duration) []GPFSIOPeakNode {
	nodes := []GPFSIOPeakNode{}
	seen := map[string]struct{}{}
	parallelJobIDsByNode := parallelJobsByNode(parallelJobs)
	nodeSampleTotal := 0.0
	windowStart, windowEnd := gpfsIOAttributionWindow(peak, step)
	for node, points := range nodeSeries {
		value, ok := maxGPFSPointValueInWindow(points, windowStart, windowEnd)
		if !ok || value <= 0 {
			continue
		}
		nodeSampleTotal += value
		ibValue, _ := maxGPFSPointValueInWindow(ibSeries[node], windowStart, windowEnd)
		activeJobs, _ := maxGPFSPointValueInWindow(workloadJobSeries[node], windowStart, windowEnd)
		activeProcesses, _ := maxGPFSPointValueInWindow(workloadProcessSeries[node], windowStart, windowEnd)
		parallelJobIDs := parallelJobIDsByNode[node]
		item := GPFSIOPeakNode{
			Node:            node,
			Role:            "compute_candidate",
			GPFSValue:       value,
			GPFSShare:       0,
			IBValue:         ibValue,
			IBDirection:     metricConfig.direction,
			IBMatched:       ibValue > 0,
			IBGPFSRatio:     plainRatio(ibValue, value),
			ActiveJobs:      int(math.Round(activeJobs)),
			ActiveProcesses: int(math.Round(activeProcesses)),
			ParallelRisk:    len(parallelJobIDs) > 0,
			ParallelJobIDs:  parallelJobIDs,
			Jobs:            []GPFSIOPeakJob{},
		}
		item.Confidence, item.Reason = summarizeGPFSIOComputeNode(item)
		nodes = append(nodes, item)
		seen[node] = struct{}{}
	}
	for index := range nodes {
		nodes[index].GPFSShare = safeRatio(nodes[index].GPFSValue, nodeSampleTotal)
		nodes[index].Confidence, nodes[index].Reason = summarizeGPFSIOComputeNode(nodes[index])
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].GPFSValue > nodes[j].GPFSValue })
	if len(nodes) > topNodes {
		nodes = nodes[:topNodes]
	}
	nodes = append(nodes, buildGPFSIOIBCandidateNodes(peak, seen, ibSeries, workloadJobSeries, workloadProcessSeries, parallelJobIDsByNode, metricConfig, topNodes, step)...)
	return nodes
}

func summarizeGPFSIOComputeNode(node GPFSIOPeakNode) (string, string) {
	if node.ParallelRisk {
		return "low", "该计算节点在峰值窗口内 GPFS 读写较高，但同时命中跨多个高 IB 节点的同一 Slurm 任务，需排除并行通信影响。"
	}
	if node.GPFSShare >= 0.3 {
		return "medium", "该计算节点在 GPFS 峰值窗口内节点侧读写值较高，是主要候选来源。"
	}
	if node.GPFSValue > 0 {
		return "info", "该计算节点在 GPFS 峰值窗口内存在节点侧 GPFS 读写。"
	}
	return "low", "该计算节点缺少 GPFS 读写贡献。"
}

func buildGPFSIOIBCandidateNodes(peak GPFSIOPeak, seen map[string]struct{}, ibSeries map[string][]gpfsIOPoint, workloadJobSeries map[string][]gpfsIOPoint, workloadProcessSeries map[string][]gpfsIOPoint, parallelJobIDsByNode map[string][]string, metricConfig gpfsAttributionMetric, topNodes int, step time.Duration) []GPFSIOPeakNode {
	candidates := topGPFSIOIBNodes(peak, seen, ibSeries, topNodes, step)
	windowStart, windowEnd := gpfsIOAttributionWindow(peak, step)
	nodes := make([]GPFSIOPeakNode, 0, len(candidates))
	for _, candidate := range candidates {
		activeJobs, _ := maxGPFSPointValueInWindow(workloadJobSeries[candidate.node], windowStart, windowEnd)
		activeProcesses, _ := maxGPFSPointValueInWindow(workloadProcessSeries[candidate.node], windowStart, windowEnd)
		parallelJobIDs := parallelJobIDsByNode[candidate.node]
		item := GPFSIOPeakNode{
			Node:            candidate.node,
			Role:            "compute_candidate",
			GPFSValue:       0,
			GPFSShare:       0,
			IBValue:         candidate.value,
			IBDirection:     metricConfig.direction,
			IBMatched:       candidate.value > 0,
			IBGPFSRatio:     plainRatio(candidate.value, peak.PeakValue),
			ActiveJobs:      int(math.Round(activeJobs)),
			ActiveProcesses: int(math.Round(activeProcesses)),
			ParallelRisk:    len(parallelJobIDs) > 0,
			ParallelJobIDs:  parallelJobIDs,
			Jobs:            []GPFSIOPeakJob{},
		}
		item.Confidence, item.Reason = summarizeGPFSIOIBCandidateNode(item)
		nodes = append(nodes, item)
	}
	return nodes
}

func topGPFSIOIBNodes(peak GPFSIOPeak, excluded map[string]struct{}, ibSeries map[string][]gpfsIOPoint, limit int, step time.Duration) []gpfsIONodeValue {
	candidates := []gpfsIONodeValue{}
	windowStart, windowEnd := gpfsIOAttributionWindow(peak, step)
	for node, points := range ibSeries {
		if node == "" {
			continue
		}
		if _, ok := excluded[node]; ok {
			continue
		}
		value, ok := maxGPFSPointValueInWindow(points, windowStart, windowEnd)
		if !ok || value <= 0 {
			continue
		}
		candidates = append(candidates, gpfsIONodeValue{node: node, value: value})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].value == candidates[j].value {
			return candidates[i].node < candidates[j].node
		}
		return candidates[i].value > candidates[j].value
	})
	if limit > 0 && len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}

func gpfsIOParallelScanNodeLimit(topNodes int) int {
	limit := topNodes * 4
	if limit < 20 {
		return 20
	}
	if limit > 50 {
		return 50
	}
	return limit
}

func parallelJobsByNode(parallelJobs []GPFSIOParallelJob) map[string][]string {
	result := map[string][]string{}
	for _, job := range parallelJobs {
		for _, node := range job.Nodes {
			result[node] = append(result[node], job.JobID)
		}
	}
	for node := range result {
		sort.Strings(result[node])
	}
	return result
}

func buildGPFSIOParallelJobs(peak GPFSIOPeak, ibSeries map[string][]gpfsIOPoint, jobSeries []gpfsIOSeries, scanNodes int, step time.Duration) []GPFSIOParallelJob {
	type jobAccumulator struct {
		jobID     string
		user      string
		nodes     map[string]float64
		processes float64
		ibValue   float64
	}
	topNodes := topGPFSIOIBNodes(peak, nil, ibSeries, scanNodes, step)
	if len(topNodes) == 0 {
		return []GPFSIOParallelJob{}
	}
	windowStart, windowEnd := gpfsIOAttributionWindow(peak, step)
	nodeIB := map[string]float64{}
	for _, item := range topNodes {
		nodeIB[item.node] = item.value
	}
	groups := map[string]*jobAccumulator{}
	for _, series := range jobSeries {
		node := gpfsSeriesNode(series.Metric)
		if node == "" {
			continue
		}
		if _, ok := nodeIB[node]; !ok {
			continue
		}
		jobID := strings.TrimSpace(series.Metric["job_id"])
		if jobID == "" {
			continue
		}
		value, ok := maxGPFSPointValueInWindow(series.Points, windowStart, windowEnd)
		if !ok || value <= 0 {
			continue
		}
		user := strings.TrimSpace(series.Metric["user"])
		key := jobID + "\x00" + user
		group := groups[key]
		if group == nil {
			group = &jobAccumulator{jobID: jobID, user: user, nodes: map[string]float64{}}
			groups[key] = group
		}
		if _, exists := group.nodes[node]; !exists {
			group.ibValue += nodeIB[node]
		}
		group.nodes[node] += value
		group.processes += value
	}
	parallelJobs := []GPFSIOParallelJob{}
	for _, group := range groups {
		if len(group.nodes) < 2 {
			continue
		}
		nodes := make([]string, 0, len(group.nodes))
		for node := range group.nodes {
			nodes = append(nodes, node)
		}
		sort.Slice(nodes, func(i, j int) bool {
			left := group.nodes[nodes[i]]
			right := group.nodes[nodes[j]]
			if left == right {
				return nodes[i] < nodes[j]
			}
			return left > right
		})
		parallelJobs = append(parallelJobs, GPFSIOParallelJob{
			JobID:      group.jobID,
			User:       group.user,
			Nodes:      nodes,
			NodeCount:  len(nodes),
			Processes:  int(math.Round(group.processes)),
			IBValue:    group.ibValue,
			Confidence: "low",
			Reason:     "同一 Slurm 任务覆盖多个高 IB 节点，更可能是节点间并行通信或混合流量。",
		})
	}
	sort.Slice(parallelJobs, func(i, j int) bool {
		if parallelJobs[i].NodeCount == parallelJobs[j].NodeCount {
			if parallelJobs[i].Processes == parallelJobs[j].Processes {
				return parallelJobs[i].JobID < parallelJobs[j].JobID
			}
			return parallelJobs[i].Processes > parallelJobs[j].Processes
		}
		return parallelJobs[i].NodeCount > parallelJobs[j].NodeCount
	})
	if len(parallelJobs) > 5 {
		parallelJobs = parallelJobs[:5]
	}
	return parallelJobs
}

func gpfsIOAttributionWindow(peak GPFSIOPeak, step time.Duration) (time.Time, time.Time) {
	padding := step
	if padding < time.Minute {
		padding = time.Minute
	}
	start := peak.Start
	if start.IsZero() {
		start = peak.PeakTime
	}
	end := peak.End
	if end.IsZero() {
		end = peak.PeakTime
	}
	if end.Before(start) {
		start, end = end, start
	}
	return start.Add(-padding), end.Add(padding)
}

func maxGPFSPointValueInWindow(points []gpfsIOPoint, start time.Time, end time.Time) (float64, bool) {
	if len(points) == 0 || start.IsZero() || end.IsZero() {
		return 0, false
	}
	if end.Before(start) {
		start, end = end, start
	}
	bestValue := 0.0
	found := false
	for _, point := range points {
		if point.Timestamp.Before(start) || point.Timestamp.After(end) {
			continue
		}
		if !found || point.Value > bestValue {
			bestValue = point.Value
			found = true
		}
	}
	return bestValue, found
}

func summarizeGPFSIOPeak(peak GPFSIOPeak) (string, string) {
	if len(peak.Nodes) == 0 {
		return "low", "GPFS 出现峰值，但未匹配到节点级流量。"
	}
	if len(peak.ParallelJobs) > 0 {
		return "low", "GPFS 总吞吐出现峰值，但高 IB 节点中存在同一 Slurm 并行任务覆盖多个节点，需优先排除节点间通信。"
	}
	for _, node := range peak.Nodes {
		if node.Role != "compute_candidate" {
			continue
		}
		if node.GPFSValue > 0 && node.Confidence == "medium" {
			return "medium", "GPFS 总吞吐出现峰值，计算节点 " + node.Node + " 在峰值窗口内节点侧 GPFS 读写值较高。"
		}
		if node.GPFSValue > 0 {
			return "info", "GPFS 总吞吐出现峰值，计算节点 " + node.Node + " 在峰值窗口内存在节点侧 GPFS 读写。"
		}
		if node.Confidence == "medium" {
			return "medium", "GPFS 总吞吐出现峰值，计算侧候选节点 " + node.Node + " 在峰值窗口存在同方向 IB 流量。"
		}
		return "low", "GPFS 总吞吐出现峰值，计算侧候选节点 " + node.Node + " 仅有弱 IB 相关性，需要结合业务确认。"
	}
	top := peak.Nodes[0]
	return "info", "GPFS 总吞吐出现峰值，存储侧参考节点 " + top.Node + " 流量较高；未匹配到计算侧 IB 候选。"
}

func summarizeGPFSIOIBCandidateNode(node GPFSIOPeakNode) (string, string) {
	if node.ParallelRisk {
		return "low", "该节点命中跨多个高 IB 节点的同一 Slurm 任务，更可能包含节点间并行通信。"
	}
	if node.IBGPFSRatio >= 3 && (node.ActiveJobs > 0 || node.ActiveProcesses > 0) {
		return "low", "该节点 IB 总流量明显高于 GPFS 峰值，且本地存在 Slurm 任务/进程，更可能包含计算节点间并行通信或混合流量。"
	}
	if node.ActiveJobs > 1 || node.ActiveProcesses > 64 {
		return "low", "该节点同方向 IB 总流量较高，但本地存在多任务或大量进程，可能包含计算节点间并行通信。"
	}
	if node.IBValue > 0 {
		return "medium", "峰值窗口内该节点存在同方向 IB 流量，仅作为计算侧候选。"
	}
	return "low", "该节点缺少同方向 IB 流量，仅作为弱候选。"
}

func gpfsIOAnnotation(peak GPFSIOPeak, metricConfig gpfsAttributionMetric) GPFSIOAnnotation {
	topNode := ""
	if len(peak.Nodes) > 0 {
		topNode = peak.Nodes[0].Node
	}
	label := metricConfig.title
	tooltip := buildGPFSIOAnnotationTooltip(peak, metricConfig)
	return GPFSIOAnnotation{
		Type:     "area",
		Start:    peak.Start,
		End:      peak.End,
		PeakTime: peak.PeakTime,
		Value:    peak.PeakValue,
		Label:    label,
		PeakID:   peak.ID,
		TopNode:  topNode,
		Severity: peak.Confidence,
		Tooltip:  tooltip,
	}
}

func buildGPFSIOAnnotationTooltip(peak GPFSIOPeak, metricConfig gpfsAttributionMetric) string {
	lines := []string{
		metricConfig.title + "：" + formatGPFSIOTooltipValue(peak.PeakValue, metricConfig.unit),
	}
	computeNodes := []GPFSIOPeakNode{}
	referenceNodes := []GPFSIOPeakNode{}
	for _, node := range peak.Nodes {
		if node.Role == "compute_candidate" {
			computeNodes = append(computeNodes, node)
		}
		if node.Role == "gpfs_reference" {
			referenceNodes = append(referenceNodes, node)
		}
	}
	if len(computeNodes) > 0 {
		lines = append(lines, "疑似来源："+gpfsIOCandidateNodesText(computeNodes, metricConfig.unit))
		if len(peak.ParallelJobs) > 0 {
			lines = append(lines, "Slurm并行通信："+gpfsIOParallelJobsText(peak.ParallelJobs))
		}
	} else if len(referenceNodes) > 0 {
		lines = append(lines, "存储侧参考："+referenceNodes[0].Node)
	}
	return strings.Join(lines, "\n")
}

func gpfsIOCandidateNodesText(nodes []GPFSIOPeakNode, unit string) string {
	filtered := make([]GPFSIOPeakNode, 0, len(nodes))
	for _, node := range nodes {
		if !node.ParallelRisk {
			filtered = append(filtered, node)
		}
	}
	if len(filtered) == 0 {
		filtered = nodes
	}
	if len(filtered) > 5 {
		filtered = filtered[:5]
	}
	parts := make([]string, 0, len(filtered))
	for _, node := range filtered {
		text := node.Node
		if node.GPFSValue > 0 {
			text += " " + formatGPFSIOTooltipValue(node.GPFSValue, unit)
		} else if node.IBValue > 0 {
			text += " " + formatGPFSIOTooltipValue(node.IBValue, "B/s")
		}
		if node.ParallelRisk && len(node.ParallelJobIDs) > 0 {
			text += " (" + strings.Join(node.ParallelJobIDs, "/") + ")"
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "；")
}

func gpfsIOParallelJobsText(jobs []GPFSIOParallelJob) string {
	parts := make([]string, 0, len(jobs))
	for _, job := range jobs {
		parts = append(parts, job.JobID+" "+defaultString(job.User, "-")+" ["+strings.Join(job.Nodes, ", ")+"]")
	}
	return strings.Join(parts, "；")
}

func formatGPFSIOTooltipValue(value float64, unit string) string {
	if unit == "B/s" {
		return formatBytesPerSecond(value)
	}
	if unit == "IOPS" {
		return strconv.FormatFloat(value, 'f', 1, 64) + " IOPS"
	}
	return strconv.FormatFloat(value, 'f', 1, 64)
}

func formatBytesPerSecond(value float64) string {
	units := []string{"B/s", "KiB/s", "MiB/s", "GiB/s", "TiB/s"}
	scaled := value
	unit := units[0]
	for i := 1; i < len(units) && math.Abs(scaled) >= 1024; i++ {
		scaled /= 1024
		unit = units[i]
	}
	return strconv.FormatFloat(scaled, 'f', 1, 64) + " " + unit
}

func safeRatio(value float64, total float64) float64 {
	if total <= 0 {
		return 0
	}
	ratio := value / total
	if ratio < 0 {
		return 0
	}
	if ratio > 1 {
		return 1
	}
	return ratio
}

func plainRatio(value float64, total float64) float64 {
	if total <= 0 {
		return 0
	}
	ratio := value / total
	if !isFinitePositiveOrZero(ratio) {
		return 0
	}
	return ratio
}

func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}

func isFinitePositiveOrZero(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}
