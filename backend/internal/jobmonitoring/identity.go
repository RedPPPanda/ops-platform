package jobmonitoring

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/models"
)

// JobIdentity is the canonical identity boundary shared by the monitoring,
// history, alert, and extension adapters. Slurm's internal job number remains
// available for source correlation, but it is never allowed to replace the
// display identity of an array task.
type JobIdentity struct {
	DisplayJobID   string
	InternalJobID  string
	ArrayDisplayID string
	ArrayJobID     string
	ArrayTaskID    string
}

// CanonicalJobIdentity normalizes the labels/values emitted by the Slurm
// exporters and the archive pipeline. A direct array_display_id wins. When
// exporters expose array_job_id + array_task_id instead, the same display ID
// is reconstructed without guessing a root or collapsing sibling tasks.
func CanonicalJobIdentity(jobID string, values models.JSONB) JobIdentity {
	read := func(keys ...string) string {
		for _, key := range keys {
			value := strings.TrimSpace(fmt.Sprint(values[key]))
			if value != "" && value != "<nil>" && value != "null" {
				return value
			}
		}
		return ""
	}

	rawJobID := strings.TrimSpace(jobID)
	// Exporters have used several names for the Slurm internal id over time.
	// Keep all of them at this boundary so a resource sample cannot silently
	// fall back to a different task identity just because one query used a
	// legacy label spelling.
	internal := read("internal_job_id", "job.internal_id", "job_id", "job.id", "jobid", "slurm_job_id", "JobId")
	if internal == "" {
		internal = rawJobID
	}
	arrayDisplay := read("array_display_id", "job.array_display_id", "array_task_job_id", "job.array_task_job_id", "ArrayTaskIdDisplay")
	arrayJob := read("array_job_id", "job.array_job_id", "ArrayJobId", "array_job")
	arrayTask := read("array_task_id", "job.array_task_id", "ArrayTaskId", "array_task")
	if arrayDisplay == "" && arrayJob != "" && arrayTask != "" {
		arrayDisplay = arrayJob + "_" + arrayTask
	}
	display := arrayDisplay
	if display == "" {
		display = rawJobID
	}
	if display == "" {
		display = internal
	}
	return JobIdentity{
		DisplayJobID: display, InternalJobID: internal,
		ArrayDisplayID: arrayDisplay, ArrayJobID: arrayJob, ArrayTaskID: arrayTask,
	}
}

func JobIdentityKey(clusterID uint, displayJobID string) string {
	return fmt.Sprintf("%d:%s", clusterID, strings.TrimSpace(displayJobID))
}
