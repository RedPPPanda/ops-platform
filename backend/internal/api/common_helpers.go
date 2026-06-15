package api

import (
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
	"ops-platform/backend/internal/services"

	"github.com/gin-gonic/gin"
)

func ensureJSONB(value models.JSONB) models.JSONB {
	if value == nil {
		return models.JSONB{}
	}
	return value
}

func parseUintList(value string) []uint {
	parts := strings.Split(value, ",")
	result := make([]uint, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		parsed, err := strconv.ParseUint(part, 10, 64)
		if err != nil || parsed == 0 {
			continue
		}
		result = append(result, uint(parsed))
	}
	return result
}

func defaultString(value string, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func pagination(c *gin.Context) (int, int) {
	page := parsePositiveInt(c.Query("page"), 1)
	pageSize := parsePositiveInt(c.Query("page_size"), 20)
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func requestHasPermission(c *gin.Context, permission string) bool {
	roleValue, exists := c.Get("role")
	if !exists {
		return false
	}
	role, ok := roleValue.(string)
	if !ok {
		return false
	}
	if database.DB == nil {
		return services.HasPermission(role, permission)
	}
	var roleModel models.Role
	if err := database.DB.Where("name = ? AND status = ?", role, "active").First(&roleModel).Error; err != nil {
		return false
	}
	var rows []models.RolePermission
	if err := database.DB.Where("role_name = ?", role).Find(&rows).Error; err != nil {
		return false
	}
	grants := make([]string, 0, len(rows))
	for _, row := range rows {
		grants = append(grants, row.Permission)
	}
	return services.HasAnyPermission(grants, permission)
}
