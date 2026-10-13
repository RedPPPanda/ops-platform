package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

const loginNodeGovernanceMetricSelector = `node_ext_login_node_audit_(info|last_run_timestamp_seconds|host_cpu_percent|host_memory_percent|host_cpu_threshold_percent|host_memory_threshold_percent|violating_users|user_violation|user_cpu_percent|user_memory_percent|user_processes|user_violation_seconds|process_info|process_cpu_cores_percent|process_cpu_host_percent|process_memory_percent|process_rss_bytes|actions_total|last_action_timestamp_seconds|last_action_success)`
const loginNodeGovernanceHistoryMetricSelector = `node_ext_login_node_audit_(user_violation|user_cpu_percent|user_memory_percent|user_processes|user_violation_seconds|last_action_timestamp_seconds)`
const loginNodeGovernanceViolationSampleTimestampMetric = `node_ext_login_node_audit_user_violation_sample_timestamp`
const loginNodeGovernanceVariableKey = `login_node.governance_metrics`
const loginNodeGovernanceFeatureKey = `monitoring.login_node_governance`

const (
	loginNodeGovernanceFreshAge   = 5 * time.Minute
	loginNodeGovernanceOfflineAge = 15 * time.Minute
)

type LoginNodeGovernanceSummary struct {
	NodeCount               int        `json:"node_count"`
	HealthyNodeCount        int        `json:"healthy_node_count"`
	UnknownStatusNodes      int        `json:"unknown_status_nodes"`
	AutoCleanupNodes        int        `json:"auto_cleanup_nodes"`
	ObserveOnlyNodes        int        `json:"observe_only_nodes"`
	UnknownModeNodes        int        `json:"unknown_mode_nodes"`
	ViolatingUsers          *int       `json:"violating_users"`
	MaxCPUPercent           *float64   `json:"max_cpu_percent"`
	MaxMemoryPercent        *float64   `json:"max_memory_percent"`
	SuccessfulCleanups      *float64   `json:"successful_cleanups"`
	FailedCleanups          *float64   `json:"failed_cleanups"`
	SkippedCleanups         *float64   `json:"skipped_cleanups"`
	LastCleanupAt           *time.Time `json:"last_cleanup_at"`
	LastCleanupResult       string     `json:"last_cleanup_result"`
	LastCleanupReason       string     `json:"last_cleanup_reason"`
	LastSuccessfulCleanupAt *time.Time `json:"last_successful_cleanup_at"`
}

type LoginNodeGovernanceNode struct {
	ClusterCode             string     `json:"cluster_code"`
	Hostname                string     `json:"hostname"`
	Instance                string     `json:"instance"`
	ActionMode              string     `json:"action_mode"`
	AuditEnabled            *bool      `json:"audit_enabled"`
	ScriptStatus            string     `json:"script_status"`
	LastRunAt               *time.Time `json:"last_run_at"`
	ObservedAt              *time.Time `json:"observed_at"`
	CPUPercent              *float64   `json:"cpu_percent"`
	CPUThresholdPercent     *float64   `json:"cpu_threshold_percent"`
	MemoryPercent           *float64   `json:"memory_percent"`
	MemoryThresholdPercent  *float64   `json:"memory_threshold_percent"`
	ViolatingUsers          *int       `json:"violating_users"`
	SuccessfulCleanups      *float64   `json:"successful_cleanups"`
	FailedCleanups          *float64   `json:"failed_cleanups"`
	SkippedCleanups         *float64   `json:"skipped_cleanups"`
	LastCleanupAt           *time.Time `json:"last_cleanup_at"`
	LastCleanupResult       string     `json:"last_cleanup_result"`
	LastCleanupReason       string     `json:"last_cleanup_reason"`
	LastSuccessfulCleanupAt *time.Time `json:"last_successful_cleanup_at"`
}

type LoginNodeGovernanceViolation struct {
	ClusterCode            string     `json:"cluster_code"`
	Hostname               string     `json:"hostname"`
	Username               string     `json:"username"`
	UID                    string     `json:"uid"`
	Reasons                []string   `json:"reasons"`
	CPUPercent             *float64   `json:"cpu_percent"`
	MemoryPercent          *float64   `json:"memory_percent"`
	ProcessCount           *int       `json:"process_count"`
	TotalProcessCount      *int       `json:"total_process_count"`
	ActionableProcessCount *int       `json:"actionable_process_count"`
	DurationSeconds        *float64   `json:"duration_seconds"`
	ObservedAt             *time.Time `json:"observed_at"`
}

type LoginNodeGovernanceProcess struct {
	ClusterCode    string     `json:"cluster_code"`
	Hostname       string     `json:"hostname"`
	Username       string     `json:"username"`
	UID            string     `json:"uid"`
	Command        string     `json:"command"`
	ProcessCount   int        `json:"process_count"`
	CPUCorePercent *float64   `json:"cpu_core_percent"`
	CPUHostPercent *float64   `json:"cpu_host_percent"`
	MemoryPercent  *float64   `json:"memory_percent"`
	RSSBytes       *float64   `json:"rss_bytes"`
	ObservedAt     *time.Time `json:"observed_at"`
}

