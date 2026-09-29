package api

import "testing"

func TestNodeHealthIPMISemanticPairs(t *testing.T) {
	if len(nodeHealthIPMISemanticPairs) != 2 {
		t.Fatalf("pair count = %d, want 2", len(nodeHealthIPMISemanticPairs))
	}
	for _, pair := range nodeHealthIPMISemanticPairs {
		if len(pair.AllowedCurrent) == 0 || pair.LegacyRawQuery == "" || pair.CurrentRawQuery == "" {
			t.Fatalf("incomplete pair: %+v", pair)
		}
	}
}

func TestIPMISensorNamesAllowed(t *testing.T) {
	allowed := map[string]struct{}{"Outlet_Temp": {}, "Sys_Outlet_Temp": {}}
	if !ipmiSensorNamesAllowed([]nodeHealthIPMISensorCount{{Name: "Outlet_Temp"}}, allowed) {
		t.Fatal("allowed sensor rejected")
	}
	if !ipmiSensorNamesAllowed([]nodeHealthIPMISensorCount{{Name: "Sys_Outlet_Temp"}}, allowed) {
		t.Fatal("system-prefixed allowed sensor rejected")
	}
	if ipmiSensorNamesAllowed([]nodeHealthIPMISensorCount{{Name: "Inlet_Temp"}}, allowed) {
		t.Fatal("unexpected sensor accepted")
	}
}

func TestNodeHealthIPMICoverageStatus(t *testing.T) {
	one := nodeHealthComparisonValue{}
	legacy := map[string]nodeHealthComparisonValue{"a": one}
	current := map[string]nodeHealthComparisonValue{"a": one, "b": one}
	if status := nodeHealthIPMICoverageStatus(legacy, current, nil); status != "current_coverage_expansion" {
		t.Fatalf("status = %s", status)
	}
}
