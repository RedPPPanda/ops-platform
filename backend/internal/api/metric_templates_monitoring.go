package api

import (
	"net/http"
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func ListMonitoringPanelGroups(c *gin.Context) {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	rawClusterID := strings.TrimSpace(c.Query("cluster_id"))
	if rawClusterID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster_id is required"})
		return
	}
	parsedClusterID, err := strconv.ParseUint(rawClusterID, 10, 64)
	if err != nil || parsedClusterID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cluster_id"})
		return
	}
	clusterID := uint(parsedClusterID)

	var cluster models.Cluster
	if err := database.DB.Where("id = ?", clusterID).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var nodes []models.Node
	if err := database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list cluster nodes failed"})
		return
	}

	templateGroups := monitoringPanelGroupsFromBindings(cluster, nodes)
	c.JSON(http.StatusOK, gin.H{"groups": templateGroups})
}

func ImportMonitoringTemplates(c *gin.Context) {
	var req ImportMonitoringTemplatesRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.ClusterID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	var cluster models.Cluster
	if err := database.DB.Where("id = ?", req.ClusterID).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	response, err := importMonitoringTemplatesForCluster(cluster, monitoringTemplateImportOptions{
		Source:  req.Source,
		Replace: req.ReplaceBindings,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "import monitoring templates failed",
			"details": err.Error(),
			"result":  response,
		})
		return
	}
	c.JSON(http.StatusOK, response)
}
