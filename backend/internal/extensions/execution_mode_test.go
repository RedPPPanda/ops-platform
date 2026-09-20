package extensions

import "testing"

func TestParseExecutionModeDefaultsToLegacy(t *testing.T) {
	mode, err := ParseExecutionMode("")
	if err != nil {
		t.Fatal(err)
	}
	if mode != ExecutionModeLegacy {
		t.Fatalf("empty mode = %q, want legacy", mode)
	}
}

func TestParseExecutionModeSupportsActiveRollback(t *testing.T) {
	active, err := ParseExecutionMode("active")
	if err != nil || active != ExecutionModeActive {
		t.Fatalf("active mode = %q, err=%v", active, err)
	}
	legacy, err := ParseExecutionMode("legacy")
	if err != nil || legacy != ExecutionModeLegacy {
		t.Fatalf("legacy rollback mode = %q, err=%v", legacy, err)
	}
}

func TestParseExecutionModeRejectsUnknownMode(t *testing.T) {
	if _, err := ParseExecutionMode("production"); err == nil {
		t.Fatal("unknown mode was accepted")
	}
}
