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
	internal := read("internal_job_id", "job.internal_id", "job_id", "job.id")
	if internal == "" {
		internal = rawJobID
	}
	arrayDisplay := read("array_display_id", "job.array_display_id", "array_task_job_id", "job.array_task_job_id")
	arrayJob := read("array_job_id", "job.array_job_id", "ArrayJobId")
	arrayTask := read("array_task_id", "job.array_task_id", "ArrayTaskId")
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
