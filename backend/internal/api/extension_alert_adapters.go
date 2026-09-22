package api

// This file contains platform adapters for the built-in extension providers.
// The adapters own database/Prometheus access and the existing notification
// presentation; providers only turn these records into extension findings.

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

type storageQuotaAlertDataSource struct {
	db *gorm.DB
}

// storageQuotaPartialQuality records only samples that cannot safely become
// quota records.  Its cluster identity is kept with the counters so a local
// bad/stale sample cannot be promoted to an evaluation-wide quality failure.
// A zero cluster ID is intentionally retained as unlocalized: without a
// reliable owner, the platform must fail closed for the configured scope.
type storageQuotaPartialQuality struct {
	ClusterID         uint
	ClusterCode       string
	PartialCount      int
	ScopeInvalidCount int
	InvalidRatioCount int
	StaleCount        int
}

func (quality *storageQuotaPartialQuality) mark(reason string) {
	if quality == nil {
		return
	}
	quality.PartialCount++
	switch reason {
	case "scope_invalid":
		quality.ScopeInvalidCount++
	case "invalid_ratio":
		quality.InvalidRatioCount++
	case "stale":
		quality.StaleCount++
	}
}

func storageQuotaPartialQualities(byCluster map[uint]storageQuotaPartialQuality, unlocalized storageQuotaPartialQuality, maxAge time.Duration) []extensions.DataQuality {
	clusterIDs := make([]uint, 0, len(byCluster))
	for clusterID := range byCluster {
		clusterIDs = append(clusterIDs, clusterID)
	}
	sort.Slice(clusterIDs, func(i, j int) bool { return clusterIDs[i] < clusterIDs[j] })

	qualities := make([]extensions.DataQuality, 0, len(clusterIDs)+1)
	for _, clusterID := range clusterIDs {
		bucket := byCluster[clusterID]
		scope := models.JSONB{
			"cluster_id":           bucket.ClusterID,
			"cluster_code":         bucket.ClusterCode,
			"max_data_age_seconds": int(maxAge / time.Second),
			"partial_count":        bucket.PartialCount,
			"scope_invalid_count":  bucket.ScopeInvalidCount,
			"invalid_ratio_count":  bucket.InvalidRatioCount,
			"stale_count":          bucket.StaleCount,
		}
		qualities = append(qualities, extensions.DataQuality{
			Status:  extensions.DataQualityPartial,
			Code:    "storage_quota_sample_invalid_or_stale",
			Message: "some GPFS user quota samples in this cluster had an invalid scope, ratio, or timestamp",
			Scope:   scope,
		})
	}
	if unlocalized.PartialCount > 0 {
		qualities = append(qualities, extensions.DataQuality{
			Status:  extensions.DataQualityPartial,
			Code:    "storage_quota_sample_invalid_or_stale",
			Message: "some GPFS user quota samples could not be attributed to a cluster",
			Scope: models.JSONB{
				"unlocalized":          true,
				"max_data_age_seconds": int(maxAge / time.Second),
				"partial_count":        unlocalized.PartialCount,
				"scope_invalid_count":  unlocalized.ScopeInvalidCount,
				"invalid_ratio_count":  unlocalized.InvalidRatioCount,
				"stale_count":          unlocalized.StaleCount,
			},
		})
	}
	return qualities
}

func NewStorageQuotaAlertDataSource(db *gorm.DB) extensions.StorageQuotaAlertDataSource {
	return &storageQuotaAlertDataSource{db: db}
}

