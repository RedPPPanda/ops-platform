package dataarchive

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm/clause"
)

var runMu sync.Mutex
var identifier = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

const defaultArchiveRoot = "/var/lib/ops-platform/data-archive"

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
	tables, err := discoverTables()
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

func discoverTables() ([]tableInfo, error) {
	type row struct {
		Name          string
		TimeColumn    string
		EstimatedRows int64
	}
	rows := []row{}
	// Tables without updated_at are append-only from the archive's point of
	// view. Advancing them by primary key avoids repeatedly sorting large
	// sample tables by (created_at, id), while still exporting every row once.
	query := `SELECT t.tablename AS name,
		CASE WHEN EXISTS (SELECT 1 FROM information_schema.columns c WHERE c.table_schema='public' AND c.table_name=t.tablename AND c.column_name='updated_at') THEN 'updated_at'
			ELSE '' END AS time_column,
		GREATEST(c.reltuples, 0)::bigint AS estimated_rows
	FROM pg_tables t
	JOIN pg_namespace n ON n.nspname=t.schemaname
	JOIN pg_class c ON c.relnamespace=n.oid AND c.relname=t.tablename
	WHERE t.schemaname='public'
		AND EXISTS (SELECT 1 FROM information_schema.columns c WHERE c.table_schema='public' AND c.table_name=t.tablename AND c.column_name='id')
		AND t.tablename NOT IN ('data_file_archive_configs','data_file_archive_cursors')
	ORDER BY t.tablename`
	if err := database.DB.Raw(query).Scan(&rows).Error; err != nil {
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
	if batchSize < 100 {
		batchSize = 100
	}
	if batchSize > 10000 {
		batchSize = 10000
	}
	cursor, err := loadOrCreateCursor(ctx, table.Name)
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
			if err := database.DB.WithContext(ctx).Raw(query, cursor.CursorAt, cursor.CursorID, limit).Scan(&rows).Error; err != nil {
				return total, err
			}
		} else {
			query = fmt.Sprintf(`SELECT id, '1970-01-01'::timestamptz AS changed_at, (%s)::text AS payload FROM %s t WHERE id > ? ORDER BY id LIMIT ?`, archiveRowExpression(table.Name), table.Name)
			if err := database.DB.WithContext(ctx).Raw(query, cursor.CursorID, limit).Scan(&rows).Error; err != nil {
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
		if err := database.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "table_name"}}, DoUpdates: clause.AssignmentColumns([]string{"cursor_at", "cursor_id", "exported_rows", "updated_at"})}).Create(&cursor).Error; err != nil {
			return total, err
		}
		if len(rows) < limit {
			break
		}
	}
	return total, nil
}

func loadOrCreateCursor(ctx context.Context, tableName string) (models.DataFileArchiveCursor, error) {
	initial := models.DataFileArchiveCursor{TableName: tableName, CursorAt: time.Unix(0, 0)}
	if err := database.DB.WithContext(ctx).
		Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "table_name"}}, DoNothing: true}).
		Create(&initial).Error; err != nil {
		return models.DataFileArchiveCursor{}, err
	}
	var cursor models.DataFileArchiveCursor
	if err := database.DB.WithContext(ctx).Where("table_name = ?", tableName).First(&cursor).Error; err != nil {
		return models.DataFileArchiveCursor{}, err
	}
	return cursor, nil
}

func archiveRowExpression(tableName string) string {
	keys := `ARRAY['password_hash','password','token','headers','request_body','request_payload','response_body']`
	if tableName == "alert_notification_channels" || tableName == "user_email_sync_configs" {
		keys = `ARRAY['password_hash','password','token','headers','request_body','request_payload','response_body','config']`
	}
	return "to_jsonb(t) - " + keys
}
