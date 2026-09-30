package builtin

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

const (
	jobHealthIdleRuleKey       = "job-health-idle-window-ratio"
	jobHealthOverloadedRuleKey = "job-health-overloaded-sustained"
)

// Capabilities describes facts and derived window evidence exposed by the Job
// Health provider. It does not expose a provider-specific form or hide the
// idle decision inside a boolean metric.
func (provider *JobHealthProvider) Capabilities() extensions.CapabilityCatalog {
	return extensions.CapabilityCatalog{
		ContractVersion: extensions.ContractVersion,
		ProviderKey:     JobHealthExtensionKey,
		Version:         "1.0.0",
		Objects:         []extensions.ObjectDescriptor{jobHealthObjectDescriptor()},
		Metrics: []extensions.MetricDescriptor{
			jobHealthNumberMetric("job_cpu_usage_cores", "作业 CPU 使用量", "cores", "gauge"),
			jobHealthNumberMetric("job_memory_usage_bytes", "作业内存使用量", "bytes", "gauge"),
			jobHealthNumberMetric("job_process_count", "作业进程数", "processes", "gauge"),
			jobHealthNumberMetric("job_elapsed_seconds", "作业已运行时间", "seconds", "gauge"),
			jobHealthNumberMetric("job_idle_ratio", "窗口期低利用占比", "ratio", "derived"),
			jobHealthNumberMetric("job_idle_window_sample_count", "闲置窗口采样数", "samples", "derived"),
			jobHealthNumberMetric("job_idle_window_coverage_seconds", "闲置窗口覆盖时长", "seconds", "derived"),
			jobHealthNumberMetric("job_overloaded_duration_seconds", "持续超额时长", "seconds", "derived"),
			{Key: "job_health_status", DisplayName: "作业健康状态", ObjectType: slurmJobObject, ValueType: extensions.MetricValueString, SemanticType: "state", Operators: []string{"==", "!="}, Dimensions: jobHealthDimensions(), Filterable: true, Groupable: true},
			{Key: "job_running", DisplayName: "作业处于可评估运行状态", ObjectType: slurmJobObject, ValueType: extensions.MetricValueBoolean, SemanticType: "state", Operators: []string{"==", "!="}, Dimensions: jobHealthDimensions(), Filterable: true, Groupable: true},
		},
	}
}

func jobHealthObjectDescriptor() extensions.ObjectDescriptor {
	return extensions.ObjectDescriptor{
		Key: slurmJobObject, DisplayName: "Slurm 作业",
		IdentityFields:  []string{"cluster_id", "job_id"},
		DimensionFields: jobHealthDimensions(),
		DisplayFields:   []string{"cluster_code", "job_id", "user", "job_name", "partition"},
	}
}

func jobHealthDimensions() []string {
	return []string{"cluster_id", "cluster_code", "job_id", "display_job_id", "internal_job_id", "user", "job_name", "partition", "state"}
}

func jobHealthNumberMetric(key, name, unit, semantic string) extensions.MetricDescriptor {
	return extensions.MetricDescriptor{
		Key: key, DisplayName: name, ObjectType: slurmJobObject, ValueType: extensions.MetricValueNumber,
		Unit: unit, SemanticType: semantic, Operators: append([]string(nil), observationComparisonOperators...),
		Aggregations: []string{"max", "min", "avg"}, Dimensions: jobHealthDimensions(), Filterable: true, Groupable: true,
	}
}

