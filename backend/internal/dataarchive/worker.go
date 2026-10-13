package dataarchive

import (
	"bufio"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var runMu sync.Mutex
var identifier = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

const defaultArchiveRoot = "/var/lib/ops-platform/data-archive"
const legacyEpochTolerance = 24 * time.Hour

type tableInfo struct {
	Name          string
	TimeColumn    string
	EstimatedRows int64
}
type exportRow struct {
	ID        uint64
	ChangedAt time.Time
	Payload   string
}

func EnsureConfig() (models.DataFileArchiveConfig, error) {
	var item models.DataFileArchiveConfig
	err := database.DB.First(&item).Error
	if err == nil {
		return item, nil
	}
	item = models.DataFileArchiveConfig{Enabled: false, Path: defaultArchiveRoot, IntervalSeconds: 3600, BatchSize: 2000, MaxRowsPerRun: 50000, LastStatus: "idle"}
	err = database.DB.Create(&item).Error
	return item, err
}

// LoadConfig reads the persisted archive configuration without creating or
// changing anything. Read-only status endpoints should use this instead of
// EnsureConfig so a GET cannot initialize runtime state as a side effect.
func LoadConfig(ctx context.Context) (models.DataFileArchiveConfig, error) {
	var item models.DataFileArchiveConfig
	err := database.DB.WithContext(ctx).First(&item).Error
	return item, err
}

func Start(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cfg, err := EnsureConfig()
			if err != nil || !cfg.Enabled {
				continue
			}
			if cfg.LastStartedAt != nil && time.Since(*cfg.LastStartedAt) < time.Duration(cfg.IntervalSeconds)*time.Second {
				continue
			}
			go func() { _, _ = Run(context.Background()) }()
		}
	}
}

func Run(ctx context.Context) (string, error) {
	runMu.Lock()
	defer runMu.Unlock()
	cfg, err := EnsureConfig()
	if err != nil {
		return "", err
	}
	started := time.Now()
	database.DB.Model(&cfg).Updates(map[string]any{"last_started_at": &started, "last_status": "running", "last_message": ""})
	message, runErr := exportAll(ctx, cfg)
	finished := time.Now()
	status := "success"
	if runErr != nil {
		status, message = "failed", runErr.Error()
	}
	database.DB.Model(&cfg).Updates(map[string]any{"last_finished_at": &finished, "last_status": status, "last_message": message})
	return message, runErr
}

func exportAll(ctx context.Context, cfg models.DataFileArchiveConfig) (string, error) {
	root, err := ValidateArchivePath(cfg.Path)
	if err != nil {
		return "", err
	}
	tables, err := discoverTables(ctx)
	if err != nil {
		return "", err
	}
	total := 0
	maxRows := cfg.MaxRowsPerRun
	if maxRows < 1000 {
		maxRows = 1000
	}
	if maxRows > 1000000 {
		maxRows = 1000000
	}
	for _, table := range tables {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		remaining := maxRows - total
		if remaining <= 0 {
			break
		}
		count, err := exportTable(ctx, root, table, cfg.BatchSize, remaining)
		if err != nil {
			return "", fmt.Errorf("export %s: %w", table.Name, err)
		}
		total += count
	}
	return fmt.Sprintf("tables=%d rows=%d path=%s", len(tables), total, root), nil
}

// ValidateArchivePath restricts writes to explicitly approved roots and
// resolves symlinks before accepting the path. Multiple roots may be supplied
// through DATA_ARCHIVE_ALLOWED_ROOTS using the OS path-list separator.
func ValidateArchivePath(value string) (string, error) {
	target, err := filepath.Abs(strings.TrimSpace(value))
	if err != nil || target == "/" {
		return "", fmt.Errorf("invalid archive path")
	}
	rawRoots := strings.TrimSpace(os.Getenv("DATA_ARCHIVE_ALLOWED_ROOTS"))
	if rawRoots == "" {
		rawRoots = defaultArchiveRoot
	}
	for _, rawRoot := range filepath.SplitList(rawRoots) {
		root, rootErr := filepath.Abs(strings.TrimSpace(rawRoot))
		if rootErr != nil || root == "/" {
			continue
		}
		rel, relErr := filepath.Rel(root, target)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			continue
		}
		if err := os.MkdirAll(root, 0750); err != nil {
			return "", err
		}
		if err := os.MkdirAll(target, 0750); err != nil {
			return "", err
		}
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			return "", err
		}
		realTarget, err := filepath.EvalSymlinks(target)
		if err != nil {
			return "", err
		}
		realRel, err := filepath.Rel(realRoot, realTarget)
		if err == nil && realRel != ".." && !strings.HasPrefix(realRel, ".."+string(os.PathSeparator)) {
			return realTarget, nil
		}
	}
	return "", fmt.Errorf("archive path is outside DATA_ARCHIVE_ALLOWED_ROOTS")
}

