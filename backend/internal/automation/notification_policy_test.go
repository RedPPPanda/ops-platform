package automation

import (
	"strings"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestNotificationIdempotencyKeyOncePerJob(t *testing.T) {
	run := &models.AutomationWorkflowRun{ID: 99, WorkflowID: 9, Context: models.JSONB{
		"load_job": models.JSONB{"cluster": models.JSONB{"code": "hanhai25"}, "job": models.JSONB{"job_id": "180942"}},
	}}
	node := Node{ID: "send_email", Config: models.JSONB{
		"delivery_policy": "once_per_key", "deduplication_key": "{{ load_job.cluster.code }}:{{ load_job.job.job_id }}",
	}}
	got, err := notificationIdempotencyKey(run, node)
	if err != nil {
		t.Fatal(err)
	}
	if got != "automation:9:send_email:hanhai25:180942" {
		t.Fatalf("unexpected idempotency key: %s", got)
	}
}

func TestNotificationIdempotencyKeyOncePerIntervalIncludesAnomalyType(t *testing.T) {
	run := &models.AutomationWorkflowRun{ID: 99, WorkflowID: 9, Context: models.JSONB{
		"trigger":  models.JSONB{"alert_rule_key": "job-health-idle-sustained"},
		"load_job": models.JSONB{"cluster": models.JSONB{"code": "hanhai25"}, "job": models.JSONB{"job_id": "180942"}},
	}}
	node := Node{ID: "send_email", Config: models.JSONB{
		"delivery_policy": "once_per_interval", "deduplication_key": "{{ load_job.cluster.code }}:{{ load_job.job.job_id }}:{{ trigger.alert_rule_key }}",
		"repeat_interval_seconds": 3600,
	}}
	got, err := notificationIdempotencyKey(run, node)
	if err != nil {
		t.Fatal(err)
	}
	if got != "automation:9:send_email:hanhai25:180942:job-health-idle-sustained" {
		t.Fatalf("unexpected idempotency key: %s", got)
	}
	if interval := notificationRepeatIntervalSeconds(node); interval != 3600 {
		t.Fatalf("repeat interval = %d, want 3600", interval)
	}
}

func TestNotificationCooldownKeyDoesNotContainLocalIDs(t *testing.T) {
	run := &models.AutomationWorkflowRun{ID: 99, WorkflowID: 9, Context: models.JSONB{
		"trigger":  models.JSONB{"alert_rule_key": "job-health-idle-sustained"},
		"load_job": models.JSONB{"cluster": models.JSONB{"code": "hanhai25"}, "job": models.JSONB{"job_id": "180942"}},
	}}
	node := Node{ID: "send_email", Config: models.JSONB{
		"delivery_policy":   "once_per_interval",
		"deduplication_key": "{{ load_job.cluster.code }}:{{ load_job.job.job_id }}:{{ trigger.alert_rule_key }}",
		"cooldown_key":      "job-health-email:v1:{{ load_job.cluster.code }}:{{ load_job.job.job_id }}:{{ trigger.alert_rule_key }}",
	}}
	got, err := notificationIdempotencyKey(run, node)
	if err != nil {
		t.Fatal(err)
	}
	if got != "automation:cooldown:job-health-email:v1:hanhai25:180942:job-health-idle-sustained" {
		t.Fatalf("unexpected cooldown key: %s", got)
	}
}

func TestNotificationRepeatIntervalDefaultsToSevenDays(t *testing.T) {
	node := Node{Config: models.JSONB{"delivery_policy": "once_per_interval"}}
	if got := notificationRepeatIntervalSeconds(node); got != 604800 {
		t.Fatalf("repeat interval = %d, want 604800", got)
	}
	node.Config["repeat_interval_seconds"] = 0
	if got := notificationRepeatIntervalSeconds(node); got != 604800 {
		t.Fatalf("invalid repeat interval = %d, want safe default 604800", got)
	}
}

func TestJobResourceNoticeDoesNotExposeInternalStatus(t *testing.T) {
	title, summary, reason := jobResourceNotice(models.JobCurrent{Health: "idle"})
	if title != "计算资源持续低利用" || !strings.Contains(summary, "超算中心监控系统") || !strings.Contains(summary, "过去 6 小时") || !strings.Contains(reason, "过去 6 小时") {
		t.Fatalf("unexpected notice: %q %q %q", title, summary, reason)
	}
}

func TestJobWorkdirUsesConfiguredVariableCandidates(t *testing.T) {
	job := models.JobCurrent{Values: models.JSONB{"job.workdir": "/home/user/project"}}
	if got := jobWorkdir(job); got != "/home/user/project" {
		t.Fatalf("jobWorkdir() = %q", got)
	}
}

func TestJobWorkdirHasReadableFallback(t *testing.T) {
	if got := jobWorkdir(models.JobCurrent{}); got != "暂无数据" {
		t.Fatalf("jobWorkdir() = %q", got)
	}
}

func TestJobResourceNoticeDescribesCPUOverrun(t *testing.T) {
	allocated := 8.0
	title, _, reason := jobResourceNotice(models.JobCurrent{Health: "overloaded", CPU: 10.5, AllocatedCPU: &allocated})
	if title != "CPU 资源使用超出申请量" || !strings.Contains(reason, "连续 30 分钟") || !strings.Contains(reason, "10.5") || !strings.Contains(reason, "8.0") {
		t.Fatalf("unexpected overrun notice: %q %q", title, reason)
	}
}

func TestFormatJobResourceUsageIncludesRequestedAndSixHourAverage(t *testing.T) {
	allocatedCPU, averageCPU := 10.0, 0.93
	got := formatJobResourceUsage(models.JobCurrent{AllocatedCPU: &allocatedCPU}, jobResourceUsageWindow{Samples: 120, AverageCPU: &averageCPU})
	for _, expected := range []string{"申请 CPU：10.0 个核心", "平均 CPU 使用：0.9 个核心", "9.3%"} {
		if !strings.Contains(got, expected) {
			t.Fatalf("expected %q in %q", expected, got)
		}
	}
}

func TestFormatJobResourceUsageIncludesOverrunWindowAndPeak(t *testing.T) {
	allocatedCPU, averageCPU, peakCPU := 8.0, 10.2, 11.5
	got := formatJobResourceUsageWindow(models.JobCurrent{AllocatedCPU: &allocatedCPU}, jobResourceUsageWindow{
		Samples: 5, AverageCPU: &averageCPU, PeakCPU: &peakCPU,
	}, "告警前连续 30 分钟", true)
	for _, expected := range []string{"申请 CPU：8.0 个核心", "平均 CPU 使用：10.2 个核心", "峰值 CPU 使用：11.5 个核心"} {
		if !strings.Contains(got, expected) {
			t.Fatalf("expected %q in %q", expected, got)
		}
	}
}

func TestFormatJobResourceUsageIncludesGPUAverage(t *testing.T) {
	allocatedGPU, averageGPU, averageProcesses := 2.0, 17.5, 1.5
	got := formatJobResourceUsage(models.JobCurrent{AllocatedGPU: &allocatedGPU}, jobResourceUsageWindow{Samples: 120, AverageGPUPercentage: &averageGPU, AverageGPUProcesses: &averageProcesses})
	for _, expected := range []string{"申请 GPU：2 张", "平均 GPU 利用率：17.5%", "平均 GPU 计算进程数：1.5"} {
		if !strings.Contains(got, expected) {
			t.Fatalf("expected %q in %q", expected, got)
		}
	}
}

func TestFormatJobResourceUsageExplainsMissingGPUUtilization(t *testing.T) {
	allocatedGPU, averageProcesses := 1.0, 0.0
	got := formatJobResourceUsage(models.JobCurrent{AllocatedGPU: &allocatedGPU}, jobResourceUsageWindow{Samples: 120, AverageGPUProcesses: &averageProcesses})
	for _, expected := range []string{"未检测到 GPU 计算进程", "平均 GPU 计算进程数：0.0"} {
		if !strings.Contains(got, expected) {
			t.Fatalf("expected %q in %q", expected, got)
		}
	}
}