func (provider *JobHealthProvider) Observe(ctx context.Context, request extensions.ObservationRequest) (extensions.ObservationResult, error) {
	if provider == nil {
		return extensions.ObservationResult{}, fmt.Errorf("job health provider is required")
	}
	if err := request.Validate(); err != nil {
		return extensions.ObservationResult{}, err
	}
	source, ok := request.Runtime.JobHealthObservations.(extensions.JobHealthObservationSource)
	if !ok || source == nil {
		return extensions.ObservationResult{}, fmt.Errorf("job health observation source capability is required")
	}
	queryConfig := jsonObject(request.Config["query"])
	policy := jsonObject(request.Config["policy"])
	queryResult, err := source.ObserveJobs(ctx, extensions.JobHealthObservationQuery{
		ClusterCodes:       stringList(jsonObject(request.Config["source"])["cluster_codes"]),
		Now:                request.Now,
		EvaluationID:       request.Snapshot.ID,
		SnapshotCutoff:     request.Snapshot.SnapshotCutoff,
		CurrentStateCutoff: request.Snapshot.CurrentStateCutoff,
		MaxAge:             durationSeconds(policy["max_data_age_seconds"], 5*time.Minute),
		IdleWindow:         durationSeconds(queryConfig["idle_window_seconds"], 6*time.Hour),
		IdleMinSamples:     intValue(queryConfig["idle_min_samples"], 60),
		IdleCoverageRatio:  floatValue(queryConfig["idle_min_coverage_ratio"], 0.8),
		OverloadedDuration: durationSeconds(queryConfig["overloaded_duration_seconds"], 30*time.Minute),
	})
	if err != nil {
		return extensions.ObservationResult{}, err
	}
	result := extensions.ObservationResult{Stats: ensureJSONB(queryResult.Stats), Quality: queryResult.Quality}
	for _, record := range queryResult.Records {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		identity, identityErr := jobHealthObservationIdentity(record)
		if identityErr != nil {
			result.Quality = append(result.Quality, extensions.DataQuality{Status: extensions.DataQualityPartial, Code: "job_health_identity_invalid", Scope: models.JSONB{"cluster_id": record.Job.ClusterID}})
			continue
		}
		dimensions := jobHealthObservationDimensions(record)
		appendJobHealthObservation(&result, identity, dimensions, "job_cpu_usage_cores", record.CPUUsageCores, record.ResourceQuality, record.SourceTimestamp, request.Now)
		appendJobHealthObservation(&result, identity, dimensions, "job_memory_usage_bytes", record.MemoryBytes, record.ResourceQuality, record.SourceTimestamp, request.Now)
		appendJobHealthObservation(&result, identity, dimensions, "job_process_count", record.ProcessCount, record.ResourceQuality, record.SourceTimestamp, request.Now)
		elapsed := 0.0
		if record.Job.ElapsedSeconds != nil {
			elapsed = *record.Job.ElapsedSeconds
		}
		appendJobHealthObservation(&result, identity, dimensions, "job_elapsed_seconds", elapsed, record.StateQuality, record.SourceTimestamp, request.Now)
		running := strings.EqualFold(record.JobState, "RUNNING") || strings.EqualFold(record.JobState, "COMPLETING")
		appendJobHealthObservation(&result, identity, dimensions, "job_running", running, record.StateQuality, record.SourceTimestamp, request.Now)
		appendJobHealthObservation(&result, identity, dimensions, "job_health_status", record.HealthStatus, record.HealthQuality, record.SourceTimestamp, request.Now)
		if record.OverloadedDurationSec != nil {
			appendJobHealthObservation(&result, identity, dimensions, "job_overloaded_duration_seconds", *record.OverloadedDurationSec, record.HealthQuality, record.SourceTimestamp, request.Now)
		}
		if record.IdleRatio != nil {
			idleTimestamp := record.IdleLastObservedAt
			if idleTimestamp.IsZero() {
				idleTimestamp = record.SourceTimestamp
			}
			appendJobHealthObservation(&result, identity, dimensions, "job_idle_ratio", *record.IdleRatio, record.IdleQuality, idleTimestamp, request.Now)
			appendJobHealthObservation(&result, identity, dimensions, "job_idle_window_sample_count", float64(record.IdleSampleCount), record.IdleQuality, idleTimestamp, request.Now)
			appendJobHealthObservation(&result, identity, dimensions, "job_idle_window_coverage_seconds", record.IdleCoverageSeconds, record.IdleQuality, idleTimestamp, request.Now)
		}
	}
	result.Stats["observations"] = len(result.Observations)
	return result, nil
}

