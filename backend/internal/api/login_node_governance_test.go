package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func floatPtrForTest(value *float64) float64 {
	if value == nil {
		return -1
	}
	return *value
}
func intPtrForTest(value *int) int {
	if value == nil {
		return -1
	}
	return *value
}

func TestBuildLoginNodeGovernanceResponseSeparatesModeFromActions(t *testing.T) {
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.FixedZone("CST", 8*3600))
	observed := now.Add(-30 * time.Second)
	base := map[string]string{"site": "hanhai22", "hostname": "hanhai22-01", "instance": "hanhai22-01:9108"}
	sample := func(name string, value float64, labels map[string]string) MonitoringInstantSample {
		metric := map[string]string{}
		for key, item := range base {
			metric[key] = item
		}
		metric["__name__"] = name
		for key, item := range labels {
			metric[key] = item
		}
		return MonitoringInstantSample{Metric: metric, Value: value, ObservedAt: &observed}
	}

	response := buildLoginNodeGovernanceResponse([]MonitoringInstantSample{
		sample("node_ext_login_node_audit_info", 1, map[string]string{"action_mode": "kill"}),
		sample("node_ext_login_node_audit_last_run_timestamp_seconds", float64(now.Add(-90*time.Second).Unix()), nil),
		sample("node_ext_login_node_audit_host_cpu_percent", 18.5, nil),
		sample("node_ext_login_node_audit_host_cpu_threshold_percent", 50, nil),
		sample("node_ext_login_node_audit_host_memory_percent", 12.3, nil),
		sample("node_ext_login_node_audit_host_memory_threshold_percent", 30, nil),
		sample("node_ext_login_node_audit_violating_users", 1, nil),
		sample("node_ext_login_node_audit_actions_total", 17, map[string]string{"action": "cleanup", "result": "success", "reason": "exited_after_term"}),
		sample("node_ext_login_node_audit_actions_total", 2, map[string]string{"action": "cleanup", "result": "failed", "reason": "survived_sigkill"}),
		sample("node_ext_login_node_audit_actions_total", 1, map[string]string{"action": "cleanup", "result": "skipped", "reason": "identity_changed"}),
		sample("node_ext_login_node_audit_last_action_timestamp_seconds", float64(now.Add(-2*time.Minute).Unix()), map[string]string{"action": "cleanup", "result": "success", "reason": "exited_after_term"}),
		sample("node_ext_login_node_audit_user_violation", 1, map[string]string{"user": "user-a", "uid": "1001", "reasons": "user_cpu"}),
		sample("node_ext_login_node_audit_user_cpu_percent", 73, map[string]string{"user": "user-a", "uid": "1001"}),
		sample("node_ext_login_node_audit_user_processes", 4, map[string]string{"user": "user-a", "uid": "1001", "type": "total"}),
		sample("node_ext_login_node_audit_user_processes", 3, map[string]string{"user": "user-a", "uid": "1001", "type": "actionable"}),
		sample("node_ext_login_node_audit_process_info", 1, map[string]string{"user": "user-a", "uid": "1001", "pid": "11", "starttime": "101", "command": "python train.py"}),
		sample("node_ext_login_node_audit_process_cpu_cores_percent", 80, map[string]string{"user": "user-a", "uid": "1001", "pid": "11", "starttime": "101"}),
		sample("node_ext_login_node_audit_process_info", 1, map[string]string{"user": "user-a", "uid": "1001", "pid": "12", "starttime": "102", "command": "python train.py"}),
		sample("node_ext_login_node_audit_process_cpu_cores_percent", 60, map[string]string{"user": "user-a", "uid": "1001", "pid": "12", "starttime": "102"}),
	}, now)

	if response.Status != "normal" || len(response.Nodes) != 1 || len(response.Violations) != 1 {
		t.Fatalf("unexpected response shape: %#v", response)
	}
	if response.Summary.AutoCleanupNodes != 1 || response.Nodes[0].ScriptStatus != "healthy" {
		t.Fatalf("mode or script status not projected: %#v", response)
	}
	if intPtrForTest(response.Violations[0].ProcessCount) != 4 || intPtrForTest(response.Violations[0].TotalProcessCount) != 4 || intPtrForTest(response.Violations[0].ActionableProcessCount) != 3 || floatPtrForTest(response.Violations[0].CPUPercent) != 73 {
		t.Fatalf("user violation metrics not merged: %#v", response.Violations[0])
	}
	if floatPtrForTest(response.Summary.SuccessfulCleanups) != 17 || floatPtrForTest(response.Summary.FailedCleanups) != 2 || floatPtrForTest(response.Summary.SkippedCleanups) != 1 || response.Summary.LastCleanupResult != "success" {
		t.Fatalf("cleanup action metrics not projected: %#v", response.Summary)
	}
	if len(response.Processes) != 1 || response.Processes[0].ProcessCount != 2 || response.Processes[0].Command != "python train.py" || floatPtrForTest(response.Processes[0].CPUCorePercent) != 140 {
		t.Fatalf("same user command should be aggregated once: %#v", response.Processes)
	}
}

