package api

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"ops-platform/backend/internal/dataarchive"
	"ops-platform/backend/internal/models"
)

func TestDataStorageOverviewKeepsArchiveConfigWhenProgressFails(t *testing.T) {
	cfg := models.DataFileArchiveConfig{ID: 1, Enabled: true, Path: "/archive"}
	progressErr := errors.New("legacy archive boundary could not be verified")
	response := dataStorageOverviewResponse(cfg, time.Unix(1, 0))
	addDataStorageProgress(response, dataarchive.ProgressSummary{}, progressErr)

	if response["archive"] != cfg {
		t.Fatalf("archive config = %#v, want enabled config %#v", response["archive"], cfg)
	}
	if got := response["archive_progress_error_code"]; got != "progress_unavailable" {
		t.Fatalf("archive progress error code = %#v, want progress_unavailable", got)
	}
	if got, ok := response["archive_progress_error"].(string); !ok || got == "" || got == progressErr.Error() {
		t.Fatalf("archive progress error = %#v, want a non-sensitive user message", got)
	}
	if _, ok := response["archive_progress"]; ok {
		t.Fatal("failed progress calculation must not fabricate a progress payload")
	}
}

func TestDataStorageOverviewIncludesProgressWhenAvailable(t *testing.T) {
	cfg := models.DataFileArchiveConfig{ID: 1, Enabled: true}
	progress := dataarchive.ProgressSummary{PendingRows: 3, TablesTotal: 2}
	response := dataStorageOverviewResponse(cfg, time.Unix(1, 0))
	addDataStorageProgress(response, progress, nil)

	if !reflect.DeepEqual(response["archive_progress"], progress) {
		t.Fatalf("archive progress = %#v, want %#v", response["archive_progress"], progress)
	}
	if _, ok := response["archive_progress_error"]; ok {
		t.Fatal("successful progress calculation must not include an error")
	}
}
