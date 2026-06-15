package api

import (
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
	"ops-platform/backend/internal/services"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type RoleResponse struct {
	ID          uint     `json:"id"`
	Name        string   `json:"name"`
	DisplayName string   `json:"display_name"`
	Description string   `json:"description"`
	BuiltIn     bool     `json:"built_in"`
	Status      string   `json:"status"`
	Permissions []string `json:"permissions"`
}

type RoleRequest struct {
	Name        string   `json:"name" binding:"required"`
	DisplayName string   `json:"display_name" binding:"required"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	Status      string   `json:"status"`
}

func MyPermissions(c *gin.Context) {
	role, _ := c.Get("role")
	roleName, _ := role.(string)
	permissions, err := permissionsForRole(roleName)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "get permissions failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"role":         roleName,
		"permissions":  permissions,
		"capabilities": services.CapabilityPolicies(),
	})
}

func ListRoles(c *gin.Context) {
	var roles []models.Role
	if err := database.DB.Preload("Permissions").Order("id ASC").Find(&roles).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list roles failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"items":        toRoleResponses(roles),
		"capabilities": services.CapabilityPolicies(),
	})
}

func CreateRole(c *gin.Context) {
	var req RoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	roleName := strings.TrimSpace(req.Name)
	if roleName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "role name required"})
		return
	}

	role := models.Role{
		Name:        roleName,
		DisplayName: strings.TrimSpace(req.DisplayName),
		Description: strings.TrimSpace(req.Description),
		Status:      normalizeStatus(req.Status),
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&role).Error; err != nil {
			return err
		}
		return replaceRolePermissions(tx, role.Name, req.Permissions)
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create role failed"})
		return
	}

	c.JSON(http.StatusCreated, toRoleResponse(role, req.Permissions))
}

func UpdateRole(c *gin.Context) {
	roleName := c.Param("name")

	var role models.Role
	if err := database.DB.Where("name = ?", roleName).First(&role).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "role not found"})
		return
	}

	var req RoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if role.BuiltIn {
		c.JSON(http.StatusBadRequest, gin.H{"error": "built-in role cannot be modified"})
		return
	}

	role.DisplayName = strings.TrimSpace(req.DisplayName)
	role.Description = strings.TrimSpace(req.Description)
	role.Status = normalizeStatus(req.Status)

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&role).Error; err != nil {
			return err
		}
		return replaceRolePermissions(tx, role.Name, req.Permissions)
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update role failed"})
		return
	}

	c.JSON(http.StatusOK, toRoleResponse(role, req.Permissions))
}

func DeleteRole(c *gin.Context) {
	roleName := c.Param("name")

	var role models.Role
	if err := database.DB.Where("name = ?", roleName).First(&role).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "role not found"})
		return
	}

	if role.BuiltIn {
		c.JSON(http.StatusBadRequest, gin.H{"error": "built-in role cannot be deleted"})
		return
	}

	var count int64
	if err := database.DB.Model(&models.User{}).Where("role = ?", role.Name).Count(&count).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count role users failed"})
		return
	}
	if count > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "role is assigned to users"})
		return
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("role_name = ?", role.Name).Delete(&models.RolePermission{}).Error; err != nil {
			return err
		}
		return tx.Delete(&role).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete role failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func permissionsForRole(roleName string) ([]string, error) {
	var role models.Role
	if err := database.DB.Where("name = ? AND status = ?", roleName, "active").First(&role).Error; err != nil {
		return []string{}, nil
	}
	var rows []models.RolePermission
	if err := database.DB.Where("role_name = ?", roleName).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}

	permissions := make([]string, 0, len(rows))
	for _, row := range rows {
		permissions = append(permissions, row.Permission)
	}

	return permissions, nil
}

func replaceRolePermissions(tx *gorm.DB, roleName string, permissions []string) error {
	if err := tx.Where("role_name = ?", roleName).Delete(&models.RolePermission{}).Error; err != nil {
		return err
	}

	for _, permission := range normalizePermissions(permissions) {
		row := models.RolePermission{
			RoleName:   roleName,
			Permission: permission,
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}

	return nil
}

func normalizePermissions(permissions []string) []string {
	seen := make(map[string]struct{}, len(permissions))
	result := make([]string, 0, len(permissions))

	for _, permission := range permissions {
		permission = strings.TrimSpace(permission)
		if permission == "" {
			continue
		}

		if _, ok := seen[permission]; ok {
			continue
		}

		seen[permission] = struct{}{}
		result = append(result, permission)
	}

	return result
}

func normalizeStatus(status string) string {
	switch strings.TrimSpace(status) {
	case "disabled":
		return "disabled"
	default:
		return "active"
	}
}

func toRoleResponses(roles []models.Role) []RoleResponse {
	responses := make([]RoleResponse, 0, len(roles))
	for _, role := range roles {
		responses = append(responses, toRoleResponse(role, rolePermissionStrings(role.Permissions)))
	}
	return responses
}

func toRoleResponse(role models.Role, permissions []string) RoleResponse {
	return RoleResponse{
		ID:          role.ID,
		Name:        role.Name,
		DisplayName: role.DisplayName,
		Description: role.Description,
		BuiltIn:     role.BuiltIn,
		Status:      role.Status,
		Permissions: normalizePermissions(permissions),
	}
}

func rolePermissionStrings(rows []models.RolePermission) []string {
	permissions := make([]string, 0, len(rows))
	for _, row := range rows {
		permissions = append(permissions, row.Permission)
	}
	return permissions
}