func TestLoginNodeScriptStatusUsesFreshnessThresholds(t *testing.T) {
	now := time.Now()
	healthy := now.Add(-2 * time.Minute)
	stale := now.Add(-8 * time.Minute)
	offline := now.Add(-16 * time.Minute)
	if got := loginNodeScriptStatus(&healthy, now); got != "healthy" {
		t.Fatalf("healthy status = %q", got)
	}
	if got := loginNodeScriptStatus(&stale, now); got != "stale" {
		t.Fatalf("stale status = %q", got)
	}
	if got := loginNodeScriptStatus(&offline, now); got != "offline" {
		t.Fatalf("offline status = %q", got)
	}
	if got := loginNodeScriptStatus(nil, now); got != "unknown" {
		t.Fatalf("unknown status = %q", got)
	}
}

func TestBuildLoginNodeGovernanceHistoryMergesRepeatedSamplesAndLinksUniqueCleanup(t *testing.T) {
	base := time.Date(2026, 9, 1, 18, 34, 0, 0, time.FixedZone("CST", 8*3600))
	metric := func(name string, extra map[string]string) map[string]string {
		labels := map[string]string{"__name__": name, "site": "hanhai22", "hostname": "hanhai22-02", "user": "user-a", "uid": "1001"}
		for key, value := range extra {
			labels[key] = value
		}
		return labels
	}
	points := func(values ...float64) []MonitoringRangePoint {
		result := make([]MonitoringRangePoint, 0, len(values))
		for index, value := range values {
			result = append(result, MonitoringRangePoint{Timestamp: base.Add(time.Duration(index) * time.Minute), Value: value})
		}
		return result
	}
	timestampPoints := func() []MonitoringRangePoint {
		result := make([]MonitoringRangePoint, 0, 4)
		for index := 0; index < 4; index++ {
			at := base.Add(time.Duration(index) * time.Minute)
			result = append(result, MonitoringRangePoint{Timestamp: at, Value: float64(at.Unix())})
		}
		return result
	}
	actionAt := base.Add(2*time.Minute + time.Second)
	history, cleanup := buildLoginNodeGovernanceHistory([]MonitoringRangeSeries{
		{Metric: metric(loginNodeGovernanceViolationSampleTimestampMetric, nil), Points: timestampPoints()},
		{Metric: metric("node_ext_login_node_audit_user_violation", map[string]string{"reasons": "user_cpu"}), Points: points(1, 1, 1, 1)},
		{Metric: metric("node_ext_login_node_audit_user_cpu_percent", nil), Points: points(55, 60, 72, 10)},
		{Metric: metric("node_ext_login_node_audit_user_memory_percent", nil), Points: points(8, 9, 10, 7)},
		{Metric: metric("node_ext_login_node_audit_user_violation_seconds", nil), Points: points(0, 60, 120, 0)},
		{Metric: metric("node_ext_login_node_audit_user_processes", map[string]string{"type": "total"}), Points: points(10, 11, 12, 4)},
		{Metric: metric("node_ext_login_node_audit_user_processes", map[string]string{"type": "actionable"}), Points: points(7, 8, 9, 2)},
		{Metric: metric("node_ext_login_node_audit_last_action_timestamp_seconds", map[string]string{"user": "", "uid": "", "action": "cleanup", "result": "success", "reason": "exited_after_term"}), Points: []MonitoringRangePoint{{Timestamp: base.Add(3 * time.Minute), Value: float64(actionAt.Unix())}}},
	})
	if len(history) != 2 {
		t.Fatalf("duration reset should split two episodes, got %#v", history)
	}
	if history[1].SampleCount != 3 || floatPtrForTest(history[1].MaxCPUPercent) != 72 || intPtrForTest(history[1].MaxTotalProcesses) != 12 || intPtrForTest(history[1].MaxActionableProcesses) != 9 {
		t.Fatalf("repeated samples were not merged: %#v", history[1])
	}
	if history[1].HandledAt == nil || !history[1].HandledAt.Equal(actionAt) {
		t.Fatalf("unique cleanup was not linked to the preceding event: %#v", history[1])
	}
	if len(cleanup) != 1 || cleanup[0].Result != "success" {
		t.Fatalf("cleanup history missing: %#v", cleanup)
	}
}

