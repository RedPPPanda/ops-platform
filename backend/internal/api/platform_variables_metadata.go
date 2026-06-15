package api

import (
	"net/http"
	"sort"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type platformVariableValueOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Source      string `json:"source"`
	Count       int64  `json:"count"`
	Description string `json:"description"`
}

type platformVariableDerivedRuleView struct {
	Field      string                                 `json:"field"`
	Operator   string                                 `json:"operator"`
	Value      string                                 `json:"value"`
	Result     string                                 `json:"result"`
	Source     string                                 `json:"source"`
	Conditions []platformVariableDerivedConditionView `json:"conditions,omitempty"`
}

type platformVariableDerivedConditionView struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value"`
}

func GetPlatformVariableMetadata(c *gin.Context) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variable config failed"})
		return
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND id = ?", platformVariableDefinitionSource, c.Param("id")).First(&variable).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "platform variable not found"})
		return
	}

	options := platformVariableConfiguredValueOptions(variable)
	if platformVariableShouldSampleValueOptions(variable) {
		for _, option := range platformVariableSampleValueOptions(variable.ID, variable.ValueType) {
			existing, ok := options[option.Value]
			if ok {
				existing.Count = option.Count
				if existing.Source == "" {
					existing.Source = option.Source
				} else if !strings.Contains(existing.Source, option.Source) {
					existing.Source += "," + option.Source
				}
				options[option.Value] = existing
				continue
			}
			options[option.Value] = option
		}
	}
	optionList := make([]platformVariableValueOption, 0, len(options))
	for _, option := range options {
		optionList = append(optionList, option)
	}
	sort.Slice(optionList, func(i, j int) bool {
		if optionList[i].Source != optionList[j].Source {
			return optionList[i].Source < optionList[j].Source
		}
		return optionList[i].Value < optionList[j].Value
	})

	c.JSON(http.StatusOK, gin.H{
		"variable":      variable,
		"value_options": optionList,
		"derived_rules": platformVariableDerivedRules(variable),
	})
}

func platformVariableConfiguredValueOptions(variable models.PlatformVariable) map[string]platformVariableValueOption {
	result := map[string]platformVariableValueOption{}
	for _, option := range platformVariableExplicitValueOptions(variable.Config) {
		result[option.Value] = option
	}
	if platformVariableShouldUseDerivedValueOptions(variable) {
		if value := strings.TrimSpace(configString(variable.Config, "default_value", "")); value != "" {
			result[value] = platformVariableValueOption{Value: value, Label: value, Source: "config.default_value"}
		}
	}
	for _, rule := range platformVariableConfigRules(variable.Config) {
		if !platformVariableShouldUseDerivedValueOptions(variable) {
			continue
		}
		value := strings.TrimSpace(configString(rule, "result", ""))
		if value == "" {
			continue
		}
		result[value] = platformVariableValueOption{
			Value:       value,
			Label:       value,
			Source:      "config.rules",
			Description: platformVariableRuleDescription(rule),
		}
	}
	return result
}

func platformVariableExplicitValueOptions(config models.JSONB) []platformVariableValueOption {
	raw, ok := config["value_options"]
	if !ok || raw == nil {
		return []platformVariableValueOption{}
	}
	items, ok := raw.([]any)
	if !ok {
		return []platformVariableValueOption{}
	}
	result := make([]platformVariableValueOption, 0, len(items))
	for _, item := range items {
		switch typed := item.(type) {
		case string:
			value := strings.TrimSpace(typed)
			if value == "" {
				continue
			}
			result = append(result, platformVariableValueOption{Value: value, Label: value, Source: "config.value_options"})
		case map[string]any:
			option := platformVariableValueOption{
				Value:       strings.TrimSpace(configString(models.JSONB(typed), "value", "")),
				Label:       configString(models.JSONB(typed), "label", ""),
				Description: configString(models.JSONB(typed), "description", ""),
				Source:      "config.value_options",
			}
			if option.Value == "" {
				continue
			}
			if option.Label == "" {
				option.Label = option.Value
			}
			result = append(result, option)
		case models.JSONB:
			option := platformVariableValueOption{
				Value:       strings.TrimSpace(configString(typed, "value", "")),
				Label:       configString(typed, "label", ""),
				Description: configString(typed, "description", ""),
				Source:      "config.value_options",
			}
			if option.Value == "" {
				continue
			}
			if option.Label == "" {
				option.Label = option.Value
			}
			result = append(result, option)
		}
	}
	return result
}

