package api

import "testing"

func TestNormalizeAlertRuleSeverity(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
		valid bool
	}{
		{name: "default", want: "warning", valid: true},
		{name: "info", input: "info", want: "info", valid: true},
		{name: "warning", input: "WARNING", want: "warning", valid: true},
		{name: "critical", input: "critical", want: "critical", valid: true},
		{name: "legacy value rejected", input: "high", valid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeAlertRuleSeverity(tt.input)
			if tt.valid {
				if err != nil || got != tt.want {
					t.Fatalf("normalizeAlertRuleSeverity(%q) = %q, %v; want %q", tt.input, got, err, tt.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("normalizeAlertRuleSeverity(%q) unexpectedly succeeded with %q", tt.input, got)
			}
		})
	}
}