func TestLoginNodeGovernanceSamplesFromRowsBuildsCurrentAndHistoryReadModels(t *testing.T) {
	now := time.Date(2026, 9, 8, 16, 0, 0, 0, time.FixedZone("CST", 8*3600))
	labels := func(name string, extra models.JSONB) models.JSONB {
		result := models.JSONB{"__name__": name, "site": "hanhai22", "hostname": "login-01"}
		for key, value := range extra {
			result[key] = value
		}
		return result
	}
	value := func(number float64) *float64 { return &number }
	rows := []models.PlatformVariableSample{
		{Labels: labels("node_ext_login_node_audit_info", models.JSONB{"action_mode": "kill"}), ValueNumber: value(1), ObservedAt: now.Add(-time.Minute)},
		{Labels: labels("node_ext_login_node_audit_user_violation", models.JSONB{"user": "alice", "uid": "1001", "reasons": "user_cpu"}), ValueNumber: value(1), ObservedAt: now.Add(-time.Minute)},
		{Labels: labels("node_ext_login_node_audit_user_cpu_percent", models.JSONB{"user": "alice", "uid": "1001"}), ValueNumber: value(70), ObservedAt: now.Add(-time.Minute)},
		{Labels: labels("node_ext_login_node_audit_user_violation", models.JSONB{"user": "bob", "uid": "1002", "reasons": "user_mem"}), ValueNumber: value(1), ObservedAt: now.Add(-6 * time.Minute)},
	}
	current, series, latest := loginNodeGovernanceSamplesFromRows(rows, now)
	if latest == nil || !latest.Equal(now.Add(-time.Minute)) {
		t.Fatalf("latest observation = %v", latest)
	}
	if len(current) != 3 {
		t.Fatalf("stale user series should be excluded from current projection: %#v", current)
	}
	history, _ := buildLoginNodeGovernanceHistory(series)
	if len(history) != 2 {
		t.Fatalf("history must retain both user observations: %#v", history)
	}
}

