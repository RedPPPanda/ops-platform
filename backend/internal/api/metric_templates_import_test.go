package api

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMonitoringTemplateFilePathUsesConfigRoot(t *testing.T) {
	configRoot := t.TempDir()
	workingDir := t.TempDir()
	t.Chdir(workingDir)
	t.Setenv("CONFIG_ROOT", configRoot)

	configDir := filepath.Join(configRoot, "monitoring-templates")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("create monitoring template directory: %v", err)
	}

	expected := filepath.Join(configDir, "unified_exporter.json")
	if err := os.WriteFile(expected, []byte(`{"templates":[]}`), 0o644); err != nil {
		t.Fatalf("write monitoring template file: %v", err)
	}

	path, ok := monitoringTemplateFilePath("unified_exporter")
	if !ok {
		t.Fatal("expected monitoring template file to be found")
	}
	if path != expected {
		t.Fatalf("expected path %q, got %q", expected, path)
	}

	if err := os.Remove(expected); err != nil {
		t.Fatalf("remove monitoring template file: %v", err)
	}
	if path, ok := monitoringTemplateFilePath("unified_exporter"); ok || path != "" {
		t.Fatalf("expected missing monitoring template to return not found, got path=%q ok=%v", path, ok)
	}
}