func discoverTables(ctx context.Context) ([]tableInfo, error) {
	type row struct {
		Name          string
		TimeColumn    string
		EstimatedRows int64
	}
	rows := []row{}
	query := `SELECT t.tablename AS name,
		CASE WHEN EXISTS (SELECT 1 FROM information_schema.columns c WHERE c.table_schema='public' AND c.table_name=t.tablename AND c.column_name='updated_at') THEN 'updated_at'
			WHEN EXISTS (SELECT 1 FROM information_schema.columns c WHERE c.table_schema='public' AND c.table_name=t.tablename AND c.column_name='created_at') THEN 'created_at' ELSE '' END AS time_column,
		GREATEST(c.reltuples, 0)::bigint AS estimated_rows
	FROM pg_tables t
	JOIN pg_namespace n ON n.nspname=t.schemaname
	JOIN pg_class c ON c.relnamespace=n.oid AND c.relname=t.tablename
	WHERE t.schemaname='public'
		AND EXISTS (SELECT 1 FROM information_schema.columns c WHERE c.table_schema='public' AND c.table_name=t.tablename AND c.column_name='id')
		AND t.tablename NOT IN ('data_file_archive_configs','data_file_archive_cursors')
	ORDER BY t.tablename`
	if err := database.DB.WithContext(ctx).Raw(query).Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]tableInfo, 0, len(rows))
	for _, row := range rows {
		if identifier.MatchString(row.Name) {
			result = append(result, tableInfo{Name: row.Name, TimeColumn: row.TimeColumn, EstimatedRows: row.EstimatedRows})
		}
	}
	return result, nil
}

func exportTable(ctx context.Context, root string, table tableInfo, batchSize int, maxRows int) (int, error) {
	return exportTableWithDB(ctx, database.DB, root, table, batchSize, maxRows)
}

func exportTableWithDB(ctx context.Context, db *gorm.DB, root string, table tableInfo, batchSize int, maxRows int) (int, error) {
	if batchSize < 100 {
		batchSize = 100
	}
	if batchSize > 10000 {
		batchSize = 10000
	}
	cursor, err := ensureArchiveCursor(db, table.Name)
	if err != nil {
		return 0, err
	}
	cursor, err = normalizeLegacyArchiveCursor(ctx, db, root, table, cursor)
	if err != nil {
		return 0, err
	}
	path := filepath.Join(root, table.Name, time.Now().Format("2006-01")+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		return 0, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0640)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	writer := bufio.NewWriterSize(file, 256*1024)
	defer writer.Flush()
	total := 0
	for {
		remaining := maxRows - total
		if remaining <= 0 {
			break
		}
		limit := batchSize
		if remaining < limit {
			limit = remaining
		}
		rows := []exportRow{}
		var query string
		if table.TimeColumn != "" {
			query = fmt.Sprintf(`SELECT id, COALESCE(%s, '1970-01-01'::timestamptz) AS changed_at, (%s)::text AS payload FROM %s t WHERE (COALESCE(%s, '1970-01-01'::timestamptz), id) > (?, ?) ORDER BY COALESCE(%s, '1970-01-01'::timestamptz), id LIMIT ?`, table.TimeColumn, archiveRowExpression(table.Name), table.Name, table.TimeColumn, table.TimeColumn)
			if err := db.WithContext(ctx).Raw(query, cursor.CursorAt, cursor.CursorID, limit).Scan(&rows).Error; err != nil {
				return total, err
			}
		} else {
			query = fmt.Sprintf(`SELECT id, '1970-01-01'::timestamptz AS changed_at, (%s)::text AS payload FROM %s t WHERE id > ? ORDER BY id LIMIT ?`, archiveRowExpression(table.Name), table.Name)
			if err := db.WithContext(ctx).Raw(query, cursor.CursorID, limit).Scan(&rows).Error; err != nil {
				return total, err
			}
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			record := map[string]any{"table": table.Name, "operation": "upsert", "exported_at": time.Now(), "row": json.RawMessage(row.Payload)}
			line, err := json.Marshal(record)
			if err != nil {
				return total, err
			}
			if _, err = writer.Write(append(line, '\n')); err != nil {
				return total, err
			}
			cursor.CursorAt, cursor.CursorID = row.ChangedAt, row.ID
			total++
		}
		if err := writer.Flush(); err != nil {
			return total, err
		}
		cursor.ExportedRows += uint64(len(rows))
		cursor.UpdatedAt = time.Now()
		if err := db.WithContext(ctx).Model(&models.DataFileArchiveCursor{}).Where("id = ?", cursor.ID).Updates(map[string]any{
			"cursor_at":     cursor.CursorAt,
			"cursor_id":     cursor.CursorID,
			"exported_rows": cursor.ExportedRows,
			"updated_at":    cursor.UpdatedAt,
		}).Error; err != nil {
			return total, err
		}
		if len(rows) < limit {
			break
		}
	}
	return total, nil
}

