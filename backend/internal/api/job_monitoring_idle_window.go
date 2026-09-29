package api

import (
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
)

type jobIdleWindowHealthRow = jobmonitoring.IdleWindowEvidence

func jobIdleWindowRunningStates() []string {
	return jobmonitoring.IdleWindowRunningStates()
}

func applyJobIdleWindowHealth(clusterID uint, items []JobMonitoringItem) {
	_ = jobmonitoring.NewIdleWindowHealthService(jobmonitoring.NewRepository(database.DB)).Apply(clusterID, items)
}

func jobIdleWindowJobIDs(items []JobMonitoringItem) []string {
	return jobmonitoring.IdleWindowJobIDs(items)
}

func jobIdleWindowStateIsRunning(state string) bool {
	return jobmonitoring.IdleWindowStateIsRunning(state)
}

func applyJobIdleWindowHealthRow(item *JobMonitoringItem, row jobIdleWindowHealthRow) {
	jobmonitoring.ApplyIdleWindowHealth(item, row)
}