type LoginNodeGovernanceViolationHistory struct {
	ClusterCode            string     `json:"cluster_code"`
	Hostname               string     `json:"hostname"`
	Username               string     `json:"username"`
	UID                    string     `json:"uid"`
	Reasons                []string   `json:"reasons"`
	StartedAt              time.Time  `json:"started_at"`
	EndedAt                time.Time  `json:"ended_at"`
	SampleCount            int        `json:"sample_count"`
	MaxCPUPercent          *float64   `json:"max_cpu_percent"`
	MaxMemoryPercent       *float64   `json:"max_memory_percent"`
	MaxDurationSeconds     *float64   `json:"max_duration_seconds"`
	MaxTotalProcesses      *int       `json:"max_total_processes"`
	MaxActionableProcesses *int       `json:"max_actionable_processes"`
	HandledAt              *time.Time `json:"handled_at"`
}

type LoginNodeGovernanceCleanupHistory struct {
	ClusterCode string    `json:"cluster_code"`
	Hostname    string    `json:"hostname"`
	ActionAt    time.Time `json:"action_at"`
	Result      string    `json:"result"`
	Reason      string    `json:"reason"`
}

type LoginNodeGovernanceResponse struct {
	Summary                 LoginNodeGovernanceSummary            `json:"summary"`
	Nodes                   []LoginNodeGovernanceNode             `json:"nodes"`
	Violations              []LoginNodeGovernanceViolation        `json:"violations"`
	Processes               []LoginNodeGovernanceProcess          `json:"processes"`
	ViolationHistory        []LoginNodeGovernanceViolationHistory `json:"violation_history"`
	CleanupHistory          []LoginNodeGovernanceCleanupHistory   `json:"cleanup_history"`
	HistoryStartedAt        time.Time                             `json:"history_started_at"`
	HistoryRequestedAt      time.Time                             `json:"history_requested_at"`
	HistoryCoverageComplete bool                                  `json:"history_coverage_complete"`
	HistoryCoverageStatus   string                                `json:"history_coverage_status"`
	HistoryCoverageReasons  []string                              `json:"history_coverage_reasons"`
	HistoryExpectedInterval int                                   `json:"history_expected_interval_seconds"`
	HistoryMaxGapSeconds    int64                                 `json:"history_max_gap_seconds"`
	Status                  string                                `json:"status"`
	Message                 string                                `json:"message"`
	GeneratedAt             time.Time                             `json:"generated_at"`
}

type loginNodeCurrentViolation struct {
	LoginNodeGovernanceViolation
	Violation bool
}

type loginNodeCurrentProcess struct {
	ClusterCode    string
	Hostname       string
	Username       string
	UID            string
	PID            string
	StartTime      string
	Command        string
	CPUCorePercent *float64
	CPUHostPercent *float64
	MemoryPercent  *float64
	RSSBytes       *float64
	ObservedAt     *time.Time
}

type loginNodeViolationSnapshot struct {
	LoginNodeGovernanceViolation
	ObservedAtValue time.Time
	Violation       bool
}

type loginNodeHistoryCoverage struct {
	StartedAt     time.Time
	Status        string
	Reasons       []string
	MaxGapSeconds int64
}

func assessLoginNodeGovernanceHistoryCoverage(rows []models.PlatformVariableSample, start, end time.Time, expectedIntervalSeconds int) loginNodeHistoryCoverage {
	if expectedIntervalSeconds <= 0 {
		expectedIntervalSeconds = 60
	}
	tolerance := time.Duration(expectedIntervalSeconds*3) * time.Second
	if tolerance < 3*time.Minute {
		tolerance = 3 * time.Minute
	}
	heartbeatNames := map[string]bool{
		"node_ext_login_node_audit_info":                       true,
		"node_ext_login_node_audit_last_run_timestamp_seconds": true,
		"node_ext_login_node_audit_host_cpu_percent":           true,
		"node_ext_login_node_audit_host_memory_percent":        true,
	}
	nodeTimes := map[string]map[int64]time.Time{}
	var earliest *time.Time
	for _, row := range rows {
		labels := loginNodeStringLabels(row.Labels)
		if !heartbeatNames[labels["__name__"]] || row.ValueNumber == nil {
			continue
		}
		host := loginNodeFirstNonEmpty(labels["hostname"], strings.Split(labels["instance"], ":")[0])
		if host == "" {
			continue
		}
		key := loginNodeFirstNonEmpty(labels["site"], labels["cluster"]) + "\x00" + host
		if nodeTimes[key] == nil {
			nodeTimes[key] = map[int64]time.Time{}
		}
		nodeTimes[key][row.ObservedAt.UnixNano()] = row.ObservedAt
		if earliest == nil || row.ObservedAt.Before(*earliest) {
			value := row.ObservedAt
			earliest = &value
		}
	}
	result := loginNodeHistoryCoverage{StartedAt: start, Status: "complete", Reasons: []string{}}
	if earliest != nil && earliest.After(start) {
		result.StartedAt = *earliest
	}
	if len(nodeTimes) == 0 {
		result.Status = "unknown"
		result.Reasons = append(result.Reasons, "7 天窗口内没有可识别登录节点采样")
		return result
	}
	for key, values := range nodeTimes {
		points := make([]time.Time, 0, len(values))
		for _, at := range values {
			points = append(points, at)
		}
		sort.Slice(points, func(i, j int) bool { return points[i].Before(points[j]) })
		if len(points) == 0 {
			continue
		}
		parts := strings.SplitN(key, "\x00", 2)
		node := key
		if len(parts) == 2 {
			node = parts[0] + "/" + parts[1]
		}
		markPartial := func() { result.Status = "partial" }
		if leading := points[0].Sub(start); leading > tolerance {
			markPartial()
			result.Reasons = append(result.Reasons, fmt.Sprintf("%s 历史尚未覆盖所选窗口起点：首条采样为 %s，窗口起点为 %s，缺少 %s 的窗口历史", node, points[0].Format(time.RFC3339), start.Format(time.RFC3339), leading.Round(time.Second)))
		}
		if trailing := end.Sub(points[len(points)-1]); trailing > tolerance {
			markPartial()
			result.Reasons = append(result.Reasons, fmt.Sprintf("%s 历史尚未覆盖所选窗口末端：最近采样为 %s，窗口结束为 %s，末端缺少 %s 的窗口历史", node, points[len(points)-1].Format(time.RFC3339), end.Format(time.RFC3339), trailing.Round(time.Second)))
		}
		maxInternalGap := time.Duration(0)
		for i := 1; i < len(points); i++ {
			if gap := points[i].Sub(points[i-1]); gap > maxInternalGap {
				maxInternalGap = gap
			}
		}
		seconds := int64(maxInternalGap.Seconds())
		if seconds > result.MaxGapSeconds {
			result.MaxGapSeconds = seconds
		}
		if maxInternalGap > tolerance {
			markPartial()
			result.Reasons = append(result.Reasons, fmt.Sprintf("%s 窗口内最大采样间隔 %s，超过容许 %s", node, maxInternalGap.Round(time.Second), tolerance))
		}
	}
	sort.Strings(result.Reasons)
	if len(result.Reasons) > 10 {
		result.Reasons = append(result.Reasons[:10], "其他节点也存在采样缺口")
	}
	return result
}

