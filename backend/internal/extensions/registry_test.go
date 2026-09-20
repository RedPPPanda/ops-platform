package extensions

import (
	"context"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

type testProvider struct {
	manifest Manifest
}

func (provider testProvider) Manifest() Manifest { return provider.manifest }

func (provider testProvider) Evaluate(context.Context, EvaluationRequest) (EvaluationResult, error) {
	return EvaluationResult{Findings: []Finding{{
		ExtensionKey: provider.manifest.Key,
		RuleKey:      "test-rule",
		Identity:     FindingIdentity{ClusterID: 1, ObjectType: "node", ObjectKey: "node-a"},
		State:        "active",
		DedupKey:     "test:1:node-a",
		ObservedAt:   time.Now().UTC(),
	}}}, nil
}

type testTaskHandler struct{}

func (testTaskHandler) Type() string { return "test_task" }
func (testTaskHandler) Manifest() Manifest {
	return Manifest{ContractVersion: ContractVersion, Key: "test-task", Version: "1.0.0", Name: "Test task", Runtime: RuntimeBuiltin, Provider: "test"}
}
func (testTaskHandler) Normalize(config models.JSONB) (models.JSONB, error) { return config, nil }
func (testTaskHandler) Execute(context.Context, TaskRequest) (TaskResult, error) {
	return TaskResult{Message: "ok"}, nil
}

func TestManifestValidationRejectsDuplicateCapabilities(t *testing.T) {
	manifest := Manifest{ContractVersion: ContractVersion, Key: "test", Version: "1.0.0", Name: "Test", Runtime: RuntimeBuiltin, Provider: "test", Capabilities: []string{"metrics.query", "metrics.query"}}
	if err := manifest.Validate(); err == nil {
		t.Fatal("expected duplicate capabilities to be rejected")
	}
}

func TestProviderRegistryEvaluatesValidatedProvider(t *testing.T) {
	registry := NewProviderRegistry()
	provider := testProvider{manifest: Manifest{ContractVersion: ContractVersion, Key: "test-provider", Version: "1.0.0", Name: "Test provider", Runtime: RuntimeBuiltin, Provider: "test"}}
	if err := registry.Register(provider); err != nil {
		t.Fatal(err)
	}
	result, err := registry.Evaluate(context.Background(), EvaluationRequest{ExtensionKey: "test-provider", Now: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 || result.Findings[0].Identity.ObjectKey != "node-a" {
		t.Fatalf("unexpected evaluation result: %#v", result)
	}
}

func TestTaskRegistryRejectsDuplicateTaskOrManifest(t *testing.T) {
	registry := NewTaskRegistry()
	first := testTaskHandler{}
	if err := registry.Register(first); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(first); err == nil {
		t.Fatal("expected duplicate task type to be rejected")
	}
}