func appendJobHealthObservation(result *extensions.ObservationResult, identity extensions.ObjectIdentity, dimensions models.JSONB, metric string, value any, quality extensions.DataQuality, sourceTimestamp, observedAt time.Time) {
	if quality.Status == "" {
		quality.Status = extensions.DataQualityPartial
	}
	observation, err := extensions.NewObservation(slurmJobObject, identity, metric, value, dimensions, sourceTimestamp, observedAt, quality)
	if err == nil {
		result.Observations = append(result.Observations, observation)
	}
}

func jobHealthObservationIdentity(record extensions.JobHealthObservationRecord) (extensions.ObjectIdentity, error) {
	return extensions.NewObjectIdentity(jobHealthObjectDescriptor(), models.JSONB{
		"cluster_id": record.Job.ClusterID, "cluster_code": record.ClusterCode,
		"job_id": record.DisplayJobID, "display_job_id": record.DisplayJobID,
		"internal_job_id": record.InternalJobID, "user": record.Job.User,
		"job_name": record.Job.JobName, "partition": record.Job.Partition, "state": record.JobState,
	})
}

func jobHealthObservationDimensions(record extensions.JobHealthObservationRecord) models.JSONB {
	return models.JSONB{
		"cluster_id": record.Job.ClusterID, "cluster_code": record.ClusterCode,
		"job_id": record.DisplayJobID, "display_job_id": record.DisplayJobID,
		"internal_job_id": record.InternalJobID, "user": record.Job.User,
		"job_name": record.Job.JobName, "partition": record.Job.Partition, "state": record.JobState,
	}
}

func (provider *JobHealthProvider) BuildRuleDefinition(config models.JSONB) (extensions.RuleDefinition, error) {
	rules, err := provider.BuildRuleDefinitions(config)
	if err != nil {
		return extensions.RuleDefinition{}, err
	}
	if len(rules) == 0 {
		return extensions.RuleDefinition{}, fmt.Errorf("job health has no rule definitions")
	}
	return rules[0], nil
}