func floatValue(value float64) *float64 { return &value }
func intValue(value int) *int           { return &value }
func boolValue(value bool) *bool        { return &value }

func addOptionalFloat(target **float64, value float64) {
	if *target == nil {
		*target = floatValue(value)
		return
	}
	**target += value
}

func maxOptionalFloat(current, candidate *float64) *float64 {
	if candidate == nil {
		return current
	}
	if current == nil || *candidate > *current {
		return floatValue(*candidate)
	}
	return current
}

func maxOptionalInt(current, candidate *int) *int {
	if candidate == nil {
		return current
	}
	if current == nil || *candidate > *current {
		return intValue(*candidate)
	}
	return current
}

// GetLoginNodeGovernance serves the database read model populated by the
// platform-variable sampler. Ordinary page requests never query Prometheus.
func GetLoginNodeGovernance(c *gin.Context) {
	navigation, err := loadUINavigation("admin")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load UI capabilities failed"})
		return
	}
	if !navigation.Features[loginNodeGovernanceFeatureKey] {
		c.JSON(http.StatusNotFound, gin.H{"error": "feature is disabled"})
		return
	}
	clusterID, err := optionalUintQuery(c, "cluster_id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	now := time.Now()
	historyStartedAt := now.Add(-7 * 24 * time.Hour)
	allSamples, historySeries, latestObservedAt, rows, expectedInterval, err := loadLoginNodeGovernanceReadModel(clusterID, historyStartedAt, now)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load login node governance read model failed"})
		return
	}
	if len(allSamples) == 0 {
		c.JSON(http.StatusOK, emptyLoginNodeGovernanceResponse("登录节点治理数据正在采集，请稍后刷新"))
		return
	}
	response := buildLoginNodeGovernanceResponse(allSamples, now)
	response.ViolationHistory, response.CleanupHistory = buildLoginNodeGovernanceHistory(historySeries)
	response.HistoryRequestedAt = historyStartedAt
	response.HistoryStartedAt = historyStartedAt
	coverage := assessLoginNodeGovernanceHistoryCoverage(rows, historyStartedAt, now, expectedInterval)
	response.HistoryStartedAt = coverage.StartedAt
	response.HistoryCoverageStatus = coverage.Status
	response.HistoryCoverageReasons = coverage.Reasons
	response.HistoryExpectedInterval = expectedInterval
	response.HistoryMaxGapSeconds = coverage.MaxGapSeconds
	if latestObservedAt == nil || now.Sub(*latestObservedAt) > loginNodeGovernanceFreshAge {
		response.Status = "degraded"
		response.Message = "数据库中的登录节点治理采样已延迟"
	}
	if coverage.Status != "complete" {
		response.Status = "degraded"
		response.Message = strings.TrimSpace(strings.Join([]string{response.Message, "7 天历史覆盖不完整"}, "; "))
	}
	c.JSON(http.StatusOK, response)
}

func loginNodeGovernanceHistoryStart(series []MonitoringRangeSeries) *time.Time {
	var oldest *time.Time
	for _, item := range series {
		for _, point := range item.Points {
			if oldest == nil || point.Timestamp.Before(*oldest) {
				value := point.Timestamp
				oldest = &value
			}
		}
	}
	return oldest
}

func loadLoginNodeGovernanceReadModel(clusterID *uint, historyStartedAt time.Time, now time.Time) ([]MonitoringInstantSample, []MonitoringRangeSeries, *time.Time, []models.PlatformVariableSample, int, error) {
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND key = ? AND enabled = ?", platformVariableDefinitionSource, loginNodeGovernanceVariableKey, true).First(&variable).Error; err != nil {
		return nil, nil, nil, nil, 0, err
	}
	query := database.DB.Where("variable_id = ? AND observed_at >= ? AND observed_at <= ?", variable.ID, historyStartedAt, now)
	if clusterID != nil {
		query = query.Where("cluster_id = ?", *clusterID)
	}
	var rows []models.PlatformVariableSample
	if err := query.Order("observed_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, nil, nil, nil, 0, err
	}
	current, series, latest := loginNodeGovernanceSamplesFromRows(rows, now)
	policy, _ := configMap(variable.Config, "sample_policy")
	interval := configInt(policy, "history_interval_seconds", 60)
	if interval <= 0 {
		interval = 60
	}
	return current, series, latest, rows, interval, nil
}

