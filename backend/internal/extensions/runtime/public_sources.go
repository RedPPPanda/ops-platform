package runtime

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

type PostgresJobHealthDataSource struct{ db *gorm.DB }

func NewPostgresJobHealthDataSource(db *gorm.DB) *PostgresJobHealthDataSource {
	return &PostgresJobHealthDataSource{db: db}
}

func (source *PostgresJobHealthDataSource) Query(ctx context.Context, query extensions.JobHealthQuery) (extensions.JobHealthQueryResult, error) {
	if source == nil || source.db == nil {
		return extensions.JobHealthQueryResult{}, fmt.Errorf("job health data source database is required")
	}
	now := query.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	maxAge := query.MaxAge
	if maxAge <= 0 {
		maxAge = 5 * time.Minute
	}
	ruleKeys := cleanStrings(query.RuleKeys)
	ruleQuery := source.db.WithContext(ctx).Where("enabled = ?", true)
	if len(ruleKeys) > 0 {
		ruleQuery = ruleQuery.Where("key IN ? OR definition_key IN ?", ruleKeys, ruleKeys)
	}
	var rules []models.AlertRule
	if err := ruleQuery.Find(&rules).Error; err != nil {
		return extensions.JobHealthQueryResult{}, err
	}
	if len(rules) == 0 {
		return extensions.JobHealthQueryResult{Quality: []extensions.DataQuality{{Status: extensions.DataQualityMissing, Code: "rules_not_found", Message: "no enabled job-health rules matched"}}}, nil
	}
	ruleIDs := make([]uint, 0, len(rules))
	ruleByID := make(map[uint]models.AlertRule, len(rules))
	for _, rule := range rules {
		ruleIDs = append(ruleIDs, rule.ID)
		ruleByID[rule.ID] = rule
	}
	eventQuery := source.db.WithContext(ctx).Where("alert_rule_id IN ? AND status = ?", ruleIDs, "firing")
	if clusters := cleanStrings(query.ClusterCodes); len(clusters) > 0 {
		var rows []models.Cluster
		if err := source.db.WithContext(ctx).Where("code IN ?", clusters).Find(&rows).Error; err != nil {
			return extensions.JobHealthQueryResult{}, err
		}
		ids := make([]uint, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		if len(ids) == 0 {
			return extensions.JobHealthQueryResult{Quality: []extensions.DataQuality{{Status: extensions.DataQualityOK, Code: "no_clusters_matched"}}}, nil
		}
		eventQuery = eventQuery.Where("cluster_id IN ?", ids)
	}
	var events []models.AlertEvent
	if err := eventQuery.Order("cluster_id ASC, id ASC").Find(&events).Error; err != nil {
		return extensions.JobHealthQueryResult{}, err
	}
	jobsByKey, err := source.currentJobs(ctx, events)
	if err != nil {
		return extensions.JobHealthQueryResult{}, err
	}
	result := extensions.JobHealthQueryResult{Stats: models.JSONB{"events": len(events)}}
	for _, event := range events {
		jobID := eventJobID(event)
		job, ok := jobsByKey[jobIdentity(event.ClusterID, jobID)]
		if jobID == "" || !ok || !job.Active || job.Terminal || !strings.EqualFold(strings.TrimSpace(job.State), "RUNNING") || strings.TrimSpace(job.User) == "" || (!job.LastSeenAt.IsZero() && now.Sub(job.LastSeenAt) > maxAge) {
			continue
		}
		observed := event.LastFiredAt
		if observed.IsZero() {
			observed = event.UpdatedAt
		}
		result.Records = append(result.Records, extensions.JobHealthAlertRecord{Rule: ruleByID[event.AlertRuleID], Event: event, Job: job, JobID: jobID, ObservedAt: observed})
	}
	result.Stats["records"] = len(result.Records)
	result.Quality = []extensions.DataQuality{{Status: extensions.DataQualityOK}}
	return result, nil
}

func (source *PostgresJobHealthDataSource) currentJobs(ctx context.Context, events []models.AlertEvent) (map[string]models.JobCurrent, error) {
	if len(events) == 0 {
		return map[string]models.JobCurrent{}, nil
	}
	clusterIDs := make([]uint, 0, len(events))
	jobIDs := make([]string, 0, len(events))
	seenClusters, seenJobs := map[uint]struct{}{}, map[string]struct{}{}
	for _, event := range events {
		if _, ok := seenClusters[event.ClusterID]; !ok {
			seenClusters[event.ClusterID] = struct{}{}
			clusterIDs = append(clusterIDs, event.ClusterID)
		}
		if jobID := eventJobID(event); jobID != "" {
			if _, ok := seenJobs[jobID]; !ok {
				seenJobs[jobID] = struct{}{}
				jobIDs = append(jobIDs, jobID)
			}
		}
	}
	var jobs []models.JobCurrent
	if len(jobIDs) == 0 || len(clusterIDs) == 0 {
		return map[string]models.JobCurrent{}, nil
	}
	if err := source.db.WithContext(ctx).Preload("Cluster").Where("cluster_id IN ? AND job_id IN ?", clusterIDs, jobIDs).Find(&jobs).Error; err != nil {
		return nil, err
	}
	result := make(map[string]models.JobCurrent, len(jobs))
	for _, job := range jobs {
		result[jobIdentity(job.ClusterID, job.JobID)] = job
	}
	return result, nil
}

type PostgresStorageQuotaDataSource struct{ db *gorm.DB }

func NewPostgresStorageQuotaDataSource(db *gorm.DB) *PostgresStorageQuotaDataSource {
	return &PostgresStorageQuotaDataSource{db: db}
}

func (source *PostgresStorageQuotaDataSource) Query(ctx context.Context, query extensions.StorageQuotaAlertQuery) (extensions.StorageQuotaAlertQueryResult, error) {
	if source == nil || source.db == nil {
		return extensions.StorageQuotaAlertQueryResult{}, fmt.Errorf("storage quota data source database is required")
	}
	now := query.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	maxAge := query.MaxAge
	if maxAge <= 0 {
		maxAge = 15 * time.Minute
	}
	dbQuery := source.db.WithContext(ctx).Preload("Cluster").Where("object_type = ? AND last_collected_at >= ?", "user", now.Add(-maxAge))
	if clusters := cleanStrings(query.ClusterCodes); len(clusters) > 0 {
		var rows []models.Cluster
		if err := source.db.WithContext(ctx).Where("code IN ?", clusters).Find(&rows).Error; err != nil {
			return extensions.StorageQuotaAlertQueryResult{}, err
		}
		ids := make([]uint, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		if len(ids) == 0 {
			return extensions.StorageQuotaAlertQueryResult{Quality: []extensions.DataQuality{{Status: extensions.DataQualityOK, Code: "no_clusters_matched"}}}, nil
		}
		dbQuery = dbQuery.Where("cluster_id IN ?", ids)
	}
	var samples []models.StorageQuotaSample
	if err := dbQuery.Order("cluster_id, filesystem, fileset, object_name").Find(&samples).Error; err != nil {
		return extensions.StorageQuotaAlertQueryResult{}, err
	}
	result := extensions.StorageQuotaAlertQueryResult{Stats: models.JSONB{"samples": 0}}
	for _, sample := range samples {
		if query.Filesystem != "" && sample.Filesystem != query.Filesystem || query.Fileset != "" && sample.Fileset != query.Fileset {
			continue
		}
		if query.QuotaScope != "" && !strings.EqualFold(jsonLabel(sample.Labels, "quota_scope"), query.QuotaScope) {
			continue
		}
		ratio := quotaRatio(sample)
		if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 {
			continue
		}
		observed := sample.LastCollectedAt
		if observed.IsZero() {
			observed = sample.ObservedAt
		}
		result.Records = append(result.Records, extensions.StorageQuotaAlertRecord{Sample: sample, Ratio: ratio, ObservedAt: observed, IdentityKey: strings.Join([]string{sample.Filesystem, sample.Fileset, sample.ObjectName}, "\x00")})
	}
	result.Stats["samples"] = len(result.Records)
	result.Quality = []extensions.DataQuality{{Status: extensions.DataQualityOK}}
	return result, nil
}

type PostgresSlurmOOMRiskDataSource struct{ db *gorm.DB }

func NewPostgresSlurmOOMRiskDataSource(db *gorm.DB) *PostgresSlurmOOMRiskDataSource {
	return &PostgresSlurmOOMRiskDataSource{db: db}
}

func (source *PostgresSlurmOOMRiskDataSource) Query(ctx context.Context, query extensions.SlurmOOMRiskQuery) (extensions.SlurmOOMRiskQueryResult, error) {
	if source == nil || source.db == nil {
		return extensions.SlurmOOMRiskQueryResult{}, fmt.Errorf("Slurm OOM data source database is required")
	}
	// The public adapter consumes the existing normalized job read model. It
	// only promotes explicitly OOM-marked active jobs; a missing risk signal is
	// reported as an empty, healthy evaluation rather than a false alert.
	var jobs []models.JobCurrent
	if err := source.db.WithContext(ctx).Preload("Cluster").Where("active = ? AND terminal = ? AND upper(state) = ? AND lower(health) IN ?", true, false, "RUNNING", []string{"oom", "out_of_memory"}).Find(&jobs).Error; err != nil {
		return extensions.SlurmOOMRiskQueryResult{}, err
	}
	result := extensions.SlurmOOMRiskQueryResult{Stats: models.JSONB{"jobs": len(jobs)}, Quality: []extensions.DataQuality{{Status: extensions.DataQualityOK}}}
	for _, job := range jobs {
		observed := job.LastObservedAt
		if observed.IsZero() {
			observed = job.LastSeenAt
		}
		result.Records = append(result.Records, extensions.SlurmOOMRiskRecord{ClusterID: job.ClusterID, ClusterCode: job.Cluster.Code, JobID: job.JobID, User: job.User, JobName: job.JobName, Partition: job.Partition, ObservedAt: observed})
	}
	return result, nil
}

func eventJobID(event models.AlertEvent) string {
	for _, key := range []string{"array_display_id", "job_id"} {
		if value := strings.TrimSpace(fmt.Sprint(event.Labels[key])); value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}

func jobIdentity(clusterID uint, jobID string) string {
	return fmt.Sprintf("%d:%s", clusterID, strings.TrimSpace(jobID))
}

func cleanStrings(values []string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func quotaRatio(sample models.StorageQuotaSample) float64 {
	if sample.BlockUsageRatio != nil {
		return *sample.BlockUsageRatio
	}
	if sample.BlockUsageBytes == nil || sample.BlockLimitBytes == nil || *sample.BlockLimitBytes <= 0 {
		return math.NaN()
	}
	return *sample.BlockUsageBytes / *sample.BlockLimitBytes
}

func jsonLabel(labels models.JSONB, key string) string {
	if labels == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(labels[key]))
}