func (provider *JobHealthProvider) BuildRuleDefinitions(config models.JSONB) ([]extensions.RuleDefinition, error) {
	query := jsonObject(config["query"])
	keys := stringList(query["rule_keys"])
	if len(keys) == 0 {
		keys = []string{jobHealthIdleRuleKey, jobHealthOverloadedRuleKey}
	}
	policy := jsonObject(config["policy"])
	cooldown := int(durationSeconds(policy["cooldown_seconds"], 7*24*time.Hour) / time.Second)
	windowSeconds := int(durationSeconds(query["idle_window_seconds"], 6*time.Hour) / time.Second)
	minSamples := intValue(query["idle_min_samples"], 60)
	coverage := floatValue(query["idle_min_coverage_ratio"], 0.8)
	if coverage > 1 {
		coverage /= 100
	}
	idleThreshold := floatValue(query["idle_ratio_threshold"], 0.6)
	if idleThreshold > 1 {
		idleThreshold /= 100
	}
	minElapsed := int(durationSeconds(query["idle_min_elapsed_seconds"], 6*time.Hour) / time.Second)
	overloadedSeconds := int(durationSeconds(query["overloaded_duration_seconds"], 30*time.Minute) / time.Second)
	result := make([]extensions.RuleDefinition, 0, 2)
	for _, key := range keys {
		switch strings.TrimSpace(key) {
		case jobHealthIdleRuleKey:
			result = append(result, extensions.RuleDefinition{
				ContractVersion: extensions.ContractVersion, Key: jobHealthIdleRuleKey, Name: "作业窗口期疑似闲置", ExtensionKey: JobHealthExtensionKey, ObjectType: slurmJobObject, Enabled: true,
				Conditions: []extensions.RuleCondition{{MetricKey: "job_running", Operator: "==", Value: true}, {MetricKey: "job_elapsed_seconds", Operator: ">=", Value: minElapsed}, {MetricKey: "job_idle_ratio", Operator: ">=", Value: idleThreshold}, {MetricKey: "job_idle_window_sample_count", Operator: ">=", Value: minSamples}, {MetricKey: "job_idle_window_coverage_seconds", Operator: ">=", Value: float64(windowSeconds) * coverage}},
				// These values are derived from a historical window. Their source
				// timestamp is the last archived sample, which can sit on the
				// five-minute scrape boundary while the window still has the
				// required coverage. Current-job freshness is enforced by the
				// Observation quality layer; one 300s max-age for every derived
				// metric would diverge from the legacy window rule.
				Recovery: &extensions.RuleCondition{MetricKey: "job_idle_ratio", Operator: "<", Value: idleThreshold}, CooldownSeconds: cooldown, DedupBy: []string{"cluster_id", "job_id"}, MaxAgeSeconds: 0,
			})
		case jobHealthOverloadedRuleKey:
			result = append(result, extensions.RuleDefinition{
				ContractVersion: extensions.ContractVersion, Key: jobHealthOverloadedRuleKey, Name: "作业持续疑似超额", ExtensionKey: JobHealthExtensionKey, ObjectType: slurmJobObject, Enabled: true,
				Conditions: []extensions.RuleCondition{{MetricKey: "job_running", Operator: "==", Value: true}, {MetricKey: "job_health_status", Operator: "==", Value: "overloaded"}, {MetricKey: "job_overloaded_duration_seconds", Operator: ">=", Value: overloadedSeconds}},
				Recovery:   &extensions.RuleCondition{MetricKey: "job_health_status", Operator: "!=", Value: "overloaded"}, CooldownSeconds: cooldown, DedupBy: []string{"cluster_id", "job_id"}, MaxAgeSeconds: 0,
			})
		}
	}
	return result, nil
}

func intValue(raw any, fallback int) int {
	value := floatValue(raw, float64(fallback))
	if value <= 0 {
		return fallback
	}
	return int(value)
}

func floatValue(raw any, fallback float64) float64 {
	switch value := raw.(type) {
	case float64:
		return value
	case float32:
		return float64(value)
	case int:
		return float64(value)
	case int64:
		return float64(value)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err == nil {
			return parsed
		}
	}
	return fallback
}

func (provider *JobHealthProvider) ShadowObjectIdentity(finding extensions.Finding) (extensions.ObjectIdentity, error) {
	evidence := finding.Evidence
	displayJobID := firstNonEmpty(finding.DisplayID, shadowString(evidence["job_id"]))
	if displayJobID == "" {
		return extensions.ObjectIdentity{}, fmt.Errorf("Job Health shadow finding %s has no display job identity", finding.DedupKey)
	}
	return extensions.NewObjectIdentity(jobHealthObjectDescriptor(), models.JSONB{
		"cluster_id": finding.Identity.ClusterID, "cluster_code": shadowString(evidence["cluster_code"]),
		"job_id": displayJobID, "display_job_id": displayJobID,
		"internal_job_id": shadowString(evidence["internal_job_id"]), "user": shadowString(evidence["user"]),
		"job_name": shadowString(evidence["job_name"]), "partition": shadowString(evidence["partition"]),
		"state": "RUNNING",
	})
}

func (provider *JobHealthProvider) ShadowLegacyResult(finding extensions.Finding, rule extensions.RuleDefinition) (bool, models.JSONB, error) {
	result := strings.EqualFold(strings.TrimSpace(finding.State), "firing") && strings.TrimSpace(finding.RuleKey) == rule.Key
	evidence := cloneJSONB(finding.Evidence)
	evidence["legacy_rule_key"] = finding.RuleKey
	evidence["legacy_condition_result"] = result
	return result, evidence, nil
}

