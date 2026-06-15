package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/models"
)

func transformGroupBy(rule models.JSONB) []string {
	raw, ok := rule["group_by"].([]any)
	if !ok || len(raw) == 0 {
		return []string{"cluster_id", "node_id", "subject_type", "subject_key"}
	}
	values := []string{}
	for _, item := range raw {
		if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
			values = append(values, value)
		}
	}
	if len(values) == 0 {
		return []string{"cluster_id", "node_id", "subject_type", "subject_key"}
	}
	return values
}

func buildTransformGroups(inputs []transformInputConfig, variables map[string]models.PlatformVariable, latest map[uint][]models.PlatformVariableSample, groupBy []string) map[string]*transformGroup {
	groups := map[string]*transformGroup{}
	for _, input := range inputs {
		variable, ok := variables[input.Key]
		if !ok {
			continue
		}
		for _, sample := range latest[variable.ID] {
			key := transformSampleGroupKey(sample, groupBy)
			group := groups[key]
			if group == nil {
				group = &transformGroup{
					ClusterID:   sample.ClusterID,
					NodeID:      sample.NodeID,
					SubjectType: sample.SubjectType,
					SubjectKey:  sample.SubjectKey,
					Labels:      ensureJSONB(sample.Labels),
					ObservedAt:  sample.ObservedAt,
					Inputs:      map[string][]transformInputSample{},
				}
				groups[key] = group
			}
			if sample.ObservedAt.After(group.ObservedAt) {
				group.ObservedAt = sample.ObservedAt
			}
			mergeJSONBInto(group.Labels, sample.Labels)
			group.Inputs[input.Alias] = append(group.Inputs[input.Alias], transformInputSample{Variable: variable, Sample: sample})
		}
	}
	for key, group := range groups {
		for _, input := range inputs {
			if input.Required {
				if len(group.Inputs[input.Alias]) == 0 {
					delete(groups, key)
					break
				}
			}
		}
	}
	return groups
}

func transformSampleGroupKey(sample models.PlatformVariableSample, groupBy []string) string {
	parts := make([]string, 0, len(groupBy))
	for _, key := range groupBy {
		switch {
		case key == "cluster_id":
			parts = append(parts, fmt.Sprintf("cluster_id=%d", uintPointerValue(sample.ClusterID)))
		case key == "node_id":
			parts = append(parts, fmt.Sprintf("node_id=%d", uintPointerValue(sample.NodeID)))
		case key == "subject_type":
			parts = append(parts, "subject_type="+sample.SubjectType)
		case key == "subject_key":
			parts = append(parts, "subject_key="+sample.SubjectKey)
		case strings.HasPrefix(key, "label."):
			label := strings.TrimPrefix(key, "label.")
			parts = append(parts, label+"="+strings.TrimSpace(fmt.Sprint(sample.Labels[label])))
		default:
			parts = append(parts, key+"=")
		}
	}
	return strings.Join(parts, "|")
}
