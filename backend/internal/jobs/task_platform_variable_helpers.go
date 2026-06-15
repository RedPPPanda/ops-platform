package jobs

import (
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func splitTransformVariables(variables []models.PlatformVariable) ([]models.PlatformVariable, []models.PlatformVariable) {
	rawVariables := make([]models.PlatformVariable, 0, len(variables))
	transformVariables := []models.PlatformVariable{}
	for _, variable := range variables {
		if schedulerPlatformVariableSourceKind(variable) == "variable" {
			transformVariables = append(transformVariables, variable)
			continue
		}
		rawVariables = append(rawVariables, variable)
	}
	return rawVariables, transformVariables
}

func mapPlatformVariableIDs(variables []models.PlatformVariable) []uint {
	ids := make([]uint, 0, len(variables))
	for _, variable := range variables {
		if variable.ID > 0 {
			ids = append(ids, variable.ID)
		}
	}
	return ids
}

func latestPlatformVariableObservedAt(variables []models.PlatformVariable, now time.Time) (map[uint]time.Time, error) {
	latest := map[uint]time.Time{}
	variableIDs := mapPlatformVariableIDs(variables)
	if len(variableIDs) == 0 {
		return latest, nil
	}
	maxRefreshSeconds := 60
	for _, variable := range variables {
		refreshSeconds := platformVariableSampleIntervalSeconds(variable)
		if refreshSeconds <= 0 {
			refreshSeconds = 60
		}
		if refreshSeconds > maxRefreshSeconds {
			maxRefreshSeconds = refreshSeconds
		}
	}
	since := now.Add(-time.Duration(maxRefreshSeconds) * time.Second)
	type latestRow struct {
		VariableID uint
		ObservedAt time.Time
	}
	var rows []latestRow
	if err := database.DB.
		Raw(
			`SELECT variable_id, MAX(updated_at) AS observed_at
			FROM platform_variable_latest_samples
			WHERE variable_id IN ?
			  AND updated_at >= ?
			GROUP BY variable_id`,
			variableIDs,
			since,
		).
		Scan(&rows).Error; err != nil {
		return latest, err
	}
	for _, row := range rows {
		if row.VariableID > 0 && !row.ObservedAt.IsZero() {
			latest[row.VariableID] = row.ObservedAt
		}
	}
	return latest, nil
}

func platformVariableDue(variable models.PlatformVariable, now time.Time, latestObservedAt map[uint]time.Time) bool {
	refreshSeconds := platformVariableSampleIntervalSeconds(variable)
	if refreshSeconds <= 0 {
		refreshSeconds = 60
	}
	latest, ok := latestObservedAt[variable.ID]
	if !ok || latest.IsZero() {
		return true
	}
	return now.Sub(latest) >= time.Duration(refreshSeconds)*time.Second
}

func platformVariableHistoryEnabled(variable models.PlatformVariable) bool {
	policy, ok := configMap(variable.Config, "sample_policy")
	if !ok {
		return false
	}
	if configBool(policy, "cache_only", false) {
		return false
	}
	return configBool(policy, "history_enabled", false)
}

func platformVariableSampleIntervalSeconds(variable models.PlatformVariable) int {
	policy, ok := configMap(variable.Config, "sample_policy")
	if ok {
		if interval := configInt(policy, "history_interval_seconds", 0); interval > 0 {
			return interval
		}
	}
	return variable.RefreshSeconds
}

func platformVariablesForCluster(variables []models.PlatformVariable, clusterID *uint) []models.PlatformVariable {
	result := make([]models.PlatformVariable, 0, len(variables))
	for _, variable := range variables {
		if clusterID != nil {
			result = append(result, variable)
			continue
		}
		if schedulerPlatformVariableSourceKind(variable) == "prometheus" && variable.DataSourceID != nil && !strings.Contains(fmt.Sprint(variable.Config["query"]), "$cluster") {
			result = append(result, variable)
		}
	}
	return result
}

func filterPlatformVariablesForSampling(variables []models.PlatformVariable, config models.JSONB) []models.PlatformVariable {
	sourceKinds := schedulerVariableKindFilter(taskSectionStringSet(config, "source_types"))
	parameterKinds := taskSectionStringSet(config, "parameter_kinds")
	runtimeTypes := taskSectionStringSet(config, "runtime_types")
	subjectTypes := taskSectionStringSet(config, "subject_types")
	availabilityContexts := taskSectionStringSet(config, "availability_contexts")
	result := make([]models.PlatformVariable, 0, len(variables))
	for _, variable := range variables {
		if !platformVariableHistoryEnabled(variable) {
			continue
		}
		if len(sourceKinds) > 0 {
			if _, ok := sourceKinds[schedulerPlatformVariableSourceKind(variable)]; !ok {
				continue
			}
		}
		if len(parameterKinds) > 0 {
			if _, ok := parameterKinds[strings.TrimSpace(configString(variable.Config, "parameter_kind", ""))]; !ok {
				continue
			}
		}
		if len(runtimeTypes) > 0 {
			if _, ok := runtimeTypes[strings.TrimSpace(configString(variable.Config, "runtime_type", ""))]; !ok {
				continue
			}
		}
		if len(subjectTypes) > 0 {
			subjectType := strings.TrimSpace(configString(variable.Config, "subject_type", ""))
			if subjectType == "" {
				subjectType = strings.TrimSpace(variable.ScopeType)
			}
			if _, ok := subjectTypes[subjectType]; !ok {
				continue
			}
		}
		if len(availabilityContexts) > 0 {
			if !schedulerPlatformVariableHasAvailabilityContext(variable, availabilityContexts) {
				continue
			}
		}
		result = append(result, variable)
	}
	return result
}

func schedulerVariableKindFilter(values map[string]struct{}) map[string]struct{} {
	result := map[string]struct{}{}
	for value := range values {
		switch strings.TrimSpace(value) {
		case "prometheus":
			result["prometheus"] = struct{}{}
		case "variable":
			result["variable"] = struct{}{}
		}
	}
	return result
}

func schedulerPlatformVariableSourceKind(variable models.PlatformVariable) string {
	sourceKind := strings.TrimSpace(configString(variable.Config, "source_kind", ""))
	if sourceKind == "prometheus" || sourceKind == "variable" {
		return sourceKind
	}
	return variable.SourceType
}

func schedulerPlatformVariableHasAvailabilityContext(variable models.PlatformVariable, contexts map[string]struct{}) bool {
	availability, ok := configMap(variable.Config, "availability")
	if !ok {
		return false
	}
	items, ok := availability["contexts"].([]any)
	if !ok {
		return false
	}
	for _, item := range items {
		if _, ok := contexts[strings.TrimSpace(fmt.Sprint(item))]; ok {
			return true
		}
	}
	return false
}

func countUniqueSampledVariables(samples []models.PlatformVariableSample) int {
	seen := map[uint]struct{}{}
	for _, sample := range samples {
		seen[sample.VariableID] = struct{}{}
	}
	return len(seen)
}
