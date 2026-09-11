package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestJobCurrentArchiveValuesKeepsNamespacedDetails(t *testing.T) {
	values := jobCurrentArchiveValues(models.JSONB{
		"job.workdir": "/work/job", "job.command": "python train.py",
		"job.stdout": "slurm.out", "job.stderr": "slurm.err",
		"job.time_limit_seconds": 3600.0, "job.reason": "(Priority)",
	})
	for key, expected := range map[string]string{
		"job.workdir": "/work/job", "job.command": "python train.py",
		"job.stdout": "slurm.out", "job.stderr": "slurm.err",
	} {
		if values[key] != expected {
			t.Fatalf("%s = %#v, want %q", key, values[key], expected)
		}
	}
	if values["job.time_limit_seconds"] != 3600.0 || values["job.reason"] != "(Priority)" {
		t.Fatalf("stable definition fields were not retained: %#v", values)
	}
}

func TestNormalizeJobCurrentTimesDropsPredictedPendingStart(t *testing.T) {
	observedAt := time.Unix(1788860000, 0).UTC()
	predicted := observedAt.Add(12 * time.Hour)
	current := normalizeJobCurrentTimes(models.JobCurrent{
		State: "PENDING", StartTime: &predicted, LastObservedAt: observedAt,
		Values: models.JSONB{"job.start_time": float64(predicted.Unix())},
	})
	if current.StartTime != nil {
		t.Fatalf("pending predicted start was retained: %v", current.StartTime)
	}
	if _, exists := current.Values["job.start_time"]; exists {
		t.Fatalf("pending predicted start remained in values: %#v", current.Values)
	}
}

func TestNormalizeJobCurrentTimesKeepsObservedRunningStart(t *testing.T) {
	observedAt := time.Unix(1788860000, 0).UTC()
	startedAt := observedAt.Add(-time.Hour)
	current := normalizeJobCurrentTimes(models.JobCurrent{
		State: "RUNNING", StartTime: &startedAt, LastObservedAt: observedAt,
		Values: models.JSONB{"job.start_time": float64(startedAt.Unix())},
	})
	if current.StartTime == nil || !current.StartTime.Equal(startedAt) {
		t.Fatalf("valid running start was removed: %v", current.StartTime)
	}
}

func TestJobCurrentArchiveValuesDropsEmptyStableReason(t *testing.T) {
	values := jobCurrentArchiveValues(models.JSONB{"job.reason": "", "job.submit_time": nil, "job.time_left_seconds": 120.0, "job.memory_limit_set": true})
	if _, exists := values["job.reason"]; exists {
		t.Fatalf("empty stable reason must not be archived: %#v", values)
	}
	if values["job.time_left_seconds"] != 120.0 {
		t.Fatalf("numeric stable field must be retained: %#v", values)
	}
	if _, exists := values["job.submit_time"]; exists {
		t.Fatalf("null stable field must not be retained: %#v", values)
	}
	if values["job.memory_limit_set"] != true {
		t.Fatalf("auxiliary stable field must be retained: %#v", values)
	}
}

func TestPreserveActiveJobDetailsKeepsLastNonEmptyValues(t *testing.T) {
	current := models.JobCurrent{Values: models.JSONB{"sources": []any{"cluster_ext_slurm"}}}
	existing := models.JobCurrent{Active: true, Values: models.JSONB{
		"job.workdir": "/work/job", "job.command": "vasp_std",
		"sources": []any{"cluster_ext_slurm", "node_ext_slurm_job_local_info"},
	}}

	preserveActiveJobDetails(&current, existing)

	if current.Values["job.workdir"] != "/work/job" || current.Values["job.command"] != "vasp_std" {
		t.Fatalf("details were not preserved: %#v", current.Values)
	}
	sources := configStringListValue(current.Values["sources"])
	if len(sources) != 2 {
		t.Fatalf("sources = %#v, want two unique sources", sources)
	}
}

func TestPreserveActiveJobDetailsDoesNotReuseTerminalLifecycle(t *testing.T) {
	current := models.JobCurrent{Values: models.JSONB{}}
	existing := models.JobCurrent{Active: false, Terminal: true, Values: models.JSONB{"job.workdir": "/old/job"}}

	preserveActiveJobDetails(&current, existing)

	if _, ok := current.Values["job.workdir"]; ok {
		t.Fatalf("terminal lifecycle detail was reused: %#v", current.Values)
	}
}
