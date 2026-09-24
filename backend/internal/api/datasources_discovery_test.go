package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"ops-platform/backend/internal/models"
)

func TestPrometheusClusterQueryUsesConfiguredClusterLabel(t *testing.T) {
	query := prometheusClusterQuery(models.JSONB{
		"cluster_label": "cluster",
		"status_query":  `node_ext_exporter_collector_up{$cluster_label="$cluster",collector="system"}`,
	}, "local-cluster")
	want := `node_ext_exporter_collector_up{cluster="local-cluster",collector="system"}`
	if query != want {
		t.Fatalf("query = %q, want %q", query, want)
	}

	query = prometheusClusterQuery(models.JSONB{
		"cluster_label": "site",
		"status_query":  `node_ext_exporter_collector_up{$cluster_label="$cluster",collector="system"}`,
	}, "legacy-cluster")
	want = `node_ext_exporter_collector_up{site="legacy-cluster",collector="system"}`
	if query != want {
		t.Fatalf("query with configured label = %q, want %q", query, want)
	}
}

func TestAggregatePrometheusNodesUsesConfiguredNodeLabel(t *testing.T) {
	now := time.Unix(100, 0)
	nodes, diagnostics := aggregatePrometheusNodesWithDiagnostics(models.JSONB{
		"node_label":     "nodename",
		"instance_label": "instance",
	}, []PrometheusQueryResult{{
		Metric: map[string]string{"nodename": "compute-01", "instance": "10.0.0.1:9108"},
		Value:  []any{"100", "1"},
	}}, now, time.Minute, 5*time.Minute)

	if len(nodes) != 1 || nodes["compute-01"] == nil {
		t.Fatalf("expected configured node label to identify one node, got %#v", nodes)
	}
	if diagnostics.PrometheusResultCount != 1 || diagnostics.RecognizedNodeCount != 1 || diagnostics.DiscardedResultCount != 0 {
		t.Fatalf("unexpected diagnostics: %#v", diagnostics)
	}
}

func TestAggregatePrometheusNodesHonorsLabelMappingBeforeNodeLabel(t *testing.T) {
	now := time.Unix(100, 0)
	nodes, _ := aggregatePrometheusNodesWithDiagnostics(models.JSONB{
		"node_label":     "hostname",
		"instance_label": "instance",
		"label_mapping":  map[string]any{"node": "nodename"},
	}, []PrometheusQueryResult{{
		Metric: map[string]string{"nodename": "mapped-node", "hostname": "ignored-node"},
		Value:  []any{"100", "1"},
	}}, now, time.Minute, 5*time.Minute)

	if len(nodes) != 1 || nodes["mapped-node"] == nil {
		t.Fatalf("expected label_mapping.node to take precedence, got %#v", nodes)
	}
}

func TestAggregatePrometheusNodesFallsBackToInstanceHostname(t *testing.T) {
	now := time.Unix(100, 0)
	nodes, diagnostics := aggregatePrometheusNodesWithDiagnostics(models.JSONB{
		"node_label":     "node",
		"instance_label": "instance",
	}, []PrometheusQueryResult{{
		Metric: map[string]string{"instance": "172.17.10.90:9108"},
		Value:  []any{"100", "1"},
	}}, now, time.Minute, 5*time.Minute)

	if len(nodes) != 1 || nodes["172.17.10.90"] == nil {
		t.Fatalf("expected instance fallback to identify one node, got %#v", nodes)
	}
	if diagnostics.RecognizedNodeCount != 1 || diagnostics.DiscardedResultCount != 0 {
		t.Fatalf("unexpected diagnostics: %#v", diagnostics)
	}
}

func TestAggregatePrometheusNodesReportsEmptyAndDiscardedResults(t *testing.T) {
	now := time.Unix(100, 0)
	_, emptyDiagnostics := aggregatePrometheusNodesWithDiagnostics(models.JSONB{}, nil, now, time.Minute, 5*time.Minute)
	if emptyDiagnostics.PrometheusResultCount != 0 || emptyDiagnostics.RecognizedNodeCount != 0 || emptyDiagnostics.DiscardedResultCount != 0 {
		t.Fatalf("unexpected empty diagnostics: %#v", emptyDiagnostics)
	}

	_, discardedDiagnostics := aggregatePrometheusNodesWithDiagnostics(models.JSONB{}, []PrometheusQueryResult{{
		Metric: map[string]string{"collector": "system"},
		Value:  []any{"100", "1"},
	}}, now, time.Minute, 5*time.Minute)
	if discardedDiagnostics.PrometheusResultCount != 1 || discardedDiagnostics.RecognizedNodeCount != 0 || discardedDiagnostics.DiscardedResultCount != 1 {
		t.Fatalf("unexpected discarded diagnostics: %#v", discardedDiagnostics)
	}
}

func TestMergeDiscoveredNodeRolePreservesExplicitInventoryRole(t *testing.T) {
	tests := []struct {
		name     string
		existing string
		incoming string
		want     string
	}{
		{name: "unknown keeps service", existing: "service", incoming: "unknown", want: "service"},
		{name: "empty keeps service", existing: "service", incoming: "", want: "service"},
		{name: "explicit role updates service", existing: "service", incoming: "compute", want: "compute"},
		{name: "unknown initializes empty role", existing: "", incoming: "unknown", want: "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mergeDiscoveredNodeRole(tt.existing, tt.incoming); got != tt.want {
				t.Fatalf("mergeDiscoveredNodeRole(%q, %q) = %q, want %q", tt.existing, tt.incoming, got, tt.want)
			}
		})
	}
}