func loginNodeGovernanceSamplesFromRows(rows []models.PlatformVariableSample, now time.Time) ([]MonitoringInstantSample, []MonitoringRangeSeries, *time.Time) {
	latest := map[string]MonitoringInstantSample{}
	seriesByKey := map[string]*MonitoringRangeSeries{}
	seriesPointKeys := map[string]map[int64]struct{}{}
	var latestObservedAt *time.Time
	for _, row := range rows {
		labels := loginNodeStringLabels(row.Labels)
		metricName := labels["__name__"]
		if metricName == "" || row.ValueNumber == nil {
			continue
		}
		observedAt := row.ObservedAt
		if latestObservedAt == nil || observedAt.After(*latestObservedAt) {
			value := observedAt
			latestObservedAt = &value
		}
		identity := loginNodeMetricIdentity(labels)
		instant := MonitoringInstantSample{Metric: labels, Value: *row.ValueNumber, ObservedAt: &observedAt}
		if previous, ok := latest[identity]; !ok || previous.ObservedAt == nil || observedAt.After(*previous.ObservedAt) {
			latest[identity] = instant
		}
		if !loginNodeGovernanceHistoryMetric(metricName) {
			continue
		}
		appendLoginNodeGovernancePoint(seriesByKey, seriesPointKeys, identity, labels, observedAt, *row.ValueNumber)
		if metricName == "node_ext_login_node_audit_user_violation" {
			timestampLabels := make(map[string]string, len(labels))
			for key, value := range labels {
				timestampLabels[key] = value
			}
			timestampLabels["__name__"] = loginNodeGovernanceViolationSampleTimestampMetric
			timestampIdentity := loginNodeMetricIdentity(timestampLabels)
			appendLoginNodeGovernancePoint(seriesByKey, seriesPointKeys, timestampIdentity, timestampLabels, observedAt, float64(observedAt.Unix()))
		}
	}
	current := make([]MonitoringInstantSample, 0, len(latest))
	for _, sample := range latest {
		if sample.ObservedAt == nil {
			continue
		}
		maxAge := 10 * time.Minute
		if sample.Metric["user"] != "" {
			maxAge = loginNodeGovernanceFreshAge
		}
		if now.Sub(*sample.ObservedAt) <= maxAge {
			current = append(current, sample)
		}
	}
	series := make([]MonitoringRangeSeries, 0, len(seriesByKey))
	for _, item := range seriesByKey {
		series = append(series, *item)
	}
	return current, series, latestObservedAt
}

func appendLoginNodeGovernancePoint(series map[string]*MonitoringRangeSeries, pointKeys map[string]map[int64]struct{}, identity string, labels map[string]string, observedAt time.Time, value float64) {
	item := series[identity]
	if item == nil {
		item = &MonitoringRangeSeries{Metric: labels, Points: []MonitoringRangePoint{}}
		series[identity] = item
		pointKeys[identity] = map[int64]struct{}{}
	}
	timestampKey := observedAt.UnixNano()
	if _, exists := pointKeys[identity][timestampKey]; exists {
		return
	}
	pointKeys[identity][timestampKey] = struct{}{}
	item.Points = append(item.Points, MonitoringRangePoint{Timestamp: observedAt, Value: value})
}

func loginNodeGovernanceHistoryMetric(metricName string) bool {
	switch metricName {
	case "node_ext_login_node_audit_user_violation", "node_ext_login_node_audit_user_cpu_percent", "node_ext_login_node_audit_user_memory_percent", "node_ext_login_node_audit_user_processes", "node_ext_login_node_audit_user_violation_seconds", "node_ext_login_node_audit_last_action_timestamp_seconds":
		return true
	default:
		return false
	}
}

func loginNodeStringLabels(labels models.JSONB) map[string]string {
	result := make(map[string]string, len(labels))
	for key, value := range labels {
		result[key] = fmt.Sprint(value)
	}
	return result
}

func loginNodeMetricIdentity(labels map[string]string) string {
	encoded, _ := json.Marshal(labels)
	return string(encoded)
}

func optionalUintQuery(c *gin.Context, key string) (*uint, error) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return nil, nil
	}
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || value == 0 {
		return nil, fmt.Errorf("%s must be a positive integer", key)
	}
	converted := uint(value)
	return &converted, nil
}

func emptyLoginNodeGovernanceResponse(message string) LoginNodeGovernanceResponse {
	now := time.Now()
	return LoginNodeGovernanceResponse{
		Summary: LoginNodeGovernanceSummary{},
		Nodes:   []LoginNodeGovernanceNode{}, Violations: []LoginNodeGovernanceViolation{}, Processes: []LoginNodeGovernanceProcess{}, ViolationHistory: []LoginNodeGovernanceViolationHistory{}, CleanupHistory: []LoginNodeGovernanceCleanupHistory{},
		HistoryStartedAt: now.Add(-7 * 24 * time.Hour), HistoryRequestedAt: now.Add(-7 * 24 * time.Hour), HistoryCoverageStatus: "unknown",
		HistoryCoverageReasons: []string{"7 天窗口内没有可识别登录节点采样"}, HistoryExpectedInterval: 60,
		Status: "no_data", Message: message, GeneratedAt: now,
	}
}

