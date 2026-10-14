package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestPublicJobCPUDefaultsUseSupportedMetric(t *testing.T) {
	path := filepath.Join("..", "..", "..", "configs", "platform-variables", "variable-patches.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read public platform variable defaults: %v", err)
	}
	var items []PlatformVariableRequest
	if err := json.Unmarshal(data, &items); err != nil {
		t.Fatalf("decode public platform variable defaults: %v", err)
	}

	byKey := make(map[string]PlatformVariableRequest, len(items))
	for _, item := range items {
		byKey[item.Key] = item
	}

	jobCPU, ok := byKey["job.query.cpu"]
	if !ok {
		t.Fatal("job.query.cpu default is missing")
	}
	if got := configString(jobCPU.Config, "query", ""); got != defaultJobCPUQuery {
		t.Fatalf("job.query.cpu default = %q, want %q", got, defaultJobCPUQuery)
	}
	if !strings.Contains(configString(jobCPU.Config, "query", ""), "deriv(") || strings.Contains(configString(jobCPU.Config, "query", ""), "rate(") {
		t.Fatal("CPU-seconds default must use reset-tolerant deriv rather than rate")
	}

	clusterCPU, ok := byKey["job.cluster.cpu_usage_cores"]
	if !ok {
		t.Fatal("job.cluster.cpu_usage_cores default is missing")
	}
	if got := configString(clusterCPU.Config, "query", ""); got != defaultClusterCPUQuery {
		t.Fatalf("cluster CPU default = %q, want %q", got, defaultClusterCPUQuery)
	}
	if got := configString(clusterCPU.Config, "node_query", ""); got != defaultClusterNodeCPUQuery {
		t.Fatalf("cluster node CPU default = %q, want %q", got, defaultClusterNodeCPUQuery)
	}
}

func TestReconcileLegacyJobMonitoringCPUQuery(t *testing.T) {
	items := []PlatformVariableRequest{
		{Key: "job.query.cpu", Config: models.JSONB{"query": legacyDefaultJobCPUQuery}},
		{Key: "job.cluster.cpu_usage_cores", Config: models.JSONB{
			"query":      legacyDefaultClusterCPUQuery,
			"node_query": legacyDefaultClusterNodeCPUQuery,
		}},
		{Key: "custom.cpu", Config: models.JSONB{"query": "sum(custom_cpu)"}},
	}
	reconciled, changed := reconcileLegacyJobMonitoringCPUQuery(items)
	if !changed {
		t.Fatal("expected obsolete CPU defaults to be reconciled")
	}
	if got := configString(reconciled[0].Config, "query", ""); got != defaultJobCPUQuery {
		t.Fatalf("job CPU query = %q, want %q", got, defaultJobCPUQuery)
	}
	if got := configString(reconciled[1].Config, "query", ""); got != defaultClusterCPUQuery {
		t.Fatalf("cluster CPU query = %q, want %q", got, defaultClusterCPUQuery)
	}
	if got := configString(reconciled[1].Config, "node_query", ""); got != defaultClusterNodeCPUQuery {
		t.Fatalf("cluster node CPU query = %q, want %q", got, defaultClusterNodeCPUQuery)
	}
	if got := configString(reconciled[2].Config, "query", ""); got != "sum(custom_cpu)" {
		t.Fatalf("custom CPU override was changed to %q", got)
	}

	secondPass, changed := reconcileLegacyJobMonitoringCPUQuery(reconciled)
	if changed {
		t.Fatal("expected CPU reconciliation to be idempotent")
	}
	if got := configString(secondPass[2].Config, "query", ""); got != "sum(custom_cpu)" {
		t.Fatalf("custom CPU override changed on second pass to %q", got)
	}

	oldMetric := []PlatformVariableRequest{{Key: "job.query.cpu", Config: models.JSONB{"query": legacyDefaultJobCPUQuery}}}
	oldMetric, changed = reconcileLegacyJobMonitoringCPUQuery(oldMetric)
	if !changed || configString(oldMetric[0].Config, "query", "") != defaultJobCPUQuery {
		t.Fatalf("legacy metric query was not reconciled to the supported job metric: %#v", oldMetric)
	}

	rateDefaults := []PlatformVariableRequest{
		{Key: "job.query.cpu", Config: models.JSONB{"query": previousDefaultJobCPUQuery}},
		{Key: "job.cluster.cpu_usage_cores", Config: models.JSONB{"query": previousDefaultClusterCPUQuery, "node_query": previousDefaultClusterNodeCPUQuery}},
		{Key: "custom.cpu", Config: models.JSONB{"query": "user_custom_query"}},
	}
	rateDefaults, changed = reconcileLegacyJobMonitoringCPUQuery(rateDefaults)
	if !changed {
		t.Fatal("expected exact shipped rate defaults to migrate to deriv")
	}
	if got := configString(rateDefaults[0].Config, "query", ""); got != defaultJobCPUQuery {
		t.Fatalf("job CPU query = %q, want deriv default", got)
	}
	if got := configString(rateDefaults[1].Config, "query", ""); got != defaultClusterCPUQuery {
		t.Fatalf("cluster CPU query = %q, want deriv default", got)
	}
	if got := configString(rateDefaults[1].Config, "node_query", ""); got != defaultClusterNodeCPUQuery {
		t.Fatalf("cluster node query = %q, want deriv default", got)
	}
	if got := configString(rateDefaults[2].Config, "query", ""); got != "user_custom_query" {
		t.Fatalf("user CPU override changed: %q", got)
	}
	secondPass, changed = reconcileLegacyJobMonitoringCPUQuery(rateDefaults)
	if changed || configString(secondPass[0].Config, "query", "") != defaultJobCPUQuery {
		t.Fatalf("CPU migration is not idempotent: changed=%v config=%#v", changed, secondPass[0].Config)
	}
	currentDefaults := []PlatformVariableRequest{
		{Key: "job.query.cpu", Config: models.JSONB{"query": defaultJobCPUQuery}},
		{Key: "job.cluster.cpu_usage_cores", Config: models.JSONB{"query": defaultClusterCPUQuery, "node_query": defaultClusterNodeCPUQuery}},
	}
	if unchanged, changed := reconcileLegacyJobMonitoringCPUQuery(currentDefaults); changed || configString(unchanged[0].Config, "query", "") != defaultJobCPUQuery {
		t.Fatalf("current deriv defaults should remain unchanged: changed=%v config=%#v", changed, unchanged)
	}
}
