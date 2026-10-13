package dataarchive

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ops-platform/backend/internal/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestArchiveCursorInitializationIsConflictSafe(t *testing.T) {
	db := openArchiveIntegrationDB(t)
	const workers = 2
	start := make(chan struct{})
	results := make(chan models.DataFileArchiveCursor, workers)
	errors := make(chan error, workers)
	var group sync.WaitGroup
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			cursor, err := ensureArchiveCursor(db, "archive_fixture_rows")
			if err != nil {
				errors <- err
				return
			}
			// Both concurrent initializers must be able to continue with the
			// single durable cursor they obtained.
			var count int64
			err = db.Model(&models.DataFileArchiveCursor{}).Where("id = ?", cursor.ID).Count(&count).Error
			if err != nil {
				errors <- err
				return
			}
			if count != 1 {
				errors <- fmt.Errorf("cursor disappeared after initialization")
				return
			}
			results <- cursor
		}()
	}
	close(start)
	group.Wait()
	close(results)
	close(errors)
	for err := range errors {
		t.Fatalf("concurrent cursor initialization failed: %v", err)
	}
	var ids []uint
	for cursor := range results {
		ids = append(ids, cursor.ID)
	}
	if len(ids) != workers || ids[0] != ids[1] {
		t.Fatalf("workers did not converge on one cursor: %v", ids)
	}
	var count int64
	if err := db.Model(&models.DataFileArchiveCursor{}).Where("table_name = ?", "archive_fixture_rows").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("cursor row count = %d, want 1", count)
	}
}

func TestArchiveLegacyEpochCursorResumesWithoutDuplicatesOrGaps(t *testing.T) {
	db := openArchiveIntegrationDB(t)
	root := t.TempDir()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for id := uint64(1); id <= 10; id++ {
		if err := db.Exec("INSERT INTO archive_fixture_rows (id, created_at, value) VALUES (?, ?, ?)", id, base.Add(time.Duration(id)*time.Minute), fmt.Sprintf("row-%d", id)).Error; err != nil {
			t.Fatal(err)
		}
	}
	legacy := models.DataFileArchiveCursor{TableName: "archive_fixture_rows", CursorAt: time.Unix(0, 0).UTC(), CursorID: 4, ExportedRows: 4}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(root, "archive_fixture_rows", time.Now().Format("2006-01")+".jsonl")
	if err := os.MkdirAll(filepath.Dir(archivePath), 0750); err != nil {
		t.Fatal(err)
	}
	archive, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	for id := uint64(1); id <= 4; id++ {
		line, _ := json.Marshal(map[string]any{"exported_at": base.Add(time.Duration(id) * time.Minute), "row": map[string]any{"id": id}})
		if _, err := archive.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}

	info := tableInfo{Name: "archive_fixture_rows", TimeColumn: "created_at"}
	count, err := exportTableWithDB(context.Background(), db, root, info, 100, 100)
	if err != nil {
		t.Fatalf("resume from legacy cursor: %v", err)
	}
	if count != 6 {
		t.Fatalf("resumed rows = %d, want 6", count)
	}
	assertArchiveIDs(t, archivePath, 1, 10)

	var cursor models.DataFileArchiveCursor
	if err := db.Where("table_name = ?", info.Name).First(&cursor).Error; err != nil {
		t.Fatal(err)
	}
	if cursor.CursorID != 10 || !cursor.CursorAt.Equal(base.Add(10*time.Minute)) || cursor.ExportedRows != 10 {
		t.Fatalf("cursor after resume = id:%d at:%s exported:%d", cursor.CursorID, cursor.CursorAt, cursor.ExportedRows)
	}
	if cursor.UpdatedAt.IsZero() {
		t.Fatal("expected cursor updated_at to be refreshed")
	}

	count, err = exportTableWithDB(context.Background(), db, root, info, 100, 100)
	if err != nil || count != 0 {
		t.Fatalf("second run should be idempotent: rows=%d err=%v", count, err)
	}
	assertArchiveIDs(t, archivePath, 1, 10)

	for id := uint64(11); id <= 12; id++ {
		if err := db.Exec("INSERT INTO archive_fixture_rows (id, created_at, value) VALUES (?, ?, ?)", id, base.Add(time.Duration(id)*time.Minute), fmt.Sprintf("row-%d", id)).Error; err != nil {
			t.Fatal(err)
		}
	}
	count, err = exportTableWithDB(context.Background(), db, root, info, 100, 100)
	if err != nil || count != 2 {
		t.Fatalf("third run should append only new rows: rows=%d err=%v", count, err)
	}
	assertArchiveIDs(t, archivePath, 1, 12)
	if err := db.Where("table_name = ?", info.Name).First(&cursor).Error; err != nil {
		t.Fatal(err)
	}
	if cursor.CursorID != 12 || cursor.ExportedRows != 12 {
		t.Fatalf("final cursor = id:%d exported:%d, want 12/12", cursor.CursorID, cursor.ExportedRows)
	}
}

