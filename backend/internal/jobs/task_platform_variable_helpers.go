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

type platformVariableSampleScope struct {
	VariableID uint
	ClusterID  uint
}

func platformVariableSampleScopeKey(variableID uint, clusterID *uint) platformVariableSampleScope {
	key := platformVariableSampleScope{VariableID: variableID}
	if clusterID != nil {
		key.ClusterID = *clusterID
	}
	return key
}

func latestPlatformVariableObservedAt(variables []models.PlatformVariable, now time.Time) (map[platformVariableSampleScope]time.Time, error) {
	latest := map[platformVariableSampleScope]time.Time{}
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
		ClusterID  uint
		ObservedAt time.Time
	}
	var rows []latestRow
	if err := database.DB.
		Raw(
			`SELECT variable_id, COALESCE(cluster_id, 0) AS cluster_id, MAX(updated_at) AS observed_at
			FROM platform_variable_latest_samples
			WHERE variable_id IN ?
			  AND updated_at >= ?
			GROUP BY variable_id, COALESCE(cluster_id, 0)`,
			variableIDs,
			since,
		).
		Scan(&rows).Error; err != nil {
		return latest, err
	}
	for _, row := range rows {
		if row.VariableID > 0 && !row.ObservedAt.IsZero() {
			latest[platformVariableSampleScope{VariableID: row.VariableID, ClusterID: row.ClusterID}] = row.ObservedAt
		}
	}
	return latest, nil
}

func latestPlatformVariableHistoryStoredAt(variables []models.PlatformVariable, now time.Time) (map[platformVariableSampleScope]time.Time, error) {
	latest := map[platformVariableSampleScope]time.Time{}
	variableIDs := make([]uint, 0, len(variables))
	for _, variable := range variables {
		if !platformVariableHistoryEnabled(variable) {
			continue
		}
		variableIDs = append(variableIDs, variable.ID)
	}
	if len(variableIDs) == 0 {
		return latest, nil
	}
	type latestRow struct {
		VariableID uint
		ClusterID  uint
		StoredAt   time.Time
	}
	var rows []latestRow
	if err := database.DB.Raw(
		`SELECT latest.variable_id,
				COALESCE(latest.cluster_id, 0) AS cluster_id,
				latest.created_at AS stored_at
		 FROM (
			 SELECT DISTINCT ON (variable_id, cluster_id)
					variable_id, cluster_id, created_at
			 FROM platform_variable_samples
			 WHERE variable_id IN ?
			 ORDER BY variable_id, cluster_id, observed_at DESC, id DESC
		 ) AS latest`,
		variableIDs,
	).Scan(&rows).Error; err != nil {
		return latest, err
	}
	for _, row := range rows {
		latest[platformVariableSampleScope{VariableID: row.VariableID, ClusterID: row.ClusterID}] = row.StoredAt
	}
	return latest, nil
}

func platformVariableDue(variable models.PlatformVariable, clusterID *uint, now time.Time, latestObservedAt map[platformVariableSampleScope]time.Time) bool {
	refreshSeconds := platformVariableSampleIntervalSeconds(variable)
	if refreshSeconds <= 0 {
		refreshSeconds = 60
	}
	latest, ok := latestObservedAt[platformVariableSampleScopeKey(variable.ID, clusterID)]
	if !ok || latest.IsZero() {
		return true
	}
	return now.Sub(latest) >= time.Duration(refreshSeconds)*time.Second
}

func platformVariableHistoryDue(variable models.PlatformVariable, clusterID *uint, now time.Time, latestStoredAt map[platformVariableSampleScope]time.Time) bool {
	if !platformVariableHistoryEnabled(variable) {
		return false
	}
	latest, ok := latestStoredAt[platformVariableSampleScopeKey(variable.ID, clusterID)]
	if !ok || latest.IsZero() {
		return true
	}
	return now.Sub(latest) >= time.Duration(platformVariableHistoryIntervalSeconds(variable))*time.Second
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

// platformVariableLatestEnabled is deliberately independent from history
// retention.  A value can be useful to alerts and read models without needing
// one immutable history row for every collector run.
//
// Existing definitions remain backwards compatible: history-enabled variables
// continue to maintain a latest projection unless latest_enabled is explicitly
// disabled. cache_only definitions keep their old no-database behaviour unless
// latest_enabled is explicitly enabled during a consumer migration.
func platformVariableLatestEnabled(variable models.PlatformVariable) bool {
	policy, ok := configMap(variable.Config, "sample_policy")
	if !ok {
		return false
	}
	if _, configured := policy["latest_enabled"]; configured {
		return configBool(policy, "latest_enabled", false)
	}
	if configBool(policy, "cache_only", false) {
		return false
	}
	return configBool(policy, "history_enabled", false)
}

func platformVariableSamplingEnabled(variable models.PlatformVariable) bool {
	return platformVariableLatestEnabled(variable) || platformVariableHistoryEnabled(variable)
}

func platformVariableSampleIntervalSeconds(variable models.PlatformVariable) int {
	interval := 0
	if platformVariableLatestEnabled(variable) {
		interval = platformVariableLatestIntervalSeconds(variable)
	}
	if platformVariableHistoryEnabled(variable) {
		historyInterval := platformVariableHistoryIntervalSeconds(variable)
		if interval <= 0 || historyInterval < interval {
			interval = historyInterval
		}
	}
	if interval <= 0 {
		interval = variable.RefreshSeconds
	}
	return interval
}

func platformVariableLatestIntervalSeconds(variable models.PlatformVariable) int {
	policy, ok := configMap(variable.Config, "sample_policy")
	if ok {
		if interval := configInt(policy, "latest_interval_seconds", 0); interval > 0 {
			return interval
		}
		// A legacy history-enabled definition implicitly maintains latest, but
		// must keep its former collection cadence until it explicitly opts into
		// a faster latest projection.
		if _, explicitLatest := policy["latest_enabled"]; !explicitLatest {
			return platformVariableHistoryIntervalSeconds(variable)
		}
	}
	if variable.RefreshSeconds > 0 {
		return variable.RefreshSeconds
	}
	return 60
}

func platformVariableHistoryIntervalSeconds(variable models.PlatformVariable) int {
	policy, ok := configMap(variable.Config, "sample_policy")
	if ok {
		if interval := configInt(policy, "history_interval_seconds", 0); interval > 0 {
			return interval
		}
	}
	if variable.RefreshSeconds > 0 {
		return variable.RefreshSeconds
	}
	return 60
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
		if !platformVariableSamplingEnabled(variable) {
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