// EvaluateLegacyFromObservations is the read-only legacy side of Job Health
// shadow validation.  The normal legacy evaluator reads persisted alert
// events, which is intentionally frozen after the extension takes ownership.
// Comparing those rows with a fresh extension evaluation makes a resolved job
// look like a current legacy firing.  Re-evaluate only the legacy objects that
// were present in this snapshot from the same observations, without touching
// legacy state, events, cooldowns, or notification delivery.
func (provider *JobHealthProvider) EvaluateLegacyFromObservations(
	ctx context.Context,
	request extensions.EvaluationRequest,
	observations extensions.ObservationResult,
	rules []extensions.RuleDefinition,
	legacy extensions.EvaluationResult,
) (extensions.EvaluationResult, error) {
	if provider == nil {
		return extensions.EvaluationResult{}, fmt.Errorf("job health provider is required")
	}
	rulesByKey := make(map[string]extensions.RuleDefinition, len(rules))
	for _, rule := range rules {
		rulesByKey[rule.Key] = rule
	}
	observationsByObject := make(map[string][]extensions.Observation)
	for _, observation := range observations.Observations {
		observationsByObject[observation.ObjectIdentity.Key] = append(observationsByObject[observation.ObjectIdentity.Key], observation)
	}
	ruleEngine := extensions.NewRuleEngine()
	result := extensions.EvaluationResult{
		Quality: append([]extensions.DataQuality(nil), legacy.Quality...),
		Stats:   cloneJSONB(legacy.Stats),
	}
	if result.Stats == nil {
		result.Stats = models.JSONB{}
	}
	result.Stats["evaluation_mode"] = "pure_legacy_observations"
	result.Stats["read_only"] = true

	// Re-evaluate the complete legacy condition set from the current
	// observation snapshot.  The persisted legacy evaluator only returns
	// objects that already have an alert event; after extension ownership has
	// taken over, that is not a complete condition baseline.  Comparing that
	// partial set with the extension rule matches would incorrectly report
	// every newly observed object as legacy_object_missing.
	ruleResults := make(map[string]extensions.RuleEvaluationResult, len(rules))
	for _, rule := range rules {
		pureResult, evalErr := ruleEngine.Evaluate(ctx, extensions.RuleEvaluationRequest{
			Rule:         rule,
			Observations: observations.Observations,
			Now:          request.Now,
		})
		if evalErr != nil {
			return result, evalErr
		}
		ruleResults[rule.Key] = pureResult
	}
	seenObjects := make(map[string]struct{}, len(legacy.Findings))

	for _, legacyFinding := range legacy.Findings {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		rule, exists := rulesByKey[legacyFinding.RuleKey]
		if !exists {
			// Keep an older rule visible to diagnostics, but do not attempt to
			// reinterpret it with a different public rule definition.
			result.Findings = append(result.Findings, legacyFinding)
			continue
		}
		identity, err := provider.ShadowObjectIdentity(legacyFinding)
		if err != nil {
			return result, err
		}
		seenObjects[jobHealthShadowObjectKey(rule.Key, identity.Key)] = struct{}{}
		objectObservations := observationsByObject[identity.Key]
		current := legacyFinding
		current.Evidence = cloneJSONB(current.Evidence)
		current.Evidence["shadow_evaluation_mode"] = "pure_legacy_read_only"
		current.Evidence["legacy_reference_source"] = "current_observations"
		current.Evidence["legacy_condition_result"] = false
		if observedAt := latestObservationTime(objectObservations); !observedAt.IsZero() {
			current.ObservedAt = observedAt
			current.Evidence["observation_timestamp"] = observedAt.Format(time.RFC3339Nano)
		}

		matched := false
		if len(objectObservations) > 0 {
			for _, match := range ruleResults[rule.Key].Matches {
				if match.ObjectIdentity.Key == identity.Key {
					matched = true
					break
				}
			}
		} else {
			current.DataQuality = extensions.DataQuality{
				Status:  extensions.DataQualityMissing,
				Code:    "job_health_observation_missing",
				Message: "current Job Health observation is unavailable",
			}
		}
		if matched {
			current.State = "firing"
			current.Evidence["legacy_condition_result"] = true
		} else {
			// A recovery result is deliberately non-notifying.  This prevents
			// shadow validation from treating a stale persisted firing as a new
			// historical notification candidate.
			current.State = "rearmed"
			current.Notify = boolPointer(false)
		}
		result.Findings = append(result.Findings, current)
	}

	// A current observation can satisfy a legacy-compatible rule even when
	// the old alert-event table never contained a row for that object.  Add a
	// synthetic legacy finding for those matches so the shadow comparison tests
	// condition equivalence rather than event-history existence. This is
	// strictly an in-memory read-only projection. The finding intentionally
	// keeps the default notification eligibility: the Notification Shadow
	// engine compares the two pre-send plans, while the task execution mode
	// remains the guard that prevents a sender call.
	for _, rule := range rules {
		for _, match := range ruleResults[rule.Key].Matches {
			comparisonKey := jobHealthShadowObjectKey(rule.Key, match.ObjectIdentity.Key)
			if _, exists := seenObjects[comparisonKey]; exists {
				continue
			}
			result.Findings = append(result.Findings, pureLegacyFindingFromRuleMatch(rule, match))
			seenObjects[comparisonKey] = struct{}{}
		}
	}
	result.Stats["legacy_findings"] = len(result.Findings)
	return result, nil
}

