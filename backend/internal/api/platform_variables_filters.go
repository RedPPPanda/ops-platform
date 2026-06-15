package api

import (
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func applyPlatformVariableListFilters(c *gin.Context, query *gorm.DB) (*gorm.DB, error) {
	if sourceType := strings.TrimSpace(c.Query("source_type")); sourceType != "" {
		query = query.Where("source_type = ?", sourceType)
	}
	if sourceKind := strings.TrimSpace(c.Query("source_kind")); sourceKind != "" {
		switch sourceKind {
		case "prometheus":
			query = query.Where("config->>'source_kind' = ? OR source_type = ?", "prometheus", "prometheus")
		case "variable":
			query = query.Where("config->>'source_kind' = ? OR source_type = ?", "variable", "variable")
		default:
			return nil, fmt.Errorf("unsupported source_kind")
		}
	}
	if parameterKind := strings.TrimSpace(c.Query("parameter_kind")); parameterKind != "" {
		if !validPlatformParameterKind(parameterKind) {
			return nil, fmt.Errorf("unsupported parameter_kind")
		}
		query = query.Where("config->>'parameter_kind' = ?", parameterKind)
	}
	if parameterRole := strings.TrimSpace(c.Query("parameter_role")); parameterRole != "" {
		if !validPlatformParameterRole(parameterRole) {
			return nil, fmt.Errorf("unsupported parameter_role")
		}
		query = query.Where("config->>'parameter_role' = ?", parameterRole)
	}
	if runtimeType := strings.TrimSpace(c.Query("runtime_type")); runtimeType != "" {
		if !validPlatformParameterRuntimeType(runtimeType) {
			return nil, fmt.Errorf("unsupported runtime_type")
		}
		query = query.Where("config->>'runtime_type' = ?", runtimeType)
	}
	if subjectType := strings.TrimSpace(c.Query("subject_type")); subjectType != "" {
		query = query.Where("config->>'subject_type' = ? OR scope_type = ?", subjectType, subjectType)
	}
	if availabilityScope := strings.TrimSpace(c.Query("availability_scope")); availabilityScope != "" {
		if !validPlatformParameterAvailabilityScope(availabilityScope) {
			return nil, fmt.Errorf("unsupported availability_scope")
		}
		query = query.Where("config->'availability'->>'scope' = ?", availabilityScope)
	}
	if availabilityContext := strings.TrimSpace(c.Query("availability_context")); availabilityContext != "" {
		query = query.Where("config->'availability'->'contexts' ? ?", availabilityContext)
	}
	if valueType := strings.TrimSpace(c.Query("value_type")); valueType != "" {
		query = query.Where("value_type = ?", valueType)
	}
	if enabled := strings.TrimSpace(c.Query("enabled")); enabled != "" {
		query = query.Where("enabled = ?", enabled == "true" || enabled == "1")
	}
	if managedBy := strings.TrimSpace(c.Query("managed_by")); managedBy != "" {
		query = query.Where("managed_by = ?", managedBy)
	}
	if category := strings.TrimSpace(c.Query("category")); category != "" {
		query = query.Where("category = ?", category)
	}
	if visibility := strings.TrimSpace(c.Query("visibility")); visibility != "" {
		query = query.Where("visibility = ?", visibility)
	}
	if editable := strings.TrimSpace(c.Query("editable")); editable != "" {
		query = query.Where("editable = ?", editable == "true" || editable == "1")
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name ILIKE ? OR key ILIKE ? OR description ILIKE ?", like, like, like)
	}
	return query, nil
}