func (source *storageQuotaAlertDataSource) Query(ctx context.Context, query extensions.StorageQuotaAlertQuery) (extensions.StorageQuotaAlertQueryResult, error) {
	if source == nil || source.db == nil {
		return extensions.StorageQuotaAlertQueryResult{}, fmt.Errorf("storage quota alert database is required")
	}
	now := query.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	maxAge := query.MaxAge
	if maxAge <= 0 {
		maxAge = defaultStorageQuotaSampleMaxAge
	}

	dbQuery := source.db.WithContext(ctx).Model(&models.StorageQuotaSample{}).
		Preload("Cluster").
		Where("object_type = ? AND last_collected_at >= ?", "user", now.Add(-maxAge)).
		Order("cluster_id ASC, filesystem ASC, fileset ASC, object_name ASC")
	clusterCodes := trimExtensionStrings(query.ClusterCodes)
	selectedClusterIDs := make([]uint, 0)
	if len(clusterCodes) > 0 {
		var clusters []models.Cluster
		if err := source.db.WithContext(ctx).Where("code IN ?", clusterCodes).Find(&clusters).Error; err != nil {
			return extensions.StorageQuotaAlertQueryResult{}, err
		}
		clusterIDs := make([]uint, 0, len(clusters))
		for _, cluster := range clusters {
			clusterIDs = append(clusterIDs, cluster.ID)
		}
		selectedClusterIDs = append(selectedClusterIDs, clusterIDs...)
		if len(clusterIDs) == 0 {
			return extensions.StorageQuotaAlertQueryResult{Stats: models.JSONB{"samples": 0, "records": 0, "skipped": 0, "not_applicable": 0, "scope_invalid": 0, "cluster_ids": []uint{}}, Quality: []extensions.DataQuality{{Status: "ok", Code: "no_clusters_matched"}}}, nil
		}
		dbQuery = dbQuery.Where("cluster_id IN ?", clusterIDs)
	} else {
		// An empty cluster filter means all clusters in the configured database
		// scope. Preserve that scope even when the current sample query returns
		// no rows, so shadow evaluation counts remain attributable rather than
		// silently collapsing into cluster_id=0.
		if err := source.db.WithContext(ctx).Model(&models.Cluster{}).Order("id ASC").Pluck("id", &selectedClusterIDs).Error; err != nil {
			return extensions.StorageQuotaAlertQueryResult{}, err
		}
	}
	if filesystem := strings.TrimSpace(query.Filesystem); filesystem != "" {
		dbQuery = dbQuery.Where("filesystem = ?", filesystem)
	}
	if fileset := strings.TrimSpace(query.Fileset); fileset != "" {
		dbQuery = dbQuery.Where("fileset = ?", fileset)
	}
	if quotaScope := strings.TrimSpace(query.QuotaScope); quotaScope != "" {
		dbQuery = dbQuery.Where("quota_scope = ?", quotaScope)
	}

	var samples []models.StorageQuotaSample
	if err := dbQuery.Find(&samples).Error; err != nil {
		return extensions.StorageQuotaAlertQueryResult{}, err
	}
	result := extensions.StorageQuotaAlertQueryResult{
		Stats: models.JSONB{"samples": len(samples), "records": 0, "skipped": 0, "not_applicable": 0, "scope_invalid": 0, "cluster_ids": selectedClusterIDs},
	}
	partialByCluster := make(map[uint]storageQuotaPartialQuality)
	var unlocalizedPartial storageQuotaPartialQuality
	markPartial := func(sample models.StorageQuotaSample, reason string) {
		clusterID := sample.ClusterID
		if clusterID == 0 {
			unlocalizedPartial.mark(reason)
			return
		}
		bucket := partialByCluster[clusterID]
		bucket.ClusterID = clusterID
		bucket.ClusterCode = strings.TrimSpace(sample.Cluster.Code)
		if bucket.ClusterCode == "" {
			bucket.ClusterCode = strings.TrimSpace(sample.Cluster.Name)
		}
		bucket.mark(reason)
		partialByCluster[clusterID] = bucket
	}
	for _, sample := range samples {
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		default:
		}
		if normalized, ok := models.NormalizeStorageQuotaScope(sample.QuotaScope); !ok || models.ValidateStorageQuotaScope(normalized, sample.Fileset) != nil {
			result.Stats["skipped"] = int(result.Stats["skipped"].(int)) + 1
			result.Stats["scope_invalid"] = int(result.Stats["scope_invalid"].(int)) + 1
			markPartial(sample, "scope_invalid")
			continue
		} else {
			sample.QuotaScope = normalized
		}
		// GPFS reports a zero block limit for an explicitly unbounded quota.
		// There is no meaningful usage ratio for this sample, so it is outside
		// this ratio-based rule rather than incomplete input. Do not key this
		// classification on object_name == "root": an unbounded quota is a
		// source-level property and must not be inferred from a display name.
		if storageQuotaSampleHasUnboundedBlockLimit(sample) {
			result.Stats["skipped"] = int(result.Stats["skipped"].(int)) + 1
			result.Stats["not_applicable"] = int(result.Stats["not_applicable"].(int)) + 1
			continue
		}
		if sample.BlockUsageRatio == nil || !validStorageQuotaRatio(*sample.BlockUsageRatio) {
			result.Stats["skipped"] = int(result.Stats["skipped"].(int)) + 1
			markPartial(sample, "invalid_ratio")
			continue
		}
		observedAt := sample.LastCollectedAt
		if observedAt.IsZero() {
			observedAt = sample.ObservedAt
		}
		if observedAt.IsZero() || observedAt.Before(now.Add(-maxAge)) || observedAt.After(now.Add(30*time.Second)) {
			result.Stats["skipped"] = int(result.Stats["skipped"].(int)) + 1
			markPartial(sample, "stale")
			continue
		}
		result.Records = append(result.Records, extensions.StorageQuotaAlertRecord{
			Sample:      sample,
			Ratio:       *sample.BlockUsageRatio,
			ObservedAt:  observedAt.UTC(),
			IdentityKey: storageQuotaAlertIdentity(sample),
		})
	}
	result.Stats["records"] = len(result.Records)
	if len(selectedClusterIDs) == 0 {
		seenClusterIDs := make(map[uint]struct{})
		for _, record := range result.Records {
			if record.Sample.ClusterID != 0 {
				seenClusterIDs[record.Sample.ClusterID] = struct{}{}
			}
		}
		for clusterID := range seenClusterIDs {
			selectedClusterIDs = append(selectedClusterIDs, clusterID)
		}
		sort.Slice(selectedClusterIDs, func(i, j int) bool { return selectedClusterIDs[i] < selectedClusterIDs[j] })
		result.Stats["cluster_ids"] = selectedClusterIDs
	}
	qualityScope := models.JSONB{"max_data_age_seconds": int(maxAge / time.Second)}
	if notApplicable := result.Stats["not_applicable"].(int); notApplicable > 0 {
		qualityScope["not_applicable_count"] = notApplicable
		qualityScope["not_applicable_reason"] = "unbounded_block_limit"
	}
	partialQualities := storageQuotaPartialQualities(partialByCluster, unlocalizedPartial, maxAge)
	if len(partialQualities) > 0 {
		result.Quality = append(result.Quality, partialQualities...)
	} else {
		result.Quality = append(result.Quality, extensions.DataQuality{Status: extensions.DataQualityOK, Scope: qualityScope})
	}
	return result, nil
}