func TestValidateDataSourceNodeDiscoveryRequiresBoundPrometheusClusters(t *testing.T) {
	if err := validateDataSourceNodeDiscovery(models.DataSource{Type: "prometheus"}); err == nil || err.Error() != "data source has no bound clusters" {
		t.Fatalf("unexpected unbound datasource error: %v", err)
	}
	if err := validateDataSourceNodeDiscovery(models.DataSource{Type: "prometheus", Clusters: []models.Cluster{{Code: "local-cluster"}}}); err != nil {
		t.Fatalf("bound prometheus datasource rejected: %v", err)
	}
}

func TestQueryPrometheusAtPreservesUpstreamFailureFor502Mapping(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}))
	defer server.Close()

	_, err := queryPrometheusAt(context.Background(), models.DataSource{URL: server.URL, TimeoutSeconds: 5}, "up", nil)
	if err == nil || err.Error() != "prometheus returned status 502" {
		t.Fatalf("unexpected Prometheus error: %v", err)
	}
}

func TestQueryPrometheusAtReturnsPrometheusQueryError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"error","error":"bad_data"}`))
	}))
	defer server.Close()

	_, err := queryPrometheusAt(context.Background(), models.DataSource{URL: server.URL, TimeoutSeconds: 5}, "up", nil)
	if err == nil || err.Error() != "bad_data" {
		t.Fatalf("unexpected Prometheus query error: %v", err)
	}
}

func TestClusterDependencyChecksCoverAllClusterScopedModels(t *testing.T) {
	if len(clusterDependencySpecs) < 20 {
		t.Fatalf("expected the complete cluster dependency list, got %d entries", len(clusterDependencySpecs))
	}

	for _, wantTable := range []string{
		"nodes",
		"data_source_clusters",
		"platform_variable_samples",
		"platform_variable_latest_samples",
		"alert_events",
		"job_histories",
		"job_currents",
		"storage_quota_samples",
	} {
		if !hasClusterDependencyTable(wantTable) {
			t.Fatalf("dependency table %q is missing", wantTable)
		}
	}
}

func TestCollectClusterDependenciesWithCounter(t *testing.T) {
	noDependencies, err := collectClusterDependenciesWithCounter(func(clusterDependencySpec) (int64, error) {
		return 0, nil
	})
	if err != nil || len(noDependencies) != 0 {
		t.Fatalf("expected no dependencies, got %v, %v", noDependencies, err)
	}

	counts := map[string]int64{
		"nodes":                     2,
		"platform_variable_samples": 123,
		"data_source_clusters":      1,
	}
	dependencies, err := collectClusterDependenciesWithCounter(func(spec clusterDependencySpec) (int64, error) {
		return counts[spec.table], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(dependencies) != len(counts) {
		t.Fatalf("dependency count = %d, want %d: %#v", len(dependencies), len(counts), dependencies)
	}
	if dependencies[0].Resource != "节点" || dependencies[0].Count != 2 {
		t.Fatalf("unexpected first dependency: %#v", dependencies[0])
	}
	if dependencies[1].Resource != "数据源绑定" || dependencies[1].Count != 1 {
		t.Fatalf("unexpected second dependency: %#v", dependencies[1])
	}
	if dependencies[2].Resource != "平台变量历史采样" || dependencies[2].Count != 123 {
		t.Fatalf("unexpected third dependency: %#v", dependencies[2])
	}

	for _, expected := range clusterDependencySpecs {
		dependencies, err := collectClusterDependenciesWithCounter(func(spec clusterDependencySpec) (int64, error) {
			if spec.table == expected.table {
				return 1, nil
			}
			return 0, nil
		})
		if err != nil || len(dependencies) != 1 || dependencies[0].Resource != expected.resource || dependencies[0].Count != 1 {
			t.Fatalf("dependency %q was not collected correctly: %#v, %v", expected.table, dependencies, err)
		}
	}
}

func TestClusterDeleteConflictBodyAndForeignKeyDetection(t *testing.T) {
	body := clusterDeleteConflictBody([]ClusterDependency{{Resource: "数据源绑定", Count: 1}})
	if body.Error != "cluster has dependent records" || body.Message == "" || len(body.Dependencies) != 1 {
		t.Fatalf("unexpected conflict body: %#v", body)
	}
	if !isForeignKeyViolation(&pgconn.PgError{Code: "23503"}) {
		t.Fatal("expected PostgreSQL foreign key violation to be recognized")
	}
	if isForeignKeyViolation(&pgconn.PgError{Code: "23505"}) {
		t.Fatal("unexpected foreign key violation")
	}
	if isForeignKeyViolation(errors.New("foreign key constraint text without PostgreSQL error type")) {
		t.Fatal("unexpected text-only foreign key violation")
	}
}

func hasClusterDependencyTable(table string) bool {
	for _, spec := range clusterDependencySpecs {
		if spec.table == table {
			return true
		}
	}
	return false
}