func TestArchiveProductionScaleTimezoneLegacyCursorResumesOnlyUnarchivedRows(t *testing.T) {
	db := openArchiveIntegrationDB(t)
	root := t.TempDir()
	info := tableInfo{Name: "archive_fixture_rows", TimeColumn: "created_at"}
	const firstID, archivedMaxID, sourceMaxID = uint64(1554), uint64(47694), uint64(48036)
	base := time.Date(2026, 7, 15, 11, 3, 59, 114102000, time.UTC)
	insertFixtureRowsRange(t, db, firstID, sourceMaxID, base)

	// Mirror production's two prior monthly archive files and exact archived
	// boundary. The boundary record's exported_at is later than every prior row.
	writeArchiveFixtureRows(t, filepath.Join(root, info.Name, "2026-08.jsonl.gz"), info.Name, firstID, 29777, time.Date(2026, 8, 31, 22, 23, 51, 307669000, time.UTC))
	writeArchiveFixtureRows(t, filepath.Join(root, info.Name, "2026-09.jsonl.gz"), info.Name, 29778, archivedMaxID, time.Date(2026, 9, 28, 22, 53, 43, 774638000, time.UTC))
	legacyAt := time.Date(1970, 1, 1, 0, 0, 0, 0, time.FixedZone("UTC+08", 8*60*60))
	cursor := models.DataFileArchiveCursor{TableName: info.Name, CursorAt: legacyAt, CursorID: archivedMaxID, ExportedRows: archivedMaxID - firstID + 1}
	if err := db.Create(&cursor).Error; err != nil {
		t.Fatal(err)
	}
	var stored models.DataFileArchiveCursor
	if err := db.Where("table_name = ?", info.Name).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if !isLegacyEpochCursor(stored.CursorAt) {
		t.Fatalf("timezone-adjusted epoch was not recognized: %s (unix=%d)", stored.CursorAt, stored.CursorAt.Unix())
	}

	count, err := exportTableWithDB(context.Background(), db, root, info, 1000, 100000)
	if err != nil {
		t.Fatalf("first production-scale resume: %v", err)
	}
	if count != 342 {
		t.Fatalf("first resume exported %d rows, want 342", count)
	}
	currentFile := filepath.Join(root, info.Name, time.Now().Format("2006-01")+".jsonl")
	assertArchiveFileIDs(t, currentFile, 47695, 48036)
	assertArchiveTreeExactRange(t, filepath.Join(root, info.Name), firstID, sourceMaxID)

	if err := db.Where("table_name = ?", info.Name).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.CursorID != sourceMaxID || stored.ExportedRows != sourceMaxID-firstID+1 {
		t.Fatalf("cursor after first resume id=%d exported_rows=%d, want %d/%d", stored.CursorID, stored.ExportedRows, sourceMaxID, sourceMaxID-firstID+1)
	}
	wantLastAt := base.Add(time.Duration(sourceMaxID-firstID) * time.Microsecond)
	if !stored.CursorAt.Equal(wantLastAt) {
		t.Fatalf("cursor timestamp=%s, want %s", stored.CursorAt, wantLastAt)
	}
	stableCursor := stored
	fileInfo, err := os.Stat(currentFile)
	if err != nil {
		t.Fatal(err)
	}
	count, err = exportTableWithDB(context.Background(), db, root, info, 1000, 100000)
	if err != nil || count != 0 {
		t.Fatalf("second cycle exported %d rows, err=%v; want 0", count, err)
	}
	if err := db.Where("table_name = ?", info.Name).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.CursorAt != stableCursor.CursorAt || stored.CursorID != stableCursor.CursorID || stored.ExportedRows != stableCursor.ExportedRows || !stored.UpdatedAt.Equal(stableCursor.UpdatedAt) {
		t.Fatalf("second cycle changed cursor: before=%#v after=%#v", stableCursor, stored)
	}
	fileInfoAfter, err := os.Stat(currentFile)
	if err != nil {
		t.Fatal(err)
	}
	if fileInfoAfter.Size() != fileInfo.Size() {
		t.Fatalf("second cycle changed archive size: before=%d after=%d", fileInfo.Size(), fileInfoAfter.Size())
	}

	insertFixtureRowsRange(t, db, 48037, 48050, base)
	count, err = exportTableWithDB(context.Background(), db, root, info, 1000, 100000)
	if err != nil || count != 14 {
		t.Fatalf("third cycle exported %d rows, err=%v; want 14", count, err)
	}
	assertArchiveFileIDs(t, currentFile, 47695, 48050)
	assertArchiveTreeExactRange(t, filepath.Join(root, info.Name), firstID, 48050)
	if err := db.Where("table_name = ?", info.Name).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.CursorID != 48050 || stored.ExportedRows != 46497 {
		t.Fatalf("cursor after append id=%d exported_rows=%d, want 48050/46497", stored.CursorID, stored.ExportedRows)
	}
}

