package api

import (
	"net/http"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/extensions/builtin"

	"github.com/gin-gonic/gin"
)

// ListExtensionCapabilities exposes provider data metadata for the common
// rule editor. The response is intentionally capability-oriented: callers
// can discover objects and metrics without having to understand or select a
// provider-specific configuration form.
func ListExtensionCapabilities(c *gin.Context) {
	items, err := builtin.PublicProviderRegistry().Capabilities()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"contract_version": extensions.ContractVersion,
		"items":            items,
	})
}
