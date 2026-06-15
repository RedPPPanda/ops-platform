package api

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"ops-platform/backend/internal/models"
)

func transformRuleOutputValue(variable models.PlatformVariable, values map[string]float64, labels models.JSONB, expression string, defaultValue string, rules []models.JSONB) (*float64, string, *bool) {
	for _, rule := range rules {
		if condition := configString(rule, "condition", ""); condition != "" && !evaluateTransformCondition(condition, values) {
			continue
		}
		return transformRuleLiteralValue(variable, renderTransformTemplate(configString(rule, "value", ""), values, labels), values, rule)
	}
	if expression == "" {
		expression = defaultValue
	}
	if expression == "" {
		return nil, "", nil
	}
	return transformRuleLiteralValue(variable, renderTransformTemplate(expression, values, labels), values, models.JSONB{})
}

func transformRuleLiteralValue(variable models.PlatformVariable, value string, values map[string]float64, rule models.JSONB) (*float64, string, *bool) {
	value = transformRuleLookupValue(value, rule)
	switch variable.ValueType {
	case "number":
		result, err := evalNumericExpression(value, values)
		if err != nil {
			return nil, value, nil
		}
		result = normalizeMetricValue(variable.Unit, result)
		return &result, "", nil
	case "bool":
		parsed := strings.EqualFold(value, "true") || value == "1" || strings.EqualFold(value, "yes") || strings.EqualFold(value, "ok")
		return nil, "", &parsed
	default:
		return nil, value, nil
	}
}

func transformRuleLookupValue(value string, rule models.JSONB) string {
	raw, ok := rule["lookup"]
	if !ok || raw == nil {
		return value
	}
	lookup, ok := jsonMap(raw)
	if !ok {
		return value
	}
	if mapped, ok := lookup[value]; ok {
		return strings.TrimSpace(fmt.Sprint(mapped))
	}
	if mapped, ok := lookup["default"]; ok {
		return strings.TrimSpace(fmt.Sprint(mapped))
	}
	return value
}

func transformRuleStatus(values map[string]float64, labels models.JSONB, rules []models.JSONB) string {
	for _, rule := range rules {
		if condition := configString(rule, "condition", ""); condition != "" && !evaluateTransformCondition(condition, values) {
			continue
		}
		if status := renderTransformTemplate(configString(rule, "status", ""), values, labels); status != "" {
			return status
		}
	}
	return ""
}

func transformGroupMatchesFilters(group *transformGroup, inputs []transformInputConfig, filters []models.JSONB) bool {
	values := transformGroupValues(group, inputs)
	for _, filter := range filters {
		if condition := configString(filter, "condition", ""); condition != "" && !evaluateTransformCondition(condition, values) {
			return false
		}
	}
	return true
}

func transformRuleStringMap(rule models.JSONB, key string) map[string]string {
	return extractRuleStringMap(rule, key)
}

func transformRuleList(rule models.JSONB, key string) []models.JSONB {
	raw, ok := rule[key].([]any)
	if !ok {
		return nil
	}
	items := []models.JSONB{}
	for _, rawItem := range raw {
		if item, ok := jsonMap(rawItem); ok {
			items = append(items, models.JSONB(item))
		}
	}
	return items
}

func renderTransformTemplate(template string, values map[string]float64, labels models.JSONB) string {
	template = strings.TrimSpace(template)
	if template == "" {
		return ""
	}
	re := regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)
	return re.ReplaceAllStringFunc(template, func(match string) string {
		parts := re.FindStringSubmatch(match)
		if len(parts) < 2 {
			return ""
		}
		expr := strings.TrimSpace(parts[1])
		if strings.HasPrefix(expr, "labels.") {
			return strings.TrimSpace(fmt.Sprint(labels[strings.TrimPrefix(expr, "labels.")]))
		}
		if value, ok := values[expr]; ok {
			return strconv.FormatFloat(value, 'f', -1, 64)
		}
		result, err := evalNumericExpression(expr, values)
		if err != nil {
			return ""
		}
		return strconv.FormatFloat(result, 'f', -1, 64)
	})
}

func evaluateTransformCondition(condition string, values map[string]float64) bool {
	operators := []string{">=", "<=", "==", "!=", ">", "<"}
	for _, operator := range operators {
		if index := strings.Index(condition, operator); index > 0 {
			left := strings.TrimSpace(condition[:index])
			right := strings.TrimSpace(condition[index+len(operator):])
			leftValue, leftErr := evalNumericExpression(left, values)
			rightValue, rightErr := evalNumericExpression(right, values)
			if leftErr != nil || rightErr != nil {
				return false
			}
			switch operator {
			case ">=":
				return leftValue >= rightValue
			case "<=":
				return leftValue <= rightValue
			case "==":
				return leftValue == rightValue
			case "!=":
				return leftValue != rightValue
			case ">":
				return leftValue > rightValue
			case "<":
				return leftValue < rightValue
			}
		}
	}
	value, err := evalNumericExpression(condition, values)
	return err == nil && value != 0
}
