package builtin

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

const JobHealthExtensionKey = "job-health-alert"

// JobHealthProvider contains only the domain mapping from platform-provided
// records to Finding objects. Database reads and notification rendering are
// supplied by Runtime capabilities.
type JobHealthProvider struct{}

func NewJobHealthProvider() *JobHealthProvider {
	return &JobHealthProvider{}
}

func (provider *JobHealthProvider) Manifest() extensions.Manifest {
	return extensions.Manifest{
		ContractVersion: extensions.ContractVersion,
		Key:             JobHealthExtensionKey,
		Version:         "1.0.0",
		Name:            "Slurm 作业闲置/超用告警",
		Runtime:         extensions.RuntimeBuiltin,
		Provider:        "builtin.job_health_alert",
		Capabilities:    []string{"alert.read", "job.current.read", "job.history.read", "state.store", "notification.send", "user.email.lookup"},
		Dependencies:    []string{"alert_rules", "job_monitoring", "alert_notifications"},
	}
}

func (provider *JobHealthProvider) Evaluate(ctx context.Context, request extensions.EvaluationRequest) (extensions.EvaluationResult, error) {
	if provider == nil {
		return extensions.EvaluationResult{}, fmt.Errorf("job health provider is required")
	}
	if request.Runtime.JobHealth == nil {
		return extensions.EvaluationResult{}, fmt.Errorf("job health data source capability is required")
	}
	queryConfig := jsonObject(request.Config["query"])
	ruleKeys := stringList(queryConfig["rule_keys"])
	if len(ruleKeys) == 0 {
		ruleKeys = []string{"job-health-idle-window-ratio", "job-health-overloaded-sustained"}
	}
	policyConfig := jsonObject(request.Config["policy"])
	maxAge := durationSeconds(policyConfig["max_data_age_seconds"], 5*time.Minute)
	queryResult, err := request.Runtime.JobHealth.Query(ctx, extensions.JobHealthQuery{
		RuleKeys:           ruleKeys,
		ClusterCodes:       stringList(jsonObject(request.Config["source"])["cluster_codes"]),
		Now:                request.Now,
		EvaluationID:       request.Snapshot.ID,
		SnapshotCutoff:     request.Snapshot.SnapshotCutoff,
		CurrentStateCutoff: request.Snapshot.CurrentStateCutoff,
		MaxAge:             maxAge,
	})
	if err != nil {
		return extensions.EvaluationResult{}, err
	}
	result := extensions.EvaluationResult{Stats: ensureJSONB(queryResult.Stats), Quality: queryResult.Quality}
	for _, record := range queryResult.Records {
		ruleKey := strings.TrimSpace(record.Rule.DefinitionKey)
		if ruleKey == "" {
			ruleKey = strings.TrimSpace(record.Rule.Key)
		}
		if strings.TrimSpace(record.JobID) == "" || strings.TrimSpace(record.Job.User) == "" {
			continue
		}
		if record.Quality.Status != "" && record.Quality.Status != extensions.DataQualityOK {
			// A stale/partial current-job record remains part of the object
			// snapshot, but cannot produce a legacy finding. Missing data must
			// never be interpreted as a non-zero or zero alert result.
			continue
		}
		identityValues := cloneJSONB(record.Job.Labels)
		for key, value := range record.Job.Values {
			identityValues[key] = value
		}
		identity := jobmonitoring.CanonicalJobIdentity(record.JobID, identityValues)
		displayJobID := firstNonEmpty(identity.DisplayJobID, record.JobID)
		labels := cloneJSONB(record.Event.Labels)
		labels["job_id"] = displayJobID
		labels["internal_job_id"] = identity.InternalJobID
		if identity.ArrayDisplayID != "" {
			labels["array_display_id"] = identity.ArrayDisplayID
		}
		if identity.ArrayJobID != "" {
			labels["array_job_id"] = identity.ArrayJobID
		}
		if identity.ArrayTaskID != "" {
			labels["array_task_id"] = identity.ArrayTaskID
		}
		labels["user"] = record.Job.User
		labels["job_name"] = record.Job.JobName
		labels["partition"] = record.Job.Partition
		labels["cluster_code"] = record.Job.Cluster.Code
		labels["rule_key"] = ruleKey
		labels["observed_at"] = record.ObservedAt.Format(time.RFC3339Nano)
		clusterCode := strings.TrimSpace(record.Job.Cluster.Code)
		if clusterCode == "" {
			clusterCode = fmt.Sprintf("cluster-%d", record.Event.ClusterID)
		}
		// Keep the old workflow's durable business key during migration. The
		// extension state key is still based on cluster_id + JobID + rule, while
		// this claim key lets the common state store honor old cooldown records.
		dedupKey := fmt.Sprintf("automation:cooldown:job-health-email:v1:%s:%s:%s", clusterCode, displayJobID, ruleKey)
		result.Findings = append(result.Findings, extensions.Finding{
			ExtensionKey: JobHealthExtensionKey,
			RuleKey:      ruleKey,
			Identity: extensions.FindingIdentity{
				ClusterID:   record.Event.ClusterID,
				ObjectType:  "slurm_job",
				ObjectKey:   displayJobID,
				SubjectType: "user",
				SubjectKey:  strings.TrimSpace(record.Job.User),
			},
			DisplayID:  firstNonEmpty(strings.TrimSpace(fmt.Sprint(labels["array_display_id"])), displayJobID),
			State:      "firing",
			Severity:   firstNonEmpty(record.Event.Severity, record.Rule.Severity, "warning"),
			DedupKey:   dedupKey,
			ObservedAt: record.ObservedAt,
			Evidence: models.JSONB{
				"event_id": record.Event.ID, "event_message": record.Event.Message, "event_labels": labels,
				"job_id": displayJobID, "internal_job_id": identity.InternalJobID, "user": record.Job.User, "job_name": record.Job.JobName, "partition": record.Job.Partition,
				"cluster_code": record.Job.Cluster.Code, "observed_at": record.ObservedAt.Format(time.RFC3339Nano),
				// Keep the read-model row used by this evaluation with the finding.
				// JobCurrent is mutable and may be refreshed before the notification
				// formatter runs; re-reading it later would break the shared snapshot
				// boundary and can make an otherwise valid object disappear.
				"job_context": record.Job,
			},
			DataQuality: record.Quality,
			Message:     firstNonEmpty(record.Event.Message, record.Job.HealthMessage, record.Rule.Description, "作业资源使用状态需要关注"),
		})
	}
	return result, nil
}

