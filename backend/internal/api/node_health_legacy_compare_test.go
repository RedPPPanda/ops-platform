package api

import "testing"

func TestNodeHealthLegacyPairsCoverTwelveVariables(t *testing.T) {
	keys := sortedNodeHealthLegacyPairKeys()
	if len(keys) != 12 {
		t.Fatalf("pair count = %d, want 12", len(keys))
	}
	for index := 1; index < len(keys); index++ {
		if keys[index] == keys[index-1] {
			t.Fatalf("duplicate legacy key: %s", keys[index])
		}
	}
	for _, pair := range nodeHealthLegacyPairs {
		if pair.DifferenceClass == "" {
			t.Fatalf("difference class is empty for %s", pair.LegacyKey)
		}
	}
}

func TestLegacyNodeHealthStatusUsesNarrowedExporterScope(t *testing.T) {
	for _, pair := range nodeHealthLegacyPairs {
		if pair.LegacyKey != "node.health.status" {
			continue
		}
		if pair.RequiresQueryNarrowing {
			t.Fatal("node.health.status must not remain marked for query narrowing")
		}
		return
	}
	t.Fatal("node.health.status pair is missing")
}

func TestNodeHealthComparisonDeltas(t *testing.T) {
	one, two, three := 1.0, 2.0, 3.0
	legacy := map[string]nodeHealthComparisonValue{"a": {Number: &one}, "b": {Number: &two}}
	current := map[string]nodeHealthComparisonValue{"a": {Number: &two}, "b": {Number: &three}}
	average, maximum, relative := nodeHealthComparisonDeltas(legacy, current)
	if average != 1 || maximum != 1 || relative != 100 {
		t.Fatalf("unexpected deltas: average=%v maximum=%v relative=%v", average, maximum, relative)
	}
}
