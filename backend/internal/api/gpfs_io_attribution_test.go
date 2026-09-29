package api

import (
	"strings"
	"testing"
)

func TestGPFSIOCandidateNodesTextOmitsParallelJobIDs(t *testing.T) {
	nodes := []GPFSIOPeakNode{{
		Node:           "anode075",
		IBValue:        3.3 * 1024 * 1024 * 1024,
		ParallelRisk:   true,
		ParallelJobIDs: []string{"189306", "190594"},
	}}

	got := gpfsIOCandidateNodesText(nodes, "B/s")

	if got != "anode075 3.3 GiB/s" {
		t.Fatalf("unexpected candidate node text: %q", got)
	}
	if strings.Contains(got, "189306") || strings.Contains(got, "190594") {
		t.Fatalf("candidate node row leaked parallel job IDs: %q", got)
	}
}

func TestGPFSIOAnnotationKeepsJobsInParallelCommunicationSection(t *testing.T) {
	peak := GPFSIOPeak{
		PeakValue: 20 * 1024 * 1024,
		Nodes: []GPFSIOPeakNode{{
			Node:           "anode075",
			Role:           "compute_candidate",
			IBValue:        3.3 * 1024 * 1024 * 1024,
			ParallelRisk:   true,
			ParallelJobIDs: []string{"189306"},
		}},
		ParallelJobs: []GPFSIOParallelJob{{
			JobID: "189306", User: "user-a", Nodes: []string{"anode075", "anode077"},
		}},
	}

	tooltip := buildGPFSIOAnnotationTooltip(peak, gpfsAttributionMetric{title: "读吞吐", unit: "B/s"})

	if strings.Contains(tooltip, "anode075 3.3 GiB/s (189306)") {
		t.Fatalf("candidate row still contains a job suffix: %q", tooltip)
	}
	if !strings.Contains(tooltip, "Slurm并行通信：189306 user-a [anode075, anode077]") {
		t.Fatalf("parallel job detail was lost: %q", tooltip)
	}
}
