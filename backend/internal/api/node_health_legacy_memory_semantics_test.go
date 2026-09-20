package api

import (
	"strings"
	"testing"
)

func TestNodeHealthMemoryFormulaQueries(t *testing.T) {
	if len(nodeHealthMemoryFormulaQueries) != 3 {
		t.Fatalf("formula count = %d, want 3", len(nodeHealthMemoryFormulaQueries))
	}
	if nodeHealthMemoryFormulaQueries[0].Name != "used_bytes_over_total" {
		t.Fatalf("first formula = %s", nodeHealthMemoryFormulaQueries[0].Name)
	}
	for _, expected := range []string{"node_ext_node_memory_used_bytes", "node_ext_node_memory_total_bytes"} {
		if !strings.Contains(nodeHealthMemoryFormulaQueries[0].Query, expected) {
			t.Fatalf("used formula does not contain %s", expected)
		}
	}
}

func TestRateComparisonExact(t *testing.T) {
	if !rateComparisonExact(nodeHealthRateComparisonSummary{Matched: 3}, 3) {
		t.Fatal("fully matched comparison must be exact")
	}
	if rateComparisonExact(nodeHealthRateComparisonSummary{Matched: 2, Mismatched: 1}, 3) {
		t.Fatal("mismatched comparison must not be exact")
	}
}
