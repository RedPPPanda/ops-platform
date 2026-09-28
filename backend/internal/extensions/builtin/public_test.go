package builtin

import (
	"context"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func TestPublicRegistriesExposeGenericAndOptionalInstances(t *testing.T) {
	management := NewManagementRegistry()
	providers := NewProviderRegistry()
	want := map[string]bool{
		JobHealthExtensionKey:    false,
		SlurmOOMRiskExtensionKey: false,
		StorageQuotaExtensionKey: false,
	}
	for _, item := range management.List() {
		if _, ok := want[item.Manifest.Key]; !ok {
			t.Fatalf("unexpected public extension %q", item.Manifest.Key)
		}
		want[item.Manifest.Key] = true
		if item.Binding == nil || item.Binding.Key == "" {
			t.Fatalf("extension %q has no scheduled binding", item.Manifest.Key)
		}
	}
	for key, found := range want {
		if !found {
			t.Fatalf("public extension %q is not registered", key)
		}
		if _, ok := providers.Get(key); !ok {
			t.Fatalf("public provider %q is not registered", key)
		}
	}
	registration, ok := management.Get(StorageQuotaExtensionKey)
	if !ok {
		t.Fatal("GPFS management registration is missing")
	}
	if enabled, ok := registration.Management.Defaults()["enabled"].(bool); !ok || enabled {
		t.Fatal("GPFS must remain disabled by default")
	}
}

func TestPublicProvidersDegradeWithoutOptionalProviders(t *testing.T) {
	now := time.Now().UTC()
	providers := NewProviderRegistry()
	for _, key := range []string{JobHealthExtensionKey, SlurmOOMRiskExtensionKey, StorageQuotaExtensionKey} {
		result, err := providers.Evaluate(context.Background(), extensions.EvaluationRequest{ExtensionKey: key, Config: models.JSONB{}, Now: now})
		if err != nil {
			t.Fatalf("%s should degrade without provider: %v", key, err)
		}
		if len(result.Quality) == 0 || result.Quality[0].Status != extensions.DataQualityMissing {
			t.Fatalf("%s should report missing provider quality, got %#v", key, result.Quality)
		}
	}
}
