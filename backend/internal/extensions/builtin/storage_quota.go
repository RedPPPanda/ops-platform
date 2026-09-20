package builtin

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

const StorageQuotaExtensionKey = "gpfs-storage-quota"

type StorageQuotaProvider struct{}

func NewStorageQuotaProvider() *StorageQuotaProvider {
	return &StorageQuotaProvider{}
}

func (provider *StorageQuotaProvider) Manifest() extensions.Manifest {
	return extensions.Manifest{
		ContractVersion: extensions.ContractVersion,
		Key:             StorageQuotaExtensionKey,
		Version:         "1.0.0",
		Name:            "用户 GPFS 存储用量告警",
		Runtime:         extensions.RuntimeBuiltin,
		Provider:        "builtin.gpfs_storage_quota",
		Capabilities:    []string{"storage.quota.read", "state.store", "notification.send", "user.email.lookup"},
		Dependencies:    []string{"storage.quota.read", "alert_notifications"},
	}
}

func (provider *StorageQuotaProvider) Evaluate(ctx context.Context, request extensions.EvaluationRequest) (extensions.EvaluationResult, error) {
	if provider == nil {
		return extensions.EvaluationResult{}, fmt.Errorf("storage quota provider is required")
	}
	if request.Runtime.StorageQuota == nil {
		return extensions.EvaluationResult{}, fmt.Errorf("storage quota data source capability is required")
	}
	if request.Runtime.State == nil {
		return extensions.EvaluationResult{}, fmt.Errorf("storage quota state capability is required")
	}
	policy := jsonObject(request.Config["policy"])
	if !builtinBoolWithDefault(policy["enabled"], true) {
		return extensions.EvaluationResult{}, nil
	}
	queryConfig := jsonObject(request.Config["query"])
	if usageField := firstNonEmpty(fmt.Sprint(queryConfig["usage_field"])); usageField != "" && usageField != "<nil>" && usageField != "block_usage_ratio" {
		return extensions.EvaluationResult{}, fmt.Errorf("unsupported storage quota usage field: %s", usageField)
	}
	threshold := floatWithDefault(policy["threshold_ratio"], 0.8)
	if math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold < 0 || threshold > 1 {
		return extensions.EvaluationResult{}, fmt.Errorf("storage quota threshold_ratio must be between 0 and 1")
	}
	maxAge := durationSeconds(policy["sample_max_age_seconds"], 15*time.Minute/time.Second)
	if maxAge <= 0 {
		return extensions.EvaluationResult{}, fmt.Errorf("storage quota sample_max_age_seconds must be positive")
	}
	cooldown := durationSeconds(policy["cooldown_seconds"], 7*24*time.Hour/time.Second)
	if cooldown < 0 {
		return extensions.EvaluationResult{}, fmt.Errorf("storage quota cooldown_seconds cannot be negative")
	}

	queryResult, err := request.Runtime.StorageQuota.Query(ctx, extensions.StorageQuotaAlertQuery{
		ClusterCodes: stringList(jsonObject(request.Config["source"])["cluster_codes"]),
		Filesystem:   firstNonEmpty(fmt.Sprint(jsonObject(request.Config["source"])["filesystem"])),
		Fileset:      firstNonEmpty(fmt.Sprint(jsonObject(request.Config["source"])["fileset"])),
		QuotaScope:   firstNonEmpty(fmt.Sprint(jsonObject(request.Config["source"])["quota_scope"])),
		Now:          request.Now,
		MaxAge:       maxAge,
	})
	if err != nil {
		return extensions.EvaluationResult{}, err
	}
	result := extensions.EvaluationResult{Stats: ensureJSONB(queryResult.Stats), Quality: queryResult.Quality}
	for _, record := range queryResult.Records {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if record.Sample.ClusterID == 0 || strings.TrimSpace(record.Sample.ObjectName) == "" || strings.TrimSpace(record.IdentityKey) == "" || models.ValidateStorageQuotaScope(record.Sample.QuotaScope, record.Sample.Fileset) != nil || math.IsNaN(record.Ratio) || math.IsInf(record.Ratio, 0) || record.Ratio < 0 {
			continue
		}
		observedAt := record.ObservedAt.UTC()
		if observedAt.IsZero() {
			observedAt = request.Now.UTC()
		}
		stateKey := extensions.StateKey{
			ExtensionKey: StorageQuotaExtensionKey,
			RuleKey:      "storage-quota-usage",
			ClusterID:    record.Sample.ClusterID,
			ObjectType:   "gpfs_user_quota",
			ObjectKey:    extensions.StableObjectKey(record.IdentityKey),
		}
		state, found, err := request.Runtime.State.Get(ctx, stateKey)
		if err != nil {
			return result, err
		}
		belowAt := storageQuotaStateBelowAt(state)
		stateName := "active"
		notify := false
		if record.Ratio < threshold {
			belowAt = &observedAt
			stateName = "rearmed"
		} else {
			rearmed := state.LastNotificationAt == nil || (belowAt != nil && belowAt.After(state.LastNotificationAt.UTC()))
			if !found {
				rearmed = true
			}
			if state.LastNotificationAt == nil && found && !storageQuotaStateArmed(state) && belowAt == nil {
				rearmed = false
			}
			if !rearmed {
				stateName = "active"
			} else if state.LastNotificationAt != nil && cooldown > 0 && request.Now.UTC().Before(state.LastNotificationAt.Add(cooldown)) {
				stateName = "cooldown"
			} else {
				stateName = "firing"
				notify = true
			}
		}
		sequence := state.NotificationSequence + 1
		if state.NextRetryAt != nil && state.NotificationSequence > 0 {
			sequence = state.NotificationSequence
		}
		evidence := storageQuotaFindingEvidence(record, threshold, belowAt)
		dedupKey := fmt.Sprintf("gpfs-storage-quota:v2:%s:%d", stateKey.ObjectKey, sequence)
		dedupKey = retryAwareDedupKey(state, dedupKey)
		result.Findings = append(result.Findings, extensions.Finding{
			ExtensionKey: StorageQuotaExtensionKey,
			RuleKey:      "storage-quota-usage",
			Identity: extensions.FindingIdentity{
				ClusterID: record.Sample.ClusterID, ObjectType: "gpfs_user_quota",
				ObjectKey: stateKey.ObjectKey, SubjectType: "user", SubjectKey: strings.TrimSpace(record.Sample.ObjectName),
			},
			DisplayID:  record.Sample.ObjectName,
			State:      stateName,
			Notify:     boolPointer(notify),
			Severity:   "warning",
			DedupKey:   dedupKey,
			ObservedAt: observedAt,
			Evidence:   evidence,
			Message:    fmt.Sprintf("GPFS 用户存储使用率达到 %.2f%%（阈值 %.2f%%）", record.Ratio*100, threshold*100),
		})
	}
	return result, nil
}