func ensureArchiveCursor(db *gorm.DB, tableName string) (models.DataFileArchiveCursor, error) {
	if db == nil || !identifier.MatchString(tableName) {
		return models.DataFileArchiveCursor{}, fmt.Errorf("invalid archive cursor table %q", tableName)
	}
	initial := models.DataFileArchiveCursor{TableName: tableName, CursorAt: time.Unix(0, 0).UTC()}
	err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "table_name"}},
		DoNothing: true,
	}).Create(&initial).Error
	if err != nil {
		return models.DataFileArchiveCursor{}, err
	}
	var cursor models.DataFileArchiveCursor
	if err := db.Where("table_name = ?", tableName).First(&cursor).Error; err != nil {
		return models.DataFileArchiveCursor{}, err
	}
	return cursor, nil
}

func normalizeLegacyArchiveCursor(ctx context.Context, db *gorm.DB, root string, table tableInfo, cursor models.DataFileArchiveCursor) (models.DataFileArchiveCursor, error) {
	if table.TimeColumn == "" || cursor.CursorID == 0 || !isLegacyEpochCursor(cursor.CursorAt) {
		return cursor, nil
	}
	boundary, err := verifyLegacyArchiveBoundary(ctx, root, table.Name, cursor.CursorID)
	if err != nil {
		return cursor, err
	}
	recoveredAt, err := legacyArchiveCursorTimestamp(ctx, db, table, cursor, boundary)
	if err != nil {
		return cursor, err
	}
	legacyCursorAt := cursor.CursorAt
	result := db.WithContext(ctx).Model(&models.DataFileArchiveCursor{}).
		Where("table_name = ? AND cursor_at = ? AND cursor_id = ?", table.Name, legacyCursorAt, cursor.CursorID).
		Updates(map[string]any{"cursor_at": recoveredAt, "updated_at": time.Now()})
	if result.Error != nil {
		return cursor, result.Error
	}
	if result.RowsAffected == 0 {
		// Another worker may have repaired the same sentinel first. Reload and
		// accept only a now-non-sentinel cursor; never overwrite a newer cursor.
		var current models.DataFileArchiveCursor
		if err := db.WithContext(ctx).Where("table_name = ?", table.Name).First(&current).Error; err != nil {
			return cursor, err
		}
		if current.CursorID == cursor.CursorID && current.CursorAt.Equal(legacyCursorAt) {
			return cursor, fmt.Errorf("legacy archive cursor for %s changed concurrently and remains unresolved", table.Name)
		}
		return current, nil
	}
	cursor.CursorAt = recoveredAt
	cursor.UpdatedAt = time.Now()
	return cursor, nil
}

