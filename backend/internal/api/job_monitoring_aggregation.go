package api

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type jobAggregationActionContext struct {
	group           *jobAggregation
	config          jobMetricConfig
	kind            string
	sample          PrometheusQueryResult
	value           float64
	deviceSnapshots map[string]map[string]deviceSnapshot
	action          JobMonitoringAggregationAction
}

type jobAggregationActionHandler func(jobAggregationActionContext)

type jobAggregationActionSpec struct {
	handler  jobAggregationActionHandler
	required []string
	optional []string
}

var jobAggregationActionRegistry = map[string]jobAggregationActionSpec{
	"set_field": {
		handler:  applyJobAggregationSetField,
		required: []string{"target", "target_variable"},
	},
	"set_field_if_zero": {
		handler:  applyJobAggregationSetFieldIfZero,
		required: []string{"target", "target_variable"},
	},
	"set_static_field": {
		handler:  applyJobAggregationSetStaticField,
		required: []string{"target", "value"},
		optional: []string{"target_variable"},
	},
	"set_bool_from_number": {
		handler:  applyJobAggregationSetBoolFromNumber,
		required: []string{"target", "operator", "value"},
		optional: []string{"target_variable"},
	},
	"set_time_field": {
		handler:  applyJobAggregationSetTimeField,
		required: []string{"target", "target_variable"},
	},
	"collect_from_label": {
		handler:  applyJobAggregationCollectFromLabel,
		required: []string{"target", "target_variable", "label"},
		optional: []string{"labels"},
	},
	"collect_variable_from_label": {
		handler:  applyJobAggregationCollectVariableFromLabel,
		required: []string{"target_variable", "label"},
		optional: []string{"labels"},
	},
	"collect_instance_hostname": {
		handler:  applyJobAggregationCollectInstanceHostname,
		required: []string{"target", "target_variable"},
	},
	"set_from_label": {
		handler:  applyJobAggregationSetFromLabel,
		required: []string{"target", "target_variable", "label"},
		optional: []string{"require_valid_state"},
	},
	"set_from_label_if_empty": {
		handler:  applyJobAggregationSetFromLabelIfEmpty,
		required: []string{"target", "target_variable", "label"},
		optional: []string{"require_valid_state"},
	},
	"set_from_label_candidates_if_empty": {
		handler:  applyJobAggregationSetFromLabelCandidatesIfEmpty,
		required: []string{"target", "target_variable", "labels"},
		optional: []string{"ignore_values", "require_valid_state"},
	},
	"collect_device_identity": {
		handler:  applyJobAggregationCollectDeviceIdentity,
		required: []string{"device_mapping", "target_variable"},
		optional: []string{"label", "labels"},
	},
	"add_source": {
		handler:  applyJobAggregationAddSource,
		required: []string{"target_variable", "value"},
	},
	"touch": {
		handler: applyJobAggregationTouch,
	},
	"update_observed_at": {
		handler:  applyJobAggregationUpdateObservedAt,
		required: []string{"target_variable"},
	},
}