func storageQuotaSampleHasUnboundedBlockLimit(sample models.StorageQuotaSample) bool {
	return sample.BlockLimitBytes != nil && *sample.BlockLimitBytes == 0
}

type storageQuotaAlertNotificationFormatter struct{}

func NewStorageQuotaAlertNotificationFormatter() extensions.StorageQuotaAlertNotificationFormatter {
	return &storageQuotaAlertNotificationFormatter{}
}

func (formatter *storageQuotaAlertNotificationFormatter) Format(_ context.Context, request extensions.EvaluationRequest, findings []extensions.Finding) ([]extensions.NotificationRequest, error) {
	if formatter == nil {
		return nil, fmt.Errorf("storage quota notification formatter is required")
	}
	notification := configObjectFromJSONB(request.Config, "notification")
	channelKey := configString(notification, "channel_key", "")
	connectorKey := configString(notification, "email_connector_key", "")
	subject := configString(notification, "subject", "GPFS 用户存储用量告警")
	contentType := configString(notification, "content_type", "text/plain; charset=UTF-8")
	if channelKey == "" || connectorKey == "" {
		return nil, fmt.Errorf("storage quota notification channel and email connector are required")
	}
	threshold := configFloat(configObjectFromJSONB(request.Config, "policy"), "threshold_ratio", defaultStorageQuotaAlertThreshold)
	result := make([]extensions.NotificationRequest, 0, len(findings))
	for _, finding := range findings {
		sample, err := storageQuotaSampleFromFinding(finding)
		if err != nil {
			return nil, err
		}
		result = append(result, extensions.NotificationRequest{
			ExtensionKey:          request.ExtensionKey,
			RuleKey:               finding.RuleKey,
			GroupKey:              fmt.Sprintf("%d:%s", finding.Identity.ClusterID, finding.Identity.SubjectKey),
			IdempotencyKey:        finding.DedupKey,
			FindingKeys:           []string{finding.DedupKey},
			Recipients:            []extensions.RecipientRef{{Type: "user", Key: finding.Identity.SubjectKey}},
			Subject:               subject,
			Content:               storageQuotaAlertContent(sample, threshold),
			ContentType:           contentType,
			RepeatIntervalSeconds: int(configInt(configObjectFromJSONB(request.Config, "policy"), "cooldown_seconds", int(defaultStorageQuotaAlertCooldown/time.Second))),
			Metadata: models.JSONB{
				"channel_key": channelKey, "email_connector_key": connectorKey,
				"cluster_id": finding.Identity.ClusterID, "user": finding.Identity.SubjectKey,
			},
		})
	}
	return result, nil
}

