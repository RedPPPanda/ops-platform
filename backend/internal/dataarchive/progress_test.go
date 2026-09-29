package dataarchive

import "testing"

func TestDirectorySizeMissingDirectory(t *testing.T) {
	if got := directorySize(t.TempDir() + "/missing"); got != 0 {
		t.Fatalf("directorySize(missing) = %d", got)
	}
}
