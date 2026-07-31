package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestJobCurrentArchiveValuesKeepsNamespacedDetails(t *testing.T) {
	values := jobCurrentArchiveValues(models.JSONB{
		"job.workdir": "/work/job", "job.command": "python train.py",
		"job.stdout": "slurm.out", "job.stderr": "slurm.err",
	})
	for key, expected := range map[string]string{
		"job.workdir": "/work/job", "job.command": "python train.py",
		"job.stdout": "slurm.out", "job.stderr": "slurm.err",
	} {
		if values[key] != expected {
			t.Fatalf("%s = %#v, want %q", key, values[key], expected)
		}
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
