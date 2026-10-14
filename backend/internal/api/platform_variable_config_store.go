package api

import (
	"encoding/json"
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

const platformVariableDefinitionSource = "config_file"

const (
	legacyDefaultJobCPUQuery   = "sum by (job_id,array_display_id,array_job_id,array_task_id) (rate(node_ext_slurm_job_process_cpu_seconds_total{$unified_node_selector}[$rate_window]))"
	previousDefaultJobCPUQuery = "sum by (job_id,array_display_id,array_job_id,array_task_id) (clamp_min(rate(node_ext_slurm_job_cpu_seconds_total{$unified_node_selector}[$rate_window]), 0))"
	defaultJobCPUQuery         = "sum by (job_id,array_display_id,array_job_id,array_task_id) (clamp_min(deriv(node_ext_slurm_job_cpu_seconds_total{$unified_node_selector}[$rate_window]), 0))"

	legacyDefaultClusterCPUQuery       = "sum by (site) (rate(node_ext_slurm_job_process_cpu_seconds_total{site=\"$cluster\"}[5m]))"
	previousDefaultClusterCPUQuery     = "sum by (site) (clamp_min(rate(node_ext_slurm_job_cpu_seconds_total{site=\"$cluster\"}[5m]), 0))"
	defaultClusterCPUQuery             = "sum by (site) (clamp_min(deriv(node_ext_slurm_job_cpu_seconds_total{site=\"$cluster\"}[5m]), 0))"
	legacyDefaultClusterNodeCPUQuery   = "sum (rate(node_ext_slurm_job_process_cpu_seconds_total{site=\"$cluster\",instance=~\"$hostname:.*\"}[5m]))"
	previousDefaultClusterNodeCPUQuery = "sum (clamp_min(rate(node_ext_slurm_job_cpu_seconds_total{site=\"$cluster\",instance=~\"$hostname:.*\"}[5m]), 0))"
	defaultClusterNodeCPUQuery         = "sum (clamp_min(deriv(node_ext_slurm_job_cpu_seconds_total{site=\"$cluster\",instance=~\"$hostname:.*\"}[5m]), 0))"
)

var platformVariableConfigMu sync.Mutex
var platformVariableConfigLastSyncedAt time.Time

type platformVariableConfigPackage struct {
	Items []PlatformVariableRequest `json:"items"`
}

func syncPlatformVariableConfigProjection() error {
	return syncPlatformVariableConfigProjectionWithForce(false)
}

func forceSyncPlatformVariableConfigProjection() error {
	return syncPlatformVariableConfigProjectionWithForce(true)
}

func syncPlatformVariableConfigProjectionWithForce(force bool) error {
	platformVariableConfigMu.Lock()
	defer platformVariableConfigMu.Unlock()
	if !force && time.Since(platformVariableConfigLastSyncedAt) < configProjectionSyncInterval {
		return nil
	}
	err := syncPlatformVariableConfigProjectionLocked()
	recordConfigProjectionSync("platform_variables", err)
	return err
}

func SyncPlatformVariableConfigProjection() error {
	return syncPlatformVariableConfigProjection()
}

func syncPlatformVariableConfigProjectionLocked() error {
	sources, err := loadPlatformVariableConfigSources()
	if err != nil {
		return err
	}
	sources, items, changed, jobHealthReconciled, cpuReconciled, pendingJobsReconciled, err := preparePlatformVariableConfigSources(sources)
	if err != nil {
		return err
	}
	if changed {
		if err := persistChangedPlatformVariableConfigSources(sources); err != nil {
			return fmt.Errorf("persist platform variable reconciliation: %w", err)
		}
		if jobHealthReconciled {
			log.Printf("legacy config reconciliation: variable=job.health history_enabled=true cache_only=false")
		}
		if cpuReconciled {
			log.Printf("legacy config reconciliation: variables=job.query.cpu,job.cluster.cpu_usage_cores migrated from rate-based shipped defaults to reset-tolerant deriv semantics")
		}
		if pendingJobsReconciled {
			log.Printf("legacy config reconciliation: variable=scheduler.pending_jobs latest_enabled=true history_enabled=false")
		}
	}
	desired := map[string]struct{}{}
	for _, item := range items {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			return fmt.Errorf("platform variable key is required")
		}
		if _, exists := desired[key]; exists {
			return fmt.Errorf("duplicate platform variable key: %s", key)
		}
		desired[key] = struct{}{}
		if err := upsertPlatformVariableConfigProjection(item); err != nil {
			return err
		}
	}

	var current []models.PlatformVariable
	if err := database.DB.Where("definition_source = ?", platformVariableDefinitionSource).Find(&current).Error; err != nil {
		return err
	}
	for _, item := range current {
		if _, ok := desired[item.DefinitionKey]; ok {
			continue
		}
		if err := database.DB.Transaction(func(tx *gorm.DB) error {
			var rules []models.AlertRule
			if err := tx.Where("variable_id = ?", item.ID).Find(&rules).Error; err != nil {
				return err
			}
			for _, rule := range rules {
				if err := tx.Where("alert_rule_id = ?", rule.ID).Delete(&models.AlertEvent{}).Error; err != nil {
					return err
				}
				if err := tx.Where("alert_rule_id = ?", rule.ID).Delete(&models.AlertRuleState{}).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("variable_id = ?", item.ID).Delete(&models.AlertRuleState{}).Error; err != nil {
				return err
			}
			if err := tx.Where("variable_id = ?", item.ID).Delete(&models.AlertRule{}).Error; err != nil {
				return err
			}
			if err := tx.Where("variable_id = ?", item.ID).Delete(&models.PlatformVariableSample{}).Error; err != nil {
				return err
			}
			if err := tx.Where("variable_id = ?", item.ID).Delete(&models.PlatformVariableLatestSample{}).Error; err != nil {
				return err
			}
			return tx.Delete(&item).Error
		}); err != nil {
			return err
		}
	}
	platformVariableConfigLastSyncedAt = time.Now()
	return nil
}

// reconcileLegacySchedulerPendingJobsSampling upgrades only the exact legacy
// cache-only policy. Any additional or changed policy field is treated as a
// runtime customization and left untouched.
func reconcileLegacySchedulerPendingJobsSampling(items []PlatformVariableRequest) ([]PlatformVariableRequest, bool) {
	for index := range items {
		if strings.TrimSpace(items[index].Key) != "scheduler.pending_jobs" || items[index].Config == nil {
			continue
		}
		policy, ok := configMap(items[index].Config, "sample_policy")
		if !ok || len(policy) != 2 {
			continue
		}
		cacheOnly, cacheOnlyIsBool := policy["cache_only"].(bool)
		historyEnabled, historyEnabledIsBool := policy["history_enabled"].(bool)
		if !cacheOnlyIsBool || !historyEnabledIsBool || !cacheOnly || historyEnabled {
			continue
		}
		policy["latest_enabled"] = true
		items[index].Config["sample_policy"] = policy
		return items, true
	}
	return items, false
}

// reconcileLegacyJobMonitoringCPUQuery upgrades only exact shipped platform-
// default CPU queries. A different query is treated as an explicit runtime
// override and is preserved during projection.
func reconcileLegacyJobMonitoringCPUQuery(items []PlatformVariableRequest) ([]PlatformVariableRequest, bool) {
	reconciled := false
	for index := range items {
		if items[index].Config == nil {
			continue
		}
		switch strings.TrimSpace(items[index].Key) {
		case "job.query.cpu":
			query := configString(items[index].Config, "query", "")
			if query == legacyDefaultJobCPUQuery || query == previousDefaultJobCPUQuery {
				items[index].Config["query"] = defaultJobCPUQuery
				reconciled = true
			}
		case "job.cluster.cpu_usage_cores":
			query := configString(items[index].Config, "query", "")
			if query == legacyDefaultClusterCPUQuery || query == previousDefaultClusterCPUQuery {
				items[index].Config["query"] = defaultClusterCPUQuery
				reconciled = true
			}
			nodeQuery := configString(items[index].Config, "node_query", "")
			if nodeQuery == legacyDefaultClusterNodeCPUQuery || nodeQuery == previousDefaultClusterNodeCPUQuery {
				items[index].Config["node_query"] = defaultClusterNodeCPUQuery
				reconciled = true
			}
		}
	}
	return items, reconciled
}

// reconcileLegacyJobHealthConfig fixes only the old sampling flags that make
// Job Health history unavailable. Other policy values, including a deliberate
// non-default sampling interval, are preserved.
func reconcileLegacyJobHealthConfig(items []PlatformVariableRequest) ([]PlatformVariableRequest, bool) {
	reconciled := false
	for index := range items {
		if strings.TrimSpace(items[index].Key) != "job.health" {
			continue
		}
		policy, ok := configMap(items[index].Config, "sample_policy")
		if !ok {
			continue
		}
		_, cacheOnlyConfigured := policy["cache_only"]
		_, historyEnabledConfigured := policy["history_enabled"]
		legacy := (cacheOnlyConfigured && configBool(policy, "cache_only", false)) ||
			(historyEnabledConfigured && !configBool(policy, "history_enabled", false))
		if !legacy {
			continue
		}

		policy["cache_only"] = false
		policy["history_enabled"] = true
		if configInt(policy, "history_interval_seconds", 0) <= 0 {
			policy["history_interval_seconds"] = 60
		}
		if items[index].Config == nil {
			items[index].Config = models.JSONB{}
		}
		items[index].Config["sample_policy"] = policy
		reconciled = true
	}
	return items, reconciled
}

func parsePlatformVariableConfigFile(data []byte) ([]PlatformVariableRequest, error) {
	var single PlatformVariableRequest
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.Key) != "" {
		return []PlatformVariableRequest{single}, nil
	}
	var items []PlatformVariableRequest
	if err := json.Unmarshal(data, &items); err == nil {
		return items, nil
	}
	var payload platformVariableConfigPackage
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func upsertPlatformVariableConfigProjection(req PlatformVariableRequest) error {
	var existing models.PlatformVariable
	err := database.DB.Where("definition_source = ? AND definition_key = ?", platformVariableDefinitionSource, strings.TrimSpace(req.Key)).First(&existing).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return err
	}
	if err == gorm.ErrRecordNotFound {
		err = database.DB.Where("key = ?", strings.TrimSpace(req.Key)).First(&existing).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
	}

	item, err := platformVariableFromRequest(req, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", req.Key, err)
	}
	item.DefinitionSource = platformVariableDefinitionSource
	item.DefinitionKey = item.Key
	if err == nil {
		item.ID = existing.ID
		item.CreatedAt = existing.CreatedAt
		if platformVariableConfigProjectionEqual(existing, item) {
			return nil
		}
		return database.DB.Save(&item).Error
	}
	return database.DB.Create(&item).Error
}

