package dataarchive

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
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
		line, _ := json.Marshal(map[string]any{"row": map[string]any{"id": id}})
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

func TestArchiveMissingLegacyCursorSourceFailsClosed(t *testing.T) {
	db := openArchiveIntegrationDB(t)
	cursor := models.DataFileArchiveCursor{TableName: "archive_fixture_rows", CursorAt: time.Unix(0, 0).UTC(), CursorID: 88, ExportedRows: 88}
	if err := db.Create(&cursor).Error; err != nil {
		t.Fatal(err)
	}
	_, err := exportTableWithDB(context.Background(), db, t.TempDir(), tableInfo{Name: cursor.TableName, TimeColumn: "created_at"}, 100, 100)
	if err == nil || !strings.Contains(err.Error(), "missing source row id 88") {
		t.Fatalf("expected diagnostic error for missing cursor source row, got %v", err)
	}
	var after models.DataFileArchiveCursor
	if err := db.Where("table_name = ?", cursor.TableName).First(&after).Error; err != nil {
		t.Fatal(err)
	}
	if after.CursorID != cursor.CursorID || !after.CursorAt.Equal(time.Unix(0, 0)) {
		t.Fatalf("missing-source cursor was changed: %#v", after)
	}
}

func TestArchiveNormalCursorIsUnchanged(t *testing.T) {
	db := openArchiveIntegrationDB(t)
	at := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	cursor := models.DataFileArchiveCursor{TableName: "archive_fixture_rows", CursorAt: at, CursorID: 4, ExportedRows: 4}
	if err := db.Create(&cursor).Error; err != nil {
		t.Fatal(err)
	}
	got, err := normalizeLegacyArchiveCursor(context.Background(), db, tableInfo{Name: cursor.TableName, TimeColumn: "created_at"}, cursor)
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
