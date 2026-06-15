package api

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"ops-platform/backend/internal/models"
)

type transformVariableSource struct{}

func (transformVariableSource) Preview(ctx context.Context, variable models.PlatformVariable, opts platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	_ = ctx
	inputs := transformRuleInputs(variable.Config)
	if len(inputs) == 0 {
		return nil, nil, fmt.Errorf("config.inputs is required")
	}
	inputVariables, err := loadTransformInputVariables(inputs)
	if err != nil {
		return nil, nil, err
	}
	latest, err := loadLatestTransformInputSamples(inputVariables, opts.ClusterID, opts.NodeID, maxInt(opts.Limit*len(inputs)*20, 1000))
	if err != nil {
		return nil, nil, err
	}
	rule, _ := configMap(variable.Config, "transform_rule")
	groups := buildTransformGroups(inputs, inputVariables, latest, transformGroupBy(rule))
	samples := applyTransformRule(variable, inputs, groups, rule)
	sort.SliceStable(samples, func(i, j int) bool {
		return samples[i].ObservedAt.After(samples[j].ObservedAt)
	})
	return samples, defaultPlatformVariablePreviewColumns(), nil
}

func applyTransformRule(variable models.PlatformVariable, inputs []transformInputConfig, groups map[string]*transformGroup, rule models.JSONB) []PlatformVariablePreviewSample {
	samples := make([]PlatformVariablePreviewSample, 0, len(groups))
	valueExpression := configString(rule, "value", "")
	defaultValue := configString(rule, "default_value", "")
	labelTemplates := transformRuleStringMap(rule, "labels")
	statusRules := transformRuleList(rule, "status_rules")
	valueRules := transformRuleList(rule, "rules")
	for _, group := range groups {
		if !transformGroupMatchesFilters(group, inputs, transformRuleList(rule, "filters")) {
			continue
		}
		values := transformGroupValues(group, inputs)
		labels := ensureJSONB(group.Labels)
		for key, template := range labelTemplates {
			if rendered := renderTransformTemplate(template, values, labels); rendered != "" {
				labels[key] = rendered
			}
		}
		number, text, boolValue := transformRuleOutputValue(variable, values, labels, valueExpression, defaultValue, valueRules)
		status := transformRuleStatus(values, labels, statusRules)
		samples = append(samples, platformVariableSample(variable, group.ClusterID, group.NodeID, defaultString(configString(rule, "subject_type", ""), group.SubjectType), group.SubjectKey, labels, number, text, boolValue, group.ObservedAt))
		if status != "" {
			samples[len(samples)-1].Status = status
		}
	}
	return samples
}

func transformGroupValues(group *transformGroup, inputs []transformInputConfig) map[string]float64 {
	values := map[string]float64{}
	aggregateByAlias := map[string]string{}
	for _, input := range inputs {
		aggregateByAlias[input.Alias] = input.Aggregate
	}
	for alias, samples := range group.Inputs {
		numbers := make([]float64, 0, len(samples))
		for _, input := range samples {
			if input.Sample.ValueNumber != nil {
				numbers = append(numbers, *input.Sample.ValueNumber)
				continue
			}
			if input.Sample.ValueBool != nil {
				if *input.Sample.ValueBool {
					numbers = append(numbers, 1)
				} else {
					numbers = append(numbers, 0)
				}
			}
		}
		if len(numbers) == 0 {
			continue
		}
		values[alias] = aggregateFloatValues(numbers, aggregateByAlias[alias])
	}
	return values
}

func aggregateFloatValues(values []float64, aggregate string) float64 {
	if len(values) == 0 {
		return 0
	}
	switch strings.TrimSpace(aggregate) {
	case "sum":
		var total float64
		for _, value := range values {
			total += value
		}
		return total
	case "avg", "mean":
		var total float64
		for _, value := range values {
			total += value
		}
		return total / float64(len(values))
	case "min":
		result := values[0]
		for _, value := range values[1:] {
			if value < result {
				result = value
			}
		}
		return result
	case "max":
		result := values[0]
		for _, value := range values[1:] {
			if value > result {
				result = value
			}
		}
		return result
	case "count":
		return float64(len(values))
	case "first":
		return values[len(values)-1]
	case "last", "":
		return values[0]
	default:
		return values[0]
	}
}

func mergeJSONBInto(target models.JSONB, source models.JSONB) {
	for key, value := range source {
		if _, exists := target[key]; exists {
			continue
		}
		target[key] = value
	}
}

func uintPointerValue(value *uint) uint {
	if value == nil {
		return 0
	}
	return *value
}

func maxInt(left int, right int) int {
	if left > right {
		return left
	}
	return right
}
