package dataarchive

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"gorm.io/gorm"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

type TableProgress struct {
	Table           string     `json:"table"`
	SourceRows      int64      `json:"source_rows"`
	SyncedRows      int64      `json:"synced_rows"`
	PendingRows     int64      `json:"pending_rows"`
	ExportedRows    uint64     `json:"exported_rows"`
	ProgressPercent float64    `json:"progress_percent"`
	ArchiveBytes    int64      `json:"archive_bytes"`
	CaughtUp        bool       `json:"caught_up"`
	CursorAt        *time.Time `json:"cursor_at,omitempty"`
	CursorID        uint64     `json:"cursor_id"`
	CursorUpdatedAt *time.Time `json:"cursor_updated_at,omitempty"`
}

type ProgressSummary struct {
	SourceRows             int64           `json:"source_rows"`
	SyncedRows             int64           `json:"synced_rows"`
	PendingRows            int64           `json:"pending_rows"`
	ProgressPercent        float64         `json:"progress_percent"`
	ArchiveBytes           int64           `json:"archive_bytes"`
	TablesTotal            int             `json:"tables_total"`
	TablesCaughtUp         int             `json:"tables_caught_up"`
	EstimatedRuns          int64           `json:"estimated_runs"`
	EstimatedCatchUpAt     *time.Time      `json:"estimated_catch_up_at,omitempty"`
	EstimatedCatchUpSecond *int64          `json:"estimated_catch_up_seconds,omitempty"`
	EstimateNote           string          `json:"estimate_note"`
	ObservedAt             time.Time       `json:"observed_at"`
	Tables                 []TableProgress `json:"tables"`
}

func Progress(ctx context.Context, cfg models.DataFileArchiveConfig) (ProgressSummary, error) {
	tables, err := discoverTables(ctx)
	if err != nil {
		return ProgressSummary{}, err
	}
	var cursors []models.DataFileArchiveCursor
	if err := database.DB.WithContext(ctx).Find(&cursors).Error; err != nil {
		return ProgressSummary{}, err
	}
	cursorByTable := make(map[string]models.DataFileArchiveCursor, len(cursors))
	for _, cursor := range cursors {
		cursorByTable[cursor.TableName] = cursor
	}

	now := time.Now()
	summary := ProgressSummary{
		ObservedAt:   now,
		TablesTotal:  len(tables),
		Tables:       make([]TableProgress, 0, len(tables)),
		EstimateNote: "按当前待同步量、单次上限和调度周期估算，不包含估算期间新增或更新的数据",
	}
	for _, table := range tables {
		item, err := tableProgress(ctx, cfg.Path, table, cursorByTable[table.Name])
		if err != nil {
			return ProgressSummary{}, fmt.Errorf("progress %s: %w", table.Name, err)
		}
		summary.SourceRows += item.SourceRows
		summary.SyncedRows += item.SyncedRows
		summary.PendingRows += item.PendingRows
		summary.ArchiveBytes += item.ArchiveBytes
		if item.CaughtUp {
			summary.TablesCaughtUp++
		}
		summary.Tables = append(summary.Tables, item)
	}
	if summary.SourceRows == 0 {
		summary.ProgressPercent = 100
	} else {
		summary.ProgressPercent = math.Round(float64(summary.SyncedRows)*10000/float64(summary.SourceRows)) / 100
	}
	maxRows := int64(cfg.MaxRowsPerRun)
	if maxRows < 1000 {
		maxRows = 1000
	}
	if maxRows > 1000000 {
		maxRows = 1000000
	}
	if summary.PendingRows > 0 {
		summary.EstimatedRuns = (summary.PendingRows + maxRows - 1) / maxRows
	}
	if cfg.Enabled && summary.EstimatedRuns > 0 {
		interval := int64(cfg.IntervalSeconds)
		if interval < 60 {
			interval = 60
		}
		seconds := summary.EstimatedRuns * interval
		summary.EstimatedCatchUpSecond = &seconds
		catchUpAt := now.Add(time.Duration(seconds) * time.Second)
		summary.EstimatedCatchUpAt = &catchUpAt
	}
	return summary, nil
}

func tableProgress(ctx context.Context, root string, table tableInfo, cursor models.DataFileArchiveCursor) (TableProgress, error) {
	return tableProgressWithDB(ctx, database.DB, root, table, cursor)
}

func tableProgressWithDB(ctx context.Context, db *gorm.DB, root string, table tableInfo, cursor models.DataFileArchiveCursor) (TableProgress, error) {
	item := TableProgress{Table: table.Name, SourceRows: table.EstimatedRows, ExportedRows: cursor.ExportedRows}
	if cursor.ID != 0 {
		if table.TimeColumn != "" && cursor.CursorID > 0 && isLegacyEpochCursor(cursor.CursorAt) {
			boundary, err := verifyLegacyArchiveBoundary(ctx, root, table.Name, cursor.CursorID)
			if err != nil {
				return item, err
			}
			cursorAt, err := legacyArchiveCursorTimestamp(ctx, db, table, cursor, boundary)
			if err != nil {
				return item, err
			}
			cursor.CursorAt = cursorAt
		}
		item.CursorID = cursor.CursorID
		cursorAt, cursorUpdatedAt := cursor.CursorAt, cursor.UpdatedAt
		item.CursorAt, item.CursorUpdatedAt = &cursorAt, &cursorUpdatedAt
		var pendingSQL string
		var args []any
		if table.TimeColumn != "" {
			pendingSQL = fmt.Sprintf("SELECT EXISTS(SELECT 1 FROM %s WHERE (COALESCE(%s, '1970-01-01'::timestamptz), id) > (?, ?) LIMIT 1)", table.Name, table.TimeColumn)
			args = []any{cursor.CursorAt, cursor.CursorID}
		} else {
			pendingSQL = fmt.Sprintf("SELECT EXISTS(SELECT 1 FROM %s WHERE id > ? LIMIT 1)", table.Name)
			args = []any{cursor.CursorID}
		}
		var hasPending bool
		if err := db.WithContext(ctx).Raw(pendingSQL, args...).Scan(&hasPending).Error; err != nil {
			return item, err
		}
		if hasPending {
			syncedEstimate := int64(cursor.ExportedRows)
			if syncedEstimate > item.SourceRows {
				syncedEstimate = item.SourceRows
			}
			item.PendingRows = item.SourceRows - syncedEstimate
			if item.PendingRows <= 0 {
				item.PendingRows = 1
			}
		} else {
			item.PendingRows = 0
		}
	} else {
		item.PendingRows = item.SourceRows
	}
	item.SyncedRows = item.SourceRows - item.PendingRows
	if item.SyncedRows < 0 {
		item.SyncedRows = 0
	}
	item.CaughtUp = item.PendingRows == 0
	if item.SourceRows == 0 {
		item.ProgressPercent = 100
	} else {
		item.ProgressPercent = math.Round(float64(item.SyncedRows)*10000/float64(item.SourceRows)) / 100
	}
	archiveBytes, err := directorySize(ctx, filepath.Join(root, table.Name))
	if err != nil {
		return item, err
	}
	item.ArchiveBytes = archiveBytes
	return item, nil
}

func directorySize(ctx context.Context, root string) (int64, error) {
	var total int64
	err := filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			return err
		}
		if err == nil && info != nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return total, err
	}
	return total, nil
}
