package api

import (
	"strconv"
	"strings"

	"ops-platform/backend/internal/models"
)

func monitoringTemplateBlocks(config models.JSONB) []MonitoringTemplateBlock {
	result := []MonitoringTemplateBlock{}
	seen := map[string]struct{}{}

	raw, ok := config["blocks"]
	if ok && raw != nil {
		if values, ok := raw.([]any); ok {
			result = make([]MonitoringTemplateBlock, 0, len(values))
			for index, value := range values {
				blockMap, ok := jsonMap(value)
				if !ok {
					continue
				}
				key, _ := blockMap["key"].(string)
				key = strings.TrimSpace(key)
				if key == "" {
					key = "block_" + strconv.Itoa(index+1)
				}
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				block := MonitoringTemplateBlock{}
				for blockKey, blockValue := range blockMap {
					block[blockKey] = blockValue
				}
				block["key"] = key
				if _, ok := block["display_type"]; !ok {
					block["display_type"] = monitoringTemplateBlockDisplayType(block)
				}
				block = resolveMonitoringTemplateBlockVariable(block)
				block = resolveMonitoringTemplateBlockQueries(block)
				result = append(result, block)
			}
		}
	}
	return result
}

func resolveMonitoringTemplateBlockVariable(block MonitoringTemplateBlock) MonitoringTemplateBlock {
	panelMap := map[string]any{}
	for key, value := range block {
		panelMap[key] = value
	}
	resolved := resolveMetricPanelVariable(panelMap)
	next := MonitoringTemplateBlock{}
	for key, value := range resolved {
		next[key] = value
	}
	return next
}

func resolveMonitoringTemplateBlockQueries(block MonitoringTemplateBlock) MonitoringTemplateBlock {
	rawQueries, ok := block["queries"]
	if !ok || rawQueries == nil {
		return restoreGPFSQuotaQueries(block)
	}
	queryMap, ok := jsonMap(rawQueries)
	if !ok || len(queryMap) == 0 {
		return restoreGPFSQuotaQueries(block)
	}
	nextQueries := models.JSONB{}
	for key, rawQuery := range queryMap {
		if query, ok := rawQuery.(string); ok {
			nextQueries[key] = query
			continue
		}
		queryConfig, ok := jsonMap(rawQuery)
		if !ok {
			continue
		}
		resolved := resolveMetricPanelVariable(queryConfig)
		if query := strings.TrimSpace(stringFromMap(resolved, "query")); query != "" {
			nextQueries[key] = query
		}
	}
	if len(nextQueries) == 0 {
		return restoreGPFSQuotaQueries(block)
	}
	next := MonitoringTemplateBlock{}
	for key, value := range block {
		next[key] = value
	}
	next["queries"] = nextQueries
	return next
}

// restoreGPFSQuotaQueries keeps older projected storage templates usable when
// their quota table lost its query map. The fallback is deliberately limited
// to this public table; other table blocks must retain their configured data
// source and query definitions.
func restoreGPFSQuotaQueries(block MonitoringTemplateBlock) MonitoringTemplateBlock {
	if blockString(block, "key") != "gpfs_quota_usage" {
		return block
	}
	queries := models.JSONB{
		"info":              `cluster_ext_gpfs_api_quota_info{site="$cluster"}`,
		"block_usage_bytes": `cluster_ext_gpfs_api_quota_block_usage_bytes{site="$cluster"}`,
		"block_quota_bytes": `cluster_ext_gpfs_api_quota_block_quota_bytes{site="$cluster"}`,
		"block_limit_bytes": `cluster_ext_gpfs_api_quota_block_limit_bytes{site="$cluster"}`,
		"files_usage":       `cluster_ext_gpfs_api_quota_files_usage{site="$cluster"}`,
		"files_quota":       `cluster_ext_gpfs_api_quota_files_quota{site="$cluster"}`,
		"files_limit":       `cluster_ext_gpfs_api_quota_files_limit{site="$cluster"}`,
	}
	next := MonitoringTemplateBlock{}
	for key, value := range block {
		next[key] = value
	}
	next["queries"] = queries
	return next
}

func monitoringTemplateBlockDisplayType(block MonitoringTemplateBlock) string {
	if displayType, _ := block["display_type"].(string); strings.TrimSpace(displayType) != "" {
		return strings.TrimSpace(displayType)
	}
	if blockType, _ := block["type"].(string); strings.TrimSpace(blockType) != "" {
		return strings.TrimSpace(blockType)
	}
	return "custom"
}

func metricTemplatePanelByKey(config models.JSONB, key string) (MonitoringTemplatePanel, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return MonitoringTemplatePanel{}, false
	}
	for _, listKey := range []string{"columns", "blocks"} {
		raw, ok := config[listKey]
		if !ok || raw == nil {
			continue
		}
		values, ok := raw.([]any)
		if !ok {
			continue
		}
		for index, value := range values {
			panelMap, ok := jsonMap(value)
			if !ok {
				continue
			}
			panelMap = resolveMetricPanelVariable(panelMap)
			panelKey, _ := panelMap["key"].(string)
			if strings.TrimSpace(panelKey) == "" {
				panelKey = "panel_" + strconv.Itoa(index+1)
			}
			if strings.TrimSpace(panelKey) != key {
				continue
			}
			if listKey == "blocks" {
				displayType := strings.TrimSpace(stringFromMap(panelMap, "display_type"))
				if displayType == "" {
					displayType = strings.TrimSpace(stringFromMap(panelMap, "type"))
				}
				if displayType != "line_chart" && displayType != "line" {
					continue
				}
			}
			title, _ := panelMap["title"].(string)
			if strings.TrimSpace(title) == "" {
				title = panelKey
			}
			panelType, _ := panelMap["type"].(string)
			if listKey == "blocks" && strings.TrimSpace(panelType) == "" {
				panelType = "line_chart"
			}
			unit, _ := panelMap["unit"].(string)
			query, _ := panelMap["query"].(string)
			nodeQuery, _ := panelMap["node_query"].(string)
			return MonitoringTemplatePanel{
				Key:       strings.TrimSpace(panelKey),
				Title:     strings.TrimSpace(title),
				Type:      strings.TrimSpace(panelType),
				Unit:      strings.TrimSpace(unit),
				Query:     strings.TrimSpace(query),
				NodeQuery: strings.TrimSpace(nodeQuery),
			}, true
		}
	}
	return MonitoringTemplatePanel{}, false
}

func blockString(block MonitoringTemplateBlock, key string) string {
	value, _ := block[key].(string)
	return strings.TrimSpace(value)
}

func stringFromMap(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return strings.TrimSpace(value)
}
