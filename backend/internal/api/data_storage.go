package api

import (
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

func GetDataStorageOverview(c *gin.Context) {
	var databaseSize int64
	if err := database.DB.Raw(`SELECT pg_database_size(current_database())`).Scan(&databaseSize).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	rows := []dataStorageTableStat{}
	query := `SELECT c.relname AS name, GREATEST(c.reltuples, 0)::bigint AS estimated_rows, pg_total_relation_size(c.oid) AS size_bytes
		FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
		WHERE n.nspname='public' AND c.relkind='r' ORDER BY size_bytes DESC`
	if err := database.DB.Raw(query).Scan(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var totalRows int64
	for _, row := range rows {
		totalRows += row.EstimatedRows
	}
	cfg, err := dataarchive.EnsureConfig()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	progress, progressErr := dataarchive.Progress(c.Request.Context(), cfg)
	if progressErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": progressErr.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"database_size_bytes": databaseSize, "estimated_rows": totalRows, "tables": rows, "archive": cfg, "archive_progress": progress, "observed_at": time.Now()})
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
