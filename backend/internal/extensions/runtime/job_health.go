package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/automation"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

// PostgresJobHealthDataSource is the platform adapter for the existing alert
// event and current-job read models. It performs all freshness and identity
// checks before a Provider sees a record.
type PostgresJobHealthDataSource struct {
	db *gorm.DB
}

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
	ruleKeys := trimStrings(query.RuleKeys)
	var rules []models.AlertRule
	ruleQuery := source.db.WithContext(ctx).Where("enabled = ?", true)
	if len(ruleKeys) > 0 {
		ruleQuery = ruleQuery.Where("key IN ? OR definition_key IN ?", ruleKeys, ruleKeys)
	}
	if err := ruleQuery.Find(&rules).Error; err != nil {
		return extensions.JobHealthQueryResult{}, err
	}
	if len(rules) == 0 {
		return extensions.JobHealthQueryResult{
			Quality: []extensions.DataQuality{{Status: "partial", Code: "rules_not_found", Message: "no enabled job-health rules matched the extension configuration"}},
		}, nil
	}
	ruleIDs := make([]uint, 0, len(rules))
	ruleByID := make(map[uint]models.AlertRule, len(rules))
	for _, rule := range rules {
		ruleIDs = append(ruleIDs, rule.ID)
		ruleByID[rule.ID] = rule
	}
	eventQuery := source.db.WithContext(ctx).Where("alert_rule_id IN ? AND status = ?", ruleIDs, "firing")
	clusterCodes := trimStrings(query.ClusterCodes)
	if len(clusterCodes) > 0 {
		var clusters []models.Cluster
		if err := source.db.WithContext(ctx).Where("code IN ?", clusterCodes).Find(&clusters).Error; err != nil {
			return extensions.JobHealthQueryResult{}, err
		}
		clusterIDs := make([]uint, 0, len(clusters))
		for _, cluster := range clusters {
			clusterIDs = append(clusterIDs, cluster.ID)
		}
		if len(clusterIDs) == 0 {
			return extensions.JobHealthQueryResult{Stats: models.JSONB{"events": 0, "records": 0, "skipped": 0}, Quality: []extensions.DataQuality{{Status: "ok", Code: "no_clusters_matched"}}}, nil
		}
		eventQuery = eventQuery.Where("cluster_id IN ?", clusterIDs)
	}
	var events []models.AlertEvent
	if err := eventQuery.Order("cluster_id ASC, id ASC").Find(&events).Error; err != nil {
		return extensions.JobHealthQueryResult{}, err
	}
	jobsByKey, err := source.loadCurrentJobs(ctx, events)
	if err != nil {
		return extensions.JobHealthQueryResult{}, err
	}
	result := extensions.JobHealthQueryResult{
		Stats: models.JSONB{"events": len(events), "records": 0, "skipped": 0},
	}
	skipped := 0
	for _, event := range events {
		jobID := stableJobID(event)
		job, found := jobsByKey[jobHealthIdentity(event.ClusterID, jobID)]
		if jobID == "" || !found || !eligibleRunningJob(job, now, maxAge) {
			skipped++
			continue
		}
		observedAt := event.LastFiredAt
		if observedAt.IsZero() {
			observedAt = event.UpdatedAt
		}
		if observedAt.IsZero() {
			observedAt = now
		}
		result.Records = append(result.Records, extensions.JobHealthAlertRecord{Rule: ruleByID[event.AlertRuleID], Event: event, Job: job, JobID: jobID, ObservedAt: observedAt})
	}
	result.Stats["skipped"] = skipped
	result.Stats["records"] = len(result.Records)
	if skipped > 0 {
		result.Quality = append(result.Quality, extensions.DataQuality{Status: "partial", Code: "job_context_unavailable", Message: fmt.Sprintf("%d active alert event(s) had missing, non-running, or stale job data", skipped)})
	} else {
		result.Quality = append(result.Quality, extensions.DataQuality{Status: "ok", Scope: models.JSONB{"max_data_age_seconds": int(maxAge / time.Second)}})
	}
	return result, nil
}

