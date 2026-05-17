package api

import (
	"net/http"

	"ops-platform/backend/internal/services"

	"github.com/gin-gonic/gin"
)

func MyPermissions(c *gin.Context) {
	role, _ := c.Get("role")
	roleName, _ := role.(string)

	c.JSON(http.StatusOK, gin.H{
		"role":         roleName,
		"permissions":  services.PermissionsForRole(roleName),
		"capabilities": services.CapabilityPolicies(),
	})
}

func ListRoles(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"items":        services.RoleDefinitions(),
		"capabilities": services.CapabilityPolicies(),
	})
}
