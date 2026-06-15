package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestClassifyJobArchiveRecordArrayShapes(t *testing.T) {
	cases := []struct {
		name string
		ctx  jobArchiveRecordContext
		want string
	}{
		{
			name: "array task",
			ctx:  jobArchiveRecordContext{JobID: "152900_33"},
			want: "array_task",
		},
		{
			name: "array range placeholder",
			ctx:  jobArchiveRecordContext{JobID: "152900_[16-39%16]"},
			want: "array_range",
		},
		{
			name: "array parent explicit values references own child",
			ctx: jobArchiveRecordContext{
				JobID: "152900",
				Values: models.JSONB{
					"array_job_id":  "152900",
					"array_task_id": "39",
				},
			},
			want: "array_task_alias",
		},
		{
			name: "numeric slurm job id has explicit array identity",
			ctx: jobArchiveRecordContext{
				JobID: "153722",
				Values: models.JSONB{
					"job.array_job_id":  "152900",
					"job.array_task_id": "33",
				},
			},
			want: "array_task_alias",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyJobArchiveRecord(tc.ctx)
			if got.Type != tc.want {
				t.Fatalf("record type = %q, want %q; label=%q note=%q", got.Type, tc.want, got.Label, got.Note)
			}
		})
	}
}

func TestClassifyJobArchiveRecordDoesNotInferArrayIdentityFromStdout(t *testing.T) {
	got := classifyJobArchiveRecord(jobArchiveRecordContext{
		JobID: "153722",
		State: "RUNNING",
		Values: models.JSONB{
			"job.stderr": "/home/wxpgroup/zhoulongdi0703/dc3d20k_rho80_300_high5k20k/ustc_hpc_multitype_20000_20260528/logs/slurm_152900_33.err",
			"sources":    []any{"cluster_ext_slurm_job_detail"},
		},
	})
	if got.Type == "array_task_alias" {
		t.Fatalf("expected no array alias classification without explicit array labels")
	}
}

func TestClassifyJobArchiveRecordRuntimeSummary(t *testing.T) {
	got := classifyJobArchiveRecord(jobArchiveRecordContext{
		JobID: "153722",
		State: "RUNNING",
		Values: models.JSONB{
			"sources": []any{"cluster_ext_slurm_job_detail", "cluster_ext_slurm_job_node_info"},
		},
	})
	if got.Type != "runtime_summary" {
		t.Fatalf("record type = %q, want runtime_summary", got.Type)
	}
}