func TestArchiveLegacyCursorUsesIDTieBreakForEqualTimestamps(t *testing.T) {
	db := openArchiveIntegrationDB(t)
	root := t.TempDir()
	info := tableInfo{Name: "archive_fixture_rows", TimeColumn: "created_at"}
	sameAt := time.Date(2026, 9, 28, 22, 44, 13, 701320000, time.FixedZone("UTC+08", 8*60*60))
	for id := uint64(47690); id <= 47695; id++ {
		if err := db.Exec("INSERT INTO archive_fixture_rows (id, created_at, value) VALUES (?, ?, ?)", id, sameAt, fmt.Sprintf("row-%d", id)).Error; err != nil {
			t.Fatal(err)
		}
	}
	writeArchiveFixtureRows(t, filepath.Join(root, info.Name, "2026-09.jsonl.gz"), info.Name, 47690, 47694, time.Date(2026, 9, 28, 22, 53, 43, 0, time.UTC))
	cursor := models.DataFileArchiveCursor{
		TableName: info.Name,
		CursorAt:  time.Date(1970, 1, 1, 0, 0, 0, 0, time.FixedZone("UTC+08", 8*60*60)),
		CursorID:  47694,
	}
	if err := db.Create(&cursor).Error; err != nil {
		t.Fatal(err)
	}
	count, err := exportTableWithDB(context.Background(), db, root, info, 100, 100)
	if err != nil || count != 1 {
		t.Fatalf("same-timestamp resume exported %d rows, err=%v; want only ID 47695", count, err)
	}
	currentFile := filepath.Join(root, info.Name, time.Now().Format("2006-01")+".jsonl")
	assertArchiveFileIDs(t, currentFile, 47695, 47695)
	assertArchiveTreeExactRange(t, filepath.Join(root, info.Name), 47690, 47695)
}

func TestArchiveLegacyCursorFailsClosedWhenArchiveBoundaryDisagrees(t *testing.T) {
	db := openArchiveIntegrationDB(t)
	root := t.TempDir()
	info := tableInfo{Name: "archive_fixture_rows", TimeColumn: "created_at"}
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	if err := db.Exec("INSERT INTO archive_fixture_rows (id, created_at, value) VALUES (?, ?, ?)", 47694, base, "row").Error; err != nil {
		t.Fatal(err)
	}
	writeArchiveFixtureRows(t, filepath.Join(root, info.Name, "2026-09.jsonl.gz"), info.Name, 47693, 47693, base)
	cursor := models.DataFileArchiveCursor{TableName: info.Name, CursorAt: time.Unix(0, 0).UTC(), CursorID: 47694}
	if err := db.Create(&cursor).Error; err != nil {
		t.Fatal(err)
	}
	_, err := exportTableWithDB(context.Background(), db, root, info, 100, 100)
	if err == nil || !strings.Contains(err.Error(), "legacy archive boundary mismatch") {
		t.Fatalf("expected archive boundary mismatch, got %v", err)
	}
	var after models.DataFileArchiveCursor
	if err := db.Where("table_name = ?", info.Name).First(&after).Error; err != nil {
		t.Fatal(err)
	}
	if after.CursorID != cursor.CursorID || !isLegacyEpochCursor(after.CursorAt) {
		t.Fatalf("mismatched boundary changed cursor: %#v", after)
	}
	currentFile := filepath.Join(root, info.Name, time.Now().Format("2006-01")+".jsonl")
	if _, err := os.Stat(currentFile); !os.IsNotExist(err) {
		t.Fatalf("archive output should not be created before boundary validation: stat err=%v", err)
	}
}

