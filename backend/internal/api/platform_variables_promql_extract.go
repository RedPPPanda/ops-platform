package api

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func extractPrometheusVariableSamples(variable models.PlatformVariable, cluster *models.Cluster, results []PrometheusQueryResult, rule models.JSONB) []PlatformVariablePreviewSample {
	subjectType := configString(rule, "subject_type", defaultString(configString(variable.Config, "subject_type", ""), variable.ScopeType))
	subjectTemplate := configString(rule, "subject_key", "")
	nodeTemplate := configString(rule, "node_key", "")
	valueTemplate := configString(rule, "value", "{{value}}")
	statusTemplate := configString(rule, "status", "")
	includeRawLabels := configBool(rule, "include_raw_labels", true)
	labelTemplates := extractRuleStringMap(rule, "labels")
	nodeIDs := platformVariableNodeIDIndex(cluster, results, nodeTemplate)
	samples := make([]PlatformVariablePreviewSample, 0, len(results))
	for _, item := range results {
		if !prometheusSampleMatchesExtractRule(item, rule) {
			continue
		}
		rawValue := prometheusSampleValue(item)
		labels := models.JSONB{}
		if includeRawLabels {
			for key, labelValue := range item.Metric {
				labels[key] = labelValue
			}
		}
		for key, template := range labelTemplates {
			if rendered := renderPrometheusSampleTemplate(template, item, rawValue); rendered != "" {
				labels[key] = rendered
			}
		}
		nextSubjectType := renderPrometheusSampleTemplate(subjectType, item, rawValue)
		if nextSubjectType == "" {
			nextSubjectType = variable.ScopeType
		}
		subjectKey := renderPrometheusSampleTemplate(subjectTemplate, item, rawValue)
		if subjectKey == "" {
			subjectKey = prometheusSampleDefaultSubjectKey(nextSubjectType, item)
		}
		var nodeID *uint
		if nodeTemplate != "" {
			if id, ok := nodeIDs[renderPrometheusSampleTemplate(nodeTemplate, item, rawValue)]; ok {
				nodeID = &id
			}
		}
		var clusterID *uint
		if cluster != nil {
			id := cluster.ID
			clusterID = &id
		}
		number, text, boolValue := extractRuleValue(variable, renderPrometheusSampleTemplate(valueTemplate, item, rawValue), rawValue)
		status := renderPrometheusSampleTemplate(statusTemplate, item, rawValue)
		samples = append(samples, platformVariableSample(variable, clusterID, nodeID, nextSubjectType, subjectKey, labels, number, text, boolValue, prometheusSampleTimestampOrNow(item)))
		if status != "" {
			samples[len(samples)-1].Status = status
		}
	}
	return samples
}

func platformVariableNodeIDIndex(cluster *models.Cluster, results []PrometheusQueryResult, nodeTemplate string) map[string]uint {
	if cluster == nil || cluster.ID == 0 || strings.TrimSpace(nodeTemplate) == "" {
		return map[string]uint{}
	}
	hostnames := map[string]struct{}{}
	for _, item := range results {
		if hostname := renderPrometheusSampleTemplate(nodeTemplate, item, prometheusSampleValue(item)); hostname != "" {
			hostnames[hostname] = struct{}{}
		}
	}
	if len(hostnames) == 0 {
		return map[string]uint{}
	}
	var nodes []models.Node
	if err := database.DB.Select("id", "hostname").
		Where("cluster_id = ? AND hostname IN ?", cluster.ID, stringSetKeys(hostnames)).
		Find(&nodes).Error; err != nil {
		return map[string]uint{}
	}
	index := map[string]uint{}
	for _, node := range nodes {
		index[node.Hostname] = node.ID
	}
	return index
}

func stringSetKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func prometheusSampleDefaultSubjectKey(subjectType string, item PrometheusQueryResult) string {
	switch subjectType {
	case "node":
		if hostname := hostnameFromInstance(item.Metric["instance"]); hostname != "" {
			return hostname
		}
	case "cluster":
		if site := strings.TrimSpace(item.Metric["site"]); site != "" {
			return site
		}
	case "job":
		for _, label := range []string{"job_id", "jobid", "slurm_job_id"} {
			if value := strings.TrimSpace(item.Metric[label]); value != "" {
				return value
			}
		}
	}
	return strings.Join(sortedMetricLabels(item.Metric), ",")
}