func (provider *JobHealthProvider) FormatNotifications(ctx context.Context, request extensions.EvaluationRequest, findings []extensions.Finding) ([]extensions.NotificationRequest, error) {
	if provider == nil || request.Runtime.JobHealthNotifications == nil {
		return nil, fmt.Errorf("job health notification formatter capability is required")
	}
	return request.Runtime.JobHealthNotifications.Format(ctx, request, findings)
}

func jsonObject(raw any) models.JSONB {
	switch typed := raw.(type) {
	case models.JSONB:
		return typed
	case map[string]any:
		return models.JSONB(typed)
	default:
		return models.JSONB{}
	}
}

func cloneJSONB(value models.JSONB) models.JSONB {
	result := models.JSONB{}
	for key, item := range value {
		result[key] = item
	}
	return result
}

func ensureJSONB(value models.JSONB) models.JSONB {
	if value == nil {
		return models.JSONB{}
	}
	return value
}

func stringList(raw any) []string {
	values := []string{}
	switch typed := raw.(type) {
	case []any:
		for _, item := range typed {
			values = append(values, fmt.Sprint(item))
		}
	case []string:
		values = append(values, typed...)
	case string:
		values = strings.Split(typed, ",")
	}
	result := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || value == "<nil>" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func durationSeconds(raw any, fallback time.Duration) time.Duration {
	var seconds float64
	switch typed := raw.(type) {
	case int:
		seconds = float64(typed)
	case int64:
		seconds = float64(typed)
	case float64:
		seconds = typed
	case string:
		_, _ = fmt.Sscanf(strings.TrimSpace(typed), "%f", &seconds)
	}
	if seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds * float64(time.Second))
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}
