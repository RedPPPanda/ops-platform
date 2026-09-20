package extensions

import (
	"context"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

type testManagementAdapter struct{}

func (testManagementAdapter) ConfigSchema() ConfigSchema { return ConfigSchema{Version: "v1"} }

func (testManagementAdapter) Defaults() models.JSONB { return models.JSONB{} }

func (testManagementAdapter) ConfigFromTask(models.JSONB, bool, int) (models.JSONB, error) {
	return models.JSONB{}, nil
}

func (testManagementAdapter) ApplyConfig(models.JSONB, bool, int, models.JSONB) (models.JSONB, bool, int, error) {
	return models.JSONB{}, true, 60, nil
}

func (testManagementAdapter) RuntimeStatus(context.Context, ManagementRuntimeRequest) (models.JSONB, error) {
	return models.JSONB{}, nil
}

func TestManagementRegistryRegistersAndSortsExtensionContributions(t *testing.T) {
	registry := NewManagementRegistry()
	adapter := testManagementAdapter{}
	for _, key := range []string{"zeta-extension", "alpha-extension"} {
		if err := registry.Register(ExtensionRegistration{
			Manifest: Manifest{
				ContractVersion: ContractVersion,
				Key:             key,
				Version:         "1.0.0",
				Name:            key,
				Runtime:         RuntimeBuiltin,
				Provider:        "test." + key,
			},
			Binding:    &ExecutionBinding{Kind: ExecutionBindingScheduledTask, Key: key + "_task"},
			Management: adapter,
		}); err != nil {
			t.Fatalf("register %s: %v", key, err)
		}
	}

	items := registry.List()
	if len(items) != 2 || items[0].Manifest.Key != "alpha-extension" || items[1].Manifest.Key != "zeta-extension" {
		t.Fatalf("registry list = %#v, want sorted registered contributions", items)
	}
	if got, ok := registry.Get(" alpha-extension "); !ok || got.Binding == nil || got.Binding.Kind != ExecutionBindingScheduledTask {
		t.Fatalf("registry lookup did not return the scheduled binding: %#v, %v", got, ok)
	}
	if err := registry.Register(items[0]); err == nil {
		t.Fatal("duplicate management registration was accepted")
	}
}

func TestManagementRuntimeRequestCarriesSnapshotTime(t *testing.T) {
	now := time.Date(2026, time.September, 15, 0, 0, 0, 0, time.UTC)
	request := ManagementRuntimeRequest{Now: now, Config: models.JSONB{"enabled": true}}
	if !request.Now.Equal(now) || request.Config["enabled"] != true {
		t.Fatalf("runtime request lost management snapshot: %#v", request)
	}
}

func TestConfigSchemaValidatesRuntimeFormShape(t *testing.T) {
	minimum := 0.0
	maximum := 100.0
	schema := ConfigSchema{
		Version: "v1",
		Fields: []ConfigField{
			{Key: "enabled", Label: "Enabled", Type: ConfigFieldTypeBoolean, Default: true},
			{Key: "threshold", Label: "Threshold", Type: ConfigFieldTypePercentage, Default: 80.0, Min: &minimum, Max: &maximum},
			{Key: "scope", Label: "Scope", Type: ConfigFieldTypeEnum, Default: "all", Options: []ConfigOption{{Value: "all", Label: "All"}, {Value: "fileset", Label: "Fileset"}}},
		},
	}

	valid := models.JSONB{"enabled": true, "threshold": 80.0, "scope": "all"}
	if err := schema.ValidateConfig(valid); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if err := schema.ValidateConfig(models.JSONB{"enabled": true, "threshold": 101.0, "scope": "all"}); err == nil {
		t.Fatal("out-of-range percentage was accepted")
	}
	if err := schema.ValidateConfig(models.JSONB{"enabled": true, "threshold": 80.0, "scope": "all", "new_capability": true}); err == nil {
		t.Fatal("unknown runtime field was accepted")
	}
}