func extractRuleValue(variable models.PlatformVariable, rendered string, rawValue float64) (*float64, string, *bool) {
	valueType := strings.TrimSpace(variable.ValueType)
	if rendered == "" || rendered == "{{value}}" {
		rendered = strconv.FormatFloat(rawValue, 'f', -1, 64)
	}
	switch valueType {
	case "number":
		value, err := strconv.ParseFloat(strings.TrimSpace(rendered), 64)
		if err != nil {
			return nil, rendered, nil
		}
		value = normalizeMetricValue(variable.Unit, value)
		return &value, "", nil
	case "bool":
		parsed := strings.EqualFold(rendered, "true") || rendered == "1" || strings.EqualFold(rendered, "yes") || strings.EqualFold(rendered, "ok")
		return nil, "", &parsed
	default:
		return nil, rendered, nil
	}
}

func extractRuleStringMap(rule models.JSONB, key string) map[string]string {
	raw, ok := rule[key]
	if !ok || raw == nil {
		return map[string]string{}
	}
	values := map[string]string{}
	switch typed := raw.(type) {
	case map[string]any:
		for k, v := range typed {
			values[k] = strings.TrimSpace(fmt.Sprint(v))
		}
	case models.JSONB:
		for k, v := range typed {
			values[k] = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	return values
}

func prometheusSampleMatchesExtractRule(item PrometheusQueryResult, rule models.JSONB) bool {
	raw, ok := rule["filters"]
	if !ok || raw == nil {
		return true
	}
	filters, ok := raw.([]any)
	if !ok {
		return true
	}
	for _, rawFilter := range filters {
		filter, ok := jsonMap(rawFilter)
		if !ok {
			continue
		}
		label := strings.TrimSpace(fmt.Sprint(filter["label"]))
		operator := strings.TrimSpace(fmt.Sprint(filter["operator"]))
		expected := strings.TrimSpace(fmt.Sprint(filter["value"]))
		actual := strings.TrimSpace(item.Metric[label])
		if !extractRuleFilterMatches(actual, operator, expected) {
			return false
		}
	}
	return true
}

func extractRuleFilterMatches(actual string, operator string, expected string) bool {
	switch operator {
	case "", "=", "==", "eq":
		return actual == expected
	case "!=", "ne":
		return actual != expected
	case "exists":
		return actual != ""
	case "not_exists":
		return actual == ""
	case "=~", "regex":
		ok, _ := regexp.MatchString(expected, actual)
		return ok
	case "!~", "not_regex":
		ok, _ := regexp.MatchString(expected, actual)
		return !ok
	default:
		return true
	}
}

func renderPrometheusSampleTemplate(template string, item PrometheusQueryResult, value float64) string {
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
		return evalPrometheusSampleExpression(parts[1], item, value)
	})
}

func evalPrometheusSampleExpression(expression string, item PrometheusQueryResult, value float64) string {
	segments := strings.Split(expression, "|")
	base := strings.TrimSpace(segments[0])
	result := ""
	switch {
	case base == "value":
		result = strconv.FormatFloat(value, 'f', -1, 64)
	case base == "timestamp":
		if observedAt := prometheusSampleTimestamp(item); observedAt != nil {
			result = strconv.FormatFloat(float64(observedAt.Unix()), 'f', 0, 64)
		}
	case strings.HasPrefix(base, "labels."):
		result = strings.TrimSpace(item.Metric[strings.TrimPrefix(base, "labels.")])
	case strings.HasPrefix(base, "label."):
		result = strings.TrimSpace(item.Metric[strings.TrimPrefix(base, "label.")])
	default:
		result = base
	}
	for _, rawPipe := range segments[1:] {
		pipe := strings.TrimSpace(rawPipe)
		switch {
		case pipe == "hostname":
			result = hostnameFromInstance(result)
		case strings.HasPrefix(pipe, "default:"):
			if result == "" {
				result = strings.TrimPrefix(pipe, "default:")
			}
		case strings.HasPrefix(pipe, "or:"):
			if result == "" {
				result = strings.TrimSpace(item.Metric[strings.TrimPrefix(pipe, "or:")])
			}
		}
	}
	return result
}
