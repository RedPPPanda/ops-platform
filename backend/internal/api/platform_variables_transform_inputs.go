package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func transformRuleInputs(config models.JSONB) []transformInputConfig {
	raw, ok := config["inputs"].([]any)
	if !ok {
		return nil
	}
	inputs := []transformInputConfig{}
	for _, rawItem := range raw {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		key := strings.TrimSpace(fmt.Sprint(item["key"]))
		if key == "" {
			continue
		}
		alias := strings.TrimSpace(fmt.Sprint(item["alias"]))
		if alias == "" {
			alias = transformAliasFromKey(key)
		}
		inputs = append(inputs, transformInputConfig{
			Key:       key,
			Alias:     alias,
			Required:  item["required"] == nil || fmt.Sprint(item["required"]) != "false",
			Aggregate: defaultString(strings.TrimSpace(fmt.Sprint(item["aggregate"])), "last"),
		})
	}
	return inputs
}

func transformAliasFromKey(key string) string {
	key = strings.TrimSpace(key)
	if index := strings.LastIndex(key, "."); index >= 0 && index < len(key)-1 {
		return key[index+1:]
	}
	return strings.NewReplacer("-", "_", ".", "_").Replace(key)
}

func loadTransformInputVariables(inputs []transformInputConfig) (map[string]models.PlatformVariable, error) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(inputs))
	for _, input := range inputs {
		keys = append(keys, input.Key)
	}
	var variables []models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND key IN ?", platformVariableDefinitionSource, true, keys).Find(&variables).Error; err != nil {
		return nil, err
	}
	byKey := map[string]models.PlatformVariable{}
	for _, variable := range variables {
		byKey[variable.Key] = variable
	}
	for _, input := range inputs {
		if _, ok := byKey[input.Key]; !ok && input.Required {
			return nil, fmt.Errorf("input variable %s not found", input.Key)
		}
	}
	return byKey, nil
}

func loadLatestTransformInputSamples(variables map[string]models.PlatformVariable, clusterID *uint, nodeID *uint, limit int) (map[uint][]models.PlatformVariableSample, error) {
	if len(variables) == 0 {
		return map[uint][]models.PlatformVariableSample{}, nil
	}
	ids := make([]uint, 0, len(variables))
	for _, variable := range variables {
		ids = append(ids, variable.ID)
	}
	query := database.DB.Model(&models.PlatformVariableLatestSample{}).Where("variable_id IN ?", ids)
	if clusterID != nil && *clusterID > 0 {
		query = query.Where("cluster_id = ?", *clusterID)
	}
	if nodeID != nil && *nodeID > 0 {
		query = query.Where("node_id = ?", *nodeID)
	}
	if limit <= 0 {
		limit = 5000
	}
	if limit > 20000 {
		limit = 20000
	}
	var latestRows []models.PlatformVariableLatestSample
	if err := query.Order("observed_at DESC, id DESC").Limit(limit).Find(&latestRows).Error; err != nil {
		return nil, err
	}
	samples := platformVariableLatestSamplesToSamples(latestRows)
	byVariable := map[uint][]models.PlatformVariableSample{}
	for _, sample := range samples {
		byVariable[sample.VariableID] = append(byVariable[sample.VariableID], sample)
	}
	return byVariable, nil
}
