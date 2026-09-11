package api

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

// samplesForVariableRule selects the authoritative current set for the
// variable's subject. Job alerts must be evaluated against every running job;
// the retained latest-value projection is deliberately not a membership list
// because it keeps the last value of finished jobs for several days.
func samplesForVariableRule(rule models.AlertRule, now time.Time) ([]models.PlatformVariableSample, error) {
	if rule.Variable != nil && rule.Variable.ScopeType == "job" && configString(rule.Variable.Config, "runtime_type", "") == "job_monitoring" {
		return currentJobSamplesForVariableRule(rule, now)
	}
	return latestSamplesForVariableRule(rule, now)
}

func currentJobSamplesForVariableRule(rule models.AlertRule, now time.Time) ([]models.PlatformVariableSample, error) {
	var taskState models.ScheduledTaskState
	if err := database.DB.Where("key = ?", "job_monitoring_archive").First(&taskState).Error; err != nil {
		return nil, fmt.Errorf("job monitoring archive state unavailable: %w", err)
	}
	if taskState.LastFinishedAt == nil || now.Sub(*taskState.LastFinishedAt) > jobMonitoringCurrentFreshness || (taskState.Status != "success" && taskState.Status != "running") {
		return nil, fmt.Errorf("job monitoring archive is not fresh: status=%s last_finished_at=%v", taskState.Status, taskState.LastFinishedAt)
	}

	query := database.DB.Model(&models.JobCurrent{}).
		Preload("Cluster").
		Where("active = ? AND terminal = ? AND upper(state) = ?", true, false, "RUNNING")
	switch rule.ScopeType {
	case "cluster":
		if rule.ClusterID != nil {
			query = query.Where("cluster_id = ?", *rule.ClusterID)
		}
	case "node":
		return nil, fmt.Errorf("job monitoring variable rule %s cannot use node scope", rule.Key)
	}
	var jobs []models.JobCurrent
	if err := query.Order("cluster_id ASC, job_id ASC").Find(&jobs).Error; err != nil {
		return nil, err
	}

	cutoff := now.Add(-jobMonitoringCurrentFreshness)
	for _, job := range jobs {
		if job.LastSeenAt.IsZero() || job.LastSeenAt.Before(cutoff) {
			return nil, fmt.Errorf("job monitoring current set contains stale running job: cluster_id=%d job_id=%s last_seen_at=%s", job.ClusterID, job.JobID, job.LastSeenAt.Format(time.RFC3339))
		}
	}

	result := make([]models.PlatformVariableSample, 0, len(jobs))
	for _, job := range jobs {
		sample, err := platformVariableSampleFromJobCurrent(rule, job)
		if err != nil {
			return nil, err
		}
		result = append(result, sample)
	}
	return result, nil
}

func platformVariableSampleFromJobCurrent(rule models.AlertRule, job models.JobCurrent) (models.PlatformVariableSample, error) {
	if rule.Variable == nil || rule.VariableID == nil {
		return models.PlatformVariableSample{}, fmt.Errorf("job monitoring variable rule %s has no variable", rule.Key)
	}
	labels := mergeJSONB(models.JSONB{}, ensureJSONB(job.Labels))
	labels["job_id"] = job.JobID
	labels["user"] = job.User
	labels["job_name"] = job.JobName
	labels["partition"] = job.Partition
	labels["state"] = job.State
	clusterID := job.ClusterID
	sample := models.PlatformVariableSample{
		VariableID:  *rule.VariableID,
		Variable:    *rule.Variable,
		ClusterID:   &clusterID,
		Cluster:     &job.Cluster,
		SubjectType: "job",
		SubjectKey:  job.JobID,
		Labels:      labels,
		Status:      "normal",
		ObservedAt:  job.LastObservedAt,
	}

	switch rule.Variable.Key {
	case "job.health":
		sample.ValueString = job.Health
	case "job.cpu_usage_percent":
		if job.AllocatedCPU != nil && *job.AllocatedCPU > 0 {
			value := job.CPU / *job.AllocatedCPU * 100
			sample.ValueNumber = &value
		}
	default:
		return models.PlatformVariableSample{}, fmt.Errorf("job monitoring variable rule %s uses unsupported current field %s", rule.Key, rule.Variable.Key)
	}
	return sample, nil
}

