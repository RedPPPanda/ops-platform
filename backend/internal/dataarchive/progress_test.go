package dataarchive

import (
	"context"
	"errors"
	"testing"
)

func TestDirectorySizeMissingDirectory(t *testing.T) {
	if got, err := directorySize(context.Background(), t.TempDir()+"/missing"); err != nil || got != 0 {
		t.Fatalf("directorySize(missing) = %d, err=%v", got, err)
	}
}

func TestDirectorySizeHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := directorySize(ctx, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatalf("directorySize canceled error = %v, want context.Canceled", err)
	}
}

func TestVerifyLegacyArchiveBoundaryHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := verifyLegacyArchiveBoundary(ctx, t.TempDir(), "archive_fixture_rows", 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("verifyLegacyArchiveBoundary canceled error = %v, want context.Canceled", err)
	}
}
