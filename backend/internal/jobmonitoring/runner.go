// Package jobmonitoring defines the application boundary shared by HTTP and
// scheduled-task entry points. Concrete archive/query persistence remains
// behind Runner while it is migrated out of the legacy API package.
package jobmonitoring

import (
	"context"

	"ops-platform/backend/internal/models"
)

// ArchiveResult is the stable result contract consumed by scheduled tasks.
type ArchiveResult struct {
	Clusters              int
	Jobs                  int
	Events                int
	Histories             int
	Samples               int
	NodeSamples           int
	SkippedSamples        int
	SkippedNodeSamples    int
	BackfilledJobs        int
	BackfilledSamples     int
	BackfilledNodeSamples int
	BackfillErrors        int
	MissingCurrentJobs    int
	MissingCurrentSkipped int
	MissingCurrentErrors  int
	Cleaned               int64
	Skipped               int
	QueryDurationMS       int64
	ArchiveDurationMS     int64
	AccountingDurationMS  int64
	CleanupDurationMS     int64
}

// Runner exposes job-monitoring use cases without coupling callers to HTTP.
type Runner interface {
	Archive(context.Context, models.JSONB) (ArchiveResult, error)
	Backfill(context.Context, models.JSONB) (ArchiveResult, error)
	ArchiveAccounting(context.Context, models.JSONB) (ArchiveResult, error)
	Cleanup(context.Context, models.JSONB) (ArchiveResult, error)
}
