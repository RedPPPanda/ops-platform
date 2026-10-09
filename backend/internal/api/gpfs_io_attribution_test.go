package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGPFSIOAnnotationRetainsStorageAttributionWithoutSlurmAnalysis(t *testing.T) {
	peak := GPFSIOPeak{
		PeakValue: 20 * 1024 * 1024,
		Nodes: []GPFSIOPeakNode{{
			Node:       "anode075",
			Role:       "compute_candidate",
			GPFSValue:  3.3 * 1024 * 1024 * 1024,
			IBValue:    3.3 * 1024 * 1024 * 1024,
			Confidence: "medium",
		}},
	}

	tooltip := buildGPFSIOAnnotationTooltip(peak, gpfsAttributionMetric{title: "读吞吐", unit: "B/s"})
	if !strings.Contains(tooltip, "读吞吐") || !strings.Contains(tooltip, "anode075") {
		t.Fatalf("storage peak attribution was lost: %q", tooltip)
	}
	if strings.Contains(tooltip, "Slurm") || strings.Contains(tooltip, "并行通信") {
		t.Fatalf("Slurm parallel communication leaked into storage tooltip: %q", tooltip)
	}

	payload, err := json.Marshal(peak)
	if err != nil {
		t.Fatalf("marshal GPFS peak: %v", err)
	}
	for _, removedField := range []string{"parallel_jobs", "parallel_job_ids", "parallel_risk", "active_jobs", "active_processes"} {
		if strings.Contains(string(payload), removedField) {
			t.Fatalf("removed Slurm analysis field %q remains in payload: %s", removedField, payload)
		}
	}
}

func TestGPFSIOIBCandidateReasonDoesNotInferSlurmParallelCommunication(t *testing.T) {
	confidence, reason := summarizeGPFSIOIBCandidateNode(GPFSIOPeakNode{
		IBValue:     100,
		IBGPFSRatio: 4,
	})
	if confidence != "medium" {
		t.Fatalf("expected an IB-based candidate classification, got %q", confidence)
	}
	if strings.Contains(reason, "Slurm") || strings.Contains(reason, "并行通信") {
		t.Fatalf("unexpected parallel-communication inference: %q", reason)
	}
}
