package api

import (
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func ListDataSources(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.DataSource{}).Preload("Clusters").Where("definition_source = ?", dataSourceDefinitionSource)

	if dataSourceType := strings.TrimSpace(c.Query("type")); dataSourceType != "" {
		query = query.Where("type = ?", dataSourceType)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name ILIKE ? OR url ILIKE ?", like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count data sources failed"})
		return
	}

	var dataSources []models.DataSource
	if err := query.Order("id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&dataSources).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list data sources failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"items":         dataSourceResponses(dataSources),
		"total":         total,
		"page":          page,
		"page_size":     pageSize,
		"config_status": configStatusForDir("data source", dataSourceConfigDir),
	})
}

func GetDataSource(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Preload("Clusters").Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}

	c.JSON(http.StatusOK, dataSourceResponse(dataSource))
}

func CreateDataSource(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var req DataSourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	dataSource, err := dataSourceFromRequest(req, nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	dataSource.DefinitionSource = dataSourceDefinitionSource
	dataSource.DefinitionKey = dataSourceConfigKey(dataSource.Name, 0)
	var existingCount int64
	if err := database.DB.Model(&models.DataSource{}).Where("definition_source = ? AND definition_key = ?", dataSourceDefinitionSource, dataSource.DefinitionKey).Count(&existingCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "check data source config failed"})
		return
	}
	if existingCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data source config key already exists"})
		return
	}

	clusterIDs, err := dataSourceClusterIDsFromCodes(req.ClusterCodes)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var addedClusterIDs []uint
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&dataSource).Error; err != nil {
			return err
		}
		var err error
		addedClusterIDs, err = replaceDataSourceClustersWithAdded(tx, dataSource.ID, clusterIDs)
		return err
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create data source failed"})
		return
	}

	if err := database.DB.Preload("Clusters").First(&dataSource, dataSource.ID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source failed"})
		return
	}
	if dataSource.DefinitionKey == "" || dataSource.DefinitionKey == "datasource-0" {
		dataSource.DefinitionKey = dataSourceConfigKey(dataSource.Name, dataSource.ID)
		_ = database.DB.Model(&dataSource).Updates(map[string]any{"definition_source": dataSourceDefinitionSource, "definition_key": dataSource.DefinitionKey}).Error
	}
	if err := writeDataSourceConfigFile(dataSource, req.ClusterCodes); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write data source config failed"})
		return
	}
	if err := initializeUnifiedExporterForNewClusters(dataSource, addedClusterIDs); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "datasource binding succeeded, monitoring initialization failed",
			"details": err.Error(),
		})
		return
	}

	c.JSON(http.StatusCreated, dataSourceResponse(dataSource))
}

func UpdateDataSource(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}

	var req DataSourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	updated, err := dataSourceFromRequest(req, &dataSource)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	updated.ID = dataSource.ID
	updated.CreatedAt = dataSource.CreatedAt
	updated.DefinitionSource = dataSourceDefinitionSource
	updated.DefinitionKey = defaultString(dataSource.DefinitionKey, dataSourceConfigKey(updated.Name, updated.ID))
	updated.LastCheckedAt = dataSource.LastCheckedAt
	updated.LastCheckMessage = dataSource.LastCheckMessage

	clusterIDs, err := dataSourceClusterIDsFromCodes(req.ClusterCodes)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var addedClusterIDs []uint
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&updated).Error; err != nil {
			return err
		}
		var err error
		addedClusterIDs, err = replaceDataSourceClustersWithAdded(tx, updated.ID, clusterIDs)
		return err
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update data source failed"})
		return
	}

	if err := database.DB.Preload("Clusters").First(&updated, updated.ID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source failed"})
		return
	}
	if err := writeDataSourceConfigFile(updated, req.ClusterCodes); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write data source config failed"})
		return
	}
	if err := initializeUnifiedExporterForNewClusters(updated, addedClusterIDs); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "datasource binding succeeded, monitoring initialization failed",
			"details": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, dataSourceResponse(updated))
}

func DeleteDataSource(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}
	if err := deleteDataSourceConfigFile(dataSource.DefinitionKey); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete data source config failed"})
		return
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("data_source_id = ?", dataSource.ID).Delete(&models.DataSourceCluster{}).Error; err != nil {
			return err
		}
		return tx.Delete(&dataSource).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete data source failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}