func storageQuotaSampleFromFinding(finding extensions.Finding) (models.StorageQuotaSample, error) {
	evidence := finding.Evidence
	sample := models.StorageQuotaSample{
		ClusterID:  finding.Identity.ClusterID,
		Filesystem: extensionText(evidence["filesystem"]),
		Fileset:    extensionText(evidence["fileset"]),
		QuotaScope: extensionText(evidence["quota_scope"]),
		ObjectType: extensionText(evidence["object_type"]),
		ObjectName: extensionText(evidence["object_name"]),
		ObjectID:   extensionText(evidence["object_id"]),
		Cluster:    models.Cluster{ID: finding.Identity.ClusterID, Code: extensionText(evidence["cluster_code"])},
	}
	if sample.ObjectType == "" {
		sample.ObjectType = "user"
	}
	if value, ok := extensionFloat(evidence["block_usage_bytes"]); ok {
		sample.BlockUsageBytes = &value
	}
	if value, ok := extensionFloat(evidence["block_limit_bytes"]); ok {
		sample.BlockLimitBytes = &value
	}
	if value, ok := extensionFloat(evidence["block_usage_ratio"]); ok {
		sample.BlockUsageRatio = &value
	}
	if raw := extensionText(evidence["observed_at"]); raw != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			sample.LastCollectedAt = parsed
			sample.ObservedAt = parsed
		}
	}
	// An empty fileset is a valid source value for filesystem-level quota.
	// Do not turn it into "root" or reject the finding; the identity keeps the
	// empty value so filesystem-level and named-fileset quota remain distinct.
	if sample.Filesystem == "" || sample.ObjectName == "" || sample.BlockUsageRatio == nil {
		return models.StorageQuotaSample{}, fmt.Errorf("storage quota finding %s has incomplete evidence", finding.DedupKey)
	}
	return sample, nil
}

func trimExtensionStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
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

func extensionText(raw any) string {
	value := strings.TrimSpace(fmt.Sprint(raw))
	if value == "<nil>" {
		return ""
	}
	return value
}

