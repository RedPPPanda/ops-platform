package buildinfo

import "testing"

func TestCurrent(t *testing.T) {
	oldVersion, oldCommit, oldTime := Version, GitCommit, BuildTime
	t.Cleanup(func() {
		Version, GitCommit, BuildTime = oldVersion, oldCommit, oldTime
	})

	Version = "v1.0.11"
	GitCommit = "test-commit"
	BuildTime = "2026-09-29T00:00:00Z"

	got := Current()
	if got.Version != Version || got.GitCommit != GitCommit || got.BuildTime != BuildTime {
		t.Fatalf("unexpected build info: %#v", got)
	}
}
