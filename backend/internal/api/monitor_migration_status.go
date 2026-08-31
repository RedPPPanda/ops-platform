package api

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type monitorMigrationDefinitionStatus struct {
	Total                  int   `json:"total"`
	Published              int   `json:"published"`
	EnabledPublished       int   `json:"enabled_published"`
	ActiveConsumerBindings int64 `json:"active_consumer_bindings"`
}

type monitorMigrationJobStatus struct {
	MigratedStableFields   int      `json:"migrated_stable_fields"`
	ActiveLegacyWriters    int      `json:"active_legacy_writers"`
	LegacyWriterReferences []string `json:"legacy_writer_references"`
	Status                 string   `json:"status"`
}

type monitorMigrationConsumerStatus struct {
	Total              int    `json:"total"`
	Related            int    `json:"related"`
	RequiringSwitch    int    `json:"requiring_switch"`
	LegacyDependencies int    `json:"legacy_dependencies,omitempty"`
	Status             string `json:"status"`
}

type monitorMigrationLegacyNodeStatus struct {
	Total            int      `json:"total"`
	EnabledRetained  int      `json:"enabled_retained"`
	DisabledRollback int      `json:"disabled_rollback"`
	EnabledKeys      []string `json:"enabled_keys"`
	DisabledKeys     []string `json:"disabled_keys"`
	Status           string   `json:"status"`
}

type monitorMigrationDuplicateStatus struct {
	ActiveGroups              int    `json:"active_groups"`
	ConsumerMigrationRequired int    `json:"consumer_migration_required"`
	SharedSourceAliases       int    `json:"shared_source_aliases"`
	Status                    string `json:"status"`
}

type monitorMigrationStatusResponse struct {
	Mode                 string                           `json:"mode"`
	RuntimeEffect        string                           `json:"runtime_effect"`
	GeneratedAt          time.Time                        `json:"generated_at"`
	OverallStatus        string                           `json:"overall_status"`
	BusinessSwitchesOpen int                              `json:"business_switches_open"`
	Definitions          monitorMigrationDefinitionStatus `json:"definitions"`
	JobConsumers         monitorMigrationJobStatus        `json:"job_consumers"`
	AlertConsumers       monitorMigrationConsumerStatus   `json:"alert_consumers"`
	NodeHealthConsumers  monitorMigrationConsumerStatus   `json:"node_health_consumers"`
	LegacyNodeVariables  monitorMigrationLegacyNodeStatus `json:"legacy_node_variables"`
	DuplicateSources     monitorMigrationDuplicateStatus  `json:"duplicate_sources"`
	RemainingEnvironment []string                         `json:"remaining_environment_items"`
	RetainedSemantics    []string                         `json:"retained_semantics"`
}

