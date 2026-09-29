package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestJobArchiveReasonIsNodeList(t *testing.T) {
	values := models.JSONB{"nodes": []any{"gnode21"}}
	if !jobArchiveReasonIsNodeList("gnode21", values) {
		t.Fatal("expected node reason to be detected")
	}
	if jobArchiveReasonIsNodeList("(Priority)", values) {
		t.Fatal("expected scheduler reason to be preserved")
	}
	if jobArchiveReasonIsNodeList("gnode22", values) {
		t.Fatal("expected unmatched node reason to be preserved")
	}
}

func TestSanitizeJobArchiveCurrentReasons(t *testing.T) {
	items := []models.JobCurrent{
		{Reason: "gnode21", Values: models.JSONB{"nodes": []any{"gnode21"}}},
		{Reason: "(Resources)", Values: models.JSONB{"nodes": []any{"gnode21"}}},
		{State: "RUNNING", Reason: "gnode22", Values: models.JSONB{"nodes": []any{}, "reason": "gnode22", "job.reason": "gnode22"}},
	}
	sanitizeJobArchiveCurrentReasons(items)
	if items[0].Reason != "" {
		t.Fatalf("expected node reason cleared, got %q", items[0].Reason)
	}
	if items[1].Reason != "(Resources)" {
		t.Fatalf("expected scheduler reason preserved, got %q", items[1].Reason)
	}
	if items[2].Reason != "" {
		t.Fatalf("expected running node reason cleared, got %q", items[2].Reason)
	}
	if _, ok := items[2].Values["reason"]; ok {
		t.Fatal("expected response values.reason removed")
	}
}

func TestNormalizedJobArchiveReasonTreatsSerializedNilAsEmpty(t *testing.T) {
	if normalizedJobArchiveReason("<nil>") != "" || normalizedJobArchiveReason(" null ") != "" {
		t.Fatal("serialized nil reasons must be normalized to empty")
	}
	if normalizedJobArchiveReason("(Priority)") != "(Priority)" {
		t.Fatal("real scheduler reason must be preserved")
	}
}