func TestIsLegacyEpochCursorRecognizesTimezoneAdjustedSentinels(t *testing.T) {
	if !isLegacyEpochCursor(time.Date(1970, 1, 1, 0, 0, 0, 0, time.FixedZone("UTC+08", 8*60*60))) {
		t.Fatal("UTC+08 wall epoch should be recognized as a legacy sentinel")
	}
	if !isLegacyEpochCursor(time.Unix(0, 0).UTC()) {
		t.Fatal("UTC Unix epoch should be recognized as a legacy sentinel")
	}
	if isLegacyEpochCursor(time.Date(2026, 9, 28, 22, 44, 13, 701320000, time.UTC)) {
		t.Fatal("normal archive timestamp must not be treated as a sentinel")
	}
}

func TestLegacyArchiveBoundaryRestoresTimestampWhenSourceRowWasPruned(t *testing.T) {
	root := t.TempDir()
	archivedAt := time.Date(2026, 9, 28, 22, 53, 43, 774638000, time.UTC)
	path := filepath.Join(root, "archive_fixture_rows", "2026-09.jsonl.gz")
	writeArchiveFixtureRows(t, path, "archive_fixture_rows", 47694, 47694, archivedAt)

	cursor := models.DataFileArchiveCursor{TableName: "archive_fixture_rows", CursorAt: time.Unix(0, 0).UTC(), CursorID: 47694}
	table := tableInfo{Name: cursor.TableName, TimeColumn: "created_at"}
	boundary, err := verifyLegacyArchiveBoundary(context.Background(), root, table.Name, cursor.CursorID)
	if err != nil {
		t.Fatalf("verify exact archived cursor boundary: %v", err)
	}
	got, err := legacyArchiveCursorTimestampFromBoundary(table, cursor, boundary)
	if err != nil {
		t.Fatalf("recover timestamp from exact archived row: %v", err)
	}
	if !got.Equal(archivedAt) {
		t.Fatalf("recovered timestamp=%s, want %s", got, archivedAt)
	}
}

func TestLegacyArchiveBoundaryWithoutTimestampFailsClosed(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "archive_fixture_rows", "2026-09.jsonl.gz")
	writeArchiveFixtureRowsWithoutTimestamp(t, path, "archive_fixture_rows", 88, 88, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC))

	cursor := models.DataFileArchiveCursor{TableName: "archive_fixture_rows", CursorAt: time.Unix(0, 0).UTC(), CursorID: 88}
	table := tableInfo{Name: cursor.TableName, TimeColumn: "created_at"}
	boundary, err := verifyLegacyArchiveBoundary(context.Background(), root, table.Name, cursor.CursorID)
	if err != nil {
		t.Fatalf("verify exact archived cursor boundary: %v", err)
	}
	if _, err := legacyArchiveCursorTimestampFromBoundary(table, cursor, boundary); err == nil || !strings.Contains(err.Error(), "lacks usable created_at timestamp") {
		t.Fatalf("expected fail-closed error for missing archived timestamp, got %v", err)
	}
}

