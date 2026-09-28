package jobs

import (
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions/builtin"

	"github.com/gin-gonic/gin"
)

// ListExtensionShadowDiagnostics is the generic diagnostics boundary. Public
// builds may have no registered extension instances; in that case the
// platform still returns an empty, stable response instead of removing the
// extension platform surface.
func ListExtensionShadowDiagnostics(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if _, ok := builtin.PublicManagementRegistry().Get(key); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension not found"})
		return
	}
	now := time.Now().UTC()
	c.JSON(http.StatusOK, gin.H{
		"extension_key":      key,
		"supplement_key":     strings.TrimSpace(c.Query("supplement_key")),
		"comparison_phase":   "pre_send",
		"from":               now.Add(-14 * 24 * time.Hour),
		"to":                 now,
		"retention_days":     14,
		"incidents":          []any{},
		"incident_history":   []any{},
		"validation_records": []any{},
		"summaries":          map[string]any{},
		"coverage":           map[string]any{},
	})
}