func TestLoginNodeGovernanceMissingMetricsRemainUnknownAndRealZeroRemainsZero(t *testing.T) {
	now := time.Now()
	observed := now.Add(-time.Minute)
	sample := func(name string, value float64) MonitoringInstantSample {
		return MonitoringInstantSample{Metric: map[string]string{"__name__": name, "site": "site-a", "hostname": "login-1"}, Value: value, ObservedAt: &observed}
	}
	response := buildLoginNodeGovernanceResponse([]MonitoringInstantSample{
		sample("node_ext_login_node_audit_info", 1),
		sample("node_ext_login_node_audit_host_cpu_percent", 0),
	}, now)
	if response.Nodes[0].CPUPercent == nil || *response.Nodes[0].CPUPercent != 0 {
		t.Fatalf("explicit zero must remain known zero: %#v", response.Nodes[0].CPUPercent)
	}
	if response.Nodes[0].MemoryPercent != nil || response.Nodes[0].ViolatingUsers != nil || response.Summary.MaxMemoryPercent != nil {
		t.Fatalf("missing metrics must remain unknown: node=%#v summary=%#v", response.Nodes[0], response.Summary)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"memory_percent":null`) || !strings.Contains(string(encoded), `"max_memory_percent":null`) {
		t.Fatalf("missing metric should serialize as null, got %s", encoded)
	}
}

func TestLoginNodeGovernanceHistoryCoverageDetectsInternalAndBoundaryGaps(t *testing.T) {
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	row := func(at time.Time) models.PlatformVariableSample {
		value := float64(0)
		return models.PlatformVariableSample{Labels: models.JSONB{"__name__": "node_ext_login_node_audit_info", "site": "site-a", "hostname": "login-1"}, ValueNumber: &value, ObservedAt: at}
	}
	complete := assessLoginNodeGovernanceHistoryCoverage([]models.PlatformVariableSample{row(start), row(start.Add(time.Hour)), row(end)}, start, end, 3600)
	if complete.Status != "complete" {
		t.Fatalf("regular samples expected complete coverage: %#v", complete)
	}
	partialEnd := start.Add(7 * time.Hour)
	partial := assessLoginNodeGovernanceHistoryCoverage([]models.PlatformVariableSample{row(start), row(start.Add(time.Hour)), row(start.Add(5 * time.Hour)), row(partialEnd)}, start, partialEnd, 3600)
	if partial.Status != "partial" || len(partial.Reasons) == 0 || partial.MaxGapSeconds < int64(3*time.Hour/time.Second) {
		t.Fatalf("internal gap must mark partial and explain: %#v", partial)
	}
	boundaryEnd := start.Add(7 * time.Hour)
	boundary := assessLoginNodeGovernanceHistoryCoverage([]models.PlatformVariableSample{row(start.Add(5 * time.Hour)), row(boundaryEnd)}, start, boundaryEnd, 3600)
	if boundary.Status != "partial" || boundary.MaxGapSeconds != int64(2*time.Hour/time.Second) {
		t.Fatalf("missing leading coverage must be partial without reporting warm-up as an internal sample gap: %#v", boundary)
	}
	if len(boundary.Reasons) != 1 || !strings.Contains(boundary.Reasons[0], "历史尚未覆盖所选窗口起点") || strings.Contains(boundary.Reasons[0], "最大采样间隔") {
		t.Fatalf("leading history warm-up should have a distinct explanation: %#v", boundary.Reasons)
	}
	trailing := assessLoginNodeGovernanceHistoryCoverage([]models.PlatformVariableSample{row(start), row(start.Add(time.Hour))}, start, boundaryEnd, 3600)
	if trailing.Status != "partial" || trailing.MaxGapSeconds != int64(time.Hour/time.Second) || len(trailing.Reasons) != 1 || !strings.Contains(trailing.Reasons[0], "历史尚未覆盖所选窗口末端") {
		t.Fatalf("missing trailing coverage should be distinct from an internal gap: %#v", trailing)
	}
	unknown := assessLoginNodeGovernanceHistoryCoverage(nil, start, end, 60)
	if unknown.Status != "unknown" || len(unknown.Reasons) == 0 {
		t.Fatalf("empty history must be unknown: %#v", unknown)
	}
}

func TestLoginNodeGovernanceAPIRejectsDisabledFeatureBeforeDatabaseAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	navDir := filepath.Join(root, "ui-navigation")
	if err := os.MkdirAll(navDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(navDir, "admin.json"), []byte(`{"portal":"admin","version":1,"features":{"monitoring.login_node_governance":false},"items":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_ROOT", root)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("GET", "/api/v1/monitoring/login-node-governance", nil)
	GetLoginNodeGovernance(ctx)
	if recorder.Code != 404 || !strings.Contains(recorder.Body.String(), "feature is disabled") {
		t.Fatalf("disabled feature should be consistently unavailable before DB read: code=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
