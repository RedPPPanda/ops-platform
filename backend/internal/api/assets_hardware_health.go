package api

import (
	"strings"
)

var hardwareHealthCategories = []string{
	"thermal_power",
	"gpu",
	"edac",
	"pcie",
	"disk",
	"high_speed_network",
}

func unavailableHardwareHealth(reason string) *HardwareHealthSummary {
	categories := make(map[string]HardwareHealthGroup, len(hardwareHealthCategories))
	for _, category := range hardwareHealthCategories {
		categories[category] = HardwareHealthGroup{
			Status:  "unavailable",
			Items:   []HardwareHealthEvidence{},
			Message: reason,
		}
	}
	return &HardwareHealthSummary{
		Status:     "unavailable",
		Reasons:    []string{reason},
		Evidence:   []HardwareHealthEvidence{},
		Categories: categories,
	}
}

func buildHardwareHealthSummary(panels []metricPanelConfig, latestValues map[string]map[uint]NodeTableMetricValue, nodeID uint, latestErr error) *HardwareHealthSummary {
	if latestErr != nil {
		return unavailableHardwareHealth("读取硬件监控采样失败")
	}
	if len(panels) == 0 {
		return unavailableHardwareHealth("当前节点未配置硬件监控面板")
	}

	categories := make(map[string]HardwareHealthGroup, len(hardwareHealthCategories))
	for _, category := range hardwareHealthCategories {
		categories[category] = HardwareHealthGroup{
			Status:  "no_data",
			Items:   []HardwareHealthEvidence{},
			Message: "暂无监控数据",
		}
	}
	allEvidence := make([]HardwareHealthEvidence, 0)
	anyHardwarePanel := false
	anyValue := false
	overallStatus := "no_data"
	reasons := []string{}
	for _, panel := range panels {
		category, ok := hardwareHealthCategory(panel.Key)
		if !ok {
			continue
		}
		anyHardwarePanel = true
		group := categories[category]
		item := HardwareHealthEvidence{
			Key:    panel.Key,
			Title:  panel.Title,
			Unit:   panel.Unit,
			Status: "no_data",
		}
		if values := latestValues[panel.VariableKey]; values != nil {
			if value, exists := values[nodeID]; exists {
				item.Value = value.Value
				item.Status = defaultString(value.Status, "normal")
				item.Message = value.Message
				item.ObservedAt = value.ObservedAt
				if item.Value != nil {
					anyValue = true
				}
			}
		}
		group.Items = append(group.Items, item)
		if item.Status == "error" {
			group.Status = "unavailable"
			group.Message = item.Message
			overallStatus = "unavailable"
		} else if item.Status == "critical" {
			group.Status = "critical"
			group.Message = item.Message
			if overallStatus != "unavailable" {
				overallStatus = "critical"
			}
			reasons = append(reasons, firstNonEmpty(item.Message, item.Title))
		} else if item.Status == "warning" {
			if group.Status != "critical" && group.Status != "unavailable" {
				group.Status = "warning"
			}
			if overallStatus != "unavailable" && overallStatus != "critical" {
				overallStatus = "warning"
			}
			reasons = append(reasons, firstNonEmpty(item.Message, item.Title))
		} else if item.Value != nil {
			// Numeric hardware observations are real data, but the current
			// configuration does not provide a unified health threshold.
			group.Status = "unknown"
			group.Message = "已采集指标，尚未配置统一健康判定"
		}
		categories[category] = group
		allEvidence = append(allEvidence, item)
	}

	if !anyHardwarePanel {
		return unavailableHardwareHealth("当前节点未配置硬件监控面板")
	}
	if anyValue && overallStatus == "no_data" {
		overallStatus = "unknown"
		reasons = append(reasons, "已有硬件指标，但未配置统一健康判定")
	}
	return &HardwareHealthSummary{
		Status:     overallStatus,
		Reasons:    reasons,
		Evidence:   allEvidence,
		Categories: categories,
	}
}

