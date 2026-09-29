package automation

import (
	"fmt"
	"html"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"ops-platform/backend/internal/models"
)

var templateValuePattern = regexp.MustCompile(`\{\{\s*([A-Za-z][A-Za-z0-9_.-]*)\s*\}\}`)

func renderValue(expression string, context models.JSONB) (string, error) {
	expression = strings.TrimSpace(expression)
	if strings.HasPrefix(expression, "{{") && strings.HasSuffix(expression, "}}") {
		path := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(expression, "{{"), "}}"))
		value, ok := contextValue(context, path)
		if !ok {
			return "", fmt.Errorf("context value not found: %s", path)
		}
		return strings.TrimSpace(fmt.Sprint(value)), nil
	}
	return expression, nil
}

func renderHTMLTemplateString(source string, context models.JSONB) (string, error) {
	var renderErr error
	rendered := templateValuePattern.ReplaceAllStringFunc(source, func(token string) string {
		match := templateValuePattern.FindStringSubmatch(token)
		if len(match) != 2 {
			return token
		}
		value, ok := contextValue(context, match[1])
		if !ok {
			renderErr = fmt.Errorf("context value not found: %s", match[1])
			return token
		}
		return html.EscapeString(fmt.Sprint(value))
	})
	return rendered, renderErr
}

func renderTemplateString(source string, context models.JSONB) (string, error) {
	var renderErr error
	rendered := templateValuePattern.ReplaceAllStringFunc(source, func(token string) string {
		match := templateValuePattern.FindStringSubmatch(token)
		if len(match) != 2 {
			return token
		}
		value, ok := contextValue(context, match[1])
		if !ok {
			renderErr = fmt.Errorf("context value not found: %s", match[1])
			return token
		}
		return fmt.Sprint(value)
	})
	return rendered, renderErr
}

func evaluateCondition(expression string, context models.JSONB) (bool, error) {
	expression = strings.TrimSpace(expression)
	for _, operator := range []string{"!=", "=="} {
		if index := strings.Index(expression, operator); index >= 0 {
			left, err := conditionOperand(expression[:index], context)
			if err != nil {
				return false, err
			}
			right, err := conditionOperand(expression[index+len(operator):], context)
			if err != nil {
				return false, err
			}
			equal := reflect.DeepEqual(normalizeComparable(left), normalizeComparable(right))
			if operator == "!=" {
				return !equal, nil
			}
			return equal, nil
		}
	}
	value, err := conditionOperand(expression, context)
	if err != nil {
		return false, err
	}
	return truthy(value), nil
}

func conditionOperand(source string, context models.JSONB) (any, error) {
	source = strings.TrimSpace(source)
	if strings.HasPrefix(source, "{{") && strings.HasSuffix(source, "}}") {
		path := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(source, "{{"), "}}"))
		value, ok := contextValue(context, path)
		if !ok {
			return nil, fmt.Errorf("context value not found: %s", path)
		}
		return value, nil
	}
	if len(source) >= 2 && ((source[0] == '\'' && source[len(source)-1] == '\'') || (source[0] == '"' && source[len(source)-1] == '"')) {
		return source[1 : len(source)-1], nil
	}
	if value, err := strconv.ParseBool(source); err == nil {
		return value, nil
	}
	if value, err := strconv.ParseFloat(source, 64); err == nil {
		return value, nil
	}
	return source, nil
}

func contextValue(context models.JSONB, path string) (any, bool) {
	var current any = map[string]any(context)
	for _, segment := range strings.Split(path, ".") {
		switch value := current.(type) {
		case models.JSONB:
			current, _ = value[segment]
		case map[string]any:
			var ok bool
			current, ok = value[segment]
			if !ok {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return current, current != nil
}

func normalizeComparable(value any) any {
	switch item := value.(type) {
	case float32:
		return float64(item)
	case int:
		return float64(item)
	case int64:
		return float64(item)
	default:
		return item
	}
}

func truthy(value any) bool {
	switch item := value.(type) {
	case nil:
		return false
	case bool:
		return item
	case string:
		return strings.TrimSpace(item) != "" && !strings.EqualFold(item, "false") && item != "0"
	case float64:
		return item != 0
	case int:
		return item != 0
	default:
		return true
	}
}

func configStringValue(config models.JSONB, key string) string {
	return strings.TrimSpace(fmt.Sprint(config[key]))
}

func configBoolValue(config models.JSONB, key string) bool { return truthy(config[key]) }

func configIntValue(config models.JSONB, key string, fallback int) int {
	value, err := strconv.Atoi(configStringValue(config, key))
	if err != nil {
		return fallback
	}
	return value
}

func configPositiveInt(config models.JSONB, key string) (int, error) {
	value, err := strconv.Atoi(configStringValue(config, key))
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer", key)
	}
	return value, nil
}
