package api

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestMonitorDefinitionDualReadGateStatus(t *testing.T) {
	tests := []struct {
		name   string
		result gin.H
		want   string
	}{
		{name: "clean", result: gin.H{"matched": 10}, want: "success"},
		{name: "platform lag", result: gin.H{"missing_in_platform": float64(2)}, want: "degraded"},
		{name: "field mismatch", result: gin.H{"mismatched": 1}, want: "failed"},
		{name: "missing definition", result: gin.H{"missing_in_definition": int64(1)}, want: "failed"},
		{name: "identity conflict", result: gin.H{"raw_job_ids_with_conflicts": "1"}, want: "failed"},
		{name: "hard failure wins", result: gin.H{"missing_in_platform": 3, "raw_samples_unknown_cluster": 1}, want: "failed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := monitorDefinitionDualReadGateStatus(test.result); got != test.want {
				t.Fatalf("monitorDefinitionDualReadGateStatus() = %q, want %q", got, test.want)
			}
		})
	}
}
