package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestAccountingCurrentUpdatesPreservesMergedValues(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	current := models.JobCurrent{
		ID: 7,
		Labels: models.JSONB{"source": "live"},
		Values: models.JSONB{"cpu": 60.0, "existing": true},
	}
	history := models.JobHistory{
		FinalState: "COMPLETED",
		Health: "normal",
		User: "alice",
		EndObservedAt: now,
		LastSeenAt: now,
		Labels: models.JSONB{"accounting": "slurm"},
		Values: models.JSONB{"allocated_cpu": 8.0, "elapsed_seconds": 120.0},
	}

	updates := accountingCurrentUpdates(current, history)
	values := updates["values"].(models.JSONB)
	labels := updates["labels"].(models.JSONB)
	if values["existing"] != true || values["allocated_cpu"] != 8.0 || labels["source"] != "live" || labels["accounting"] != "slurm" {
		t.Fatalf("unexpected merged accounting update: values=%#v labels=%#v", values, labels)
	}
	if updates["state"] != "COMPLETED" || updates["active"] != false || updates["terminal"] != true {
		t.Fatalf("unexpected terminal update: %#v", updates)
	}
	if pointer, ok := updates["allocated_cpu"].(*float64); !ok || *pointer != 8 {
		t.Fatalf("allocated_cpu update = %#v", updates["allocated_cpu"])
	}
}