// GetMonitorMigrationStatus composes the existing configuration and impact
// audits without executing PromQL, materializing definitions, or changing any
// consumer. It is intended to keep the migration overview reproducible.
func GetMonitorMigrationStatus(c *gin.Context) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variable config failed"})
		return
	}
	if err := syncAlertRuleConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rule config failed"})
		return
	}
	if err := syncMetricTemplateConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template binding config failed"})
		return
	}

	var definitions []models.MonitorDefinition
	if err := database.DB.Preload("DataSource").Preload("FieldMappings").Preload("ConsumerBindings").Order("key").Find(&definitions).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitor definitions failed"})
		return
	}
	runtimeDefinitions, err := monitorSourceRuntimeDefinitions(definitions)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var variables []models.PlatformVariable
	if err := database.DB.Preload("DataSource").Where("definition_source = ?", platformVariableDefinitionSource).Order("key").Find(&variables).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variables failed"})
		return
	}
	views := jobMonitoringTemplateViews()
	jobStatus := buildMonitorMigrationJobStatus(variables, views)

	var rules []models.AlertRule
	if err := database.DB.Preload("Variable").Where("definition_source = ?", alertRuleDefinitionSource).Order("priority, id").Find(&rules).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rules failed"})
		return
	}
	byKey, byField := alertImpactVariableIndexes(variables)
	alertStatus := monitorMigrationConsumerStatus{Total: len(rules), Status: "complete"}
	for _, rule := range rules {
		item := buildAlertRuleImpact(rule, byKey, byField)
		if len(item.StableFields) > 0 || rule.RuleType == "job_idle_window" {
			alertStatus.Related++
		}
		if len(item.LegacyProducerVariables) > 0 {
			alertStatus.LegacyDependencies++
		}
		if item.RequiresConsumerSwitch {
			alertStatus.RequiringSwitch++
		}
	}
	if alertStatus.RequiringSwitch > 0 {
		alertStatus.Status = "consumer_switch_required"
	}

	var templates []models.MetricTemplate
	if err := database.DB.Where("definition_source = ? AND type = ?", metricTemplateDefinitionSource, "node_health_table").Order("id").Find(&templates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node health templates failed"})
		return
	}
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Where("definition_source = ?", metricTemplateBindingDefinitionSource).Order("priority, id").Find(&bindings).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node health bindings failed"})
		return
	}
	nodeImpact := buildNodeHealthImpact(templates, bindings, variables)
	nodeStatus := monitorMigrationConsumerStatus{
		Total: len(nodeImpact.Templates), Related: nodeImpact.TotalColumns,
		RequiringSwitch: nodeImpact.ColumnsRequiringSwitch, Status: "complete",
	}
	if nodeStatus.RequiringSwitch > 0 {
		nodeStatus.Status = "consumer_switch_required"
	}

	legacyNodeStatus := buildMonitorMigrationLegacyNodeStatus(legacyNodeHealthVariables(variables))
	items := buildMonitorSourceCatalog(runtimeDefinitions, variables, views)
	duplicateGroups, err := buildMonitorSourceDuplicateImpact(items, runtimeDefinitions, variables)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "build duplicate source impact failed"})
		return
	}
	sharedAliases, err := buildMonitorSourceSharedAliases(variables)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "build shared source aliases failed"})
		return
	}
	duplicateStatus := monitorMigrationDuplicateStatus{ActiveGroups: len(duplicateGroups), SharedSourceAliases: len(sharedAliases), Status: "identity_review_complete"}
	for _, group := range duplicateGroups {
		if group.ConsumerMigrationRequired {
			duplicateStatus.ConsumerMigrationRequired++
		}
	}
	if duplicateStatus.ConsumerMigrationRequired > 0 {
		duplicateStatus.Status = "consumer_migration_required"
	}

	definitionStatus := monitorMigrationDefinitionStatus{Total: len(definitions)}
	if err := database.DB.Model(&models.MonitorDefinitionActiveConsumerBinding{}).Where("enabled = ?", true).Count(&definitionStatus.ActiveConsumerBindings).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count active monitor definition consumer bindings failed"})
		return
	}
	for _, definition := range definitions {
		if definition.PublishedVersionID == nil || *definition.PublishedVersionID == 0 {
			continue
		}
		definitionStatus.Published++
		if definition.Enabled {
			definitionStatus.EnabledPublished++
		}
	}

	open := jobStatus.ActiveLegacyWriters + alertStatus.RequiringSwitch + nodeStatus.RequiringSwitch + duplicateStatus.ConsumerMigrationRequired
	overall := "development_scope_complete_with_retained_compatibility"
	if open > 0 {
		overall = "consumer_migration_required"
	}
	c.JSON(http.StatusOK, monitorMigrationStatusResponse{
		Mode: "read_only_migration_status", RuntimeEffect: "read_only", GeneratedAt: time.Now(),
		OverallStatus: overall, BusinessSwitchesOpen: open, Definitions: definitionStatus,
		JobConsumers: jobStatus, AlertConsumers: alertStatus, NodeHealthConsumers: nodeStatus,
		LegacyNodeVariables: legacyNodeStatus, DuplicateSources: duplicateStatus,
		RemainingEnvironment: []string{"external_heterogeneous_collector_validation", "production_release_approval_and_rollback_drill"},
		RetainedSemantics:    []string{"job_discovery_touch_and_provenance", "derived_job_health", "legacy_platform_variable_rollback_surface"},
	})
}

func buildMonitorMigrationJobStatus(variables []models.PlatformVariable, views []JobMonitoringViewConfig) monitorMigrationJobStatus {
	keys := map[string]struct{}{}
	fields := map[string]struct{}{}
	for _, variable := range variables {
		generatedBy := configObjectFromJSONB(variable.Config, "generated_by")
		if configString(generatedBy, "type", "") != "monitor_definition" {
			continue
		}
		keys[variable.Key] = struct{}{}
		if field := strings.TrimSpace(configString(variable.Config, "field", "")); field != "" {
			fields[field] = struct{}{}
		}
	}
	references := []string{}
	seen := map[string]struct{}{}
	for _, view := range views {
		for _, rule := range view.AggregationRules {
			for _, action := range rule.Actions {
				_, keyMatch := keys[strings.TrimSpace(action.TargetVariable)]
				_, fieldMatch := fields[strings.TrimSpace(action.Target)]
				if !keyMatch && !fieldMatch {
					continue
				}
				reference := strings.TrimSpace(rule.InputVariable) + " -> " + defaultString(strings.TrimSpace(action.TargetVariable), strings.TrimSpace(action.Target))
				if _, exists := seen[reference]; exists {
					continue
				}
				seen[reference] = struct{}{}
				references = append(references, reference)
			}
		}
	}
	sort.Strings(references)
	status := "complete"
	if len(references) > 0 {
		status = "legacy_writer_present"
	}
	return monitorMigrationJobStatus{MigratedStableFields: len(keys), ActiveLegacyWriters: len(references), LegacyWriterReferences: references, Status: status}
}

func buildMonitorMigrationLegacyNodeStatus(variables []models.PlatformVariable) monitorMigrationLegacyNodeStatus {
	status := monitorMigrationLegacyNodeStatus{Total: len(variables), EnabledKeys: []string{}, DisabledKeys: []string{}, Status: "reviewed_with_evidence"}
	for _, variable := range variables {
		if variable.Enabled {
			status.EnabledRetained++
			status.EnabledKeys = append(status.EnabledKeys, variable.Key)
		} else {
			status.DisabledRollback++
			status.DisabledKeys = append(status.DisabledKeys, variable.Key)
		}
	}
	sort.Strings(status.EnabledKeys)
	sort.Strings(status.DisabledKeys)
	return status
}