// isLegacyEpochCursor accepts epoch sentinels written with a database/session
// timezone offset. A wall-clock 1970-01-01 00:00:00+08 value is eight hours
// before the UTC Unix epoch as an instant, so time.Time.Equal(epoch) misses it.
func isLegacyEpochCursor(value time.Time) bool {
	epoch := time.Unix(0, 0).UTC()
	delta := value.Sub(epoch)
	return delta >= -legacyEpochTolerance && delta <= legacyEpochTolerance
}

// verifyLegacyArchiveBoundary ensures the legacy cursor ID is the last row
// actually appended to the table's archive before using its source timestamp
// as a resume point. This is intentionally used only for one-time legacy
// sentinel recovery; if the archive cannot prove the boundary, export fails
// closed instead of replaying historical rows.
type legacyArchiveBoundary struct {
	exportedAt time.Time
	id         uint64
	row        json.RawMessage
}

func verifyLegacyArchiveBoundary(ctx context.Context, root, tableName string, cursorID uint64) (legacyArchiveBoundary, error) {
	if err := ctx.Err(); err != nil {
		return legacyArchiveBoundary{}, err
	}
	if !identifier.MatchString(tableName) || cursorID == 0 {
		return legacyArchiveBoundary{}, fmt.Errorf("invalid legacy archive boundary %q/%d", tableName, cursorID)
	}
	dir := filepath.Join(root, tableName)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return legacyArchiveBoundary{}, fmt.Errorf("read legacy archive boundary for %s: %w", tableName, err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	var latest legacyArchiveBoundary
	found := false
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return legacyArchiveBoundary{}, err
		}
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		compressed := strings.HasSuffix(name, ".jsonl.gz")
		if !compressed && !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		path := filepath.Join(dir, name)
		file, err := os.Open(path)
		if err != nil {
			return legacyArchiveBoundary{}, fmt.Errorf("open legacy archive boundary %s: %w", path, err)
		}
		var reader io.Reader = file
		var gz *gzip.Reader
		if compressed {
			gz, err = gzip.NewReader(file)
			if err != nil {
				_ = file.Close()
				return legacyArchiveBoundary{}, fmt.Errorf("open compressed legacy archive boundary %s: %w", path, err)
			}
			reader = gz
		}
		buffered := bufio.NewReader(reader)
		lineNumber := 0
		for {
			if err := ctx.Err(); err != nil {
				if gz != nil {
					_ = gz.Close()
				}
				_ = file.Close()
				return legacyArchiveBoundary{}, err
			}
			line, readErr := buffered.ReadBytes('\n')
			if len(line) > 0 {
				lineNumber++
				var record struct {
					ExportedAt time.Time       `json:"exported_at"`
					Row        json.RawMessage `json:"row"`
				}
				if err := json.Unmarshal(line, &record); err != nil {
					if gz != nil {
						_ = gz.Close()
					}
					_ = file.Close()
					return legacyArchiveBoundary{}, fmt.Errorf("decode legacy archive boundary %s line %d: %w", path, lineNumber, err)
				}
				var row struct {
					ID uint64 `json:"id"`
				}
				if err := json.Unmarshal(record.Row, &row); err != nil {
					if gz != nil {
						_ = gz.Close()
					}
					_ = file.Close()
					return legacyArchiveBoundary{}, fmt.Errorf("decode legacy archive row %s line %d: %w", path, lineNumber, err)
				}
				if row.ID == 0 || record.ExportedAt.IsZero() {
					if gz != nil {
						_ = gz.Close()
					}
					_ = file.Close()
					return legacyArchiveBoundary{}, fmt.Errorf("legacy archive boundary %s line %d lacks exported_at or row.id", path, lineNumber)
				}
				if !found || !record.ExportedAt.Before(latest.exportedAt) {
					latest = legacyArchiveBoundary{exportedAt: record.ExportedAt, id: row.ID, row: append(json.RawMessage(nil), record.Row...)}
					found = true
				}
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				if gz != nil {
					_ = gz.Close()
				}
				_ = file.Close()
				return legacyArchiveBoundary{}, fmt.Errorf("read legacy archive boundary %s line %d: %w", path, lineNumber+1, readErr)
			}
		}
		if gz != nil {
			if err := gz.Close(); err != nil {
				_ = file.Close()
				return legacyArchiveBoundary{}, fmt.Errorf("close compressed legacy archive boundary %s: %w", path, err)
			}
		}
		if err := file.Close(); err != nil {
			return legacyArchiveBoundary{}, fmt.Errorf("close legacy archive boundary %s: %w", path, err)
		}
	}
	if !found {
		return legacyArchiveBoundary{}, fmt.Errorf("legacy archive boundary for %s is empty; refusing to replay cursor id %d", tableName, cursorID)
	}
	if latest.id != cursorID {
		return legacyArchiveBoundary{}, fmt.Errorf("legacy archive boundary mismatch for %s: latest archived row id %d does not match cursor id %d", tableName, latest.id, cursorID)
	}
	return latest, nil
}

