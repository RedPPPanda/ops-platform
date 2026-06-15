package api

import (
	"net/http"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func CheckDataSource(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}

	status, message := checkPrometheus(c.Request.Context(), dataSource)
	now := time.Now()
	dataSource.Status = status
	dataSource.LastCheckedAt = &now
	dataSource.LastCheckMessage = message

	if err := database.DB.Save(&dataSource).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "save check result failed"})
		return
	}

	c.JSON(http.StatusOK, dataSourceResponse(dataSource))
}
