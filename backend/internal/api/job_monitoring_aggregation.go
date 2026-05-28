package api

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

func applyJobMetricSample(groups map[string]*jobAggregation, config jobMetricConfig, kind string, sample PrometheusQueryResult, gpuDevices map[string]gpuDeviceSnapshot, rule JobMonitoringAggregationRule) {
	jobID := jobMonitoringSampleIdentity(config, kind, sample)
	if jobID == "" {
		return
	}
	group := groups[jobID]
	if group == nil {
		group = &jobAggregation{
			item: JobMonitoringItem{
				JobID: jobID,
			},
			variableValues: models.JSONB{"job.id": jobID},
			variableSets:   map[string]map[string]struct{}{},
			users:          map[string]struct{}{},
			nodes:          map[string]struct{}{},
			roles:          map[string]struct{}{},
			programs:       map[string]struct{}{},
			sources:        map[string]struct{}{},
			gpuIdx:         map[string]struct{}{},
			gpus:           map[string]struct{}{},
			gpuProcs:       map[string]struct{}{},
			gpuUtil:        map[string]float64{},
			sets:           map[string]map[string]struct{}{},
		}
		groups[jobID] = group
	}

	if len(rule.Actions) == 0 {
		return
	}
	for _, action := range rule.Actions {
		applyJobAggregationAction(group, config, kind, sample, prometheusSampleValue(sample), gpuDevices, action)
	}
}

func applyJobAggregationAction(group *jobAggregation, config jobMetricConfig, kind string, sample PrometheusQueryResult, value float64, gpuDevices map[string]gpuDeviceSnapshot, action JobMonitoringAggregationAction) {
	switch strings.TrimSpace(action.Op) {
	case "set_field":
		setJobNumericField(&group.item, config, action.Target, value, false)
		setJobAggregationVariableNumber(group, action.TargetVariable, value, false)
	case "set_field_if_zero":
		setJobNumericField(&group.item, config, action.Target, value, true)
		setJobAggregationVariableNumber(group, action.TargetVariable, value, true)
	case "set_allocated_cpu":
		allocatedCPU := value
		setJobNumericField(&group.item, config, "allocated_cpu", allocatedCPU, false)
		setJobAggregationVariableNumber(group, action.TargetVariable, allocatedCPU, false)
		group.item.AllocationSource = action.Source
		group.item.AllocationAccuracy = defaultString(action.Accuracy, "job")
	case "set_allocated_memory":
		allocatedMemory := value
		setJobNumericField(&group.item, config, "allocated_memory", allocatedMemory, false)
		setJobAggregationVariableNumber(group, action.TargetVariable, allocatedMemory, false)
		group.item.MemoryLimitSet = allocatedMemory > 0
	case "set_time_field":
		setJobTimeField(&group.item, config, action.Target, value)
		setJobAggregationVariableTime(group, action.TargetVariable, value)
	case "collect_from_label":
		collectJobLabel(group, action.Target, resolveJobAggregationLabel(action.Label, config), sample)
		collectJobVariableLabel(group, action.TargetVariable, resolveJobAggregationLabel(action.Label, config), sample)
	case "collect_instance_hostname":
		if node := hostnameFromInstance(sample.Metric["instance"]); node != "" {
			collectJobSet(group, action.Target, node)
			collectJobVariableSet(group, action.TargetVariable, node)
		}
	case "set_from_label":
		if jobAggregationSchedulerLabelUsable(config, kind, action.Target, sample) {
			text := strings.TrimSpace(sample.Metric[resolveJobAggregationLabel(action.Label, config)])
			setJobStringField(&group.item, config, action.Target, text, false)
			setJobAggregationVariableString(group, action.TargetVariable, text, false)
		}
	case "set_from_label_if_empty":
		if jobAggregationSchedulerLabelUsable(config, kind, action.Target, sample) {
			text := strings.TrimSpace(sample.Metric[resolveJobAggregationLabel(action.Label, config)])
			setJobStringField(&group.item, config, action.Target, text, true)
			setJobAggregationVariableString(group, action.TargetVariable, text, true)
		}
	case "set_job_name_if_empty":
		if !jobAggregationSchedulerLabelUsable(config, kind, "job_name", sample) {
			return
		}
		jobName := strings.TrimSpace(sample.Metric["job_name"])
		if jobName == "" {
			jobName = strings.TrimSpace(sample.Metric["jobname"])
		}
		if !strings.EqualFold(jobName, "job_name") && jobName != "" && group.item.JobName == "" {
			group.item.JobName = jobName
			setJobAggregationVariableString(group, action.TargetVariable, jobName, true)
		}
	case "collect_gpu_device":
		hasDeviceIndex := false
		uuidLabel := defaultString(resolveJobAggregationLabel(action.Label, config), "uuid")
		if uuid := strings.TrimSpace(sample.Metric[uuidLabel]); uuid != "" {
			group.gpus[uuid] = struct{}{}
			if device := gpuDevices[uuid]; strings.TrimSpace(device.index) != "" {
				index := strings.TrimSpace(device.index)
				group.gpuIdx[index] = struct{}{}
				hasDeviceIndex = true
				group.gpuUtil[uuid] = device.utilization
			}
		}
		if !hasDeviceIndex {
			collectGPUIndexesFromLabels(group.gpuIdx, sample, action.Labels)
		}
	case "collect_gpu_indexes":
		collectGPUIndexesFromLabels(group.gpuIdx, sample, action.Labels)
	case "add_source":
		if value := strings.TrimSpace(action.Value); value != "" {
			group.sources[value] = struct{}{}
			collectJobVariableSet(group, action.TargetVariable, value)
		}
	case "touch":
		group.touched = true
	case "update_observed_at":
		if observedAt := prometheusSampleTimestamp(sample); observedAt != nil {
			if group.item.ObservedAt == nil || observedAt.After(*group.item.ObservedAt) {
				group.item.ObservedAt = observedAt
				setJobAggregationVariableValue(group, action.TargetVariable, observedAt)
			}
		}
	}
}