func legacyArchiveCursorTimestamp(ctx context.Context, db *gorm.DB, table tableInfo, cursor models.DataFileArchiveCursor, boundary legacyArchiveBoundary) (time.Time, error) {
	if !identifier.MatchString(table.Name) || !identifier.MatchString(table.TimeColumn) {
		return time.Time{}, fmt.Errorf("invalid archive table metadata for legacy cursor %q", table.Name)
	}
	var sourceTime sql.NullTime
	row := db.WithContext(ctx).Raw(fmt.Sprintf("SELECT %s FROM %s WHERE id = ?", table.TimeColumn, table.Name), cursor.CursorID).Row()
	if err := row.Scan(&sourceTime); err != nil {
		if err == sql.ErrNoRows {
			return legacyArchiveCursorTimestampFromBoundary(table, cursor, boundary)
		}
		return time.Time{}, fmt.Errorf("read legacy archive cursor source row %s/%d: %w", table.Name, cursor.CursorID, err)
	}
	if !sourceTime.Valid || sourceTime.Time.IsZero() || sourceTime.Time.Equal(time.Unix(0, 0)) {
		return time.Time{}, fmt.Errorf("legacy archive cursor source row %s/%d has no usable %s timestamp; refusing to rescan", table.Name, cursor.CursorID, table.TimeColumn)
	}
	return sourceTime.Time, nil
}

func legacyArchiveCursorTimestampFromBoundary(table tableInfo, cursor models.DataFileArchiveCursor, boundary legacyArchiveBoundary) (time.Time, error) {
	var row map[string]json.RawMessage
	if err := json.Unmarshal(boundary.row, &row); err != nil {
		return time.Time{}, fmt.Errorf("decode archived legacy cursor row %s/%d: %w", table.Name, cursor.CursorID, err)
	}
	var archivedID uint64
	if err := json.Unmarshal(row["id"], &archivedID); err != nil || archivedID != cursor.CursorID || boundary.id != cursor.CursorID {
		return time.Time{}, fmt.Errorf("archived legacy cursor row identity mismatch for %s/%d", table.Name, cursor.CursorID)
	}
	rawTime, ok := row[table.TimeColumn]
	if !ok || len(rawTime) == 0 || string(rawTime) == "null" {
		return time.Time{}, fmt.Errorf("archived legacy cursor row %s/%d lacks usable %s timestamp; refusing to rescan", table.Name, cursor.CursorID, table.TimeColumn)
	}
	var archivedTime time.Time
	if err := json.Unmarshal(rawTime, &archivedTime); err != nil {
		return time.Time{}, fmt.Errorf("decode archived legacy cursor timestamp %s/%d: %w", table.Name, cursor.CursorID, err)
	}
	if archivedTime.IsZero() || archivedTime.Equal(time.Unix(0, 0)) {
		return time.Time{}, fmt.Errorf("archived legacy cursor row %s/%d has no usable %s timestamp; refusing to rescan", table.Name, cursor.CursorID, table.TimeColumn)
	}
	return archivedTime, nil
}

func archiveRowExpression(tableName string) string {
	keys := `ARRAY['password_hash','password','token','headers','request_body','request_payload','response_body']`
	if tableName == "alert_notification_channels" || tableName == "user_email_sync_configs" {
		keys = `ARRAY['password_hash','password','token','headers','request_body','request_payload','response_body','config']`
	}
	return "to_jsonb(t) - " + keys
}
