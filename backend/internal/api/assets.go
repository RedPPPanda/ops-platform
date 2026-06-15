package api

import (
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func clusterExists(id uint) bool {
	var count int64
	err := database.DB.Model(&models.Cluster{}).Where("id = ?", id).Count(&count).Error
	return err == nil && count > 0
}

func nodeExists(id uint) bool {
	var count int64
	err := database.DB.Model(&models.Node{}).Where("id = ?", id).Count(&count).Error
	return err == nil && count > 0
}

func dataSourceExists(id uint) bool {
	var count int64
	err := database.DB.Model(&models.DataSource{}).Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, id).Count(&count).Error
	return err == nil && count > 0
}

func nodeOrder(c *gin.Context, allowClusterSort bool) string {
	direction := "ASC"
	if strings.EqualFold(c.Query("sort_order"), "desc") || strings.EqualFold(c.Query("sort_order"), "descending") {
		direction = "DESC"
	}

	switch strings.TrimSpace(c.Query("sort_by")) {
	case "hostname":
		return "nodes.hostname " + direction + ", nodes.id ASC"
	case "cluster":
		if allowClusterSort {
			return "clusters.name " + direction + ", nodes.hostname ASC, nodes.id ASC"
		}
	case "role":
		return "nodes.role " + direction + ", nodes.hostname ASC, nodes.id ASC"
	case "status":
		return "nodes.status " + direction + ", nodes.hostname ASC, nodes.id ASC"
	case "last_observed_at":
		return "nodes.last_observed_at " + direction + " NULLS LAST, nodes.hostname ASC, nodes.id ASC"
	}

	return "nodes.hostname ASC, nodes.id ASC"
}