func (source *PostgresJobHealthDataSource) loadCurrentJobs(ctx context.Context, events []models.AlertEvent) (map[string]models.JobCurrent, error) {
	if len(events) == 0 {
		return map[string]models.JobCurrent{}, nil
	}
	clusterIDs := make([]uint, 0)
	jobIDs := make([]string, 0)
	seen := map[uint]struct{}{}
	seenJobIDs := map[string]struct{}{}
	for _, event := range events {
		if _, exists := seen[event.ClusterID]; exists {
			// Keep collecting stable job IDs even when another event already
			// established this cluster in the query scope.
		} else {
			seen[event.ClusterID] = struct{}{}
			clusterIDs = append(clusterIDs, event.ClusterID)
		}
		jobID := stableJobID(event)
		if jobID == "" {
			continue
		}
		if _, exists := seenJobIDs[jobID]; exists {
			continue
		}
		seenJobIDs[jobID] = struct{}{}
		jobIDs = append(jobIDs, jobID)
	}
	if len(jobIDs) == 0 {
		return map[string]models.JobCurrent{}, nil
	}
	var jobs []models.JobCurrent
	if err := source.db.WithContext(ctx).Preload("Cluster").Where("cluster_id IN ? AND job_id IN ?", clusterIDs, jobIDs).Find(&jobs).Error; err != nil {
		return nil, err
	}
	result := make(map[string]models.JobCurrent, len(jobs))
	for _, job := range jobs {
		result[jobHealthIdentity(job.ClusterID, job.JobID)] = job
	}
	return result, nil
}

// PostgresJobHealthNotificationFormatter contains the platform-owned content
// and grouping adapter for the former automation workflow.
type PostgresJobHealthNotificationFormatter struct {
	db *gorm.DB
}

func NewPostgresJobHealthNotificationFormatter(db *gorm.DB) *PostgresJobHealthNotificationFormatter {
	return &PostgresJobHealthNotificationFormatter{db: db}
}

func (formatter *PostgresJobHealthNotificationFormatter) Format(ctx context.Context, request extensions.EvaluationRequest, findings []extensions.Finding) ([]extensions.NotificationRequest, error) {
	if formatter == nil || formatter.db == nil {
		return nil, fmt.Errorf("job health notification formatter database is required")
	}
	if len(findings) == 0 {
		return nil, nil
	}
	notification := jsonObject(request.Config["notification"])
	channelKey := firstNonEmpty(strings.TrimSpace(fmt.Sprint(notification["channel_key"])))
	if channelKey == "" || channelKey == "<nil>" {
		return nil, fmt.Errorf("job health notification channel_key is required")
	}
	contentType := firstNonEmpty(strings.TrimSpace(fmt.Sprint(notification["content_type"])), "text/plain; charset=UTF-8")
	subject := firstNonEmpty(strings.TrimSpace(fmt.Sprint(notification["subject"])), "作业资源使用提醒")
	jobByKey, err := formatter.loadCurrentJobsForFindings(ctx, findings)
	if err != nil {
		return nil, err
	}
	groups := map[string][]automation.JobHealthNotificationItem{}
	findingByGroup := map[string][]string{}
	for _, finding := range findings {
		job, ok := jobByKey[jobHealthIdentity(finding.Identity.ClusterID, finding.Identity.ObjectKey)]
		if !ok || strings.TrimSpace(job.User) == "" {
			return nil, fmt.Errorf("job health job context disappeared for %s", finding.DedupKey)
		}
		observedAt := finding.ObservedAt
		if raw := jsonObject(finding.Evidence)["observed_at"]; raw != nil {
			if parsed, parseErr := parseTimeValue(raw); parseErr == nil {
				observedAt = parsed
			}
		}
		item, buildErr := automation.BuildJobHealthNotificationItem(formatter.db, job, finding.RuleKey, observedAt, request.Now, finding.DedupKey)
		if buildErr != nil {
			return nil, buildErr
		}
		groupKey := fmt.Sprintf("%d:%s", finding.Identity.ClusterID, strings.ToLower(strings.TrimSpace(job.User)))
		groups[groupKey] = append(groups[groupKey], item)
		findingByGroup[groupKey] = append(findingByGroup[groupKey], finding.DedupKey)
	}
	groupKeys := make([]string, 0, len(groups))
	for key := range groups {
		groupKeys = append(groupKeys, key)
	}
	sort.Strings(groupKeys)
	policy := extensions.NotificationPolicyFromConfig(request.Config)
	result := make([]extensions.NotificationRequest, 0, len(groupKeys))
	for _, groupKey := range groupKeys {
		items := groups[groupKey]
		sort.SliceStable(items, func(i, j int) bool { return items[i].JobID < items[j].JobID })
		keys := append([]string(nil), findingByGroup[groupKey]...)
		sort.Strings(keys)
		groupDigest := sha256.Sum256([]byte(strings.Join(keys, "\x00")))
		formattedSubject, content, images := automation.BuildJobHealthNotification(items, subject, contentType)
		inlineImages := make([]extensions.NotificationInlineImage, 0, len(images))
		for _, image := range images {
			inlineImages = append(inlineImages, extensions.NotificationInlineImage{ContentID: image.ContentID, Filename: image.Filename, MimeType: image.MimeType, Data: image.Data})
		}
		parts := strings.SplitN(groupKey, ":", 2)
		clusterID, user := parts[0], parts[1]
		result = append(result, extensions.NotificationRequest{
			ExtensionKey:          request.ExtensionKey,
			RuleKey:               "job-health",
			GroupKey:              groupKey,
			IdempotencyKey:        fmt.Sprintf("job-health-alert:v1:group:%s:%s", clusterID, hex.EncodeToString(groupDigest[:])),
			FindingKeys:           keys,
			Recipients:            []extensions.RecipientRef{{Type: "user", Key: user}},
			Subject:               formattedSubject,
			Content:               content,
			ContentType:           contentType,
			RepeatIntervalSeconds: int(policy.Cooldown / time.Second),
			InlineImages:          inlineImages,
			Metadata: models.JSONB{
				"channel_key": channelKey, "email_connector_key": strings.TrimSpace(fmt.Sprint(notification["email_connector_key"])),
				"cluster_id": clusterID, "user": user,
			},
		})
	}
	return result, nil
}