func buildLoginNodeGovernanceResponse(samples []MonitoringInstantSample, now time.Time) LoginNodeGovernanceResponse {
	nodes := map[string]*LoginNodeGovernanceNode{}
	violations := map[string]*loginNodeCurrentViolation{}
	processes := map[string]*loginNodeCurrentProcess{}
	for _, sample := range samples {
		metricName := sample.Metric["__name__"]
		clusterCode := loginNodeFirstNonEmpty(sample.Metric["site"], sample.Metric["cluster"])
		hostname := loginNodeFirstNonEmpty(sample.Metric["hostname"], strings.Split(sample.Metric["instance"], ":")[0])
		if hostname == "" {
			continue
		}
		nodeKey := clusterCode + "\x00" + hostname
		node := nodes[nodeKey]
		if node == nil {
			node = &LoginNodeGovernanceNode{ClusterCode: clusterCode, Hostname: hostname, Instance: sample.Metric["instance"]}
			nodes[nodeKey] = node
		}
		if newerObservedAt(sample.ObservedAt, node.ObservedAt) {
			node.ObservedAt = sample.ObservedAt
		}
		switch metricName {
		case "node_ext_login_node_audit_info":
			node.ActionMode = sample.Metric["action_mode"]
			node.AuditEnabled = boolValue(sample.Value > 0)
		case "node_ext_login_node_audit_last_run_timestamp_seconds":
			lastRun := time.Unix(int64(sample.Value), 0)
			node.LastRunAt = &lastRun
		case "node_ext_login_node_audit_host_cpu_percent":
			node.CPUPercent = floatValue(sample.Value)
		case "node_ext_login_node_audit_host_cpu_threshold_percent":
			node.CPUThresholdPercent = floatValue(sample.Value)
		case "node_ext_login_node_audit_host_memory_percent":
			node.MemoryPercent = floatValue(sample.Value)
		case "node_ext_login_node_audit_host_memory_threshold_percent":
			node.MemoryThresholdPercent = floatValue(sample.Value)
		case "node_ext_login_node_audit_violating_users":
			node.ViolatingUsers = intValue(int(sample.Value))
		case "node_ext_login_node_audit_actions_total":
			if sample.Metric["action"] == "cleanup" {
				switch sample.Metric["result"] {
				case "success":
					addOptionalFloat(&node.SuccessfulCleanups, sample.Value)
				case "failed":
					addOptionalFloat(&node.FailedCleanups, sample.Value)
				case "skipped":
					addOptionalFloat(&node.SkippedCleanups, sample.Value)
				}
			}
		case "node_ext_login_node_audit_last_action_timestamp_seconds":
			if sample.Metric["action"] == "cleanup" && sample.Value > 0 {
				actionAt := time.Unix(int64(sample.Value), 0)
				if node.LastCleanupAt == nil || actionAt.After(*node.LastCleanupAt) {
					node.LastCleanupAt = &actionAt
					node.LastCleanupResult = sample.Metric["result"]
					node.LastCleanupReason = sample.Metric["reason"]
				}
				if sample.Metric["result"] == "success" && (node.LastSuccessfulCleanupAt == nil || actionAt.After(*node.LastSuccessfulCleanupAt)) {
					node.LastSuccessfulCleanupAt = &actionAt
				}
			}
		}

		username := sample.Metric["user"]
		if username == "" {
			continue
		}
		violationKey := nodeKey + "\x00" + username
		if strings.Contains(metricName, "_process_") {
			processKey := violationKey + "\x00" + sample.Metric["uid"] + "\x00" + sample.Metric["pid"] + "\x00" + sample.Metric["starttime"]
			process := processes[processKey]
			if process == nil {
				process = &loginNodeCurrentProcess{ClusterCode: clusterCode, Hostname: hostname, Username: username, UID: sample.Metric["uid"], PID: sample.Metric["pid"], StartTime: sample.Metric["starttime"]}
				processes[processKey] = process
			}
			if newerObservedAt(sample.ObservedAt, process.ObservedAt) {
				process.ObservedAt = sample.ObservedAt
			}
			switch metricName {
			case "node_ext_login_node_audit_process_info":
				process.Command = strings.TrimSpace(sample.Metric["command"])
			case "node_ext_login_node_audit_process_cpu_cores_percent":
				process.CPUCorePercent = floatValue(sample.Value)
			case "node_ext_login_node_audit_process_cpu_host_percent":
				process.CPUHostPercent = floatValue(sample.Value)
			case "node_ext_login_node_audit_process_memory_percent":
				process.MemoryPercent = floatValue(sample.Value)
			case "node_ext_login_node_audit_process_rss_bytes":
				process.RSSBytes = floatValue(sample.Value)
			}
			continue
		}
		violation := violations[violationKey]
		if violation == nil {
			violation = &loginNodeCurrentViolation{LoginNodeGovernanceViolation: LoginNodeGovernanceViolation{ClusterCode: clusterCode, Hostname: hostname, Username: username, UID: sample.Metric["uid"], Reasons: []string{}}}
			violations[violationKey] = violation
		}
		if newerObservedAt(sample.ObservedAt, violation.ObservedAt) {
			violation.ObservedAt = sample.ObservedAt
		}
		switch metricName {
		case "node_ext_login_node_audit_user_violation":
			if sample.Value > 0 {
				violation.Violation = true
				violation.Reasons = mergeReasonLabels(violation.Reasons, sample.Metric["reasons"])
			}
		case "node_ext_login_node_audit_user_cpu_percent":
			violation.CPUPercent = floatValue(sample.Value)
		case "node_ext_login_node_audit_user_memory_percent":
			violation.MemoryPercent = floatValue(sample.Value)
		case "node_ext_login_node_audit_user_processes":
			switch sample.Metric["type"] {
			case "actionable":
				violation.ActionableProcessCount = intValue(int(sample.Value))
			case "total", "":
				violation.TotalProcessCount = intValue(int(sample.Value))
				violation.ProcessCount = intValue(int(sample.Value))
			}
		case "node_ext_login_node_audit_user_violation_seconds":
			violation.DurationSeconds = floatValue(sample.Value)
		}
	}

	response := LoginNodeGovernanceResponse{
		Summary: LoginNodeGovernanceSummary{},
		Nodes:   make([]LoginNodeGovernanceNode, 0, len(nodes)), Violations: make([]LoginNodeGovernanceViolation, 0, len(violations)), Processes: []LoginNodeGovernanceProcess{}, ViolationHistory: []LoginNodeGovernanceViolationHistory{}, CleanupHistory: []LoginNodeGovernanceCleanupHistory{},
		Status: "normal", GeneratedAt: now,
	}
	for _, node := range nodes {
		node.ScriptStatus = loginNodeScriptStatus(node.LastRunAt, now)
		response.Nodes = append(response.Nodes, *node)
		response.Summary.NodeCount++
		if node.ScriptStatus == "healthy" {
			response.Summary.HealthyNodeCount++
		} else if node.ScriptStatus == "unknown" {
			response.Summary.UnknownStatusNodes++
		}
		if node.AuditEnabled == nil {
			response.Summary.UnknownModeNodes++
		} else if *node.AuditEnabled && node.ActionMode == "kill" {
			response.Summary.AutoCleanupNodes++
		} else {
			response.Summary.ObserveOnlyNodes++
		}
		if node.ViolatingUsers != nil {
			if response.Summary.ViolatingUsers == nil {
				response.Summary.ViolatingUsers = intValue(0)
			}
			*response.Summary.ViolatingUsers += *node.ViolatingUsers
		}
		response.Summary.MaxCPUPercent = maxOptionalFloat(response.Summary.MaxCPUPercent, node.CPUPercent)
		response.Summary.MaxMemoryPercent = maxOptionalFloat(response.Summary.MaxMemoryPercent, node.MemoryPercent)
		if node.SuccessfulCleanups != nil {
			addOptionalFloat(&response.Summary.SuccessfulCleanups, *node.SuccessfulCleanups)
		}
		if node.FailedCleanups != nil {
			addOptionalFloat(&response.Summary.FailedCleanups, *node.FailedCleanups)
		}
		if node.SkippedCleanups != nil {
			addOptionalFloat(&response.Summary.SkippedCleanups, *node.SkippedCleanups)
		}
		if node.LastCleanupAt != nil && (response.Summary.LastCleanupAt == nil || node.LastCleanupAt.After(*response.Summary.LastCleanupAt)) {
			response.Summary.LastCleanupAt = node.LastCleanupAt
			response.Summary.LastCleanupResult = node.LastCleanupResult
			response.Summary.LastCleanupReason = node.LastCleanupReason
		}
		if node.LastSuccessfulCleanupAt != nil && (response.Summary.LastSuccessfulCleanupAt == nil || node.LastSuccessfulCleanupAt.After(*response.Summary.LastSuccessfulCleanupAt)) {
			response.Summary.LastSuccessfulCleanupAt = node.LastSuccessfulCleanupAt
		}
	}
	for _, violation := range violations {
		if violation.Violation {
			response.Violations = append(response.Violations, violation.LoginNodeGovernanceViolation)
		}
	}
	response.Processes = aggregateLoginNodeProcesses(processes, violations)
	sort.Slice(response.Nodes, func(i, j int) bool {
		if response.Nodes[i].ClusterCode == response.Nodes[j].ClusterCode {
			return response.Nodes[i].Hostname < response.Nodes[j].Hostname
		}
		return response.Nodes[i].ClusterCode < response.Nodes[j].ClusterCode
	})
	sort.Slice(response.Violations, func(i, j int) bool {
		if response.Violations[i].ClusterCode != response.Violations[j].ClusterCode {
			return response.Violations[i].ClusterCode < response.Violations[j].ClusterCode
		}
		if response.Violations[i].Hostname != response.Violations[j].Hostname {
			return response.Violations[i].Hostname < response.Violations[j].Hostname
		}
		return response.Violations[i].Username < response.Violations[j].Username
	})
	if len(response.Nodes) == 0 {
		response.Status = "no_data"
		response.Message = "没有读取到登录节点审计指标"
	}
	return response
}

