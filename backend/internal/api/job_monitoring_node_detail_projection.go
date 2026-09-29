package api

import (
	"fmt"
	"math"
	"strings"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

func fillJobNodeDetailCachedValues(store jobmonitoring.NodeDetailStore, clusterID uint, query JobMonitoringNodeDetailQuery, rows []JobNodeDetailRow, relation JobMonitoringNodeRelationConfig) bool {
	variableKey := strings.TrimSpace(query.CacheVariableKey)
	if variableKey == "" || jobNodeDetailQueryCacheMode(query) == "disabled" {
		return false
	}

	nodeIDs := make([]uint, 0, len(rows))
	subjectKeys := make([]string, 0, len(rows)*2)
	for _, row := range rows {
		if row.Node.ID > 0 {
			nodeIDs = append(nodeIDs, row.Node.ID)
		}
		if row.Node.Hostname != "" {
			subjectKeys = append(subjectKeys, row.Node.Hostname)
		}
		if row.Name != "" {
			subjectKeys = append(subjectKeys, row.Name)
		}
	}
	subjectKeys = uniqueJobNodeStrings(subjectKeys)

	maxAge := time.Duration(0)
	if query.CacheMaxAgeSeconds > 0 {
		maxAge = time.Duration(query.CacheMaxAgeSeconds) * time.Second
	}
	samples, err := store.FindNodeVariableSamples(jobmonitoring.NodeVariableSampleQuery{
		ClusterID:   clusterID,
		VariableKey: variableKey,
		NodeIDs:     nodeIDs,
		SubjectKeys: subjectKeys,
		MaxAge:      maxAge,
		Limit:       len(rows) * 8,
	})
	if err != nil || len(samples) == 0 {
		return false
	}
	return applyJobNodeDetailCachedSamples(query, rows, relation, samples)
}

func applyJobNodeDetailCachedSamples(query JobMonitoringNodeDetailQuery, rows []JobNodeDetailRow, relation JobMonitoringNodeRelationConfig, samples []models.PlatformVariableSample) bool {
	rowIndex := jobNodeDetailRowIndex(rows, relation)
	filled := false
	for _, sample := range samples {
		if platformVariableSampleLooksLikeMetricError(sample) {
			continue
		}
		row, ok := findJobNodeDetailSampleRow(sample, rows, relation, rowIndex)
		if !ok {
			continue
		}
		if _, exists := rows[row].Values[query.Key]; exists {
			continue
		}
		value := JobNodeDetailValue{Status: defaultString(sample.Status, "normal"), Text: sample.ValueString, ObservedAt: &sample.ObservedAt}
		if sample.ValueNumber != nil {
			number := normalizeMetricValue(query.Unit, *sample.ValueNumber)
			value.Value = &number
		}
		if sample.ValueBool != nil {
			value.Text = fmt.Sprint(*sample.ValueBool)
		}
		rows[row].Values[query.Key] = value
		filled = true
	}
	return filled && rowsHaveJobNodeDetailValue(rows, query.Key)
}

func platformVariableSampleLooksLikeMetricError(sample models.PlatformVariableSample) bool {
	if strings.EqualFold(strings.TrimSpace(sample.Status), "error") {
		return true
	}
	message := strings.TrimSpace(fmt.Sprint(sample.Labels["message"]))
	if message == "" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(sample.ValueString), "error") {
		return true
	}
	return safeMetricErrorMessage(message) == "数据源连接失败"
}

func findJobNodeDetailSampleRow(sample models.PlatformVariableSample, rows []JobNodeDetailRow, relation JobMonitoringNodeRelationConfig, index map[string]int) (int, bool) {
	if sample.NodeID != nil {
		for rowIndex, row := range rows {
			if row.Node.ID == *sample.NodeID {
				return rowIndex, true
			}
		}
	}
	if strings.TrimSpace(sample.SubjectKey) != "" {
		return findJobNodeDetailRow(sample.SubjectKey, relation, index)
	}
	return 0, false
}

