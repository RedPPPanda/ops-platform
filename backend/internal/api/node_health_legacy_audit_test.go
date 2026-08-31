package api

import "testing"

func TestClassifyLegacyNodeHealthVariable(t *testing.T) {
	tests := []struct {
		name       string
		references int
		sources    []nodeHealthLegacySourceStatus
		want       string
	}{
		{name: "referenced", references: 1, sources: []nodeHealthLegacySourceStatus{{Status: "no_data"}}, want: "referenced_keep"},
		{name: "source data", sources: []nodeHealthLegacySourceStatus{{Status: "data", SampleCount: 2}, {Status: "no_data"}}, want: "unreferenced_source_has_data"},
		{name: "no data", sources: []nodeHealthLegacySourceStatus{{Status: "no_data"}, {Status: "no_data"}}, want: "retirement_candidate_no_source_data"},
		{name: "query error", sources: []nodeHealthLegacySourceStatus{{Status: "error"}, {Status: "no_data"}}, want: "audit_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := classifyLegacyNodeHealthVariable(test.references, test.sources); got != test.want {
				t.Fatalf("classification = %q, want %q", got, test.want)
			}
		})
	}
}