func platformVariableShouldUseDerivedValueOptions(variable models.PlatformVariable) bool {
	switch strings.TrimSpace(variable.ValueType) {
	case "enum", "bool":
		return true
	default:
		return false
	}
}

func platformVariableShouldSampleValueOptions(variable models.PlatformVariable) bool {
	if enabled, ok := variable.Config["value_options_from_samples"].(bool); ok {
		return enabled
	}
	switch strings.TrimSpace(variable.ValueType) {
	case "enum", "bool":
		return true
	default:
		return false
	}
}

func platformVariableDerivedRules(variable models.PlatformVariable) []platformVariableDerivedRuleView {
	rules := platformVariableConfigRules(variable.Config)
	result := make([]platformVariableDerivedRuleView, 0, len(rules))
	for _, rule := range rules {
		result = append(result, platformVariableDerivedRuleView{
			Field:      configString(rule, "field", ""),
			Operator:   configString(rule, "operator", ""),
			Value:      configString(rule, "value", ""),
			Result:     configString(rule, "result", ""),
			Source:     "config.rules",
			Conditions: platformVariableDerivedConditions(rule),
		})
	}
	return result
}

func platformVariableDerivedConditions(rule models.JSONB) []platformVariableDerivedConditionView {
	raw, ok := rule["conditions"]
	if !ok || raw == nil {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	result := make([]platformVariableDerivedConditionView, 0, len(items))
	for _, item := range items {
		switch typed := item.(type) {
		case map[string]any:
			result = append(result, platformVariableDerivedConditionView{
				Field:    configString(models.JSONB(typed), "field", ""),
				Operator: configString(models.JSONB(typed), "operator", ""),
				Value:    configString(models.JSONB(typed), "value", ""),
			})
		case models.JSONB:
			result = append(result, platformVariableDerivedConditionView{
				Field:    configString(typed, "field", ""),
				Operator: configString(typed, "operator", ""),
				Value:    configString(typed, "value", ""),
			})
		}
	}
	return result
}

func platformVariableConfigRules(config models.JSONB) []models.JSONB {
	raw, ok := config["rules"]
	if !ok || raw == nil {
		if generatedBy, ok := configMap(config, "generated_by"); ok {
			raw = generatedBy["rules"]
		}
	}
	items, ok := raw.([]any)
	if !ok {
		return []models.JSONB{}
	}
	result := make([]models.JSONB, 0, len(items))
	for _, item := range items {
		switch typed := item.(type) {
		case map[string]any:
			result = append(result, models.JSONB(typed))
		case models.JSONB:
			result = append(result, typed)
		}
	}
	return result
}

func platformVariableSampleValueOptions(variableID uint, valueType string) []platformVariableValueOption {
	type row struct {
		Value string
		Count int64
	}
	var rows []row
	query := database.DB.Model(&models.PlatformVariableSample{}).Where("variable_id = ?", variableID)
	switch valueType {
	case "number":
		return []platformVariableValueOption{}
	case "bool":
		query = query.Select("CAST(value_bool AS text) AS value, COUNT(*) AS count").Where("value_bool IS NOT NULL")
	default:
		query = query.Select("COALESCE(NULLIF(value_string, ''), NULLIF(status, '')) AS value, COUNT(*) AS count").
			Where("(value_string <> '' OR status <> '')")
	}
	if err := query.Group("value").Order("count DESC").Limit(50).Scan(&rows).Error; err != nil {
		return []platformVariableValueOption{}
	}
	result := make([]platformVariableValueOption, 0, len(rows))
	for _, item := range rows {
		value := strings.TrimSpace(item.Value)
		if value == "" {
			continue
		}
		result = append(result, platformVariableValueOption{Value: value, Label: value, Source: "sample", Count: item.Count})
	}
	return result
}

func platformVariableRuleDescription(rule models.JSONB) string {
	field := configString(rule, "field", "")
	operator := configString(rule, "operator", "")
	value := configString(rule, "value", "")
	if field == "" || operator == "" {
		return ""
	}
	if value == "" {
		return field + " " + operator
	}
	return field + " " + operator + " " + value
}