func TestArchiveMissingLegacyCursorSourceRecoversFromVerifiedArchiveBoundary(t *testing.T) {
	db := openArchiveIntegrationDB(t)
	root := t.TempDir()
	cursor := models.DataFileArchiveCursor{TableName: "archive_fixture_rows", CursorAt: time.Unix(0, 0).UTC(), CursorID: 88, ExportedRows: 88}
	if err := db.Create(&cursor).Error; err != nil {
		t.Fatal(err)
	}
	archivedAt := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	newAt := archivedAt.Add(time.Minute)
	if err := db.Exec("INSERT INTO archive_fixture_rows (id, created_at, value) VALUES (?, ?, ?)", 89, newAt, "row-89").Error; err != nil {
		t.Fatal(err)
	}
	writeArchiveFixtureRows(t, filepath.Join(root, cursor.TableName, "2026-09.jsonl.gz"), cursor.TableName, 88, 88, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC))
	info := tableInfo{Name: cursor.TableName, TimeColumn: "created_at", EstimatedRows: 2}
	progress, err := tableProgressWithDB(context.Background(), db, root, info, cursor)
	if err != nil {
		t.Fatalf("read progress from verified archived cursor boundary: %v", err)
	}
	if progress.PendingRows != 1 || progress.CursorID != 88 || progress.CursorAt == nil || !progress.CursorAt.Equal(archivedAt) {
		t.Fatalf("progress should resume after archived row 88 without mutating cursor: %#v", progress)
	}
	var unchanged models.DataFileArchiveCursor
	if err := db.Where("table_name = ?", cursor.TableName).First(&unchanged).Error; err != nil {
		t.Fatal(err)
	}
	if !isLegacyEpochCursor(unchanged.CursorAt) || unchanged.CursorID != 88 {
		t.Fatalf("read-only progress mutated legacy cursor: %#v", unchanged)
	}

	count, err := exportTableWithDB(context.Background(), db, root, info, 100, 100)
	if err != nil || count != 1 {
		t.Fatalf("worker should append only row 89 from verified archive boundary: count=%d err=%v", count, err)
	}
	var after models.DataFileArchiveCursor
	if err := db.Where("table_name = ?", cursor.TableName).First(&after).Error; err != nil {
		t.Fatal(err)
	}
	if after.CursorID != 89 || !after.CursorAt.Equal(newAt) || after.ExportedRows != 89 {
		t.Fatalf("cursor did not advance from archived row 88 to source row 89: %#v", after)
	}
	assertArchiveTreeExactRange(t, filepath.Join(root, cursor.TableName), 88, 89)
}

func TestArchiveMissingLegacyCursorTimestampFailsClosed(t *testing.T) {
	db := openArchiveIntegrationDB(t)
	root := t.TempDir()
	cursor := models.DataFileArchiveCursor{TableName: "archive_fixture_rows", CursorAt: time.Unix(0, 0).UTC(), CursorID: 88, ExportedRows: 88}
	if err := db.Create(&cursor).Error; err != nil {
		t.Fatal(err)
	}
	writeArchiveFixtureRowsWithoutTimestamp(t, filepath.Join(root, cursor.TableName, "2026-09.jsonl.gz"), cursor.TableName, 88, 88, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC))
	_, err := exportTableWithDB(context.Background(), db, root, tableInfo{Name: cursor.TableName, TimeColumn: "created_at"}, 100, 100)
	if err == nil || !strings.Contains(err.Error(), "lacks usable created_at timestamp") {
		t.Fatalf("expected fail-closed diagnostic for missing archived timestamp, got %v", err)
	}
	var after models.DataFileArchiveCursor
	if err := db.Where("table_name = ?", cursor.TableName).First(&after).Error; err != nil {
		t.Fatal(err)
	}
	if after.CursorID != cursor.CursorID || !isLegacyEpochCursor(after.CursorAt) {
		t.Fatalf("unresolvable missing-source cursor was changed: %#v", after)
	}
}

func TestArchiveNormalCursorIsUnchanged(t *testing.T) {
	db := openArchiveIntegrationDB(t)
	at := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	cursor := models.DataFileArchiveCursor{TableName: "archive_fixture_rows", CursorAt: at, CursorID: 4, ExportedRows: 4}
	if err := db.Create(&cursor).Error; err != nil {
		t.Fatal(err)
	}
	got, err := normalizeLegacyArchiveCursor(context.Background(), db, t.TempDir(), tableInfo{Name: cursor.TableName, TimeColumn: "created_at"}, cursor)
	if err != nil {
		t.Fatal(err)
	}
	if got.CursorID != cursor.CursorID || !got.CursorAt.Equal(at) || got.ExportedRows != cursor.ExportedRows {
		t.Fatalf("normal cursor changed: %#v", got)
	}
}

func openArchiveIntegrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("OPS_PLATFORM_TEST_DSN"))
	if dsn == "" {
		t.Skip("OPS_PLATFORM_TEST_DSN is not set")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open archive integration database: %v", err)
	}
	schema := fmt.Sprintf("archive_test_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create isolated integration schema: %v", err)
	}
	testDSN := dsnWithArchiveSearchPath(dsn, schema)
	db, err := gorm.Open(postgres.Open(testDSN), &gorm.Config{})
	if err != nil {
		_ = admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error
		t.Fatalf("open isolated archive integration schema: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(8)
	if err := db.AutoMigrate(&models.DataFileArchiveCursor{}); err != nil {
		t.Fatalf("migrate isolated cursor table: %v", err)
	}
	if err := db.Exec(`CREATE TABLE archive_fixture_rows (id BIGINT PRIMARY KEY, created_at TIMESTAMPTZ, value TEXT)`).Error; err != nil {
		t.Fatalf("create isolated source table: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		if adminDB, err := admin.DB(); err == nil {
			defer adminDB.Close()
		}
		if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Errorf("drop isolated integration schema: %v", err)
		}
	})
	return db
}