func loginNodeScriptStatus(lastRun *time.Time, now time.Time) string {
	if lastRun == nil {
		return "unknown"
	}
	age := now.Sub(*lastRun)
	if age <= loginNodeGovernanceFreshAge {
		return "healthy"
	}
	if age <= loginNodeGovernanceOfflineAge {
		return "stale"
	}
	return "offline"
}

func newerObservedAt(candidate *time.Time, current *time.Time) bool {
	return candidate != nil && (current == nil || candidate.After(*current))
}

func mergeReasonLabels(current []string, raw string) []string {
	seen := map[string]bool{}
	for _, item := range current {
		seen[item] = true
	}
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item != "" && !seen[item] {
			current = append(current, item)
			seen[item] = true
		}
	}
	sort.Strings(current)
	return current
}

func loginNodeFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func aggregateLoginNodeProcesses(processes map[string]*loginNodeCurrentProcess, violations map[string]*loginNodeCurrentViolation) []LoginNodeGovernanceProcess {
	groups := map[string]*LoginNodeGovernanceProcess{}
	for _, process := range processes {
		violationKey := process.ClusterCode + "\x00" + process.Hostname + "\x00" + process.Username
		violation := violations[violationKey]
		if violation == nil || !violation.Violation {
			continue
		}
		command := strings.TrimSpace(process.Command)
		if command == "" {
			command = "（命令未提供）"
		}
		groupKey := violationKey + "\x00" + command
		group := groups[groupKey]
		if group == nil {
			group = &LoginNodeGovernanceProcess{
				ClusterCode: process.ClusterCode, Hostname: process.Hostname, Username: process.Username,
				UID: process.UID, Command: command,
			}
			groups[groupKey] = group
		}
		group.ProcessCount++
		if process.CPUCorePercent != nil {
			addOptionalFloat(&group.CPUCorePercent, *process.CPUCorePercent)
		}
		if process.CPUHostPercent != nil {
			addOptionalFloat(&group.CPUHostPercent, *process.CPUHostPercent)
		}
		if process.MemoryPercent != nil {
			addOptionalFloat(&group.MemoryPercent, *process.MemoryPercent)
		}
		if process.RSSBytes != nil {
			addOptionalFloat(&group.RSSBytes, *process.RSSBytes)
		}
		if newerObservedAt(process.ObservedAt, group.ObservedAt) {
			group.ObservedAt = process.ObservedAt
		}
	}
	result := make([]LoginNodeGovernanceProcess, 0, len(groups))
	for _, group := range groups {
		result = append(result, *group)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ClusterCode != result[j].ClusterCode {
			return result[i].ClusterCode < result[j].ClusterCode
		}
		if result[i].Hostname != result[j].Hostname {
			return result[i].Hostname < result[j].Hostname
		}
		if result[i].Username != result[j].Username {
			return result[i].Username < result[j].Username
		}
		return result[i].Command < result[j].Command
	})
	return result
}