func setJobAggregationVariableNumber(group *jobAggregation, variableKey string, value float64, onlyIfZero bool) {
	if !isFiniteFloat(value) {
		return
	}
	if onlyIfZero {
		if current, ok := jobAggregationVariableNumber(group, variableKey); ok && current > 0 {
			return
		}
	}
	setJobAggregationVariableValue(group, variableKey, value)
}

func setJobAggregationVariableTime(group *jobAggregation, variableKey string, value float64) {
	if ts := unixSecondsTime(value); ts != nil {
		setJobAggregationVariableValue(group, variableKey, ts)
	}
}

func setJobAggregationVariableString(group *jobAggregation, variableKey string, value string, onlyIfEmpty bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	variableKey = strings.TrimSpace(variableKey)
	if onlyIfEmpty && variableKey != "" {
		if current, ok := group.variableValues[variableKey]; ok && strings.TrimSpace(fmt.Sprint(current)) != "" {
			return
		}
	}
	setJobAggregationVariableValue(group, variableKey, value)
}

func setJobAggregationVariableValue(group *jobAggregation, variableKey string, value any) {
	variableKey = strings.TrimSpace(variableKey)
	if variableKey == "" {
		return
	}
	if group.variableValues == nil {
		group.variableValues = models.JSONB{}
	}
	group.variableValues[variableKey] = value
}

func jobAggregationVariableNumber(group *jobAggregation, variableKey string) (float64, bool) {
	variableKey = strings.TrimSpace(variableKey)
	if variableKey == "" || group.variableValues == nil {
		return 0, false
	}
	switch value := group.variableValues[variableKey].(type) {
	case float64:
		return value, true
	case float32:
		return float64(value), true
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	default:
		return 0, false
	}
}

func jobAggregationSchedulerLabelUsable(config jobMetricConfig, kind string, target string, sample PrometheusQueryResult) bool {
	if kind != "cluster_info" && kind != "cluster_state" {
		return true
	}
	switch target {
	case "partition", "job_name", "state":
		return jobSchedulerInfoUsable(config, kind, sample)
	default:
		return true
	}
}

func setJobNumericField(item *JobMonitoringItem, config jobMetricConfig, target string, value float64, onlyIfZero bool) {
	field := jobMonitoringStorageField(config, target)
	structField := jobMonitoringItemField(item, field)
	if !structField.IsValid() || !structField.CanSet() {
		return
	}
	switch structField.Kind() {
	case reflect.Float64:
		if !onlyIfZero || structField.Float() <= 0 {
			structField.SetFloat(value)
		}
	case reflect.Pointer:
		if structField.Type().Elem().Kind() != reflect.Float64 {
			return
		}
		if onlyIfZero && !structField.IsNil() && structField.Elem().Float() > 0 {
			return
		}
		if pointer := finitePointer(value); pointer != nil {
			structField.Set(reflect.ValueOf(pointer))
		}
	}
}