func rowsHaveJobNodeDetailValue(rows []JobNodeDetailRow, key string) bool {
	if len(rows) == 0 {
		return false
	}
	for _, row := range rows {
		if _, ok := row.Values[key]; !ok {
			return false
		}
	}
	return true
}

func fillJobNodeDetailArchiveFallback(store jobmonitoring.NodeDetailStore, clusterID uint, jobID string, rows []JobNodeDetailRow, relation JobMonitoringNodeRelationConfig, observedAt *time.Time) {
	if clusterID == 0 || strings.TrimSpace(jobID) == "" || len(rows) == 0 {
		return
	}
	limit := len(rows) * 20
	if limit < 20 {
		limit = 20
	}
	samples, err := store.FindJobNodeHistorySamples(jobmonitoring.JobNodeHistorySampleQuery{
		ClusterID: clusterID,
		JobID:     jobID,
		NotAfter:  observedAt,
		Limit:     limit,
	})
	if err != nil || len(samples) == 0 {
		return
	}
	applyJobNodeDetailHistorySamples(rows, relation, samples)
}

func applyJobNodeDetailHistorySamples(rows []JobNodeDetailRow, relation JobMonitoringNodeRelationConfig, samples []models.JobNodeHistorySample) {
	rowIndex := jobNodeDetailRowIndex(rows, relation)
	seen := map[int]bool{}
	for _, sample := range samples {
		row, ok := findJobNodeDetailRow(sample.Node, relation, rowIndex)
		if !ok || seen[row] {
			continue
		}
		observedAt := sample.ObservedAt
		fillJobNodeDetailNumberFallback(rows[row].Values, "job_node_cpu_cores", sample.CPU, &observedAt)
		fillJobNodeDetailNumberPtrFallback(rows[row].Values, "job_node_cpus_allocated", sample.AllocatedCPU, &observedAt)
		fillJobNodeDetailNumberPtrFallback(rows[row].Values, "job_node_memory_allocated", sample.AllocatedMemory, &observedAt)
		if strings.TrimSpace(sample.GRES) != "" && jobNodeDetailValueNeedsFallback(rows[row].Values["job_node_gres"]) {
			rows[row].Values["job_node_gres"] = JobNodeDetailValue{Text: sample.GRES, Status: "normal", ObservedAt: &observedAt}
		}
		seen[row] = true
	}
}

func fillJobNodeDetailNumberPtrFallback(values map[string]JobNodeDetailValue, key string, value *float64, observedAt *time.Time) {
	if value != nil {
		fillJobNodeDetailNumberFallback(values, key, *value, observedAt)
	}
}

func fillJobNodeDetailNumberFallback(values map[string]JobNodeDetailValue, key string, value float64, observedAt *time.Time) {
	if jobNodeDetailValueNeedsFallback(values[key]) {
		number := value
		values[key] = JobNodeDetailValue{Value: &number, Status: "normal", ObservedAt: observedAt}
	}
}

func jobNodeDetailValueNeedsFallback(value JobNodeDetailValue) bool {
	return value.Value == nil && strings.TrimSpace(value.Text) == ""
}

func applyJobNodeDetailDerivedFields(config jobMetricConfig, rows []JobNodeDetailRow) {
	for rowIndex := range rows {
		values := map[string]float64{"node_count": float64(len(rows))}
		for key, item := range rows[rowIndex].Values {
			if item.Value != nil {
				values[key] = *item.Value
			}
		}
		for _, field := range config.View.NodeDetail.DerivedFields {
			if strings.TrimSpace(field.Expression) == "" {
				continue
			}
			value, err := evalNumericExpression(field.Expression, values)
			if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
				continue
			}
			rows[rowIndex].Values[field.Key] = JobNodeDetailValue{Value: &value, Status: "normal"}
			values[field.Key] = value
		}
	}
}