func insertFixtureRowsRange(t *testing.T, db *gorm.DB, first, last uint64, base time.Time) {
	t.Helper()
	if err := db.Exec(`INSERT INTO archive_fixture_rows (id, created_at, value)
		SELECT series.id, ?::timestamptz + ((series.id - 1554) * interval '1 microsecond'), 'row-' || series.id::text
		FROM generate_series(?::bigint, ?::bigint) AS series(id)`, base, first, last).Error; err != nil {
		t.Fatalf("insert fixture IDs %d..%d: %v", first, last, err)
	}
}

func writeArchiveFixtureRows(t *testing.T, path, table string, first, last uint64, exportedAt time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	var output io.Writer = file
	var compressed *gzip.Writer
	if strings.HasSuffix(path, ".jsonl.gz") {
		compressed = gzip.NewWriter(file)
		output = compressed
	}
	buffered := bufio.NewWriter(output)
	for id := first; id <= last; id++ {
		line, err := json.Marshal(map[string]any{
			"table":       table,
			"operation":   "upsert",
			"exported_at": exportedAt,
			"row":         map[string]any{"id": id, "created_at": exportedAt},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := buffered.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
		if id == ^uint64(0) {
			break
		}
	}
	if err := buffered.Flush(); err != nil {
		t.Fatal(err)
	}
	if compressed != nil {
		if err := compressed.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeArchiveFixtureRowsWithoutTimestamp(t *testing.T, path, table string, first, last uint64, exportedAt time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	compressed := gzip.NewWriter(file)
	buffered := bufio.NewWriter(compressed)
	for id := first; id <= last; id++ {
		line, err := json.Marshal(map[string]any{
			"table":       table,
			"operation":   "upsert",
			"exported_at": exportedAt,
			"row":         map[string]any{"id": id},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := buffered.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
		if id == ^uint64(0) {
			break
		}
	}
	if err := buffered.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func assertArchiveFileIDs(t *testing.T, path string, first, last uint64) {
	t.Helper()
	assertArchiveIDs(t, path, first, last)
}

func assertArchiveTreeExactRange(t *testing.T, root string, first, last uint64) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[uint64]int{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || (!strings.HasSuffix(name, ".jsonl") && !strings.HasSuffix(name, ".jsonl.gz")) {
			continue
		}
		file, err := os.Open(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		var reader io.Reader = file
		var compressed *gzip.Reader
		if strings.HasSuffix(name, ".jsonl.gz") {
			compressed, err = gzip.NewReader(file)
			if err != nil {
				_ = file.Close()
				t.Fatal(err)
			}
			reader = compressed
		}
		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			var record struct {
				Row struct {
					ID uint64 `json:"id"`
				} `json:"row"`
			}
			if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
				t.Fatal(err)
			}
			counts[record.Row.ID]++
		}
		if err := scanner.Err(); err != nil {
			t.Fatal(err)
		}
		if compressed != nil {
			if err := compressed.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for id := first; id <= last; id++ {
		if counts[id] != 1 {
			t.Errorf("archive tree ID %d count=%d, want exactly 1", id, counts[id])
		}
	}
	if uint64(len(counts)) != last-first+1 {
		t.Errorf("archive tree has %d unique IDs, want %d", len(counts), last-first+1)
	}
}

func dsnWithArchiveSearchPath(dsn string, schema string) string {
	parsed, err := url.Parse(dsn)
	if err == nil && parsed.Scheme != "" {
		query := parsed.Query()
		query.Set("search_path", schema)
		parsed.RawQuery = query.Encode()
		return parsed.String()
	}
	return dsn + " search_path=" + schema
}

func assertArchiveIDs(t *testing.T, path string, first, last uint64) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	seen := map[uint64]int{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var record struct {
			Row struct {
				ID uint64 `json:"id"`
			} `json:"row"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		seen[record.Row.ID]++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	for id := first; id <= last; id++ {
		if seen[id] != 1 {
			t.Errorf("archive ID %d count=%d, want exactly 1", id, seen[id])
		}
	}
	if uint64(len(seen)) != last-first+1 {
		t.Errorf("archive has %d unique IDs, want %d", len(seen), last-first+1)
	}
}
