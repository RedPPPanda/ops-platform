package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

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
	if response.Violations[0].ProcessCount != 4 || response.Violations[0].TotalProcessCount != 4 || response.Violations[0].ActionableProcessCount != 3 || response.Violations[0].CPUPercent != 73 {
		t.Fatalf("user violation metrics not merged: %#v", response.Violations[0])
	}
	if response.Summary.SuccessfulCleanups != 17 || response.Summary.FailedCleanups != 2 || response.Summary.SkippedCleanups != 1 || response.Summary.LastCleanupResult != "success" {
		t.Fatalf("cleanup action metrics not projected: %#v", response.Summary)
	}
	if len(response.Processes) != 1 || response.Processes[0].ProcessCount != 2 || response.Processes[0].Command != "python train.py" || response.Processes[0].CPUCorePercent != 140 {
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
	if history[1].SampleCount != 3 || history[1].MaxCPUPercent != 72 || history[1].MaxTotalProcesses != 12 || history[1].MaxActionableProcesses != 9 {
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