func extensionFloat(raw any) (float64, bool) {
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
	case jsonNumberLike:
		parsed, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		value = parsed
	default:
		if _, err := fmt.Sscanf(strings.TrimSpace(fmt.Sprint(raw)), "%f", &value); err != nil {
			return 0, false
		}
	}
	return value, !math.IsNaN(value) && !math.IsInf(value, 0)
}

// jsonNumberLike keeps the extraction helper independent of encoding/json's
// concrete number type while still accepting values decoded from JSONB.
type jsonNumberLike interface {
	Float64() (float64, error)
}

// Keep deterministic ordering available to the OOM adapter in this file even
// when a data source returns records from multiple clusters.
func sortStorageQuotaRecords(records []extensions.StorageQuotaAlertRecord) {
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].IdentityKey < records[j].IdentityKey
	})
}

type slurmOOMRiskDataSource struct {
	db *gorm.DB
}

func slurmOOMSourceClusterIDs(sources []slurmOOMClusterSource) []uint {
	result := make([]uint, 0, len(sources))
	for _, source := range sources {
		if source.Cluster.ID != 0 {
			result = append(result, source.Cluster.ID)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func NewSlurmOOMRiskDataSource(db *gorm.DB) extensions.SlurmOOMRiskDataSource {
	return &slurmOOMRiskDataSource{db: db}
}

func (source *slurmOOMRiskDataSource) Query(ctx context.Context, query extensions.SlurmOOMRiskQuery) (extensions.SlurmOOMRiskQueryResult, error) {
	if source == nil || source.db == nil {
		return extensions.SlurmOOMRiskQueryResult{}, fmt.Errorf("slurm OOM risk database is required")
	}
	parsedConfig, err := parseSlurmOOMRiskConfig(query.Config)
	if err != nil {
		return extensions.SlurmOOMRiskQueryResult{}, err
	}
	sources, err := slurmOOMRiskSources(source.db, configObjectFromJSONB(query.Config, "source"))
	if err != nil {
		return extensions.SlurmOOMRiskQueryResult{}, err
	}
	now := query.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	result := extensions.SlurmOOMRiskQueryResult{
		Stats:         models.JSONB{"clusters": len(sources), "risk_jobs": 0, "invalid": 0, "query_failed": 0, "cluster_ids": slurmOOMSourceClusterIDs(sources)},
		NodeRiskStats: models.JSONB{"clusters": len(sources), "nodes": 0, "jobs": 0, "partial_data": 0, "query_failed": 0, "cluster_ids": slurmOOMSourceClusterIDs(sources)},
	}
	for _, item := range sources {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		evaluation, evalErr := evaluateSlurmOOMCluster(ctx, item, parsedConfig, now)
		if evalErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return result, ctxErr
			}
			result.Stats["query_failed"] = result.Stats["query_failed"].(int) + 1
			result.Quality = append(result.Quality, extensions.DataQuality{
				Status: "partial", Code: "prometheus_query_failed",
				Message: fmt.Sprintf("cluster %s OOM risk query failed: %v", item.Cluster.Code, evalErr),
				Scope:   models.JSONB{"cluster_id": item.Cluster.ID, "cluster_code": item.Cluster.Code},
			})
			result.NodeRiskStats["query_failed"] = result.NodeRiskStats["query_failed"].(int) + 1
			result.NodeRiskQuality = append(result.NodeRiskQuality, extensions.DataQuality{
				Status: "partial", Code: "node_risk_prometheus_query_failed",
				Message: fmt.Sprintf("cluster %s node-risk query was not evaluated: %v", item.Cluster.Code, evalErr),
				Scope:   models.JSONB{"cluster_id": item.Cluster.ID, "cluster_code": item.Cluster.Code},
			})
			continue
		}
		result.Stats["invalid"] = result.Stats["invalid"].(int) + evaluation.Invalid
		result.NodeRisks = append(result.NodeRisks, evaluation.NodeRisks...)
		for key, raw := range evaluation.NodeRiskStats {
			if value, ok := raw.(int); ok {
				current := 0
				if existing, exists := result.NodeRiskStats[key].(int); exists {
					current = existing
				}
				result.NodeRiskStats[key] = current + value
			}
		}
		result.NodeRiskQuality = append(result.NodeRiskQuality, evaluation.NodeRiskQuality...)
		for _, job := range evaluation.Jobs {
			internalIDs := make([]string, 0, len(job.InternalJobIDs))
			for internalID := range job.InternalJobIDs {
				internalIDs = append(internalIDs, internalID)
			}
			sort.Strings(internalIDs)
			nodes := make([]extensions.SlurmOOMRiskNode, 0, len(job.Nodes))
			for _, node := range job.Nodes {
				nodes = append(nodes, extensions.SlurmOOMRiskNode{
					Node: node.Node, Instance: node.Instance, InternalJobID: node.InternalJobID,
					PredictedGrowthBytes:     node.PredictedGrowthBytes,
					CurrentMemoryBytes:       node.CurrentMemoryBytes,
					NodeMemoryUsageRatio:     node.NodeMemoryUsageRatio,
					NodeMemoryAvailableBytes: node.NodeMemoryAvailableBytes,
					ObservedAt:               node.ObservedAt,
				})
			}
			sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].Node < nodes[j].Node })
			result.Records = append(result.Records, extensions.SlurmOOMRiskRecord{
				ClusterID: job.ClusterID, ClusterCode: job.ClusterCode, JobID: job.JobID,
				User: job.User, InternalJobIDs: internalIDs, JobName: job.JobName,
				Partition: job.Partition, Nodes: nodes, ObservedAt: job.ObservedAt,
				RunningStateObservedAt: job.RunningStateObservedAt,
			})
		}
	}
	sort.SliceStable(result.Records, func(i, j int) bool {
		if result.Records[i].ClusterID != result.Records[j].ClusterID {
			return result.Records[i].ClusterID < result.Records[j].ClusterID
		}
		return result.Records[i].JobID < result.Records[j].JobID
	})
	result.Stats["risk_jobs"] = len(result.Records)
	result.NodeRiskStats["nodes"] = len(result.NodeRisks)
	if len(result.Quality) == 0 {
		result.Quality = append(result.Quality, extensions.DataQuality{Status: "ok", Scope: models.JSONB{"trend_window_seconds": int(parsedConfig.TrendWindow / time.Second), "forecast_seconds": int(parsedConfig.Forecast / time.Second)}})
	}
	return result, nil
}

