package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestBuildMonitorMigrationJobStatusFindsOnlyMigratedFieldWriters(t *testing.T) {
	variables := []models.PlatformVariable{
		{Key: "job.state", Config: models.JSONB{"field": "state", "generated_by": models.JSONB{"type": "monitor_definition", "definition_key": "job.scheduler_info"}}},
		{Key: "job.sources", Config: models.JSONB{"field": "sources", "generated_by": models.JSONB{"type": "aggregation_actions"}}},
	}
	views := []JobMonitoringViewConfig{{AggregationRules: []JobMonitoringAggregationRule{
		{InputVariable: "query.one", Actions: []JobMonitoringAggregationAction{{TargetVariable: "job.state"}, {TargetVariable: "job.sources"}}},
		{InputVariable: "query.two", Actions: []JobMonitoringAggregationAction{{Target: "state"}}},
	}}}
	status := buildMonitorMigrationJobStatus(variables, views)
	if status.MigratedStableFields != 1 || status.ActiveLegacyWriters != 2 || status.Status != "legacy_writer_present" {
		t.Fatalf("unexpected job migration status: %#v", status)
	}
}

func TestBuildMonitorMigrationLegacyNodeStatus(t *testing.T) {
	status := buildMonitorMigrationLegacyNodeStatus([]models.PlatformVariable{
		{Key: "node.keep", Enabled: true},
		{Key: "node.rollback", Enabled: false},
	})
	if status.Total != 2 || status.EnabledRetained != 1 || status.DisabledRollback != 1 {
		t.Fatalf("unexpected legacy node status: %#v", status)
	}
}
