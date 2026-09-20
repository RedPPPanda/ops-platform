package api

import (
	"strings"
	"testing"
)

func TestNodeHealthRateSemanticPairs(t *testing.T) {
	if len(nodeHealthRateSemanticPairs) != 3 {
		t.Fatalf("pair count = %d, want 3", len(nodeHealthRateSemanticPairs))
	}
	seen := map[string]struct{}{}
	for _, pair := range nodeHealthRateSemanticPairs {
		if pair.Kind == "" || pair.RawQuery == nil {
			t.Fatalf("incomplete pair: %s", pair.LegacyKey)
		}
		if _, exists := seen[pair.LegacyKey]; exists {
			t.Fatalf("duplicate pair: %s", pair.LegacyKey)
		}
		seen[pair.LegacyKey] = struct{}{}
	}
}

func TestCPUNodeHealthRawQueryUsesOnlineCoreNormalization(t *testing.T) {
	query := nodeHealthRateSemanticPairs[0].RawQuery(300)
	for _, expected := range []string{"node_ext_node_cpu_seconds_total", "node_ext_node_cpu_online_cores", "[300s]"} {
		if !strings.Contains(query, expected) {
			t.Fatalf("query %q does not contain %q", query, expected)
		}
	}
}