type slurmOOMRiskNotificationFormatter struct{}

func NewSlurmOOMRiskNotificationFormatter() extensions.SlurmOOMRiskNotificationFormatter {
	return &slurmOOMRiskNotificationFormatter{}
}

func (formatter *slurmOOMRiskNotificationFormatter) Format(_ context.Context, request extensions.EvaluationRequest, findings []extensions.Finding) ([]extensions.NotificationRequest, error) {
	if formatter == nil {
		return nil, fmt.Errorf("slurm OOM risk notification formatter is required")
	}
	notification := configObjectFromJSONB(request.Config, "notification")
	channelKey := configString(notification, "channel_key", "")
	connectorKey := configString(notification, "email_connector_key", "")
	subject := configString(notification, "subject", "Slurm 作业内存耗尽风险预警")
	contentType := configString(notification, "content_type", "text/plain; charset=UTF-8")
	if channelKey == "" || connectorKey == "" {
		return nil, fmt.Errorf("slurm OOM risk notification channel and email connector are required")
	}
	policy := configObjectFromJSONB(request.Config, "policy")
	trend := time.Duration(configInt(policy, "trend_window_seconds", 600)) * time.Second
	forecast := time.Duration(configInt(policy, "forecast_seconds", 2400)) * time.Second
	cooldown := configInt(policy, "cooldown_seconds", 43200)

	type group struct {
		clusterCode string
		user        string
		findings    []extensions.Finding
	}
	groups := map[string]*group{}
	for _, finding := range findings {
		user := strings.TrimSpace(finding.Identity.SubjectKey)
		if user == "" {
			return nil, fmt.Errorf("slurm OOM risk finding %s has no user", finding.DedupKey)
		}
		clusterCode := extensionText(finding.Evidence["cluster_code"])
		if clusterCode == "" {
			clusterCode = fmt.Sprintf("cluster-%d", finding.Identity.ClusterID)
		}
		key := fmt.Sprintf("%d:%s", finding.Identity.ClusterID, user)
		if groups[key] == nil {
			groups[key] = &group{clusterCode: clusterCode, user: user}
		}
		groups[key].findings = append(groups[key].findings, finding)
	}
	groupKeys := make([]string, 0, len(groups))
	for key := range groups {
		groupKeys = append(groupKeys, key)
	}
	sort.Strings(groupKeys)
	result := make([]extensions.NotificationRequest, 0, len(groupKeys))
	for _, groupKey := range groupKeys {
		item := groups[groupKey]
		sort.SliceStable(item.findings, func(i, j int) bool { return item.findings[i].DisplayID < item.findings[j].DisplayID })
		jobs := make([]slurmOOMContentJob, 0, len(item.findings))
		findingKeys := make([]string, 0, len(item.findings))
		for _, finding := range item.findings {
			job, err := slurmOOMContentJobFromFinding(finding)
			if err != nil {
				return nil, err
			}
			jobs = append(jobs, job)
			findingKeys = append(findingKeys, finding.DedupKey)
		}
		sort.Strings(findingKeys)
		digest := sha256.Sum256([]byte(strings.Join(findingKeys, "\x00")))
		content := slurmOOMRiskContentForJobs(item.clusterCode, item.user, jobs, trend, forecast)
		result = append(result, extensions.NotificationRequest{
			ExtensionKey: request.ExtensionKey,
			RuleKey:      "slurm-oom-risk", GroupKey: groupKey,
			IdempotencyKey: fmt.Sprintf("slurm-oom-risk:v2:%x", digest[:]),
			FindingKeys:    findingKeys,
			Recipients:     []extensions.RecipientRef{{Type: "user", Key: item.user}},
			Subject:        fmt.Sprintf("%s（%d 个作业）", subject, len(jobs)),
			Content:        content, ContentType: contentType,
			RepeatIntervalSeconds: cooldown,
			Metadata:              models.JSONB{"channel_key": channelKey, "email_connector_key": connectorKey, "cluster_id": item.findings[0].Identity.ClusterID, "user": item.user},
		})
	}
	return result, nil
}