func applyJobMetricSample(groups map[string]*jobAggregation, config jobMetricConfig, kind string, sample PrometheusQueryResult, deviceSnapshots map[string]map[string]deviceSnapshot, rule JobMonitoringAggregationRule) {
	identity, ok := jobMonitoringSampleIdentityDetails(config, kind, sample)
	if !ok || strings.TrimSpace(identity.DisplayJobID) == "" {
		return
	}
	jobID := identity.DisplayJobID
	group := groups[jobID]
	if group == nil && strings.TrimSpace(identity.InternalJobID) != "" {
		for existingID, candidate := range groups {
			if candidate == nil || candidate.identityInternalIDs == nil {
				continue
			}
			if _, matched := candidate.identityInternalIDs[identity.InternalJobID]; !matched {
				continue
			}
			group = candidate
			if strings.TrimSpace(identity.ArrayDisplayID) != "" && existingID != jobID {
				delete(groups, existingID)
				groups[jobID] = candidate
				candidate.item.JobID = jobID
			}
			break
		}
	}
	if group == nil {
		group = &jobAggregation{
			item: JobMonitoringItem{
				JobID: jobID,
			},
			variableValues:      models.JSONB{"job.id": jobID},
			metricStatus:        map[string]string{},
			sourceStateEvidence: map[string]map[string]time.Time{},
			resourceSampleTimes: map[string]time.Time{},
			variableSets:        map[string]map[string]struct{}{},
			users:               map[string]struct{}{},
			nodes:               map[string]struct{}{},
			roles:               map[string]struct{}{},
			programs:            map[string]struct{}{},
			sources:             map[string]struct{}{},
			gpuIdx:              map[string]struct{}{},
			gpus:                map[string]struct{}{},
			gpuProcs:            map[string]struct{}{},
			gpuUtil:             map[string]float64{},
			sets:                map[string]map[string]struct{}{},
		}
		groups[jobID] = group
	}
	recordJobMonitoringSampleIdentity(group, identity)
	recordJobMonitoringSourceState(group, config, kind, sample)
	if group.variableValues == nil {
		group.variableValues = models.JSONB{}
	}
	if strings.TrimSpace(identity.InternalJobID) != "" {
		group.variableValues["internal_job_id"] = identity.InternalJobID
		group.variableValues["job.internal_id"] = identity.InternalJobID
	}
	if strings.TrimSpace(identity.ArrayDisplayID) != "" {
		group.variableValues["array_display_id"] = identity.ArrayDisplayID
		group.variableValues["job.array_display_id"] = identity.ArrayDisplayID
	}
	if strings.TrimSpace(identity.ArrayJobID) != "" {
		group.variableValues["array_job_id"] = identity.ArrayJobID
		group.variableValues["job.array_job_id"] = identity.ArrayJobID
	}
	if strings.TrimSpace(identity.ArrayTaskID) != "" {
		group.variableValues["array_task_id"] = identity.ArrayTaskID
		group.variableValues["job.array_task_id"] = identity.ArrayTaskID
	}
	if metric := jobMonitoringResourceMetricKind(kind); metric != "" {
		if group.metricStatus == nil {
			group.metricStatus = map[string]string{}
		}
		group.metricStatus[metric] = jobMonitoringSampleQuality(sample)
		if observedAt := prometheusSampleTimestamp(sample); observedAt != nil && observedAt.After(group.resourceSampleTimes[metric]) {
			if group.resourceSampleTimes == nil {
				group.resourceSampleTimes = map[string]time.Time{}
			}
			group.resourceSampleTimes[metric] = *observedAt
		}
	}

	if len(rule.Actions) == 0 {
		return
	}
	for _, action := range rule.Actions {
		applyJobAggregationAction(group, config, kind, sample, prometheusSampleValue(sample), deviceSnapshots, action)
	}
}

func recordJobMonitoringSourceState(group *jobAggregation, config jobMetricConfig, kind string, sample PrometheusQueryResult) {
	if group == nil || (kind != "cluster_info" && kind != "cluster_state") {
		return
	}
	state := strings.ToUpper(strings.TrimSpace(sample.Metric["state"]))
	if !validJobState(config, state) {
		return
	}
	observedAt := prometheusSampleTimestamp(sample)
	if observedAt == nil || observedAt.IsZero() {
		return
	}
	if group.sourceStateEvidence == nil {
		group.sourceStateEvidence = map[string]map[string]time.Time{}
	}
	if group.sourceStateEvidence[kind] == nil {
		group.sourceStateEvidence[kind] = map[string]time.Time{}
	}
	if current, exists := group.sourceStateEvidence[kind][state]; !exists || observedAt.After(current) {
		group.sourceStateEvidence[kind][state] = *observedAt
	}
}

func jobMonitoringSourceStateEvidence(group *jobAggregation) map[string][]jobmonitoring.SourceStateObservation {
	if group == nil || len(group.sourceStateEvidence) == 0 {
		return nil
	}
	evidence := make(map[string][]jobmonitoring.SourceStateObservation, len(group.sourceStateEvidence))
	for kind, states := range group.sourceStateEvidence {
		values := make([]jobmonitoring.SourceStateObservation, 0, len(states))
		for state, observedAt := range states {
			values = append(values, jobmonitoring.SourceStateObservation{State: state, ObservedAt: observedAt})
		}
		sort.Slice(values, func(i, j int) bool { return values[i].State < values[j].State })
		evidence[kind] = values
	}
	return evidence
}