func platformVariableConfigProjectionEqual(existing models.PlatformVariable, next models.PlatformVariable) bool {
	return strings.TrimSpace(existing.DefinitionSource) == strings.TrimSpace(next.DefinitionSource) &&
		strings.TrimSpace(existing.DefinitionKey) == strings.TrimSpace(next.DefinitionKey) &&
		strings.TrimSpace(existing.Key) == strings.TrimSpace(next.Key) &&
		strings.TrimSpace(existing.Name) == strings.TrimSpace(next.Name) &&
		strings.TrimSpace(existing.SourceType) == strings.TrimSpace(next.SourceType) &&
		strings.TrimSpace(existing.ValueType) == strings.TrimSpace(next.ValueType) &&
		strings.TrimSpace(existing.ScopeType) == strings.TrimSpace(next.ScopeType) &&
		uintPointersEqual(existing.DataSourceID, next.DataSourceID) &&
		uintPointersEqual(existing.MetricTemplateID, next.MetricTemplateID) &&
		strings.TrimSpace(existing.Unit) == strings.TrimSpace(next.Unit) &&
		strings.TrimSpace(existing.ManagedBy) == strings.TrimSpace(next.ManagedBy) &&
		strings.TrimSpace(existing.Category) == strings.TrimSpace(next.Category) &&
		strings.TrimSpace(existing.Visibility) == strings.TrimSpace(next.Visibility) &&
		existing.Editable == next.Editable &&
		reflect.DeepEqual(ensureJSONB(existing.LockFields), ensureJSONB(next.LockFields)) &&
		reflect.DeepEqual(ensureJSONB(existing.Dimensions), ensureJSONB(next.Dimensions)) &&
		reflect.DeepEqual(ensureJSONB(existing.Config), ensureJSONB(next.Config)) &&
		existing.RefreshSeconds == next.RefreshSeconds &&
		existing.RetentionSeconds == next.RetentionSeconds &&
		existing.Priority == next.Priority &&
		existing.Enabled == next.Enabled &&
		strings.TrimSpace(existing.Description) == strings.TrimSpace(next.Description)
}

