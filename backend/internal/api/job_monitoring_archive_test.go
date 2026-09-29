package api

import (
	"testing"
	"time"
)

func TestDeduplicateJobMonitoringItemsKeepsNewestAndArraySiblings(t *testing.T) {
	older := time.Date(2026, 9, 29, 10, 0, 0, 0, time.UTC)
	newer := older.Add(time.Minute)
	items := []JobMonitoringItem{
		{JobID: " 101 ", ObservedAt: &older},
		{JobID: "101", ObservedAt: &newer},
		{JobID: "12345_1", ObservedAt: &newer},
		{JobID: "12345_2", ObservedAt: &newer},
		{JobID: "", ObservedAt: &newer},
	}

	result := deduplicateJobMonitoringItems(items)
	if len(result) != 3 {
		t.Fatalf("deduplicated item count = %d, want 3", len(result))
	}
	if result[0].JobID != "101" || result[0].ObservedAt == nil || !result[0].ObservedAt.Equal(newer) {
		t.Fatalf("duplicate job did not keep newest observation: %#v", result[0])
	}
	if result[1].JobID != "12345_1" || result[2].JobID != "12345_2" {
		t.Fatalf("array task identities were merged: %#v", result)
	}
}