func hardwareHealthCategory(key string) (string, bool) {
	key = strings.ToLower(strings.TrimSpace(key))
	switch {
	case strings.HasPrefix(key, "ipmi_"), key == "psu_power":
		return "thermal_power", true
	case strings.HasPrefix(key, "gpu_"):
		return "gpu", true
	case strings.Contains(key, "edac"):
		return "edac", true
	case strings.Contains(key, "pcie"):
		return "pcie", true
	case strings.HasPrefix(key, "local_disk_"), strings.Contains(key, "filesystem"):
		return "disk", true
	case strings.HasPrefix(key, "ib_"), strings.HasPrefix(key, "network_"):
		return "high_speed_network", true
	default:
		return "", false
	}
}

func hardwareHealthEvidenceFromPanels(panels []NodeMetricPanel) []HardwareHealthEvidence {
	items := make([]HardwareHealthEvidence, 0)
	for _, panel := range panels {
		if _, ok := hardwareHealthCategory(panel.Key); !ok {
			continue
		}
		items = append(items, HardwareHealthEvidence{
			Key:        panel.Key,
			Title:      panel.Title,
			Value:      panel.Value,
			Unit:       panel.Unit,
			Status:     panel.Status,
			Message:    panel.Message,
			ObservedAt: panel.ObservedAt,
		})
	}
	return items
}

func hardwareHealthFromNodeTableRow(row NodeTableMetricRow, columns []metricPanelConfig, latestErr error) *HardwareHealthSummary {
	latestValues := map[string]map[uint]NodeTableMetricValue{}
	for _, column := range columns {
		variableKey := strings.TrimSpace(column.VariableKey)
		if variableKey == "" {
			continue
		}
		value, ok := row.Values[column.Key]
		if !ok {
			continue
		}
		if latestValues[variableKey] == nil {
			latestValues[variableKey] = map[uint]NodeTableMetricValue{}
		}
		latestValues[variableKey][row.NodeID] = value
	}
	return buildHardwareHealthSummary(columns, latestValues, row.NodeID, latestErr)
}

func hardwareHealthFromCachedPanels(panels []NodeMetricPanel) *HardwareHealthSummary {
	items := hardwareHealthEvidenceFromPanels(panels)
	if len(items) == 0 {
		return unavailableHardwareHealth("当前节点未配置硬件监控面板")
	}
	categories := make(map[string]HardwareHealthGroup, len(hardwareHealthCategories))
	for _, category := range hardwareHealthCategories {
		categories[category] = HardwareHealthGroup{Status: "no_data", Items: []HardwareHealthEvidence{}, Message: "暂无监控数据"}
	}
	overallStatus := "no_data"
	reasons := []string{}
	for _, item := range items {
		category, ok := hardwareHealthCategory(item.Key)
		if !ok {
			continue
		}
		group := categories[category]
		group.Items = append(group.Items, item)
		if item.Status == "critical" {
			group.Status = "critical"
			group.Message = item.Message
			overallStatus = "critical"
			reasons = append(reasons, firstNonEmpty(item.Message, item.Title))
		} else if item.Status == "warning" {
			if group.Status != "critical" {
				group.Status = "warning"
			}
			if overallStatus != "critical" {
				overallStatus = "warning"
			}
			reasons = append(reasons, firstNonEmpty(item.Message, item.Title))
		} else if item.Status == "error" {
			group.Status = "unavailable"
			group.Message = item.Message
			overallStatus = "unavailable"
		} else if item.Value != nil {
			group.Status = "unknown"
			group.Message = "已采集指标，尚未配置统一健康判定"
		}
		categories[category] = group
	}
	if overallStatus != "no_data" && len(reasons) == 0 {
		reasons = []string{"已有硬件指标，但未配置统一健康判定"}
	}
	return &HardwareHealthSummary{
		Status:     overallStatus,
		Reasons:    reasons,
		Evidence:   items,
		Categories: categories,
	}
}