type slurmOOMContentNode struct {
	Node                     string
	PredictedGrowthBytes     float64
	CurrentMemoryBytes       *float64
	NodeMemoryUsageRatio     *float64
	NodeMemoryAvailableBytes *float64
}

type slurmOOMContentJob struct {
	JobID     string
	JobName   string
	Partition string
	Nodes     []slurmOOMContentNode
}

func slurmOOMContentJobFromFinding(finding extensions.Finding) (slurmOOMContentJob, error) {
	evidence := finding.Evidence
	job := slurmOOMContentJob{
		JobID:     firstNonEmpty(extensionText(evidence["job_id"]), finding.DisplayID, finding.Identity.ObjectKey),
		JobName:   extensionText(evidence["job_name"]),
		Partition: extensionText(evidence["partition"]),
	}
	if job.JobID == "" || job.JobName == "" || job.Partition == "" {
		return slurmOOMContentJob{}, fmt.Errorf("slurm OOM risk finding %s has incomplete job evidence", finding.DedupKey)
	}
	rawNodes, ok := evidence["risk_nodes"].([]any)
	if !ok {
		if typed, typedOK := evidence["risk_nodes"].([]map[string]any); typedOK {
			rawNodes = make([]any, len(typed))
			for index := range typed {
				rawNodes[index] = typed[index]
			}
		}
	}
	for _, raw := range rawNodes {
		nodeMap, ok := raw.(map[string]any)
		if !ok {
			if typed, typedOK := raw.(models.JSONB); typedOK {
				nodeMap = map[string]any(typed)
			} else {
				continue
			}
		}
		node := slurmOOMContentNode{Node: extensionText(nodeMap["node"])}
		if node.Node == "" {
			continue
		}
		if value, valid := extensionFloat(nodeMap["predicted_growth_bytes"]); valid {
			node.PredictedGrowthBytes = value
		}
		if value, valid := extensionFloat(nodeMap["current_memory_bytes"]); valid {
			node.CurrentMemoryBytes = &value
		}
		if value, valid := extensionFloat(nodeMap["node_memory_usage_ratio"]); valid {
			node.NodeMemoryUsageRatio = &value
		}
		if value, valid := extensionFloat(nodeMap["node_memory_available_bytes"]); valid {
			node.NodeMemoryAvailableBytes = &value
		}
		job.Nodes = append(job.Nodes, node)
	}
	if len(job.Nodes) == 0 {
		return slurmOOMContentJob{}, fmt.Errorf("slurm OOM risk finding %s has no risk nodes", finding.DedupKey)
	}
	sort.SliceStable(job.Nodes, func(i, j int) bool { return job.Nodes[i].Node < job.Nodes[j].Node })
	return job, nil
}

