package api

import (
	"net/http"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

// GetNodeSmart exposes the stable node SMART contract without invoking a
// collector. A future exporter can populate the same response without
// changing the NodeDetail page contract.
func GetNodeSmart(c *gin.Context) {
	var node models.Node
	if err := database.DB.Select("id").Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}
	c.JSON(http.StatusOK, SmartDiskResponse{
		Status:     "unavailable",
		Reason:     "collector_not_configured",
		ObservedAt: nil,
		Items:      []SmartDiskItem{},
	})
}
