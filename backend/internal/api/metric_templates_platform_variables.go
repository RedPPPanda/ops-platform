package api

import (
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

type monitoringBlockVariableIndex struct {
	byBlockKey map[string]models.PlatformVariable
	byQuery    map[string]models.PlatformVariable
}

func monitoringConfigPreferBlocks(config models.JSONB) models.JSONB {
	next := models.JSONB{}
	for key, value := range config {
		next[key] = value
	}
	variableIndex := monitoringBlockVariableLookup()

	blocks := []any{}
	seen := map[string]struct{}{}

	if raw, ok := config["blocks"]; ok && raw != nil {
		if values, ok := raw.([]any); ok {
			blocks = make([]any, 0, len(values))
			for index, value := range values {
				blockMap, ok := jsonMap(value)
				if !ok {
					continue
				}
				key, _ := blockMap["key"].(string)
				if strings.TrimSpace(key) == "" {
					key = "block_" + strconv.Itoa(index+1)
				}
				if _, ok := seen[strings.TrimSpace(key)]; ok {
					continue
				}
				seen[strings.TrimSpace(key)] = struct{}{}
				block := MonitoringTemplateBlock{}
				for blockKey, blockValue := range blockMap {
					block[blockKey] = blockValue
				}
				block["key"] = strings.TrimSpace(key)
				if _, ok := block["display_type"]; !ok {
					block["display_type"] = monitoringTemplateBlockDisplayType(block)
				}
				block = monitoringBlockPreferPlatformVariable(block, variableIndex)
				blocks = append(blocks, block)
			}
		}
	}

	next["blocks"] = blocks
	if jobConfig, changed := monitoringJobConfigPreferPlatformVariables(next["job_monitoring"]); changed {
		next["job_monitoring"] = jobConfig
	}
	delete(next, "panels")
	delete(next, "trends")
	return next
}

func monitoringBlockVariableLookup() monitoringBlockVariableIndex {
	index := monitoringBlockVariableIndex{
		byBlockKey: map[string]models.PlatformVariable{},
		byQuery:    map[string]models.PlatformVariable{},
	}
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return index
	}
	var variables []models.PlatformVariable
	if err := database.DB.
		Where("definition_source = ? AND enabled = ?", platformVariableDefinitionSource, true).
		Where("config->>'source_kind' = ? OR source_type = ?", "prometheus", "prometheus").
		Find(&variables).Error; err != nil {
		return index
	}
	for _, variable := range variables {
		if blockKey := configString(variable.Config, "block_key", ""); blockKey != "" {
			index.byBlockKey[blockKey] = variable
		}
		if field := configString(variable.Config, "field", ""); field != "" {
			index.byBlockKey[field] = variable
		}
		if query := normalizeQueryForLookup(configString(variable.Config, "query", "")); query != "" {
			index.byQuery[query] = variable
		}
	}
	return index
}

func monitoringBlockPreferPlatformVariable(block MonitoringTemplateBlock, index monitoringBlockVariableIndex) MonitoringTemplateBlock {
	if strings.TrimSpace(blockString(block, "variable_key")) != "" {
		return monitoringBlockRemoveVariableOwnedFields(block)
	}
	variable, ok := index.byBlockKey[blockString(block, "key")]
	if !ok {
		variable, ok = index.byQuery[normalizeQueryForLookup(blockString(block, "query"))]
	}
	if !ok {
		return block
	}
	next := MonitoringTemplateBlock{}
	for key, value := range block {
		next[key] = value
	}
	next["variable_key"] = variable.Key
	delete(next, "query")
	delete(next, "node_query")
	delete(next, "title")
	delete(next, "unit")
	return next
}

func monitoringBlockRemoveVariableOwnedFields(block MonitoringTemplateBlock) MonitoringTemplateBlock {
	next := MonitoringTemplateBlock{}
	for key, value := range block {
		next[key] = value
	}
	delete(next, "query")
	delete(next, "node_query")
	delete(next, "title")
	delete(next, "unit")
	return next
}

func monitoringJobConfigPreferPlatformVariables(raw any) (models.JSONB, bool) {
	jobConfig, ok := jsonMap(raw)
	if !ok {
		return nil, false
	}
	byKind := map[string]jobMonitoringQueryVariable{}
	byQuery := map[string]jobMonitoringQueryVariable{}
	for _, item := range jobMonitoringQueryVariables() {
		byKind[item.Kind] = item
		byQuery[normalizeQueryForLookup(item.Query)] = item
	}
	next := models.JSONB{}
	for key, value := range jobConfig {
		next[key] = value
	}
	rawQueries, ok := jobConfig["queries"].([]any)
	if !ok || len(rawQueries) == 0 {
		return next, false
	}
	changed := false
	queries := make([]any, 0, len(rawQueries))
	for _, rawQuery := range rawQueries {
		queryMap, ok := jsonMap(rawQuery)
		if !ok {
			continue
		}
		nextQuery := models.JSONB{}
		for key, value := range queryMap {
			nextQuery[key] = value
		}
		if strings.TrimSpace(stringFromMap(map[string]any(nextQuery), "variable_key")) == "" {
			variable, matched := byKind[stringFromMap(map[string]any(nextQuery), "kind")]
			if !matched {
				variable, matched = byQuery[normalizeQueryForLookup(stringFromMap(map[string]any(nextQuery), "query"))]
			}
			if matched {
				nextQuery["variable_key"] = variable.VariableKey
				changed = true
			}
		}
		if strings.TrimSpace(stringFromMap(map[string]any(nextQuery), "variable_key")) != "" {
			for _, key := range []string{"query", "title", "description"} {
				if _, exists := nextQuery[key]; exists {
					delete(nextQuery, key)
					changed = true
				}
			}
		}
		queries = append(queries, nextQuery)
	}
	if changed {
		next["queries"] = queries
	}
	return next, changed
}

func normalizeQueryForLookup(query string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(query)), " ")
}