func buildLoginNodeGovernanceHistory(series []MonitoringRangeSeries) ([]LoginNodeGovernanceViolationHistory, []LoginNodeGovernanceCleanupHistory) {
	snapshots := map[string]*loginNodeViolationSnapshot{}
	cleanupByKey := map[string]LoginNodeGovernanceCleanupHistory{}
	actualSampleTimes := map[string]time.Time{}
	for _, item := range series {
		if item.Metric["__name__"] != loginNodeGovernanceViolationSampleTimestampMetric {
			continue
		}
		clusterCode := loginNodeFirstNonEmpty(item.Metric["site"], item.Metric["cluster"])
		hostname := loginNodeFirstNonEmpty(item.Metric["hostname"], strings.Split(item.Metric["instance"], ":")[0])
		identity := clusterCode + "\x00" + hostname + "\x00" + item.Metric["user"] + "\x00" + item.Metric["uid"]
		for _, point := range item.Points {
			actualSampleTimes[identity+"\x00"+strconv.FormatInt(point.Timestamp.Unix(), 10)] = time.Unix(int64(point.Value), 0)
		}
	}
	for _, item := range series {
		metricName := item.Metric["__name__"]
		if metricName == loginNodeGovernanceViolationSampleTimestampMetric {
			continue
		}
		clusterCode := loginNodeFirstNonEmpty(item.Metric["site"], item.Metric["cluster"])
		hostname := loginNodeFirstNonEmpty(item.Metric["hostname"], strings.Split(item.Metric["instance"], ":")[0])
		if metricName == "node_ext_login_node_audit_last_action_timestamp_seconds" {
			if item.Metric["action"] != "cleanup" {
				continue
			}
			for _, point := range item.Points {
				if point.Value <= 0 {
					continue
				}
				actionAt := time.Unix(int64(point.Value), 0)
				key := clusterCode + "\x00" + hostname + "\x00" + strconv.FormatInt(actionAt.Unix(), 10) + "\x00" + item.Metric["result"] + "\x00" + item.Metric["reason"]
				cleanupByKey[key] = LoginNodeGovernanceCleanupHistory{ClusterCode: clusterCode, Hostname: hostname, ActionAt: actionAt, Result: item.Metric["result"], Reason: item.Metric["reason"]}
			}
			continue
		}

		username := item.Metric["user"]
		if hostname == "" || username == "" {
			continue
		}
		for _, point := range item.Points {
			identity := clusterCode + "\x00" + hostname + "\x00" + username + "\x00" + item.Metric["uid"]
			actualSampleTime, ok := actualSampleTimes[identity+"\x00"+strconv.FormatInt(point.Timestamp.Unix(), 10)]
			if !ok {
				continue
			}
			key := identity + "\x00" + strconv.FormatInt(actualSampleTime.Unix(), 10)
			snapshot := snapshots[key]
			if snapshot == nil {
				snapshot = &loginNodeViolationSnapshot{LoginNodeGovernanceViolation: LoginNodeGovernanceViolation{ClusterCode: clusterCode, Hostname: hostname, Username: username, UID: item.Metric["uid"], Reasons: []string{}}, ObservedAtValue: actualSampleTime}
				snapshots[key] = snapshot
			}
			switch metricName {
			case "node_ext_login_node_audit_user_violation":
				if point.Value > 0 {
					snapshot.Violation = true
					snapshot.Reasons = mergeReasonLabels(snapshot.Reasons, item.Metric["reasons"])
				}
			case "node_ext_login_node_audit_user_cpu_percent":
				snapshot.CPUPercent = floatValue(point.Value)
			case "node_ext_login_node_audit_user_memory_percent":
				snapshot.MemoryPercent = floatValue(point.Value)
			case "node_ext_login_node_audit_user_violation_seconds":
				snapshot.DurationSeconds = floatValue(point.Value)
			case "node_ext_login_node_audit_user_processes":
				if item.Metric["type"] == "actionable" {
					snapshot.ActionableProcessCount = intValue(int(point.Value))
				} else if item.Metric["type"] == "total" || item.Metric["type"] == "" {
					snapshot.TotalProcessCount = intValue(int(point.Value))
				}
			}
		}
	}

	ordered := make([]*loginNodeViolationSnapshot, 0, len(snapshots))
	for _, snapshot := range snapshots {
		if snapshot.Violation {
			ordered = append(ordered, snapshot)
		}
	}
	sort.Slice(ordered, func(i, j int) bool {
		left := ordered[i]
		right := ordered[j]
		leftKey := left.ClusterCode + "\x00" + left.Hostname + "\x00" + left.Username + "\x00" + left.UID
		rightKey := right.ClusterCode + "\x00" + right.Hostname + "\x00" + right.Username + "\x00" + right.UID
		if leftKey != rightKey {
			return leftKey < rightKey
		}
		return left.ObservedAtValue.Before(right.ObservedAtValue)
	})

	history := make([]LoginNodeGovernanceViolationHistory, 0)
	var previous *loginNodeViolationSnapshot
	for _, snapshot := range ordered {
		durationReset := previous != nil && snapshot.DurationSeconds != nil && previous.DurationSeconds != nil && *snapshot.DurationSeconds < *previous.DurationSeconds
		newEpisode := previous == nil || previous.ClusterCode != snapshot.ClusterCode || previous.Hostname != snapshot.Hostname || previous.Username != snapshot.Username || previous.UID != snapshot.UID || snapshot.ObservedAtValue.Sub(previous.ObservedAtValue) > 5*time.Minute || durationReset
		if newEpisode {
			history = append(history, LoginNodeGovernanceViolationHistory{
				ClusterCode: snapshot.ClusterCode, Hostname: snapshot.Hostname, Username: snapshot.Username, UID: snapshot.UID,
				Reasons: append([]string{}, snapshot.Reasons...), StartedAt: snapshot.ObservedAtValue, EndedAt: snapshot.ObservedAtValue, SampleCount: 1,
				MaxCPUPercent: snapshot.CPUPercent, MaxMemoryPercent: snapshot.MemoryPercent, MaxDurationSeconds: snapshot.DurationSeconds,
				MaxTotalProcesses: snapshot.TotalProcessCount, MaxActionableProcesses: snapshot.ActionableProcessCount,
			})
		} else {
			event := &history[len(history)-1]
			event.EndedAt = snapshot.ObservedAtValue
			event.SampleCount++
			event.Reasons = mergeReasonLabels(event.Reasons, strings.Join(snapshot.Reasons, ","))
			event.MaxCPUPercent = maxOptionalFloat(event.MaxCPUPercent, snapshot.CPUPercent)
			event.MaxMemoryPercent = maxOptionalFloat(event.MaxMemoryPercent, snapshot.MemoryPercent)
			event.MaxDurationSeconds = maxOptionalFloat(event.MaxDurationSeconds, snapshot.DurationSeconds)
			event.MaxTotalProcesses = maxOptionalInt(event.MaxTotalProcesses, snapshot.TotalProcessCount)
			event.MaxActionableProcesses = maxOptionalInt(event.MaxActionableProcesses, snapshot.ActionableProcessCount)
		}
		previous = snapshot
	}

	cleanup := make([]LoginNodeGovernanceCleanupHistory, 0, len(cleanupByKey))
	for _, action := range cleanupByKey {
		cleanup = append(cleanup, action)
		if action.Result != "success" {
			continue
		}
		candidate := -1
		for index := range history {
			event := &history[index]
			if event.ClusterCode == action.ClusterCode && event.Hostname == action.Hostname && !action.ActionAt.Before(event.StartedAt) && !action.ActionAt.After(event.EndedAt.Add(90*time.Second)) {
				if candidate >= 0 {
					candidate = -2
					break
				}
				candidate = index
			}
		}
		if candidate >= 0 {
			actionAt := action.ActionAt
			history[candidate].HandledAt = &actionAt
		}
	}
	sort.Slice(history, func(i, j int) bool { return history[i].StartedAt.After(history[j].StartedAt) })
	sort.Slice(cleanup, func(i, j int) bool { return cleanup[i].ActionAt.After(cleanup[j].ActionAt) })
	if len(history) > 200 {
		history = history[:200]
	}
	if len(cleanup) > 100 {
		cleanup = cleanup[:100]
	}
	return history, cleanup
}