func slurmOOMRiskContentForJobs(clusterCode, user string, jobs []slurmOOMContentJob, trend, forecast time.Duration) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "您好，\n\n")
	fmt.Fprintf(&builder, "系统检测到以下仍在运行的 Slurm 作业存在内存耗尽风险预警。\n")
	fmt.Fprintf(&builder, "这不是已经发生 OOM，而是根据最近 %s 的内存持续增长趋势，预测未来 %s 可能出现内存不足。\n\n", slurmOOMDurationText(trend), slurmOOMDurationText(forecast))
	fmt.Fprintf(&builder, "集群：%s\n用户：%s\n\n", clusterCode, user)

	sort.SliceStable(jobs, func(i, j int) bool { return jobs[i].JobID < jobs[j].JobID })
	for index, job := range jobs {
		if index > 0 {
			builder.WriteString("\n")
		}
		fmt.Fprintf(&builder, "作业 %d：\n", index+1)
		fmt.Fprintf(&builder, "JobID：%s\n", job.JobID)
		fmt.Fprintf(&builder, "JobName：%s\n", nonEmptySlurmOOMText(job.JobName))
		fmt.Fprintf(&builder, "Partition：%s\n", nonEmptySlurmOOMText(job.Partition))
		builder.WriteString("风险节点：")
		nodes := make([]string, 0, len(job.Nodes))
		for _, node := range job.Nodes {
			nodes = append(nodes, node.Node)
		}
		builder.WriteString(strings.Join(nodes, ", "))
		builder.WriteString("\n")
		for _, node := range job.Nodes {
			fmt.Fprintf(&builder, "- %s：预测增长 %s", node.Node, slurmOOMBytesText(node.PredictedGrowthBytes))
			if node.CurrentMemoryBytes != nil {
				fmt.Fprintf(&builder, "，当前作业内存 %s", slurmOOMBytesText(*node.CurrentMemoryBytes))
			} else {
				builder.WriteString("，当前作业内存 未提供")
			}
			if node.NodeMemoryUsageRatio != nil {
				fmt.Fprintf(&builder, "，节点内存使用率 %.2f%%", *node.NodeMemoryUsageRatio*100)
			}
			if node.NodeMemoryAvailableBytes != nil {
				fmt.Fprintf(&builder, "，节点可用内存 %s", slurmOOMBytesText(*node.NodeMemoryAvailableBytes))
			}
			builder.WriteString("\n")
		}
	}
	builder.WriteString("\n建议检查作业内存使用情况、程序是否持续增长，以及申请的内存资源是否合理。")
	builder.WriteString("\n此通知由系统自动发送，请勿直接回复。")
	return builder.String()
}
