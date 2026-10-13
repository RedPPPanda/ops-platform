package api

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/dataarchive"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type dataStorageTableStat struct {
	Name          string `json:"name"`
	EstimatedRows int64  `json:"estimated_rows"`
	SizeBytes     int64  `json:"size_bytes"`
}

const dataStorageProgressBudget = 1200 * time.Millisecond
const dataStorageDiagnosticsBudget = 1500 * time.Millisecond
const dataStorageConfigBudget = 2 * time.Second

func GetDataStorageOverview(c *gin.Context) {
	configCtx, cancelConfig := context.WithTimeout(c.Request.Context(), dataStorageConfigBudget)
	cfg, err := dataarchive.LoadConfig(configCtx)
	cancelConfig()
	if err != nil {
		writeDataStorageOverviewError(c, "archive configuration", err)
		return
	}

	response := dataStorageOverviewResponse(cfg, time.Now())
	var diagnosticsErr bool
	diagnosticsCtx, cancelDiagnostics := context.WithTimeout(c.Request.Context(), dataStorageDiagnosticsBudget)
	var databaseSize int64
	if err := database.DB.WithContext(diagnosticsCtx).Raw(`SELECT pg_database_size(current_database())`).Scan(&databaseSize).Error; err != nil {
		log.Printf("data storage overview database size failed: %v", err)
		diagnosticsErr = true
	} else {
		response["database_size_bytes"] = databaseSize
	}
	rows := []dataStorageTableStat{}
	query := `SELECT c.relname AS name, GREATEST(c.reltuples, 0)::bigint AS estimated_rows, pg_total_relation_size(c.oid) AS size_bytes
		FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
		WHERE n.nspname='public' AND c.relkind='r' ORDER BY size_bytes DESC`
	if err := database.DB.WithContext(diagnosticsCtx).Raw(query).Scan(&rows).Error; err != nil {
		log.Printf("data storage overview table statistics failed: %v", err)
		diagnosticsErr = true
	} else {
		var totalRows int64
		for _, row := range rows {
			totalRows += row.EstimatedRows
		}
		response["tables"] = rows
		response["estimated_rows"] = totalRows
	}
	progressCtx, cancelProgress := context.WithTimeout(c.Request.Context(), dataStorageProgressBudget)
	progress, progressErr := dataarchive.Progress(progressCtx, cfg)
	cancelProgress()
	cancelDiagnostics()
	if diagnosticsErr {
		response["diagnostics_error_code"] = "database_diagnostics_unavailable"
		response["diagnostics_error"] = "部分数据库容量统计暂时不可用；归档配置仍可正常查看。"
	}
	addDataStorageProgress(response, progress, progressErr)
	c.JSON(http.StatusOK, response)
}

func writeDataStorageOverviewError(c *gin.Context, operation string, err error) {
	log.Printf("data storage overview %s failed: %v", operation, err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "数据存储状态暂时无法读取"})
}

func dataStorageOverviewResponse(cfg models.DataFileArchiveConfig, observedAt time.Time) gin.H {
	return gin.H{"archive": cfg, "observed_at": observedAt}
}

func addDataStorageProgress(response gin.H, progress dataarchive.ProgressSummary, progressErr error) {
	if progressErr != nil {
		// Progress is diagnostic data. A cursor/archive boundary problem must not
		// hide the authoritative archive configuration or make the UI display its
		// default (disabled) switch state. Keep filesystem and database details
		// in server logs rather than returning them to an authenticated client.
		log.Printf("data storage archive progress unavailable: %v", progressErr)
		response["archive_progress_error_code"] = "progress_unavailable"
		response["archive_progress_error"] = "归档进度暂时无法计算；启用状态和配置仍然有效。"
		return
	}
	response["archive_progress"] = progress
}

type dataArchiveConfigRequest struct {
	Enabled         bool   `json:"enabled"`
	Path            string `json:"path"`
	IntervalSeconds int    `json:"interval_seconds"`
	BatchSize       int    `json:"batch_size"`
	MaxRowsPerRun   int    `json:"max_rows_per_run"`
}

func UpdateDataArchiveConfig(c *gin.Context) {
	var req dataArchiveConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	path := strings.TrimSpace(req.Path)
	abs, err := dataarchive.ValidateArchivePath(path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.IntervalSeconds < 60 {
		req.IntervalSeconds = 60
	}
	if req.IntervalSeconds > 604800 {
		req.IntervalSeconds = 604800
	}
	if req.BatchSize < 100 {
		req.BatchSize = 100
	}
	if req.BatchSize > 10000 {
		req.BatchSize = 10000
	}
	if req.MaxRowsPerRun < 1000 {
		req.MaxRowsPerRun = 1000
	}
	if req.MaxRowsPerRun > 1000000 {
		req.MaxRowsPerRun = 1000000
	}
	cfg, err := dataarchive.EnsureConfig()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	tx := database.DB.Begin()
	if tx.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": tx.Error.Error()})
		return
	}
	if abs != cfg.Path {
		if err := tx.Where("1 = 1").Delete(&models.DataFileArchiveCursor{}).Error; err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	if err := tx.Model(&models.DataFileArchiveConfig{}).Where("id = ?", cfg.ID).Updates(map[string]any{"enabled": req.Enabled, "path": abs, "interval_seconds": req.IntervalSeconds, "batch_size": req.BatchSize, "max_rows_per_run": req.MaxRowsPerRun}).Error; err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if err := tx.Commit().Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = database.DB.First(&cfg, cfg.ID).Error
	c.JSON(http.StatusOK, cfg)
}

func RunDataArchiveNow(c *gin.Context) {
	message, err := dataarchive.Run(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": message})
}