func jobHealthShadowObjectKey(ruleKey, objectKey string) string {
	return strings.TrimSpace(ruleKey) + "\x00" + objectKey
}

func pureLegacyFindingFromRuleMatch(rule extensions.RuleDefinition, match extensions.RuleMatch) extensions.Finding {
	fields := cloneJSONB(match.ObjectIdentity.Fields)
	displayJobID := firstNonEmpty(shadowString(fields["display_job_id"]), shadowString(fields["job_id"]))
	if displayJobID == "" {
		displayJobID = match.ObjectIdentity.Key
	}
	observedAt := match.ObservedAt
	if observedAt.IsZero() {
		observedAt = match.SourceTimestamp
	}
	fields["job_id"] = displayJobID
	fields["display_job_id"] = displayJobID
	fields["legacy_reference_source"] = "current_observations"
	fields["shadow_evaluation_mode"] = "pure_legacy_read_only"
	return extensions.Finding{
		ExtensionKey: JobHealthExtensionKey,
		RuleKey:      rule.Key,
		Identity: extensions.FindingIdentity{
			ClusterID:   jobHealthClusterID(fields["cluster_id"]),
			ObjectType:  slurmJobObject,
			ObjectKey:   displayJobID,
			SubjectType: "user",
			SubjectKey:  shadowString(fields["user"]),
		},
		DisplayID:  displayJobID,
		State:      "firing",
		Severity:   "warning",
		DedupKey:   fmt.Sprintf("pure-legacy-shadow:%s:%s", rule.Key, match.ObjectIdentity.Key),
		ObservedAt: observedAt,
		Evidence:   fields,
		DataQuality: extensions.DataQuality{Status: extensions.DataQualityOK},
		Message:    rule.Name,
	}
}

func jobHealthClusterID(raw any) uint {
	switch value := raw.(type) {
	case uint:
		return value
	case uint64:
		return uint(value)
	case int:
		if value >= 0 {
			return uint(value)
		}
	case int64:
		if value >= 0 {
			return uint(value)
		}
	case float64:
		if value >= 0 {
			return uint(value)
		}
	case string:
		parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
		if err == nil {
			return uint(parsed)
		}
	}
	return 0
}

func latestObservationTime(observations []extensions.Observation) time.Time {
	var latest time.Time
	for _, observation := range observations {
		if observation.ObservedAt.After(latest) {
			latest = observation.ObservedAt
		}
	}
	return latest.UTC()
}