func uintPointersEqual(left *uint, right *uint) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func mutatePlatformVariableConfigPackage(mutator func([]PlatformVariableRequest) ([]PlatformVariableRequest, error)) ([]PlatformVariableRequest, error) {
	platformVariableConfigMu.Lock()
	defer platformVariableConfigMu.Unlock()

	sources, err := loadPlatformVariableConfigSources()
	if err != nil {
		return nil, err
	}
	sources, _ = reconcileLegacyMaterializedPlatformVariableDuplicates(sources)
	if err := validateUniquePlatformVariableConfigSources(sources); err != nil {
		return nil, err
	}
	items := flattenPlatformVariableConfigSources(sources)
	next, err := mutator(items)
	if err != nil {
		return nil, err
	}
	sources, err = applyPlatformVariableConfigMutation(sources, next)
	if err != nil {
		return nil, err
	}
	if err := validateUniquePlatformVariableConfigSources(sources); err != nil {
		return nil, err
	}
	if err := persistChangedPlatformVariableConfigSources(sources); err != nil {
		return nil, err
	}
	return next, syncPlatformVariableConfigProjectionLocked()
}

func platformVariableRequestFromModel(variable models.PlatformVariable) PlatformVariableRequest {
	editable := true
	return PlatformVariableRequest{
		Key:               variable.Key,
		Name:              variable.Name,
		SourceType:        variable.SourceType,
		ValueType:         variable.ValueType,
		ScopeType:         variable.ScopeType,
		DataSourceKey:     dataSourceKeyByID(variable.DataSourceID),
		MetricTemplateKey: metricTemplateKeyByPointer(variable.MetricTemplateID),
		Unit:              variable.Unit,
		ManagedBy:         variable.ManagedBy,
		Category:          variable.Category,
		Visibility:        variable.Visibility,
		Editable:          &editable,
		LockFields:        ensureJSONB(variable.LockFields),
		Dimensions:        ensureJSONB(variable.Dimensions),
		Config:            ensureJSONB(variable.Config),
		RefreshSeconds:    variable.RefreshSeconds,
		RetentionSeconds:  variable.RetentionSeconds,
		Priority:          variable.Priority,
		Enabled:           &variable.Enabled,
		Description:       variable.Description,
	}
}

func platformVariableConfigDir() (string, error) {
	dir, err := config.ResolveConfigDir("platform-variables")
	if err != nil {
		return "", fmt.Errorf("resolve platform variable config dir failed: %w", err)
	}
	return dir, nil
}
