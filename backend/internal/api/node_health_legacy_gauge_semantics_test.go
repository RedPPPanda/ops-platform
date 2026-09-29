package api

import "testing"

func TestNormalizeNodeHealthGPUUUID(t *testing.T) {
	for input, expected := range map[string]string{
		"GPU-e95e4ee2": "e95e4ee2",
		"e95e4ee2":     "e95e4ee2",
		" gpu-ABC ":    "abc",
	} {
		if actual := normalizeNodeHealthGPUUUID(input); actual != expected {
			t.Fatalf("normalize %q = %q, want %q", input, actual, expected)
		}
	}
}

func TestCompareNodeHealthDeviceGauges(t *testing.T) {
	legacy := nodeHealthDeviceValues{Values: map[string]float64{"a": 1, "b": 2}}
	current := nodeHealthDeviceValues{Values: map[string]float64{"a": 1, "b": 3, "c": 4}}
	result := compareNodeHealthDeviceGauges(legacy, current)
	if result.Matched != 1 || result.Mismatched != 1 || result.MissingInLegacy != 1 || result.MissingInCurrent != 0 {
		t.Fatalf("unexpected comparison: %+v", result)
	}
}