func (formatter *PostgresJobHealthNotificationFormatter) loadCurrentJobsForFindings(ctx context.Context, findings []extensions.Finding) (map[string]models.JobCurrent, error) {
	clusterIDs := map[uint]struct{}{}
	jobIDs := map[string]struct{}{}
	for _, finding := range findings {
		clusterIDs[finding.Identity.ClusterID] = struct{}{}
		jobIDs[finding.Identity.ObjectKey] = struct{}{}
	}
	clusters := make([]uint, 0, len(clusterIDs))
	for clusterID := range clusterIDs {
		clusters = append(clusters, clusterID)
	}
	ids := make([]string, 0, len(jobIDs))
	for jobID := range jobIDs {
		ids = append(ids, jobID)
	}
	var jobs []models.JobCurrent
	if err := formatter.db.WithContext(ctx).Preload("Cluster").Where("cluster_id IN ? AND job_id IN ?", clusters, ids).Find(&jobs).Error; err != nil {
		return nil, err
	}
	result := make(map[string]models.JobCurrent, len(jobs))
	for _, job := range jobs {
		result[jobHealthIdentity(job.ClusterID, job.JobID)] = job
	}
	return result, nil
}

func stableJobID(event models.AlertEvent) string {
	labels := event.Labels
	for _, key := range []string{"array_display_id", "job_id"} {
		if value := strings.TrimSpace(fmt.Sprint(labels[key])); value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}

func eligibleRunningJob(job models.JobCurrent, now time.Time, maxAge time.Duration) bool {
	if !job.Active || job.Terminal || !strings.EqualFold(strings.TrimSpace(job.State), "RUNNING") || strings.TrimSpace(job.User) == "" {
		return false
	}
	return !job.LastSeenAt.IsZero() && (maxAge <= 0 || now.Sub(job.LastSeenAt) <= maxAge)
}

func jobHealthIdentity(clusterID uint, jobID string) string {
	return fmt.Sprintf("%d:%s", clusterID, strings.TrimSpace(jobID))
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

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}

func parseTimeValue(raw any) (time.Time, error) {
	switch typed := raw.(type) {
	case time.Time:
		return typed, nil
	case string:
		return time.Parse(time.RFC3339Nano, strings.TrimSpace(typed))
	default:
		return time.Time{}, fmt.Errorf("unsupported time value %T", raw)
	}
}

func trimStrings(values []string) []string {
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
