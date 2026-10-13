package jobmonitoring

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"ops-platform/backend/internal/models"
)

type fakeBackend struct {
	clusters           []models.Cluster
	syncedWithBindings []bool
	requestedCodes     []string
	archiveResults     map[uint]ArchiveResult
	archiveErrors      map[uint]error
	archivedClusterIDs []uint
	archiveMaxJobs     []int
	archiveSources     map[string]struct{}
	backfillResults    map[uint]ArchiveResult
	accountingResults  map[uint]ArchiveResult
	cleanupCount       int64
	cleanupCalls       int
	syncErr            error
	operationErr       error
}

func (backend *fakeBackend) SyncProjections(includeBindings bool) error {
	backend.syncedWithBindings = append(backend.syncedWithBindings, includeBindings)
	return backend.syncErr
}

func (backend *fakeBackend) Clusters(codes []string) ([]models.Cluster, error) {
	backend.requestedCodes = codes
	return backend.clusters, nil
}

func (backend *fakeBackend) ArchiveCluster(_ context.Context, cluster models.Cluster, _ models.JSONB, maxJobs int, sources map[string]struct{}) (ArchiveResult, error) {
	backend.archivedClusterIDs = append(backend.archivedClusterIDs, cluster.ID)
	backend.archiveMaxJobs = append(backend.archiveMaxJobs, maxJobs)
	backend.archiveSources = sources
	err := backend.archiveErrors[cluster.ID]
	if err == nil {
		err = backend.operationErr
	}
	return backend.archiveResults[cluster.ID], err
}

func (backend *fakeBackend) BackfillCluster(_ context.Context, cluster models.Cluster, _ models.JSONB, _ map[string]struct{}) (ArchiveResult, error) {
	return backend.backfillResults[cluster.ID], backend.operationErr
}

func (backend *fakeBackend) ArchiveAccountingCluster(_ context.Context, cluster models.Cluster, _ models.JSONB, _ map[string]struct{}) (ArchiveResult, error) {
	return backend.accountingResults[cluster.ID], backend.operationErr
}

func (backend *fakeBackend) CleanupArchive(models.JSONB) (int64, error) {
	backend.cleanupCalls++
	return backend.cleanupCount, backend.operationErr
}

func TestServiceArchiveOwnsSelectionBoundsAndAggregation(t *testing.T) {
	backend := &fakeBackend{
		clusters: []models.Cluster{{ID: 1}, {ID: 2}},
		archiveResults: map[uint]ArchiveResult{
			1: {Clusters: 1, Jobs: 3, Samples: 5},
			2: {Skipped: 1},
		},
		cleanupCount: 7,
	}
	service := NewService(backend)
	result, err := service.Archive(context.Background(), models.JSONB{
		"source": map[string]any{
			"cluster_codes":    []any{" alpha ", "beta"},
			"data_source_keys": []any{"main", "secondary"},
		},
		"policy": map[string]any{"max_jobs_per_cluster": 50000},
	})
	if err != nil {
		t.Fatalf("Archive() error = %v", err)
	}
	if !reflect.DeepEqual(backend.syncedWithBindings, []bool{true}) {
		t.Fatalf("sync calls = %#v", backend.syncedWithBindings)
	}
	if !reflect.DeepEqual(backend.requestedCodes, []string{"alpha", "beta"}) {
		t.Fatalf("cluster codes = %#v", backend.requestedCodes)
	}
	if !reflect.DeepEqual(backend.archiveMaxJobs, []int{20000, 20000}) {
		t.Fatalf("max jobs = %#v", backend.archiveMaxJobs)
	}
	if len(backend.archiveSources) != 2 {
		t.Fatalf("source filter = %#v", backend.archiveSources)
	}
	if result.Clusters != 1 || result.Jobs != 3 || result.Samples != 5 || result.Skipped != 1 || result.Cleaned != 7 {
		t.Fatalf("aggregated result = %#v", result)
	}
}

func TestServiceBackfillAggregatesEveryCluster(t *testing.T) {
	backend := &fakeBackend{
		clusters: []models.Cluster{{ID: 1}, {ID: 2}},
		backfillResults: map[uint]ArchiveResult{
			1: {Clusters: 1, BackfilledJobs: 2, BackfilledSamples: 10},
			2: {Clusters: 1, BackfilledJobs: 3, MissingCurrentJobs: 1},
		},
	}
	result, err := NewService(backend).Backfill(context.Background(), models.JSONB{})
	if err != nil {
		t.Fatalf("Backfill() error = %v", err)
	}
	if result.Clusters != 2 || result.BackfilledJobs != 5 || result.BackfilledSamples != 10 || result.MissingCurrentJobs != 1 {
		t.Fatalf("aggregated result = %#v", result)
	}
}

func TestServiceRejectsEmptyClusterSelection(t *testing.T) {
	_, err := NewService(&fakeBackend{}).ArchiveAccounting(context.Background(), models.JSONB{})
	if err == nil || err.Error() != "no clusters matched for job accounting archive" {
		t.Fatalf("ArchiveAccounting() error = %v", err)
	}
}

func TestServiceReturnsPartialResultOnClusterFailure(t *testing.T) {
	wantErr := errors.New("archive failed")
	backend := &fakeBackend{
		clusters:       []models.Cluster{{ID: 1}},
		archiveResults: map[uint]ArchiveResult{1: {Clusters: 1, Jobs: 2}},
		operationErr:   wantErr,
	}
	result, err := NewService(backend).Archive(context.Background(), models.JSONB{})
	if !errors.Is(err, wantErr) || result.Clusters != 1 || result.Jobs != 2 {
		t.Fatalf("Archive() = (%#v, %v), want partial result and %v", result, err, wantErr)
	}
}

func TestServiceArchiveContinuesAcrossClustersButSkipsCleanupOnPartialFailure(t *testing.T) {
	wantErr := errors.New("source snapshot is stale")
	backend := &fakeBackend{
		clusters: []models.Cluster{{ID: 2, Code: "hanhai22"}, {ID: 3, Code: "hanhai25"}},
		archiveResults: map[uint]ArchiveResult{
			3: {Clusters: 1, Jobs: 7, Samples: 21},
		},
		archiveErrors: map[uint]error{2: wantErr},
		cleanupCount:  99,
	}
	result, err := NewService(backend).Archive(context.Background(), models.JSONB{})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Archive() error = %v, want wrapped cluster error", err)
	}
	if !strings.Contains(err.Error(), "cluster hanhai22 archive") {
		t.Fatalf("Archive() error lacks cluster provenance: %v", err)
	}
	if !reflect.DeepEqual(backend.archivedClusterIDs, []uint{2, 3}) {
		t.Fatalf("archive cluster calls = %v, want both clusters", backend.archivedClusterIDs)
	}
	if result.Clusters != 1 || result.Jobs != 7 || result.Samples != 21 {
		t.Fatalf("aggregated successful cluster result = %#v", result)
	}
	if backend.cleanupCalls != 0 {
		t.Fatalf("CleanupArchive called %d times after partial source failure", backend.cleanupCalls)
	}
}
