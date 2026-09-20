package runtime

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func TestPostgresJobHealthDataSourceCorrelatesOnlyFreshRunningJobs(t *testing.T) {
	db := openExtensionIntegrationDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin integration transaction: %v", tx.Error)
	}
	defer tx.Rollback()

	var cluster models.Cluster
	if err := tx.Where("code = ?", "hanhai25").First(&cluster).Error; err != nil {
		t.Fatalf("load existing hanhai25 cluster: %v", err)
	}
	var rule models.AlertRule
	if err := tx.Where("key = ? AND enabled = ?", "job-health-overloaded-sustained", true).First(&rule).Error; err != nil {
		t.Fatalf("load existing job-health rule: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	suffix := strconv.FormatInt(now.UnixNano(), 10)
	testCases := []struct {
		name       string
		jobID      string
		labels     models.JSONB
		lastSeen   time.Time
		active     bool
		terminal   bool
		state      string
		wantRecord bool
	}{
		{
			name:       "fresh running array job",
			jobID:      "extension-test-fresh-" + suffix,
			labels:     models.JSONB{"job_id": "internal-fresh-" + suffix, "array_display_id": "display-fresh-" + suffix},
			lastSeen:   now,
			active:     true,
			state:      "RUNNING",
			wantRecord: true,
		},
		{
			name:     "stale running job",
			jobID:    "extension-test-stale-" + suffix,
			labels:   models.JSONB{"job_id": "internal-stale-" + suffix, "array_display_id": "display-stale-" + suffix},
			lastSeen: now.Add(-6 * time.Minute),
			active:   true,
			state:    "RUNNING",
		},
		{
			name:     "terminal job",
			jobID:    "extension-test-terminal-" + suffix,
			labels:   models.JSONB{"job_id": "internal-terminal-" + suffix, "array_display_id": "display-terminal-" + suffix},
			lastSeen: now,
			active:   true,
			terminal: true,
			state:    "COMPLETED",
		},
		{
			name:     "hostname without job identity",
			jobID:    "extension-test-hostname-" + suffix,
			labels:   models.JSONB{"node": "cnode-do-not-use"},
			lastSeen: now,
			active:   true,
			state:    "RUNNING",
		},
	}

	for index, item := range testCases {
		jobRecordID := item.jobID
		if displayID := fmt.Sprint(item.labels["array_display_id"]); displayID != "" && displayID != "<nil>" {
			jobRecordID = displayID
		}
		job := models.JobCurrent{
			ClusterID:       cluster.ID,
			JobID:           jobRecordID,
			User:            "extension-test-user",
			JobName:         item.name,
			Partition:       "test",
			State:           item.state,
			FirstObservedAt: now.Add(-time.Hour),
			LastObservedAt:  item.lastSeen,
			LastSeenAt:      item.lastSeen,
			Active:          item.active,
			Terminal:        item.terminal,
		}
		if err := tx.Create(&job).Error; err != nil {
			t.Fatalf("insert temporary job %s: %v", item.name, err)
		}
		event := models.AlertEvent{
			AlertRuleID:  rule.ID,
			ClusterID:    cluster.ID,
			Fingerprint:  fmt.Sprintf("extension-test-fingerprint-%s-%d", suffix, index),
			Hostname:     "hostname-must-not-be-used",
			Title:        "temporary extension integration event",
			Severity:     "warning",
			Status:       "firing",
			Labels:       item.labels,
			Message:      "temporary transaction-scoped event",
			FirstFiredAt: now,
			LastFiredAt:  now,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := tx.Create(&event).Error; err != nil {
			t.Fatalf("insert temporary event %s: %v", item.name, err)
		}
	}

	result, err := NewPostgresJobHealthDataSource(tx).Query(context.Background(), extensions.JobHealthQuery{
		RuleKeys: []string{"job-health-overloaded-sustained"},
		Now:      now,
		MaxAge:   5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("query temporary job-health data: %v", err)
	}
	if len(result.Records) != 1 {
		t.Fatalf("records = %d, want exactly 1: stats=%#v quality=%#v", len(result.Records), result.Stats, result.Quality)
	}
	record := result.Records[0]
	if record.JobID != "display-fresh-"+suffix {
		t.Fatalf("stable display job id = %q, want array_display_id", record.JobID)
	}
	if record.Job.User != "extension-test-user" || record.Job.State != "RUNNING" {
		t.Fatalf("unexpected correlated job: %#v", record.Job)
	}
	if got := result.Stats["skipped"]; got != float64(3) && got != 3 {
		t.Fatalf("skipped = %#v, want 3", got)
	}
}

func TestPostgresJobHealthNotificationFormatterGroupsByClusterAndUser(t *testing.T) {
	db := openExtensionIntegrationDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin integration transaction: %v", tx.Error)
	}
	defer tx.Rollback()

	var cluster models.Cluster
	if err := tx.Where("code = ?", "hanhai25").First(&cluster).Error; err != nil {
		t.Fatalf("load existing hanhai25 cluster: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	suffix := strconv.FormatInt(now.UnixNano(), 10)
	jobIDs := []string{"extension-format-a-" + suffix, "extension-format-b-" + suffix}
	for index, jobID := range jobIDs {
		job := models.JobCurrent{
			ClusterID:       cluster.ID,
			JobID:           jobID,
			User:            "extension-format-user",
			JobName:         fmt.Sprintf("format-test-%d", index+1),
			Partition:       "test",
			State:           "RUNNING",
			FirstObservedAt: now,
			LastObservedAt:  now,
			LastSeenAt:      now,
			Active:          true,
		}
		if err := tx.Create(&job).Error; err != nil {
			t.Fatalf("insert temporary formatter job: %v", err)
		}
	}

	findings := []extensions.Finding{
		{
			ExtensionKey: "job-health-alert",
			RuleKey:      "job-health-overloaded-sustained",
			Identity:     extensions.FindingIdentity{ClusterID: cluster.ID, ObjectType: "slurm_job", ObjectKey: jobIDs[0], SubjectType: "user", SubjectKey: "extension-format-user"},
			DedupKey:     "formatter-finding-a-" + suffix,
			ObservedAt:   now,
		},
		{
			ExtensionKey: "job-health-alert",
			RuleKey:      "job-health-overloaded-sustained",
			Identity:     extensions.FindingIdentity{ClusterID: cluster.ID, ObjectType: "slurm_job", ObjectKey: jobIDs[1], SubjectType: "user", SubjectKey: "extension-format-user"},
			DedupKey:     "formatter-finding-b-" + suffix,
			ObservedAt:   now,
		},
	}
	requests, err := NewPostgresJobHealthNotificationFormatter(tx).Format(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: "job-health-alert",
		Now:          now,
		Config: models.JSONB{
			"notification": models.JSONB{"channel_key": "ops-email", "subject": "作业资源使用提醒"},
			"policy":       models.JSONB{"cooldown_seconds": 604800},
		},
	}, findings)
	if err != nil {
		t.Fatalf("format grouped notification: %v", err)
	}
	if len(requests) != 1 {
		t.Fatalf("notifications = %d, want one per (cluster,user) group", len(requests))
	}
	request := requests[0]
	if request.GroupKey != fmt.Sprintf("%d:extension-format-user", cluster.ID) {
		t.Fatalf("unexpected group key: %q", request.GroupKey)
	}
	if len(request.FindingKeys) != 2 || request.FindingKeys[0] != findings[0].DedupKey || request.FindingKeys[1] != findings[1].DedupKey {
		t.Fatalf("unexpected grouped finding keys: %#v", request.FindingKeys)
	}
	if len(request.Recipients) != 1 || request.Recipients[0].Type != "user" || request.Recipients[0].Key != "extension-format-user" {
		t.Fatalf("unexpected logical recipient: %#v", request.Recipients)
	}
	if request.Subject != "作业资源使用提醒（2 个任务）" {
		t.Fatalf("unexpected grouped subject: %q", request.Subject)
	}
	for _, jobID := range jobIDs {
		if !strings.Contains(request.Content, jobID) {
			t.Fatalf("grouped content does not contain job %q: %s", jobID, request.Content)
		}
	}
}
