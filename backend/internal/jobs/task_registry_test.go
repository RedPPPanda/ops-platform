package jobs

import "testing"

func TestBuiltinTaskRegistryHasStableManifestForEveryTask(t *testing.T) {
	handlers := taskHandlerRegistry.List()
	if len(handlers) == 0 {
		t.Fatal("expected builtin task handlers")
	}
	manifestKeys := map[string]struct{}{}
	for _, handler := range handlers {
		manifest := handler.Manifest()
		if err := manifest.Validate(); err != nil {
			t.Fatalf("invalid manifest for %s: %v", handler.Type(), err)
		}
		if _, exists := manifestKeys[manifest.Key]; exists {
			t.Fatalf("duplicate manifest key: %s", manifest.Key)
		}
		manifestKeys[manifest.Key] = struct{}{}
	}

	handler, ok := taskHandlerRegistry.Get(TaskExtensionEvaluation)
	if !ok {
		t.Fatalf("missing handler for %s", TaskExtensionEvaluation)
	}
	if handler.Manifest().Key != "extension-platform-runtime" {
		t.Fatalf("generic extension handler key = %q", handler.Manifest().Key)
	}
	for _, legacyType := range []string{TaskStorageQuotaAlert, TaskSlurmOOMRiskAlert} {
		if _, ok := taskHandlerRegistry.Get(legacyType); ok {
			t.Fatalf("legacy alert task %s must not remain an active handler", legacyType)
		}
	}
}