func setJobTimeField(item *JobMonitoringItem, config jobMetricConfig, target string, value float64) {
	field := jobMonitoringStorageField(config, target)
	structField := jobMonitoringItemField(item, field)
	if !structField.IsValid() || !structField.CanSet() || structField.Kind() != reflect.Pointer || structField.Type() != reflect.TypeOf((*time.Time)(nil)) {
		return
	}
	if ts := unixSecondsTime(value); ts != nil {
		structField.Set(reflect.ValueOf(ts))
	}
}

func setJobStringField(item *JobMonitoringItem, config jobMetricConfig, target string, value string, onlyIfEmpty bool) {
	if value == "" {
		return
	}
	field := jobMonitoringStorageField(config, target)
	structField := jobMonitoringItemField(item, field)
	if !structField.IsValid() || !structField.CanSet() || structField.Kind() != reflect.String {
		return
	}
	if !onlyIfEmpty || strings.TrimSpace(structField.String()) == "" {
		structField.SetString(value)
	}
}

func collectJobLabel(group *jobAggregation, target string, label string, sample PrometheusQueryResult) {
	if label == "" {
		return
	}
	collectJobSet(group, target, strings.TrimSpace(sample.Metric[label]))
}

func collectJobVariableLabel(group *jobAggregation, variableKey string, label string, sample PrometheusQueryResult) {
	if label == "" {
		return
	}
	collectJobVariableSet(group, variableKey, strings.TrimSpace(sample.Metric[label]))
}

func collectJobSet(group *jobAggregation, target string, value string) {
	if value == "" {
		return
	}
	if group.sets == nil {
		group.sets = map[string]map[string]struct{}{}
	}
	if group.sets[target] == nil {
		group.sets[target] = map[string]struct{}{}
	}
	group.sets[target][value] = struct{}{}
	switch target {
	case "users":
		group.users[value] = struct{}{}
	case "nodes":
		group.nodes[value] = struct{}{}
	case "roles":
		group.roles[value] = struct{}{}
	case "programs":
		group.programs[value] = struct{}{}
	case "sources":
		group.sources[value] = struct{}{}
	case "gpu_uuids":
		group.gpus[value] = struct{}{}
	case "gpu_process_names":
		group.gpuProcs[value] = struct{}{}
	}
}

func collectJobVariableSet(group *jobAggregation, variableKey string, value string) {
	variableKey = strings.TrimSpace(variableKey)
	value = strings.TrimSpace(value)
	if variableKey == "" || value == "" {
		return
	}
	if group.variableSets == nil {
		group.variableSets = map[string]map[string]struct{}{}
	}
	if group.variableSets[variableKey] == nil {
		group.variableSets[variableKey] = map[string]struct{}{}
	}
	group.variableSets[variableKey][value] = struct{}{}
	setJobAggregationVariableValue(group, variableKey, sortedSet(group.variableSets[variableKey]))
}

func setJobAggregationFinalVariableValues(group *jobAggregation) {
	setJobAggregationVariableValue(group, "job.users", group.item.Users)
	setJobAggregationVariableValue(group, "job.nodes", group.item.Nodes)
	setJobAggregationVariableValue(group, "job.roles", group.item.Roles)
	setJobAggregationVariableValue(group, "job.programs", group.item.Programs)
	setJobAggregationVariableValue(group, "job.sources", group.item.Sources)
	setJobAggregationVariableValue(group, "job.gpu_process_names", group.item.GPUProcessNames)
	if len(group.item.GPUIndexes) > 0 {
		setJobAggregationVariableValue(group, "job.gpu_identity", group.item.GPUIndexes)
	} else {
		setJobAggregationVariableValue(group, "job.gpu_identity", group.item.GPUUUIDs)
	}
	if group.item.GPUUsagePercent != nil {
		setJobAggregationVariableValue(group, "job.gpu_usage_percent", *group.item.GPUUsagePercent)
	}
}

func mergeJobMonitoringValues(values models.JSONB, generated models.JSONB) models.JSONB {
	if values == nil {
		values = models.JSONB{}
	}
	for key, value := range generated {
		if strings.TrimSpace(key) == "" {
			continue
		}
		if _, exists := values[key]; exists {
			continue
		}
		values[key] = value
	}
	return values
}
