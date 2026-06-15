package api

import (
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func ListNodes(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.Node{}).Preload("Cluster").Joins("LEFT JOIN clusters ON clusters.id = nodes.cluster_id")

	if clusterID := strings.TrimSpace(c.Query("cluster_id")); clusterID != "" {
		query = query.Where("cluster_id = ?", clusterID)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if role := strings.TrimSpace(c.Query("role")); role != "" {
		query = query.Where("role = ?", role)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("hostname ILIKE ? OR management_ip ILIKE ? OR service_ip ILIKE ?", like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count nodes failed"})
		return
	}

	var nodes []models.Node
	if err := query.Order(nodeOrder(c, true)).Limit(pageSize).Offset((page - 1) * pageSize).Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list nodes failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": nodes, "total": total, "page": page, "page_size": pageSize})
}

func GetNode(c *gin.Context) {
	var node models.Node
	if err := database.DB.Preload("Cluster").Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	c.JSON(http.StatusOK, node)
}

func CreateNode(c *gin.Context) {
	var req NodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if !clusterExists(req.ClusterID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster not found"})
		return
	}

	node := nodeFromRequest(req)
	if err := database.DB.Create(&node).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create node failed"})
		return
	}

	c.JSON(http.StatusCreated, node)
}

func UpdateNode(c *gin.Context) {
	var node models.Node
	if err := database.DB.Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	var req NodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if !clusterExists(req.ClusterID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster not found"})
		return
	}

	updated := nodeFromRequest(req)
	updated.ID = node.ID
	updated.CreatedAt = node.CreatedAt
	if err := database.DB.Save(&updated).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update node failed"})
		return
	}

	c.JSON(http.StatusOK, updated)
}

func DeleteNode(c *gin.Context) {
	var node models.Node
	if err := database.DB.Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	if err := database.DB.Delete(&node).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete node failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}
