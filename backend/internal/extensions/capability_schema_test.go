package extensions

import "testing"

func TestCapabilityCatalogValidatesMetricObjectRelationship(t *testing.T) {
	catalog := CapabilityCatalog{
		ContractVersion: ContractVersion,
		ProviderKey:     "test-provider",
		Version:         "1.0.0",
		Objects:         []ObjectDescriptor{{Key: "job", DisplayName: "Job", IdentityFields: []string{"cluster_id", "job_id"}}},
		Metrics: []MetricDescriptor{{
			Key: "memory", DisplayName: "Memory", ObjectType: "job", ValueType: MetricValueNumber,
			Operators: []string{">="},
		}},
	}
	if err := catalog.Validate(); err != nil {
		t.Fatal(err)
	}
	catalog.Metrics[0].ObjectType = "node"
	if err := catalog.Validate(); err == nil {
		t.Fatal("expected metric with unknown object type to be rejected")
	}
}

func TestCapabilityCatalogRejectsDuplicateMetricKeys(t *testing.T) {
	catalog := CapabilityCatalog{
		ContractVersion: ContractVersion,
		ProviderKey:     "test-provider",
		Version:         "1.0.0",
		Objects:         []ObjectDescriptor{{Key: "job", DisplayName: "Job", IdentityFields: []string{"job_id"}}},
		Metrics: []MetricDescriptor{
			{Key: "memory", DisplayName: "Memory", ObjectType: "job", ValueType: MetricValueNumber, Operators: []string{">="}},
			{Key: "memory", DisplayName: "Memory again", ObjectType: "job", ValueType: MetricValueNumber, Operators: []string{"<"}},
		},
	}
	if err := catalog.Validate(); err == nil {
		t.Fatal("expected duplicate metric keys to be rejected")
	}
}
