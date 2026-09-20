package api

import "testing"

func TestNodeHealthDiskSemanticPairs(t *testing.T) {
	if len(nodeHealthDiskSemanticPairs) != 2 {
		t.Fatalf("pair count = %d, want 2", len(nodeHealthDiskSemanticPairs))
	}
	if nodeHealthExtraNVMePartitionRegex != `nvme.*p[0-9]+$` {
		t.Fatalf("unexpected partition regex: %s", nodeHealthExtraNVMePartitionRegex)
	}
	for _, pair := range nodeHealthDiskSemanticPairs {
		if pair.LegacyBase == "" || pair.CurrentBase == "" {
			t.Fatalf("incomplete pair: %+v", pair)
		}
	}
}