func copyJobMonitoringSampleTimes(values map[string]time.Time) map[string]time.Time {
	if len(values) == 0 {
		return nil
	}
	result := make(map[string]time.Time, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

func recordJobMonitoringSampleIdentity(group *jobAggregation, identity jobmonitoring.JobIdentity) {
	if group == nil {
		return
	}
	if group.identityInternalIDs == nil {
		group.identityInternalIDs = map[string]struct{}{}
	}
	if internal := strings.TrimSpace(identity.InternalJobID); internal != "" {
		group.identityInternalIDs[internal] = struct{}{}
	}
	// Different exporter paths may expose the same array task with its Slurm
	// internal job number on one series and its display id on another. Those
	// are aliases when the canonical array display id agrees; only a
	// conflicting canonical array identity is unsafe to merge.
	if display := strings.TrimSpace(identity.ArrayDisplayID); display != "" {
		if group.arrayDisplayID == "" {
			group.arrayDisplayID = display
		} else if group.arrayDisplayID != display {
			group.identityQuality = "identity_mismatch"
		}
	}
	// A partial array identity cannot safely be merged into a task. Keep the
	// row for diagnosis, but make its resource observation non-evaluable.
	if strings.TrimSpace(identity.ArrayDisplayID) == "" && (strings.TrimSpace(identity.ArrayJobID) == "") != (strings.TrimSpace(identity.ArrayTaskID) == "") {
		group.identityQuality = "identity_mismatch"
	}
	if len(group.identityInternalIDs) > 1 && group.arrayDisplayID == "" {
		group.identityQuality = "identity_mismatch"
	}
}

// jobMonitoringResourceMetricKind maps query kinds to the resource facts used
// by Job Health.  It is intentionally part of the generic monitoring
// aggregation layer, not the Job Health provider: other consumers of the
// current/archive model need the same missing-vs-zero provenance.
func jobMonitoringResourceMetricKind(kind string) string {
	switch strings.TrimSpace(kind) {
	case "cpu":
		return "cpu"
	case "memory_rss":
		return "memory_rss"
	case "memory_cgroup":
		return "memory_cgroup"
	case "processes":
		return "processes"
	default:
		return ""
	}
}

func jobMonitoringSampleQuality(sample PrometheusQueryResult) string {
	if len(sample.Value) < 2 {
		return "invalid"
	}
	value := prometheusSampleValue(sample)
	if !isFiniteFloat(value) {
		return "invalid"
	}
	if value == 0 {
		return "observed_zero"
	}
	return "observed"
}

func applyJobAggregationAction(group *jobAggregation, config jobMetricConfig, kind string, sample PrometheusQueryResult, value float64, deviceSnapshots map[string]map[string]deviceSnapshot, action JobMonitoringAggregationAction) {
	spec, ok := jobAggregationActionRegistry[strings.TrimSpace(action.Op)]
	if !ok {
		return
	}
	spec.handler(jobAggregationActionContext{
		group:           group,
		config:          config,
		kind:            kind,
		sample:          sample,
		value:           value,
		deviceSnapshots: deviceSnapshots,
		action:          action,
	})
}

func validateJobAggregationActionOp(op string) error {
	op = strings.TrimSpace(op)
	if op == "" {
		return fmt.Errorf("op is required")
	}
	if _, ok := jobAggregationActionRegistry[op]; !ok {
		return fmt.Errorf("unsupported op: %s", op)
	}
	return nil
}

func validateJobAggregationActionConfig(action map[string]any) error {
	op := strings.TrimSpace(configText(action, "op"))
	if err := validateJobAggregationActionOp(op); err != nil {
		return err
	}
	spec := jobAggregationActionRegistry[op]
	allowed := map[string]struct{}{"op": {}}
	for _, field := range spec.required {
		allowed[field] = struct{}{}
		if !jobAggregationActionFieldConfigured(action, field) {
			return fmt.Errorf("%s is required", field)
		}
	}
	for _, field := range spec.optional {
		allowed[field] = struct{}{}
	}
	for field := range action {
		if _, ok := allowed[field]; !ok {
			return fmt.Errorf("%s is not supported for op %s", field, op)
		}
	}
	if op == "set_bool_from_number" {
		if !jobAggregationNumberConditionOperatorSupported(configText(action, "operator")) {
			return fmt.Errorf("operator is unsupported: %s", configText(action, "operator"))
		}
	}
	return nil
}

func jobAggregationActionFieldConfigured(action map[string]any, field string) bool {
	switch field {
	case "labels":
		return len(configTextList(action, field)) > 0
	case "ignore_values":
		return len(configTextList(action, field)) > 0
	default:
		return strings.TrimSpace(configText(action, field)) != ""
	}
}

func jobAggregationNumberConditionOperatorSupported(operator string) bool {
	switch strings.TrimSpace(operator) {
	case ">", "gt", ">=", "gte", "<", "lt", "<=", "lte", "=", "==", "eq", "!=", "ne":
		return true
	default:
		return false
	}
}

func applyJobAggregationSetField(ctx jobAggregationActionContext) {
	setJobNumericField(&ctx.group.item, ctx.config, ctx.action.Target, ctx.value, false)
	setJobAggregationVariableNumber(ctx.group, ctx.action.TargetVariable, ctx.value, false)
}

func applyJobAggregationSetFieldIfZero(ctx jobAggregationActionContext) {
	setJobNumericField(&ctx.group.item, ctx.config, ctx.action.Target, ctx.value, true)
	setJobAggregationVariableNumber(ctx.group, ctx.action.TargetVariable, ctx.value, true)
}

func applyJobAggregationSetStaticField(ctx jobAggregationActionContext) {
	setJobStaticField(&ctx.group.item, ctx.config, ctx.action.Target, ctx.action.Value)
	setJobAggregationVariableString(ctx.group, ctx.action.TargetVariable, ctx.action.Value, false)
}

func applyJobAggregationSetBoolFromNumber(ctx jobAggregationActionContext) {
	matched, ok := jobAggregationNumberConditionMatched(ctx.value, ctx.action.Operator, ctx.action.Value)
	if !ok {
		return
	}
	setJobBoolField(&ctx.group.item, ctx.config, ctx.action.Target, matched)
	setJobAggregationVariableValue(ctx.group, ctx.action.TargetVariable, matched)
}

func applyJobAggregationSetTimeField(ctx jobAggregationActionContext) {
	setJobTimeField(&ctx.group.item, ctx.config, ctx.action.Target, ctx.value)
	setJobAggregationVariableTime(ctx.group, ctx.action.TargetVariable, ctx.value)
}

func applyJobAggregationCollectFromLabel(ctx jobAggregationActionContext) {
	labels := ctx.action.Labels
	if len(labels) == 0 {
		labels = []string{ctx.action.Label}
	}
	for _, label := range labels {
		resolved := resolveJobAggregationLabel(label, ctx.config)
		collectJobLabel(ctx.group, ctx.action.Target, resolved, ctx.sample)
		collectJobVariableLabel(ctx.group, ctx.action.TargetVariable, resolved, ctx.sample)
	}
}

func applyJobAggregationCollectVariableFromLabel(ctx jobAggregationActionContext) {
	labels := ctx.action.Labels
	if len(labels) == 0 {
		labels = []string{ctx.action.Label}
	}
	for _, label := range labels {
		resolved := resolveJobAggregationLabel(label, ctx.config)
		collectJobVariableLabel(ctx.group, ctx.action.TargetVariable, resolved, ctx.sample)
	}
}

func applyJobAggregationCollectInstanceHostname(ctx jobAggregationActionContext) {
	if node := hostnameFromInstance(ctx.sample.Metric["instance"]); node != "" {
		collectJobSet(ctx.group, ctx.action.Target, node)
		collectJobVariableSet(ctx.group, ctx.action.TargetVariable, node)
	}
}

func applyJobAggregationSetFromLabel(ctx jobAggregationActionContext) {
	if jobAggregationActionSampleUsable(ctx) {
		text := strings.TrimSpace(ctx.sample.Metric[resolveJobAggregationLabel(ctx.action.Label, ctx.config)])
		if jobAggregationShouldPreserveExistingState(ctx, text) {
			return
		}
		setJobStringField(&ctx.group.item, ctx.config, ctx.action.Target, text, false)
		setJobAggregationVariableString(ctx.group, ctx.action.TargetVariable, text, false)
	}
}

func jobAggregationShouldPreserveExistingState(ctx jobAggregationActionContext, nextState string) bool {
	if strings.TrimSpace(ctx.action.Target) != "state" && strings.TrimSpace(ctx.action.TargetVariable) != "job.state" {
		return false
	}
	if strings.TrimSpace(ctx.group.item.State) == "" || strings.TrimSpace(nextState) == "" {
		return false
	}
	switch strings.TrimSpace(ctx.kind) {
	case "cluster_info", "cluster_state":
		return false
	default:
		return true
	}
}

func applyJobAggregationSetFromLabelIfEmpty(ctx jobAggregationActionContext) {
	if jobAggregationActionSampleUsable(ctx) {
		text := strings.TrimSpace(ctx.sample.Metric[resolveJobAggregationLabel(ctx.action.Label, ctx.config)])
		setJobStringField(&ctx.group.item, ctx.config, ctx.action.Target, text, true)
		setJobAggregationVariableString(ctx.group, ctx.action.TargetVariable, text, true)
	}
}

func applyJobAggregationSetFromLabelCandidatesIfEmpty(ctx jobAggregationActionContext) {
	if !jobAggregationActionSampleUsable(ctx) {
		return
	}
	ignored := map[string]struct{}{}
	for _, value := range ctx.action.IgnoreValues {
		value = strings.TrimSpace(value)
		if value != "" {
			ignored[strings.ToLower(value)] = struct{}{}
		}
	}
	for _, label := range ctx.action.Labels {
		text := strings.TrimSpace(ctx.sample.Metric[resolveJobAggregationLabel(label, ctx.config)])
		if text == "" {
			continue
		}
		if _, ok := ignored[strings.ToLower(text)]; ok {
			continue
		}
		setJobStringField(&ctx.group.item, ctx.config, ctx.action.Target, text, true)
		setJobAggregationVariableString(ctx.group, ctx.action.TargetVariable, text, true)
		return
	}
}

func jobAggregationActionSampleUsable(ctx jobAggregationActionContext) bool {
	if !ctx.action.RequireValidState {
		return true
	}
	return validJobState(ctx.config, ctx.sample.Metric["state"])
}

func applyJobAggregationCollectDeviceIdentity(ctx jobAggregationActionContext) {
	mapping, ok := ctx.config.DeviceMappings[ctx.action.DeviceMapping]
	if !ok {
		return
	}
	hasDeviceIndex := false
	uuidLabel := defaultString(resolveJobAggregationLabel(ctx.action.Label, ctx.config), mapping.IdentityLabel)
	if uuid := strings.TrimSpace(ctx.sample.Metric[uuidLabel]); uuid != "" {
		ctx.group.gpus[uuid] = struct{}{}
		if device := ctx.deviceSnapshots[ctx.action.DeviceMapping][uuid]; strings.TrimSpace(device.index) != "" {
			index := strings.TrimSpace(device.index)
			ctx.group.gpuIdx[index] = struct{}{}
			hasDeviceIndex = true
			ctx.group.gpuUtil[uuid] = device.utilization
		}
	}
	if !hasDeviceIndex {
		labels := ctx.action.Labels
		if len(labels) == 0 {
			labels = mapping.FallbackIndexLabels
		}
		collectDeviceIndexesFromLabels(ctx.group.gpuIdx, ctx.sample, labels)
	}
}

func applyJobAggregationAddSource(ctx jobAggregationActionContext) {
	if value := strings.TrimSpace(ctx.action.Value); value != "" {
		ctx.group.sources[value] = struct{}{}
		collectJobVariableSet(ctx.group, ctx.action.TargetVariable, value)
	}
}

func applyJobAggregationTouch(ctx jobAggregationActionContext) {
	ctx.group.touched = true
}

func applyJobAggregationUpdateObservedAt(ctx jobAggregationActionContext) {
	if observedAt := prometheusSampleTimestamp(ctx.sample); observedAt != nil {
		if ctx.group.item.ObservedAt == nil || observedAt.After(*ctx.group.item.ObservedAt) {
			ctx.group.item.ObservedAt = observedAt
			setJobAggregationVariableValue(ctx.group, ctx.action.TargetVariable, observedAt)
		}
	}
}