func latestSamplesForVariableRule(rule models.AlertRule, now time.Time) ([]models.PlatformVariableSample, error) {
	if rule.VariableID == nil {
		return []models.PlatformVariableSample{}, nil
	}
	refreshSeconds := 60
	if rule.Variable != nil && rule.Variable.RefreshSeconds > 0 {
		refreshSeconds = rule.Variable.RefreshSeconds
	}
	freshnessSeconds := refreshSeconds * 3
	if freshnessSeconds < 300 {
		freshnessSeconds = 300
	}
	cutoff := now.Add(-time.Duration(freshnessSeconds) * time.Second)
	query := database.DB.Model(&models.PlatformVariableLatestSample{}).
		Preload("Cluster").Preload("Node").
		Where("variable_id = ?", *rule.VariableID).
		Where("observed_at >= ?", cutoff).
		Where("expires_at IS NULL OR expires_at > ?", now)
	switch rule.ScopeType {
	case "cluster":
		if rule.ClusterID != nil {
			query = query.Where("cluster_id = ?", *rule.ClusterID)
		}
	case "node":
		if rule.NodeID != nil {
			query = query.Where("node_id = ?", *rule.NodeID)
		}
	}
	var latestRows []models.PlatformVariableLatestSample
	if err := query.Order("observed_at DESC, id DESC").Find(&latestRows).Error; err != nil {
		return nil, err
	}
	if len(latestRows) == 0 {
		return nil, fmt.Errorf("variable alert source %s has no samples newer than %s", rule.Variable.Key, cutoff.Format(time.RFC3339))
	}
	result := platformVariableLatestSamplesToSamples(latestRows)
	sort.Slice(result, func(i, j int) bool {
		return result[i].ObservedAt.After(result[j].ObservedAt)
	})
	return result, nil
}

func sampleMatchesAlertRuleScope(sample models.PlatformVariableSample, rule models.AlertRule) bool {
	switch rule.ScopeType {
	case "global":
		return true
	case "cluster":
		return rule.ClusterID != nil && sample.ClusterID != nil && *rule.ClusterID == *sample.ClusterID
	case "node":
		return rule.NodeID != nil && sample.NodeID != nil && *rule.NodeID == *sample.NodeID
	case "label":
		for key, expected := range rule.Selector {
			if fmt.Sprint(sample.Labels[key]) != fmt.Sprint(expected) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func variableAlertRuleMatched(rule models.AlertRule, variable models.PlatformVariable, sample models.PlatformVariableSample) (bool, float64, string) {
	switch variable.ValueType {
	case "number":
		if sample.ValueNumber == nil {
			return false, 0, ""
		}
		value := normalizeMetricValue(rule.Unit, *sample.ValueNumber)
		return monitoringRuleMatched(value, rule.Operator, rule.Threshold), value, fmt.Sprintf("%.4f", value)
	case "bool":
		value := ""
		if sample.ValueBool != nil {
			value = fmt.Sprint(*sample.ValueBool)
		}
		return stringRuleMatched(value, rule.Operator, rule.ValueString), 0, value
	default:
		value := sample.ValueString
		if value == "" {
			value = sample.Status
		}
		return stringRuleMatched(value, rule.Operator, rule.ValueString), 0, value
	}
}

func stringRuleMatched(value string, operator string, expected string) bool {
	switch defaultString(operator, "==") {
	case "==", "=":
		return value == expected
	case "!=":
		return value != expected
	case "contains":
		return strings.Contains(value, expected)
	case "!contains":
		return !strings.Contains(value, expected)
	case "regex":
		matched, err := regexp.MatchString(expected, value)
		return err == nil && matched
	case "!regex":
		matched, err := regexp.MatchString(expected, value)
		return err == nil && !matched
	default:
		return value == expected
	}
}

func variableAlertFingerprint(rule models.AlertRule, sample models.PlatformVariableSample) string {
	clusterID := uint(0)
	if sample.ClusterID != nil {
		clusterID = *sample.ClusterID
	} else if rule.ClusterID != nil {
		clusterID = *rule.ClusterID
	}
	return fmt.Sprintf("%d:%d:%s:%s:%s", rule.ID, clusterID, sample.SubjectType, sample.SubjectKey, rule.Key)
}

func platformVariableSampleIdentity(sample models.PlatformVariableSample) string {
	clusterID := ""
	nodeID := ""
	if sample.ClusterID != nil {
		clusterID = fmt.Sprint(*sample.ClusterID)
	}
	if sample.NodeID != nil {
		nodeID = fmt.Sprint(*sample.NodeID)
	}
	return fmt.Sprintf("%d:%s:%s:%s:%s", sample.VariableID, clusterID, nodeID, sample.SubjectType, sample.SubjectKey)
}

func variableAlertHostname(sample models.PlatformVariableSample) string {
	if sample.Node != nil && sample.Node.Hostname != "" {
		return sample.Node.Hostname
	}
	if value, ok := sample.Labels["hostname"]; ok {
		return fmt.Sprint(value)
	}
	if value, ok := sample.Labels["node"]; ok {
		return fmt.Sprint(value)
	}
	return sample.SubjectKey
}

func variableAlertEventMessage(rule models.AlertRule, variable models.PlatformVariable, sample models.PlatformVariableSample, textValue string) string {
	target := sample.SubjectKey
	if target == "" {
		target = variableAlertHostname(sample)
	}
	if variable.ValueType == "number" {
		return fmt.Sprintf("%s %s %.2f%s，%s 当前 %s%s", rule.Name, rule.Operator, rule.Threshold, rule.Unit, target, textValue, rule.Unit)
	}
	return fmt.Sprintf("%s %s %s，%s 当前 %s", rule.Name, rule.Operator, rule.ValueString, target, textValue)
}