func (provider *StorageQuotaProvider) FormatNotifications(ctx context.Context, request extensions.EvaluationRequest, findings []extensions.Finding) ([]extensions.NotificationRequest, error) {
	if provider == nil || request.Runtime.StorageQuotaNotifications == nil {
		return nil, fmt.Errorf("storage quota notification formatter capability is required")
	}
	return request.Runtime.StorageQuotaNotifications.Format(ctx, request, findings)
}

func storageQuotaFindingEvidence(record extensions.StorageQuotaAlertRecord, threshold float64, belowAt *time.Time) models.JSONB {
	sample := record.Sample
	clusterCode := strings.TrimSpace(sample.Cluster.Code)
	if clusterCode == "" {
		clusterCode = strings.TrimSpace(sample.Cluster.Name)
	}
	if clusterCode == "" {
		clusterCode = fmt.Sprintf("cluster-%d", sample.ClusterID)
	}
	evidence := models.JSONB{
		"cluster_code": clusterCode, "filesystem": sample.Filesystem, "fileset": sample.Fileset, "quota_scope": sample.QuotaScope,
		"object_type": sample.ObjectType, "object_name": sample.ObjectName, "object_id": sample.ObjectID,
		"block_usage_ratio": record.Ratio, "threshold_ratio": threshold,
		"observed_at": record.ObservedAt.UTC().Format(time.RFC3339Nano),
	}
	if belowAt != nil && !belowAt.IsZero() {
		evidence["last_below_threshold_at"] = belowAt.UTC().Format(time.RFC3339Nano)
	}
	if sample.BlockUsageBytes != nil {
		evidence["block_usage_bytes"] = *sample.BlockUsageBytes
	}
	if sample.BlockLimitBytes != nil {
		evidence["block_limit_bytes"] = *sample.BlockLimitBytes
	}
	return evidence
}

func storageQuotaStateBelowAt(state extensions.StateRecord) *time.Time {
	data := state.Data
	if raw, ok := data["last_below_threshold_at"]; ok {
		if parsed := extensionTime(raw); parsed != nil {
			return parsed
		}
	}
	evidence := jsonObject(data["evidence"])
	if raw, ok := evidence["last_below_threshold_at"]; ok {
		return extensionTime(raw)
	}
	return nil
}

func storageQuotaStateArmed(state extensions.StateRecord) bool {
	if raw, ok := state.Data["armed"]; ok {
		if value, valid := raw.(bool); valid {
			return value
		}
	}
	return true
}

func extensionTime(raw any) *time.Time {
	switch typed := raw.(type) {
	case time.Time:
		value := typed.UTC()
		return &value
	case *time.Time:
		if typed != nil && !typed.IsZero() {
			value := typed.UTC()
			return &value
		}
	case string:
		if parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(typed)); err == nil {
			parsed = parsed.UTC()
			return &parsed
		}
	}
	return nil
}

func floatWithDefault(raw any, fallback float64) float64 {
	if raw == nil {
		return fallback
	}
	var value float64
	switch typed := raw.(type) {
	case float64:
		value = typed
	case float32:
		value = float64(typed)
	case int:
		value = float64(typed)
	case int64:
		value = float64(typed)
	default:
		if _, err := fmt.Sscanf(strings.TrimSpace(fmt.Sprint(raw)), "%f", &value); err != nil {
			return fallback
		}
	}
	return value
}

func boolPointer(value bool) *bool { return &value }

func builtinBoolWithDefault(raw any, fallback bool) bool {
	if raw == nil {
		return fallback
	}
	switch typed := raw.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "1", "true", "yes", "y", "on", "enabled":
			return true
		case "0", "false", "no", "n", "off", "disabled":
			return false
		}
	}
	return fallback
}
