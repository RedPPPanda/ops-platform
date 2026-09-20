package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math"
	"net/mail"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const slurmOOMDevelopmentEmail = "jiahao@runyuchina.com"

type SlurmOOMRiskEvaluationResult struct {
	Clusters        int
	RiskJobs        int
	EligibleJobs    int
	Sent            int
	CooldownSkipped int
	RetrySkipped    int
	Failed          int
	Invalid         int
	QueryFailed     int
}

type slurmOOMRiskConfig struct {
	RiskTemplate             string
	RunningStateTemplate     string
	CoverageTemplate         string
	CurrentMemoryTemplate    string
	NodeUsageTemplate        string
	NodeAvailableTemplate    string
	NodeOOMKillTemplate      string
	NodeRiskMemoryTemplate   string
	NodeRiskRunningTemplate  string
	NodeRiskNodeInfoTemplate string
	NodeRiskJobInfoTemplate  string
	TrendWindow              time.Duration
	Forecast                 time.Duration
	MemoryUsageThreshold     float64
	MaxSampleAge             time.Duration
	HistoryTolerance         time.Duration
	Cooldown                 time.Duration
	RetryInterval            time.Duration
	ClaimLease               time.Duration
	CleanupRetention         time.Duration
	CleanupBatchSize         int
	Enabled                  bool
	ShadowEnabled            bool
	ChannelKey               string
	EmailConnectorKey        string
	Subject                  string
	ContentType              string
}

type slurmOOMClusterSource struct {
	Cluster    models.Cluster
	DataSource models.DataSource
}

type slurmOOMRiskNode struct {
	Node                     string
	Instance                 string
	InternalJobID            string
	PredictedGrowthBytes     float64
	CurrentMemoryBytes       *float64
	NodeMemoryUsageRatio     *float64
	NodeMemoryAvailableBytes *float64
	ObservedAt               time.Time
}

type slurmOOMRiskJob struct {
	ClusterID              uint
	ClusterCode            string
	JobID                  string
	User                   string
	InternalJobIDs         map[string]struct{}
	JobName                string
	Partition              string
	Nodes                  map[string]slurmOOMRiskNode
	ObservedAt             time.Time
	RunningStateObservedAt time.Time
}

type slurmOOMRunningJob struct {
	InternalJobID        string
	JobID                string
	User                 string
	JobName              string
	Partition            string
	AllocatedNodes       map[string]struct{}
	AllocationKnown      bool
	AllocationObservedAt time.Time
	ObservedAt           time.Time
	Ambiguous            bool
}

type slurmOOMClaim struct {
	ClusterID   uint
	ClusterCode string
	User        string
	BatchKey    string
	ClaimID     string
	Jobs        []*slurmOOMRiskJob
}

type slurmOOMClaimDecision struct {
	Claim           *slurmOOMClaim
	CooldownSkipped int
	RetrySkipped    int
}

type slurmOOMNotificationGroup struct {
	Source slurmOOMClusterSource
	User   string
	Jobs   []*slurmOOMRiskJob
}

type slurmOOMMetricSample struct {
	Value      float64
	ObservedAt time.Time
}

type slurmOOMClusterEvaluation struct {
	Jobs            map[string]*slurmOOMRiskJob
	Rejected        map[string]struct{}
	Invalid         int
	NodeRisks       []extensions.SlurmOOMNodeRiskRecord
	NodeRiskStats   models.JSONB
	NodeRiskQuality []extensions.DataQuality
}

func parseSlurmOOMRiskConfig(config models.JSONB) (slurmOOMRiskConfig, error) {
	query := configObjectFromJSONB(config, "query")
	policy := configObjectFromJSONB(config, "policy")
	notification := configObjectFromJSONB(config, "notification")
	shadow := configObjectFromJSONB(config, "shadow")
	result := slurmOOMRiskConfig{
		RiskTemplate:             configString(query, "risk_template", ""),
		RunningStateTemplate:     configString(query, "running_state_template", ""),
		CoverageTemplate:         configString(query, "coverage_template", ""),
		CurrentMemoryTemplate:    configString(query, "current_memory_template", ""),
		NodeUsageTemplate:        configString(query, "node_usage_template", ""),
		NodeAvailableTemplate:    configString(query, "node_available_template", ""),
		NodeOOMKillTemplate:      configString(query, "node_oom_kill_template", "max by (instance) (node_ext_node_vmstat_oom_kill{cluster=\"$cluster\"})"),
		NodeRiskMemoryTemplate:   configString(query, "node_risk_memory_template", "max by (instance, job_id, array_display_id, user) (node_ext_slurm_job_cgroup_memory_current_bytes{cluster=\"$cluster\"})"),
		NodeRiskRunningTemplate:  configString(query, "node_risk_running_state_template", "max by (job_id, array_display_id, user, job_name, partition) (cluster_ext_slurm_job_state{cluster=\"$cluster\", state=\"running\"} == 1)"),
		NodeRiskNodeInfoTemplate: configString(query, "node_risk_node_info_template", "max by (instance, node) (node_ext_slurm_node_info{cluster=\"$cluster\"})"),
		NodeRiskJobInfoTemplate:  configString(query, "node_risk_job_info_template", "max by (job_id, array_display_id, array_job_id, array_task_id, user, job_name, partition, reason) (cluster_ext_slurm_job_info{cluster=\"$cluster\", state=\"running\"})"),
		TrendWindow:              time.Duration(configInt(policy, "trend_window_seconds", 600)) * time.Second,
		Forecast:                 time.Duration(configInt(policy, "forecast_seconds", 2400)) * time.Second,
		MemoryUsageThreshold:     configFloat(policy, "memory_usage_threshold_ratio", 0.60),
		MaxSampleAge:             time.Duration(configInt(policy, "max_sample_age_seconds", 180)) * time.Second,
		HistoryTolerance:         time.Duration(configInt(policy, "history_tolerance_seconds", 60)) * time.Second,
		Cooldown:                 time.Duration(configInt(policy, "cooldown_seconds", 43200)) * time.Second,
		RetryInterval:            time.Duration(configInt(policy, "retry_interval_seconds", 900)) * time.Second,
		ClaimLease:               time.Duration(configInt(policy, "claim_lease_seconds", 900)) * time.Second,
		CleanupRetention:         time.Duration(configInt(policy, "cleanup_retention_seconds", 2592000)) * time.Second,
		CleanupBatchSize:         configInt(policy, "cleanup_batch_size", 5000),
		Enabled:                  boolFromAnyWithDefault(policy["enabled"], true),
		ShadowEnabled:            boolFromAnyWithDefault(shadow["enabled"], false),
		ChannelKey:               configString(notification, "channel_key", "ops-email"),
		EmailConnectorKey:        configString(notification, "email_connector_key", "ustc-email-lookup"),
		Subject:                  configString(notification, "subject", "Slurm 作业内存耗尽风险预警"),
		ContentType:              configString(notification, "content_type", "text/plain; charset=UTF-8"),
	}
	if result.TrendWindow <= 0 || result.Forecast <= 0 || result.MaxSampleAge <= 0 || result.HistoryTolerance < 0 || result.Cooldown < 0 || result.RetryInterval <= 0 || result.ClaimLease <= 0 || result.CleanupRetention <= 0 || result.CleanupBatchSize <= 0 {
		return slurmOOMRiskConfig{}, fmt.Errorf("invalid slurm OOM risk policy durations or cleanup batch size")
	}
	if math.IsNaN(result.MemoryUsageThreshold) || math.IsInf(result.MemoryUsageThreshold, 0) || result.MemoryUsageThreshold < 0 || result.MemoryUsageThreshold > 1 {
		return slurmOOMRiskConfig{}, fmt.Errorf("slurm OOM risk memory usage threshold must be between 0 and 1")
	}
	for key, value := range map[string]string{
		"risk_template":                    result.RiskTemplate,
		"running_state_template":           result.RunningStateTemplate,
		"coverage_template":                result.CoverageTemplate,
		"current_memory_template":          result.CurrentMemoryTemplate,
		"node_usage_template":              result.NodeUsageTemplate,
		"node_available_template":          result.NodeAvailableTemplate,
		"node_oom_kill_template":           result.NodeOOMKillTemplate,
		"node_risk_memory_template":        result.NodeRiskMemoryTemplate,
		"node_risk_running_state_template": result.NodeRiskRunningTemplate,
		"node_risk_node_info_template":     result.NodeRiskNodeInfoTemplate,
		"node_risk_job_info_template":      result.NodeRiskJobInfoTemplate,
	} {
		if strings.TrimSpace(value) == "" {
			return slurmOOMRiskConfig{}, fmt.Errorf("slurm OOM risk query.%s is required", key)
		}
	}
	if strings.TrimSpace(result.ChannelKey) == "" || strings.TrimSpace(result.EmailConnectorKey) == "" || strings.TrimSpace(result.Subject) == "" || strings.TrimSpace(result.ContentType) == "" {
		return slurmOOMRiskConfig{}, fmt.Errorf("slurm OOM risk notification configuration is incomplete")
	}
	return result, nil
}

func renderSlurmOOMQuery(template string, clusterCode string, config slurmOOMRiskConfig) string {
	query := strings.ReplaceAll(template, "${cluster}", escapePrometheusLabelValue(clusterCode))
	query = strings.ReplaceAll(query, "$cluster", escapePrometheusLabelValue(clusterCode))
	trend := promDurationLiteral(config.TrendWindow)
	forecast := promDurationLiteral(config.Forecast)
	query = strings.ReplaceAll(query, "${trend_window}", trend)
	query = strings.ReplaceAll(query, "$trend_window", trend)
	query = strings.ReplaceAll(query, "${forecast_seconds}", forecast)
	query = strings.ReplaceAll(query, "$forecast_seconds", forecast)
	threshold := strconv.FormatFloat(config.MemoryUsageThreshold, 'f', -1, 64)
	query = strings.ReplaceAll(query, "${memory_usage_threshold_ratio}", threshold)
	query = strings.ReplaceAll(query, "$memory_usage_threshold_ratio", threshold)
	return query
}

func promDurationLiteral(duration time.Duration) string {
	seconds := int64(duration / time.Second)
	if seconds <= 0 {
		return "1s"
	}
	return strconv.FormatInt(seconds, 10) + "s"
}

func slurmOOMRiskSources(db *gorm.DB, sourceConfig models.JSONB) ([]slurmOOMClusterSource, error) {
	if db == nil {
		db = database.DB
	}
	if err := SyncDataSourceConfigProjection(); err != nil {
		return nil, err
	}
	dataSourceKeys := configStringListValue(sourceConfig["data_source_keys"])
	clusterCodes := configStringListValue(sourceConfig["cluster_codes"])
	dataSourceQuery := db.Preload("Clusters").Where("definition_source = ? AND type = ?", dataSourceDefinitionSource, "prometheus").Order("id ASC")
	if len(dataSourceKeys) > 0 {
		dataSourceQuery = dataSourceQuery.Where("definition_key IN ?", dataSourceKeys)
	}
	var dataSources []models.DataSource
	if err := dataSourceQuery.Find(&dataSources).Error; err != nil {
		return nil, err
	}
	if len(dataSources) == 0 {
		return nil, fmt.Errorf("no prometheus data sources matched for slurm OOM risk alert")
	}
	allowedClusters := map[string]struct{}{}
	for _, code := range clusterCodes {
		if trimmed := strings.TrimSpace(code); trimmed != "" {
			allowedClusters[trimmed] = struct{}{}
		}
	}
	seen := map[uint]struct{}{}
	result := make([]slurmOOMClusterSource, 0)
	for _, dataSource := range dataSources {
		for _, cluster := range dataSource.Clusters {
			if len(allowedClusters) > 0 {
				if _, ok := allowedClusters[strings.TrimSpace(cluster.Code)]; !ok {
					continue
				}
			}
			if cluster.ID == 0 {
				continue
			}
			if _, ok := seen[cluster.ID]; ok {
				continue
			}
			seen[cluster.ID] = struct{}{}
			result = append(result, slurmOOMClusterSource{Cluster: cluster, DataSource: dataSource})
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("no clusters matched for slurm OOM risk alert")
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Cluster.ID != result[j].Cluster.ID {
			return result[i].Cluster.ID < result[j].Cluster.ID
		}
		return result[i].Cluster.Code < result[j].Cluster.Code
	})
	return result, nil
}

func prometheusSampleFinite(item PrometheusQueryResult) (float64, time.Time, bool) {
	value := prometheusSampleValue(item)
	observedAt := prometheusSampleTimestamp(item)
	if observedAt == nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, time.Time{}, false
	}
	return value, observedAt.UTC(), true
}

func slurmOOMMetricKey(instance, internalJobID, user string) string {
	return strings.Join([]string{strings.TrimSpace(instance), strings.TrimSpace(internalJobID), strings.TrimSpace(user)}, "\x00")
}

func slurmOOMStateKey(jobID, user string) string {
	return strings.Join([]string{strings.TrimSpace(jobID), strings.TrimSpace(user)}, "\x00")
}

func slurmOOMDisplayedJobID(labels map[string]string) string {
	if value := strings.TrimSpace(labels["array_display_id"]); value != "" {
		return value
	}
	arrayJobID := strings.TrimSpace(labels["array_job_id"])
	arrayTaskID := strings.TrimSpace(labels["array_task_id"])
	if arrayJobID != "" && arrayTaskID != "" {
		return arrayJobID + "_" + arrayTaskID
	}
	return strings.TrimSpace(labels["job_id"])
}

func slurmOOMSampleFresh(observedAt, now time.Time, maxAge time.Duration) bool {
	if observedAt.IsZero() || maxAge <= 0 {
		return false
	}
	age := now.Sub(observedAt)
	return age >= -30*time.Second && age <= maxAge
}

func slurmOOMHistorySufficient(earliest time.Time, now time.Time, window, tolerance time.Duration) bool {
	if earliest.IsZero() || window <= 0 || tolerance < 0 {
		return false
	}
	return !earliest.After(now.Add(-window + tolerance))
}

func slurmOOMStateForResult(states map[string]slurmOOMRunningJob, labels map[string]string) (slurmOOMRunningJob, bool) {
	jobID := slurmOOMDisplayedJobID(labels)
	user := strings.TrimSpace(labels["user"])
	if jobID == "" || user == "" {
		return slurmOOMRunningJob{}, false
	}
	state, ok := states[slurmOOMStateKey(jobID, user)]
	if !ok || state.Ambiguous || strings.TrimSpace(state.JobName) == "" || strings.TrimSpace(state.Partition) == "" {
		return slurmOOMRunningJob{}, false
	}
	return state, true
}

func updateSlurmOOMRunningState(states map[string]slurmOOMRunningJob, item PrometheusQueryResult, now time.Time, maxAge time.Duration) {
	value, observedAt, ok := prometheusSampleFinite(item)
	if !ok || value != 1 || !slurmOOMSampleFresh(observedAt, now, maxAge) {
		return
	}
	jobID := strings.TrimSpace(item.Metric["job_id"])
	user := strings.TrimSpace(item.Metric["user"])
	jobName := strings.TrimSpace(item.Metric["job_name"])
	partition := strings.TrimSpace(item.Metric["partition"])
	if jobID == "" || user == "" || jobName == "" || partition == "" {
		return
	}
	key := slurmOOMStateKey(jobID, user)
	existing, exists := states[key]
	if !exists || observedAt.After(existing.ObservedAt) {
		states[key] = slurmOOMRunningJob{InternalJobID: jobID, JobID: jobID, User: user, JobName: jobName, Partition: partition, ObservedAt: observedAt}
		return
	}
	if observedAt.Equal(existing.ObservedAt) && (existing.JobName != jobName || existing.Partition != partition) {
		existing.Ambiguous = true
		states[key] = existing
	}
}

// EvaluateSlurmOOMRiskAlerts evaluates the same predictive risk model used by
// the Grafana panel and delivers only durable, claimed notification batches.
// The Prometheus risk calculation is intentionally kept in configuration so
// the query remains auditable and can be adjusted without changing the
// notification state machine.
func EvaluateSlurmOOMRiskAlerts(ctx context.Context, config models.JSONB) (SlurmOOMRiskEvaluationResult, error) {
	parsedConfig, err := parseSlurmOOMRiskConfig(config)
	if err != nil {
		return SlurmOOMRiskEvaluationResult{}, err
	}
	if !parsedConfig.Enabled {
		return SlurmOOMRiskEvaluationResult{}, nil
	}

	sources, err := slurmOOMRiskSources(database.DB, configObjectFromJSONB(config, "source"))
	if err != nil {
		return SlurmOOMRiskEvaluationResult{}, err
	}

	now := time.Now().UTC()
	result := SlurmOOMRiskEvaluationResult{Clusters: len(sources)}
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return result, err
		}

		evaluation, err := evaluateSlurmOOMCluster(ctx, source, parsedConfig, now)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return result, ctxErr
			}
			result.QueryFailed++
			log.Printf("OOM_RISK_QUERY_FAILED cluster=%s error=%v", source.Cluster.Code, err)
			continue
		}
		result.Invalid += evaluation.Invalid
		result.RiskJobs += len(evaluation.Jobs)
		if len(evaluation.Jobs) == 0 {
			continue
		}

		if err := upsertSlurmOOMRiskStates(evaluation.Jobs, now); err != nil {
			return result, err
		}
		groups := groupSlurmOOMRiskJobs(source, evaluation.Jobs)
		for _, group := range groups {
			if err := ctx.Err(); err != nil {
				return result, err
			}

			decision, err := claimSlurmOOMNotificationGroup(group, parsedConfig, now)
			if err != nil {
				return result, err
			}
			result.CooldownSkipped += decision.CooldownSkipped
			result.RetrySkipped += decision.RetrySkipped
			if decision.Claim == nil {
				continue
			}
			result.EligibleJobs += len(decision.Claim.Jobs)
			log.Printf("OOM_RISK_DETECTED cluster=%s user=%s jobs=%s", decision.Claim.ClusterCode, decision.Claim.User, slurmOOMClaimJobIDs(decision.Claim))

			deliveryID, sentAt, sendErr := sendSlurmOOMRiskClaim(ctx, decision.Claim, parsedConfig)
			if sendErr != nil {
				result.Failed++
				if err := failSlurmOOMClaim(decision.Claim, sendErr, time.Now().UTC(), parsedConfig.RetryInterval); err != nil {
					return result, err
				}
				if strings.Contains(sendErr.Error(), "recipient") || strings.Contains(sendErr.Error(), "email") {
					log.Printf("OOM_RISK_RECIPIENT_UNAVAILABLE cluster=%s user=%s jobs=%s error=%v", decision.Claim.ClusterCode, decision.Claim.User, slurmOOMClaimJobIDs(decision.Claim), sendErr)
				} else {
					log.Printf("OOM_RISK_NOTIFICATION_FAILED cluster=%s user=%s jobs=%s error=%v", decision.Claim.ClusterCode, decision.Claim.User, slurmOOMClaimJobIDs(decision.Claim), sendErr)
				}
				continue
			}
			if err := finalizeSlurmOOMClaim(decision.Claim, sentAt, deliveryID); err != nil {
				return result, err
			}
			result.Sent++
			log.Printf("OOM_RISK_NOTIFICATION_SENT cluster=%s user=%s jobs=%s delivery_id=%d", decision.Claim.ClusterCode, decision.Claim.User, slurmOOMClaimJobIDs(decision.Claim), deliveryID)
		}
	}

	if err := cleanupSlurmOOMRiskStates(parsedConfig.CleanupRetention, parsedConfig.CleanupBatchSize, now); err != nil {
		return result, err
	}
	return result, nil
}

func evaluateSlurmOOMCluster(ctx context.Context, source slurmOOMClusterSource, config slurmOOMRiskConfig, now time.Time) (slurmOOMClusterEvaluation, error) {
	queries := []struct {
		name     string
		template string
	}{
		{name: "risk", template: config.RiskTemplate},
		{name: "running_state", template: config.RunningStateTemplate},
		{name: "coverage", template: config.CoverageTemplate},
		{name: "current_memory", template: config.CurrentMemoryTemplate},
		{name: "node_usage", template: config.NodeUsageTemplate},
		{name: "node_available", template: config.NodeAvailableTemplate},
	}
	responses := make(map[string]PrometheusQueryResponse, len(queries))
	for _, query := range queries {
		if err := ctx.Err(); err != nil {
			return slurmOOMClusterEvaluation{}, err
		}
		response, err := queryPrometheusAt(ctx, source.DataSource, renderSlurmOOMQuery(query.template, source.Cluster.Code, config), &now)
		if err != nil {
			return slurmOOMClusterEvaluation{}, fmt.Errorf("%s query: %w", query.name, err)
		}
		responses[query.name] = response
	}

	states := map[string]slurmOOMRunningJob{}
	for _, item := range responses["running_state"].Data.Result {
		updateSlurmOOMRunningState(states, item, now, config.MaxSampleAge)
	}

	coverage := slurmOOMTimestampSamples(responses["coverage"].Data.Result, now, config.MaxSampleAge)
	currentMemory := slurmOOMMetricSamples(responses["current_memory"].Data.Result, now, config.MaxSampleAge, func(labels map[string]string) string {
		return slurmOOMMetricKey(labels["instance"], labels["job_id"], labels["user"])
	})
	nodeUsage := slurmOOMMetricSamples(responses["node_usage"].Data.Result, now, config.MaxSampleAge, func(labels map[string]string) string {
		return strings.TrimSpace(labels["instance"])
	})
	nodeAvailable := slurmOOMMetricSamples(responses["node_available"].Data.Result, now, config.MaxSampleAge, func(labels map[string]string) string {
		return strings.TrimSpace(labels["instance"])
	})

	evaluation := slurmOOMClusterEvaluation{Jobs: map[string]*slurmOOMRiskJob{}, Rejected: map[string]struct{}{}}
	for _, item := range responses["risk"].Data.Result {
		growth, observedAt, ok := prometheusSampleFinite(item)
		if !ok || growth < 0 || !slurmOOMSampleFresh(observedAt, now, config.MaxSampleAge) {
			evaluation.Invalid++
			continue
		}
		instance := strings.TrimSpace(item.Metric["instance"])
		internalJobID := strings.TrimSpace(item.Metric["job_id"])
		user := strings.TrimSpace(item.Metric["user"])
		node := strings.TrimSpace(item.Metric["node"])
		displayedJobID := slurmOOMDisplayedJobID(item.Metric)
		if instance == "" || internalJobID == "" || user == "" || node == "" || displayedJobID == "" {
			evaluation.Invalid++
			continue
		}

		coverageSample, coverageOK := coverage[slurmOOMMetricKey(instance, internalJobID, user)]
		if !coverageOK || !slurmOOMSampleFresh(coverageSample.ObservedAt, now, config.MaxSampleAge) || !slurmOOMHistorySufficient(coverageSample.EarliestAt, now, config.TrendWindow, config.HistoryTolerance) {
			evaluation.Invalid++
			continue
		}
		state, stateOK := slurmOOMStateForResult(states, item.Metric)
		if !stateOK {
			evaluation.Invalid++
			continue
		}
		currentSample, currentOK := currentMemory[slurmOOMMetricKey(instance, internalJobID, user)]
		usageSample, usageOK := nodeUsage[instance]
		availableSample, availableOK := nodeAvailable[instance]
		if !currentOK || !usageOK || !availableOK || currentSample.Value < 0 || availableSample.Value < 0 || usageSample.Value < 0 || usageSample.Value > 1 {
			// These are the same live inputs used by the risk expression. Do
			// not send a notification when the explanatory data is absent or
			// stale, even if a federated risk result is still present.
			evaluation.Invalid++
			continue
		}

		riskNode := slurmOOMRiskNode{
			Node:                 node,
			Instance:             instance,
			InternalJobID:        internalJobID,
			PredictedGrowthBytes: growth,
			ObservedAt:           observedAt,
		}
		currentValue := currentSample.Value
		riskNode.CurrentMemoryBytes = &currentValue
		usageValue := usageSample.Value
		riskNode.NodeMemoryUsageRatio = &usageValue
		availableValue := availableSample.Value
		riskNode.NodeMemoryAvailableBytes = &availableValue

		jobKey := slurmOOMJobIdentityKey(source.Cluster.ID, displayedJobID)
		if _, rejected := evaluation.Rejected[jobKey]; rejected {
			evaluation.Invalid++
			continue
		}
		job, exists := evaluation.Jobs[jobKey]
		if !exists {
			job = &slurmOOMRiskJob{
				ClusterID:              source.Cluster.ID,
				ClusterCode:            source.Cluster.Code,
				JobID:                  displayedJobID,
				User:                   user,
				InternalJobIDs:         map[string]struct{}{},
				JobName:                state.JobName,
				Partition:              state.Partition,
				Nodes:                  map[string]slurmOOMRiskNode{},
				ObservedAt:             observedAt,
				RunningStateObservedAt: state.ObservedAt,
			}
			evaluation.Jobs[jobKey] = job
		} else if job.User != user || job.JobName != state.JobName || job.Partition != state.Partition {
			// A displayed JobID must identify one Slurm job. Conflicting metadata
			// is not safe to merge into a notification.
			delete(evaluation.Jobs, jobKey)
			evaluation.Rejected[jobKey] = struct{}{}
			evaluation.Invalid++
			continue
		}
		job.InternalJobIDs[internalJobID] = struct{}{}
		if observedAt.After(job.ObservedAt) {
			job.ObservedAt = observedAt
		}
		if state.ObservedAt.After(job.RunningStateObservedAt) {
			job.RunningStateObservedAt = state.ObservedAt
		}
		if existing, ok := job.Nodes[node]; !ok || riskNode.PredictedGrowthBytes > existing.PredictedGrowthBytes || riskNode.ObservedAt.After(existing.ObservedAt) {
			job.Nodes[node] = riskNode
		}
	}

	for key, job := range evaluation.Jobs {
		if len(job.Nodes) == 0 || strings.TrimSpace(job.JobName) == "" || strings.TrimSpace(job.Partition) == "" {
			delete(evaluation.Jobs, key)
			evaluation.Invalid++
		}
	}
	if config.ShadowEnabled {
		nodeRisks, nodeRiskStats, nodeRiskQuality := evaluateSlurmOOMNodeRisks(ctx, source, config, now, responses, evaluation)
		evaluation.NodeRisks = nodeRisks
		evaluation.NodeRiskStats = nodeRiskStats
		evaluation.NodeRiskQuality = nodeRiskQuality
	}
	return evaluation, nil
}

func markSlurmOOMNodeAudienceIncomplete(record *extensions.SlurmOOMNodeRiskRecord, reason string, contributor bool) {
	if record == nil {
		return
	}
	if record.Quality == nil {
		record.Quality = &extensions.SlurmOOMNodeRiskQuality{
			NodeQualityUsable: true, AudienceQualityUsable: true, ContributorQualityUsable: true,
		}
	}
	record.Quality.AudienceQualityUsable = false
	record.Quality.AudienceIncomplete = true
	if reason == "running_job_memory_missing" {
		record.Quality.RunningJobMissingCgroup = true
	}
	if reason == "cgroup_missing_running_state" {
		record.Quality.CgroupMissingRunningState = true
	}
	if reason == "cgroup_state_temporal_mismatch" {
		record.Quality.CgroupStateTemporalMismatch = true
	}
	if !containsString(record.Quality.AudienceQualityReasons, reason) {
		record.Quality.AudienceQualityReasons = append(record.Quality.AudienceQualityReasons, reason)
	}
	if contributor {
		markSlurmOOMNodeContributorIncomplete(record, reason, false)
	}
}

func markSlurmOOMNodeCgroupUserMismatch(record *extensions.SlurmOOMNodeRiskRecord, reason string) {
	if record == nil {
		return
	}
	if record.Quality == nil {
		record.Quality = &extensions.SlurmOOMNodeRiskQuality{
			NodeQualityUsable: true, AudienceQualityUsable: true, ContributorQualityUsable: true,
		}
	}
	record.Quality.CgroupUserMismatch = true
	if !containsString(record.Quality.AudienceQualityReasons, reason) {
		record.Quality.AudienceQualityReasons = append(record.Quality.AudienceQualityReasons, reason)
	}
	if !containsString(record.Quality.ContributorQualityReasons, reason) {
		record.Quality.ContributorQualityReasons = append(record.Quality.ContributorQualityReasons, reason)
	}
}

func markSlurmOOMNodeContributorIncomplete(record *extensions.SlurmOOMNodeRiskRecord, reason string, queryFailure bool) {
	if record == nil {
		return
	}
	if record.Quality == nil {
		record.Quality = &extensions.SlurmOOMNodeRiskQuality{
			NodeQualityUsable: true, AudienceQualityUsable: true, ContributorQualityUsable: true,
		}
	}
	record.Quality.ContributorQualityUsable = false
	record.Quality.ContributorIncomplete = true
	record.Quality.ContributorQueryFailure = record.Quality.ContributorQueryFailure || queryFailure
	if !containsString(record.Quality.ContributorQualityReasons, reason) {
		record.Quality.ContributorQualityReasons = append(record.Quality.ContributorQualityReasons, reason)
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// evaluateSlurmOOMNodeRisks builds the node-level factual snapshot used by the
// OOM shadow supplement. It deliberately runs beside the legacy six-query
// finding calculation: no node-risk record is returned as a live Finding, and
// incomplete node data cannot manufacture an affected audience.
func evaluateSlurmOOMNodeRisks(
	ctx context.Context,
	source slurmOOMClusterSource,
	config slurmOOMRiskConfig,
	now time.Time,
	responses map[string]PrometheusQueryResponse,
	evaluation slurmOOMClusterEvaluation,
) ([]extensions.SlurmOOMNodeRiskRecord, models.JSONB, []extensions.DataQuality) {
	stats := models.JSONB{
		"nodes": 0, "jobs": 0, "partial_data": 0, "query_failed": 0,
		"unmatched_jobs": 0, "unreliable_nodes": 0, "oom_evidence_query_failed": 0,
	}
	quality := make([]extensions.DataQuality, 0)
	clusterScope := func(extra models.JSONB) models.JSONB {
		scope := models.JSONB{"cluster_id": source.Cluster.ID, "cluster_code": source.Cluster.Code}
		for key, value := range extra {
			scope[key] = value
		}
		return scope
	}
	markPartialScoped := func(code, message string, extra models.JSONB) {
		stats["partial_data"] = stats["partial_data"].(int) + 1
		quality = append(quality, extensions.DataQuality{
			Status:  extensions.DataQualityPartial,
			Code:    code,
			Message: message,
			Scope:   clusterScope(extra),
		})
	}
	markQueryFailure := func(code, message string) {
		stats["query_failed"] = stats["query_failed"].(int) + 1
		quality = append(quality, extensions.DataQuality{
			Status:  extensions.DataQualityPartial,
			Code:    code,
			Message: message,
			Scope:   models.JSONB{"cluster_id": source.Cluster.ID, "cluster_code": source.Cluster.Code},
		})
	}
	markQueryFailureScoped := func(code, message string, extra models.JSONB) {
		stats["query_failed"] = stats["query_failed"].(int) + 1
		quality = append(quality, extensions.DataQuality{
			Status:  extensions.DataQualityPartial,
			Code:    code,
			Message: message,
			Scope:   clusterScope(extra),
		})
	}
	if err := ctx.Err(); err != nil {
		markQueryFailure("node_risk_context_cancelled", err.Error())
		return nil, stats, quality
	}

	usageNow := slurmOOMMetricSamples(responses["node_usage"].Data.Result, now, config.MaxSampleAge, func(labels map[string]string) string {
		return strings.TrimSpace(labels["instance"])
	})
	target10m := now.Add(-10 * time.Minute)
	usage10Response, err := queryPrometheusAt(ctx, source.DataSource, renderSlurmOOMQuery(config.NodeUsageTemplate, source.Cluster.Code, config), &target10m)
	if err != nil {
		markQueryFailure("node_risk_node_usage_10m_query_failed", fmt.Sprintf("node usage 10m query failed: %v", err))
		return nil, stats, quality
	}
	usage10m := slurmOOMMetricSamples(usage10Response.Data.Result, target10m, config.MaxSampleAge, func(labels map[string]string) string {
		return strings.TrimSpace(labels["instance"])
	})

	nodeInfoResponse, err := queryPrometheusAt(ctx, source.DataSource, renderSlurmOOMQuery(config.NodeRiskNodeInfoTemplate, source.Cluster.Code, config), &now)
	if err != nil {
		markQueryFailure("node_risk_node_info_query_failed", fmt.Sprintf("node info query failed: %v", err))
		return nil, stats, quality
	}
	instanceNode := map[string]string{}
	for _, item := range nodeInfoResponse.Data.Result {
		_, observedAt, ok := prometheusSampleFinite(item)
		if !ok || !slurmOOMSampleFresh(observedAt, now, config.MaxSampleAge) {
			continue
		}
		instance := strings.TrimSpace(item.Metric["instance"])
		node := strings.TrimSpace(item.Metric["node"])
		if instance != "" && node != "" {
			instanceNode[instance] = node
		}
	}

	// vmstat_oom_kill is auxiliary node-level evidence only. It is intentionally
	// not part of the frozen Critical rule and a failure here must not turn a
	// valid Critical evaluation into partial data. The diagnostic history layer
	// compares successive counter values and may classify a new increment as a
	// probable node OOM event.
	oomKillSamples := map[string]slurmOOMMetricSample{}
	if strings.TrimSpace(config.NodeOOMKillTemplate) != "" {
		oomKillResponse, oomKillErr := queryPrometheusAt(ctx, source.DataSource, renderSlurmOOMQuery(config.NodeOOMKillTemplate, source.Cluster.Code, config), &now)
		if oomKillErr != nil {
			stats["oom_evidence_query_failed"] = stats["oom_evidence_query_failed"].(int) + 1
		} else {
			oomKillSamples = slurmOOMMetricSamples(oomKillResponse.Data.Result, now, config.MaxSampleAge, func(labels map[string]string) string {
				return strings.TrimSpace(labels["instance"])
			})
		}
	}

	memoryNowResponse := responses["current_memory"]
	currentMemoryQueryFailed := false
	if strings.TrimSpace(config.NodeRiskMemoryTemplate) != strings.TrimSpace(config.CurrentMemoryTemplate) {
		var currentMemoryErr error
		memoryNowResponse, currentMemoryErr = queryPrometheusAt(ctx, source.DataSource, renderSlurmOOMQuery(config.NodeRiskMemoryTemplate, source.Cluster.Code, config), &now)
		if currentMemoryErr != nil {
			markQueryFailure("node_risk_memory_query_failed", fmt.Sprintf("node-risk current memory query failed: %v", currentMemoryErr))
			currentMemoryQueryFailed = true
			memoryNowResponse = PrometheusQueryResponse{}
		}
	}
	target5m := now.Add(-5 * time.Minute)
	memory5Response, memory5Err := queryPrometheusAt(ctx, source.DataSource, renderSlurmOOMQuery(config.NodeRiskMemoryTemplate, source.Cluster.Code, config), &target5m)
	memory5QueryFailed := memory5Err != nil
	if memory5QueryFailed {
		markQueryFailure("node_risk_memory_5m_query_failed", fmt.Sprintf("node-risk 5m memory query failed: %v", memory5Err))
		memory5Response = PrometheusQueryResponse{}
	}
	memory10Response, memory10Err := queryPrometheusAt(ctx, source.DataSource, renderSlurmOOMQuery(config.NodeRiskMemoryTemplate, source.Cluster.Code, config), &target10m)
	memory10QueryFailed := memory10Err != nil
	if memory10QueryFailed {
		markQueryFailure("node_risk_memory_10m_query_failed", fmt.Sprintf("node-risk 10m memory query failed: %v", memory10Err))
		memory10Response = PrometheusQueryResponse{}
	}
	memory5 := slurmOOMMetricSamples(memory5Response.Data.Result, now.Add(-5*time.Minute), config.MaxSampleAge, func(labels map[string]string) string {
		return slurmOOMMetricKey(labels["instance"], labels["job_id"], labels["user"])
	})
	memory10 := slurmOOMMetricSamples(memory10Response.Data.Result, target10m, config.MaxSampleAge, func(labels map[string]string) string {
		return slurmOOMMetricKey(labels["instance"], labels["job_id"], labels["user"])
	})

	runningResponse, runningErr := queryPrometheusAt(ctx, source.DataSource, renderSlurmOOMQuery(config.NodeRiskRunningTemplate, source.Cluster.Code, config), &now)
	runningQueryFailed := runningErr != nil
	if runningQueryFailed {
		markQueryFailure("node_risk_running_state_query_failed", fmt.Sprintf("node-risk running state query failed: %v", runningErr))
		runningResponse = PrometheusQueryResponse{}
	}
	running, invalidRunning := slurmOOMNodeRunningStates(runningResponse.Data.Result, now, config.MaxSampleAge)
	if invalidRunning > 0 {
		stats["unmatched_jobs"] = stats["unmatched_jobs"].(int) + invalidRunning
		markPartialScoped("node_risk_running_state_incomplete", fmt.Sprintf("%d running Job state sample(s) did not include a complete user/job description", invalidRunning), models.JSONB{"object_type": "audience", "unlocalized": true})
	}
	jobInfoResponse, jobInfoErr := queryPrometheusAt(ctx, source.DataSource, renderSlurmOOMQuery(config.NodeRiskJobInfoTemplate, source.Cluster.Code, config), &now)
	jobInfoQueryFailed := jobInfoErr != nil
	if jobInfoQueryFailed {
		markQueryFailureScoped("node_risk_job_info_query_failed", fmt.Sprintf("running Job allocation query failed: %v", jobInfoErr), models.JSONB{"object_type": "audience", "unlocalized": true})
		jobInfoResponse = PrometheusQueryResponse{}
	}
	allocations, invalidAllocations := slurmOOMJobAllocations(jobInfoResponse.Data.Result, now, config.MaxSampleAge)
	if invalidAllocations > 0 {
		stats["unmatched_jobs"] = stats["unmatched_jobs"].(int) + invalidAllocations
		markPartialScoped("node_risk_job_allocation_incomplete", fmt.Sprintf("%d running Job allocation sample(s) did not include a usable allocated-node list", invalidAllocations), models.JSONB{"object_type": "audience", "unlocalized": true})
	}
	mergeSlurmOOMJobAllocations(running, allocations)
	expectedRunningJobs := slurmOOMUniqueRunningJobs(running)
	presentMemoryJobsByNode := map[string]map[string]struct{}{}
	predictedByJob := slurmOOMPredictedGrowthByNodeJob(evaluation)

	nodes := map[string]*extensions.SlurmOOMNodeRiskRecord{}
	for instance, current := range usageNow {
		node := instanceNode[instance]
		if node == "" {
			stats["unmatched_jobs"] = stats["unmatched_jobs"].(int) + 1
			markPartialScoped("node_risk_node_mapping_missing", "node info did not map an instance to a node", models.JSONB{"instance": instance, "object_type": "node"})
			continue
		}
		record := &extensions.SlurmOOMNodeRiskRecord{
			ClusterID: source.Cluster.ID, ClusterCode: source.Cluster.Code,
			Node: node, Instance: instance,
			CurrentUsageObservedAt: current.ObservedAt,
			Quality: &extensions.SlurmOOMNodeRiskQuality{
				NodeQualityUsable: true, AudienceQualityUsable: true, ContributorQualityUsable: true,
			},
		}
		currentValue := current.Value
		record.CurrentUsageRatio = &currentValue
		if oomKill, ok := oomKillSamples[instance]; ok {
			count := oomKill.Value
			record.NodeOOMKillCount = &count
			record.NodeOOMKillObservedAt = oomKill.ObservedAt
		}
		if previous, ok := usage10m[instance]; ok {
			previousValue := previous.Value
			record.UsageRatio10mAgo = &previousValue
			record.UsageRatio10mAgoObservedAt = previous.ObservedAt
			record.Reliable = true
		} else {
			record.QualityCode = "node_usage_10m_sample_missing"
			record.Quality.NodeQualityUsable = false
			record.Quality.NodeQualityReasons = append(record.Quality.NodeQualityReasons, "node_usage_10m_sample_missing")
			stats["unreliable_nodes"] = stats["unreliable_nodes"].(int) + 1
			markPartialScoped("node_risk_node_usage_10m_missing", "node usage did not cover the complete 10-minute comparison point", models.JSONB{"instance": instance, "node": node, "object_type": "node"})
		}
		nodes[instance] = record
	}
	nodeInstance := map[string]string{}
	for instance, node := range instanceNode {
		if _, exists := nodeInstance[node]; !exists {
			nodeInstance[node] = instance
		}
	}

	for _, item := range memoryNowResponse.Data.Result {
		value, observedAt, ok := prometheusSampleFinite(item)
		if !ok || !slurmOOMSampleFresh(observedAt, now, config.MaxSampleAge) || value < 0 {
			continue
		}
		instance := strings.TrimSpace(item.Metric["instance"])
		internalJobID := strings.TrimSpace(item.Metric["job_id"])
		user := strings.TrimSpace(item.Metric["user"])
		if instance == "" || internalJobID == "" || user == "" {
			continue
		}
		record := nodes[instance]
		if record == nil {
			markPartialScoped("node_risk_job_node_usage_missing", "current cgroup memory sample has no fresh node usage sample", models.JSONB{
				"instance": instance, "internal_job_id": internalJobID, "user": user, "object_type": "audience",
			})
			continue
		}
		jobID := slurmOOMDisplayedJobID(item.Metric)
		state, stateOK, cgroupUserMismatch := slurmOOMFindRunningJob(running, internalJobID, jobID, record.Node, user)
		if !stateOK {
			stats["unmatched_jobs"] = stats["unmatched_jobs"].(int) + 1
			markPartialScoped("node_risk_cgroup_state_temporal_mismatch", "current cgroup memory sample could not be matched to a RUNNING Job on its allocated node", models.JSONB{
				"instance": instance, "node": record.Node, "internal_job_id": internalJobID, "job_id": jobID, "user": user, "object_type": "audience",
			})
			markSlurmOOMNodeAudienceIncomplete(record, "cgroup_state_temporal_mismatch", false)
			continue
		}
		if state.Ambiguous {
			stats["unmatched_jobs"] = stats["unmatched_jobs"].(int) + 1
			markPartialScoped("node_risk_running_state_ambiguous", "running-state labels mapped to more than one job description", models.JSONB{
				"instance": instance, "node": record.Node, "internal_job_id": internalJobID, "user": user, "object_type": "audience",
			})
			markSlurmOOMNodeAudienceIncomplete(record, "running_state_ambiguous", true)
			continue
		}
		if jobID == "" {
			stats["unmatched_jobs"] = stats["unmatched_jobs"].(int) + 1
			markPartialScoped("node_risk_job_identity_missing", "current cgroup memory sample has no stable displayed JobID", models.JSONB{
				"instance": instance, "internal_job_id": internalJobID, "user": user, "object_type": "audience",
			})
			markSlurmOOMNodeAudienceIncomplete(record, "job_identity_missing", true)
			continue
		}
		if presentMemoryJobsByNode[record.Node] == nil {
			presentMemoryJobsByNode[record.Node] = map[string]struct{}{}
		}
		for _, identity := range []string{internalJobID, jobID, state.InternalJobID, state.JobID} {
			if strings.TrimSpace(identity) != "" {
				presentMemoryJobsByNode[record.Node][identity] = struct{}{}
			}
		}
		if cgroupUserMismatch {
			markSlurmOOMNodeCgroupUserMismatch(record, "cgroup_user_mismatch")
		}
		job := extensions.SlurmOOMNodeRiskJob{
			ClusterID: source.Cluster.ID, ClusterCode: source.Cluster.Code,
			Node: record.Node, Instance: instance, JobID: jobID, InternalJobID: internalJobID,
			User: state.User, CgroupUser: user, CgroupUserMismatch: cgroupUserMismatch, JobName: state.JobName, Partition: state.Partition,
			CurrentMemoryBytes: value, ObservedAt: observedAt,
		}
		if previous, ok := memory5[slurmOOMMetricKey(instance, internalJobID, user)]; ok {
			job.Growth5mBytes = value - previous.Value
		} else {
			markSlurmOOMNodeContributorIncomplete(record, "job_memory_5m_sample_missing", false)
		}
		if previous, ok := memory10[slurmOOMMetricKey(instance, internalJobID, user)]; ok {
			job.Growth10mBytes = value - previous.Value
			job.Growth10mPerSecond = job.Growth10mBytes / (10 * 60)
		} else {
			markSlurmOOMNodeContributorIncomplete(record, "job_memory_10m_sample_missing", false)
		}
		if predicted, ok := predictedByJob[slurmOOMMetricKey(instance, internalJobID, user)]; ok {
			predictedCopy := predicted
			job.PredictedGrowthBytes = &predictedCopy
			record.Predictive = true
		} else if predicted, ok := predictedByJob[slurmOOMMetricKey(instance, internalJobID, state.User)]; ok {
			predictedCopy := predicted
			job.PredictedGrowthBytes = &predictedCopy
			record.Predictive = true
		}
		record.Jobs = append(record.Jobs, job)
	}
	for _, state := range expectedRunningJobs {
		if state.Ambiguous || strings.TrimSpace(state.JobID) == "" || strings.TrimSpace(state.User) == "" {
			continue
		}
		if !state.AllocationKnown || len(state.AllocatedNodes) == 0 {
			markPartialScoped("node_risk_running_job_allocation_missing", "a RUNNING Job did not have a reliable allocated-node list", models.JSONB{
				"job_id": state.JobID, "user": state.User, "object_type": "audience", "unlocalized": true,
			})
			continue
		}
		for node := range state.AllocatedNodes {
			if _, ok := presentMemoryJobsByNode[node][state.JobID]; ok {
				continue
			}
			if _, ok := presentMemoryJobsByNode[node][state.InternalJobID]; ok {
				continue
			}
			stats["unmatched_jobs"] = stats["unmatched_jobs"].(int) + 1
			scope := models.JSONB{
				"job_id": state.JobID, "user": state.User, "node": node, "object_type": "audience",
			}
			if instance := nodeInstance[node]; instance != "" {
				scope["instance"] = instance
			}
			markPartialScoped("node_risk_running_job_memory_missing", "a RUNNING Job on this allocated node has no matching current cgroup memory sample", scope)
			if instance := nodeInstance[node]; instance != "" {
				markSlurmOOMNodeAudienceIncomplete(nodes[instance], "running_job_memory_missing", false)
			}
		}
	}
	for _, record := range nodes {
		if currentMemoryQueryFailed {
			markSlurmOOMNodeAudienceIncomplete(record, "current_cgroup_query_failed", false)
			record.Quality.AudienceQueryFailure = true
		}
		if runningQueryFailed {
			markSlurmOOMNodeAudienceIncomplete(record, "running_state_query_failed", true)
			record.Quality.AudienceQueryFailure = true
			record.Quality.ContributorQueryFailure = true
		}
		if memory5QueryFailed {
			markSlurmOOMNodeContributorIncomplete(record, "job_memory_5m_query_failed", true)
		}
		if memory10QueryFailed {
			markSlurmOOMNodeContributorIncomplete(record, "job_memory_10m_query_failed", true)
		}
	}

	result := make([]extensions.SlurmOOMNodeRiskRecord, 0, len(nodes))
	for _, record := range nodes {
		sort.Slice(record.Jobs, func(i, j int) bool {
			if record.Jobs[i].Growth10mBytes != record.Jobs[j].Growth10mBytes {
				return record.Jobs[i].Growth10mBytes > record.Jobs[j].Growth10mBytes
			}
			return record.Jobs[i].JobID < record.Jobs[j].JobID
		})
		stats["nodes"] = stats["nodes"].(int) + 1
		stats["jobs"] = stats["jobs"].(int) + len(record.Jobs)
		result = append(result, *record)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ClusterID != result[j].ClusterID {
			return result[i].ClusterID < result[j].ClusterID
		}
		return result[i].Node < result[j].Node
	})
	if len(quality) == 0 {
		quality = append(quality, extensions.DataQuality{Status: extensions.DataQualityOK, Scope: models.JSONB{"cluster_id": source.Cluster.ID, "cluster_code": source.Cluster.Code}})
	}
	return result, stats, quality
}

func slurmOOMNodeRunningStates(items []PrometheusQueryResult, now time.Time, maxAge time.Duration) (map[string]slurmOOMRunningJob, int) {
	result := map[string]slurmOOMRunningJob{}
	invalid := 0
	for _, item := range items {
		value, observedAt, ok := prometheusSampleFinite(item)
		if !ok || value != 1 || !slurmOOMSampleFresh(observedAt, now, maxAge) {
			continue
		}
		internalJobID := strings.TrimSpace(item.Metric["job_id"])
		user := strings.TrimSpace(item.Metric["user"])
		jobName := strings.TrimSpace(item.Metric["job_name"])
		partition := strings.TrimSpace(item.Metric["partition"])
		if internalJobID == "" || user == "" || jobName == "" || partition == "" {
			invalid++
			continue
		}
		state := slurmOOMRunningJob{InternalJobID: internalJobID, JobID: slurmOOMDisplayedJobID(item.Metric), User: user, JobName: jobName, Partition: partition, ObservedAt: observedAt}
		for _, key := range []string{
			slurmOOMMetricKey("", internalJobID, user),
			slurmOOMMetricKey("", state.JobID, user),
		} {
			existing, exists := result[key]
			if !exists || observedAt.After(existing.ObservedAt) {
				result[key] = state
			} else if observedAt.Equal(existing.ObservedAt) && (existing.JobName != jobName || existing.Partition != partition) {
				existing.Ambiguous = true
				result[key] = existing
			}
		}
	}
	return result, invalid
}

// slurmOOMAllocatedNodes expands the node allocation label exposed by
// cluster_ext_slurm_job_info. The exporter uses Slurm hostlist syntax such as
// anode[010,040,046-047]; keeping the parser here makes allocation identity an
// input fact rather than a second scheduler/status source.
func slurmOOMAllocatedNodes(value string) (map[string]struct{}, bool) {
	result := map[string]struct{}{}
	value = strings.TrimSpace(value)
	if value == "" {
		return result, false
	}
	for _, token := range slurmOOMSplitHostlist(value) {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		open := strings.IndexByte(token, '[')
		if open < 0 {
			if strings.ContainsAny(token, "][") {
				return map[string]struct{}{}, false
			}
			result[token] = struct{}{}
			continue
		}
		close := strings.LastIndexByte(token, ']')
		if close <= open || strings.TrimSpace(token[close+1:]) != "" {
			return map[string]struct{}{}, false
		}
		prefix := token[:open]
		for _, item := range slurmOOMSplitHostlist(token[open+1 : close]) {
			item = strings.TrimSpace(item)
			if item == "" {
				return map[string]struct{}{}, false
			}
			if dash := strings.IndexByte(item, '-'); dash >= 0 {
				start, end := strings.TrimSpace(item[:dash]), strings.TrimSpace(item[dash+1:])
				if !slurmOOMDecimalToken(start) || !slurmOOMDecimalToken(end) {
					return map[string]struct{}{}, false
				}
				startNumber, startErr := strconv.Atoi(start)
				endNumber, endErr := strconv.Atoi(end)
				if startErr != nil || endErr != nil || endNumber < startNumber {
					return map[string]struct{}{}, false
				}
				width := len(start)
				if len(end) > width {
					width = len(end)
				}
				for number := startNumber; number <= endNumber; number++ {
					result[prefix+fmt.Sprintf("%0*d", width, number)] = struct{}{}
				}
				continue
			}
			if !slurmOOMDecimalToken(item) {
				return map[string]struct{}{}, false
			}
			result[prefix+item] = struct{}{}
		}
	}
	return result, len(result) > 0
}

func slurmOOMSplitHostlist(value string) []string {
	parts := make([]string, 0, 1)
	start, depth := 0, 0
	for index, character := range value {
		switch character {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, value[start:index])
				start = index + 1
			}
		}
	}
	parts = append(parts, value[start:])
	return parts
}

func slurmOOMDecimalToken(value string) bool {
	if value == "" {
		return false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func slurmOOMJobAllocations(items []PrometheusQueryResult, now time.Time, maxAge time.Duration) ([]slurmOOMRunningJob, int) {
	byKey := map[string]slurmOOMRunningJob{}
	invalid := 0
	for _, item := range items {
		value, observedAt, ok := prometheusSampleFinite(item)
		if !ok || value != 1 || !slurmOOMSampleFresh(observedAt, now, maxAge) {
			continue
		}
		internalJobID := strings.TrimSpace(item.Metric["job_id"])
		user := strings.TrimSpace(item.Metric["user"])
		displayedJobID := slurmOOMDisplayedJobID(item.Metric)
		nodes, nodesOK := slurmOOMAllocatedNodes(item.Metric["reason"])
		if internalJobID == "" || user == "" || displayedJobID == "" || !nodesOK {
			invalid++
			continue
		}
		state := slurmOOMRunningJob{
			InternalJobID:        internalJobID,
			JobID:                displayedJobID,
			User:                 user,
			JobName:              strings.TrimSpace(item.Metric["job_name"]),
			Partition:            strings.TrimSpace(item.Metric["partition"]),
			AllocatedNodes:       nodes,
			AllocationKnown:      true,
			AllocationObservedAt: observedAt,
			ObservedAt:           observedAt,
		}
		key := slurmOOMStateKey(state.JobID, state.User)
		existing, exists := byKey[key]
		if !exists || observedAt.After(existing.ObservedAt) {
			byKey[key] = state
			continue
		}
		if observedAt.Equal(existing.ObservedAt) && (existing.JobName != state.JobName || existing.Partition != state.Partition) {
			existing.Ambiguous = true
		}
		for node := range state.AllocatedNodes {
			if existing.AllocatedNodes == nil {
				existing.AllocatedNodes = map[string]struct{}{}
			}
			existing.AllocatedNodes[node] = struct{}{}
		}
		if observedAt.After(existing.AllocationObservedAt) {
			existing.AllocationObservedAt = observedAt
		}
		byKey[key] = existing
	}
	result := make([]slurmOOMRunningJob, 0, len(byKey))
	for _, state := range byKey {
		result = append(result, state)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].JobID != result[j].JobID {
			return result[i].JobID < result[j].JobID
		}
		return result[i].User < result[j].User
	})
	return result, invalid
}

func mergeSlurmOOMJobAllocations(running map[string]slurmOOMRunningJob, allocations []slurmOOMRunningJob) {
	for _, allocation := range allocations {
		keys := []string{
			slurmOOMMetricKey("", allocation.InternalJobID, allocation.User),
			slurmOOMMetricKey("", allocation.JobID, allocation.User),
			slurmOOMStateKey(allocation.JobID, allocation.User),
		}
		var state slurmOOMRunningJob
		found := false
		for _, key := range keys {
			if candidate, ok := running[key]; ok {
				state = candidate
				found = true
				break
			}
		}
		if !found {
			state = allocation
		} else {
			if state.InternalJobID == "" {
				state.InternalJobID = allocation.InternalJobID
			}
			if state.JobID == "" {
				state.JobID = allocation.JobID
			}
			if state.JobName == "" {
				state.JobName = allocation.JobName
			}
			if state.Partition == "" {
				state.Partition = allocation.Partition
			}
			if state.ObservedAt.Before(allocation.ObservedAt) {
				state.ObservedAt = allocation.ObservedAt
			}
		}
		state.AllocationKnown = true
		state.AllocationObservedAt = allocation.AllocationObservedAt
		if state.AllocatedNodes == nil {
			state.AllocatedNodes = map[string]struct{}{}
		}
		for node := range allocation.AllocatedNodes {
			state.AllocatedNodes[node] = struct{}{}
		}
		for _, key := range keys {
			running[key] = state
		}
	}
}

func slurmOOMUniqueRunningJobs(running map[string]slurmOOMRunningJob) []slurmOOMRunningJob {
	seen := map[string]struct{}{}
	result := make([]slurmOOMRunningJob, 0, len(running))
	for _, state := range running {
		key := strings.Join([]string{state.InternalJobID, state.JobID, state.User}, "\x00")
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, state)
	}
	return result
}

func slurmOOMRunningJobOnNode(state slurmOOMRunningJob, node string) bool {
	if !state.AllocationKnown {
		return true
	}
	_, ok := state.AllocatedNodes[strings.TrimSpace(node)]
	return ok
}

func slurmOOMFindRunningJob(running map[string]slurmOOMRunningJob, internalJobID, displayedJobID, node, cgroupUser string) (slurmOOMRunningJob, bool, bool) {
	user := strings.TrimSpace(cgroupUser)
	for _, key := range []string{
		slurmOOMMetricKey("", internalJobID, user),
		slurmOOMMetricKey("", displayedJobID, user),
	} {
		if state, ok := running[key]; ok && !state.Ambiguous && slurmOOMRunningJobOnNode(state, node) {
			return state, true, state.User != user
		}
	}
	candidates := map[string]slurmOOMRunningJob{}
	for _, state := range slurmOOMUniqueRunningJobs(running) {
		if state.Ambiguous || !slurmOOMRunningJobOnNode(state, node) {
			continue
		}
		if (internalJobID != "" && state.InternalJobID == internalJobID) || (displayedJobID != "" && state.JobID == displayedJobID) {
			key := strings.Join([]string{state.InternalJobID, state.JobID, state.User}, "\x00")
			candidates[key] = state
		}
	}
	if len(candidates) != 1 {
		return slurmOOMRunningJob{}, false, false
	}
	for _, state := range candidates {
		return state, true, state.User != user
	}
	return slurmOOMRunningJob{}, false, false
}

func slurmOOMPredictedGrowthByNodeJob(evaluation slurmOOMClusterEvaluation) map[string]float64 {
	result := map[string]float64{}
	for _, job := range evaluation.Jobs {
		for _, node := range job.Nodes {
			key := slurmOOMMetricKey(node.Instance, node.InternalJobID, job.User)
			if existing, ok := result[key]; !ok || node.PredictedGrowthBytes > existing {
				result[key] = node.PredictedGrowthBytes
			}
		}
	}
	return result
}

func slurmOOMMetricSamples(items []PrometheusQueryResult, now time.Time, maxAge time.Duration, keyFunc func(map[string]string) string) map[string]slurmOOMMetricSample {
	result := map[string]slurmOOMMetricSample{}
	for _, item := range items {
		value, observedAt, ok := prometheusSampleFinite(item)
		if !ok || !slurmOOMSampleFresh(observedAt, now, maxAge) {
			continue
		}
		key := strings.TrimSpace(keyFunc(item.Metric))
		if key == "" {
			continue
		}
		existing, exists := result[key]
		if !exists || observedAt.After(existing.ObservedAt) {
			result[key] = slurmOOMMetricSample{Value: value, ObservedAt: observedAt}
		}
	}
	return result
}

type slurmOOMTimestampSample struct {
	EarliestAt time.Time
	ObservedAt time.Time
}

func slurmOOMTimestampSamples(items []PrometheusQueryResult, now time.Time, maxAge time.Duration) map[string]slurmOOMTimestampSample {
	result := map[string]slurmOOMTimestampSample{}
	for _, item := range items {
		value, observedAt, ok := prometheusSampleFinite(item)
		if !ok || !slurmOOMSampleFresh(observedAt, now, maxAge) || value <= 0 {
			continue
		}
		earliestAt := time.Unix(int64(value), int64((value-float64(int64(value)))*1e9)).UTC()
		if earliestAt.After(now.Add(30 * time.Second)) {
			continue
		}
		key := slurmOOMMetricKey(item.Metric["instance"], item.Metric["job_id"], item.Metric["user"])
		if strings.TrimSpace(item.Metric["instance"]) == "" || strings.TrimSpace(item.Metric["job_id"]) == "" || strings.TrimSpace(item.Metric["user"]) == "" {
			continue
		}
		existing, exists := result[key]
		if !exists || earliestAt.Before(existing.EarliestAt) || observedAt.After(existing.ObservedAt) {
			result[key] = slurmOOMTimestampSample{EarliestAt: earliestAt, ObservedAt: observedAt}
		}
	}
	return result
}

func slurmOOMJobIdentityKey(clusterID uint, jobID string) string {
	return fmt.Sprintf("%d\x00%s", clusterID, strings.TrimSpace(jobID))
}

func groupSlurmOOMRiskJobs(source slurmOOMClusterSource, jobs map[string]*slurmOOMRiskJob) []slurmOOMNotificationGroup {
	groupsByUser := map[string][]*slurmOOMRiskJob{}
	for _, job := range jobs {
		groupsByUser[job.User] = append(groupsByUser[job.User], job)
	}
	users := make([]string, 0, len(groupsByUser))
	for user := range groupsByUser {
		users = append(users, user)
	}
	sort.Strings(users)
	groups := make([]slurmOOMNotificationGroup, 0, len(users))
	for _, user := range users {
		userJobs := groupsByUser[user]
		sort.Slice(userJobs, func(i, j int) bool { return userJobs[i].JobID < userJobs[j].JobID })
		groups = append(groups, slurmOOMNotificationGroup{Source: source, User: user, Jobs: userJobs})
	}
	return groups
}

func upsertSlurmOOMRiskStates(jobs map[string]*slurmOOMRiskJob, now time.Time) error {
	rows := make([]models.SlurmOOMRiskAlertState, 0, len(jobs))
	for _, job := range jobs {
		internalIDs := make([]string, 0, len(job.InternalJobIDs))
		for internalID := range job.InternalJobIDs {
			internalIDs = append(internalIDs, internalID)
		}
		sort.Strings(internalIDs)
		nodeDetails := make([]any, 0, len(job.Nodes))
		nodes := make([]string, 0, len(job.Nodes))
		var predictedGrowth float64
		var observedAt time.Time
		for node := range job.Nodes {
			nodes = append(nodes, node)
		}
		sort.Strings(nodes)
		for _, nodeName := range nodes {
			node := job.Nodes[nodeName]
			if node.PredictedGrowthBytes > predictedGrowth {
				predictedGrowth = node.PredictedGrowthBytes
			}
			if node.ObservedAt.After(observedAt) {
				observedAt = node.ObservedAt
			}
			detail := models.JSONB{
				"node":                   node.Node,
				"instance":               node.Instance,
				"internal_job_id":        node.InternalJobID,
				"predicted_growth_bytes": node.PredictedGrowthBytes,
				"observed_at":            node.ObservedAt.UTC().Format(time.RFC3339Nano),
			}
			if node.CurrentMemoryBytes != nil {
				detail["current_memory_bytes"] = *node.CurrentMemoryBytes
			}
			if node.NodeMemoryUsageRatio != nil {
				detail["node_memory_usage_ratio"] = *node.NodeMemoryUsageRatio
			}
			if node.NodeMemoryAvailableBytes != nil {
				detail["node_memory_available_bytes"] = *node.NodeMemoryAvailableBytes
			}
			nodeDetails = append(nodeDetails, detail)
		}
		if observedAt.IsZero() {
			observedAt = now
		}
		predicted := predictedGrowth
		observed := observedAt
		rows = append(rows, models.SlurmOOMRiskAlertState{
			ClusterID:     job.ClusterID,
			JobID:         job.JobID,
			User:          job.User,
			InternalJobID: strings.Join(internalIDs, ","),
			JobName:       job.JobName,
			Partition:     job.Partition,
			RiskDetails: models.JSONB{
				"cluster":          job.ClusterCode,
				"job_id":           job.JobID,
				"internal_job_ids": internalIDs,
				"risk_nodes":       nodeDetails,
				"observed_at":      observed.UTC().Format(time.RFC3339Nano),
			},
			LastPredictedGrowthBytes: &predicted,
			LastObservedAt:           &observed,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return database.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "cluster_id"}, {Name: "job_id"}},
		DoUpdates: clause.Assignments(map[string]any{
			"user":                        gorm.Expr("EXCLUDED.user"),
			"internal_job_id":             gorm.Expr("EXCLUDED.internal_job_id"),
			"job_name":                    gorm.Expr("EXCLUDED.job_name"),
			"partition":                   gorm.Expr("EXCLUDED.partition"),
			"risk_details":                gorm.Expr("EXCLUDED.risk_details"),
			"last_predicted_growth_bytes": gorm.Expr("EXCLUDED.last_predicted_growth_bytes"),
			"last_observed_at":            gorm.Expr("EXCLUDED.last_observed_at"),
			"updated_at":                  gorm.Expr("EXCLUDED.updated_at"),
		}),
	}).Create(&rows).Error
}

func claimSlurmOOMNotificationGroup(group slurmOOMNotificationGroup, config slurmOOMRiskConfig, now time.Time) (slurmOOMClaimDecision, error) {
	decision := slurmOOMClaimDecision{}
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		var states []models.SlurmOOMRiskAlertState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("cluster_id = ? AND \"user\" = ?", group.Source.Cluster.ID, group.User).Order("job_id ASC").Find(&states).Error; err != nil {
			return err
		}
		currentJobs := make(map[string]*slurmOOMRiskJob, len(group.Jobs))
		for _, job := range group.Jobs {
			currentJobs[job.JobID] = job
		}

		activeClaim := false
		pendingKeys := map[string]struct{}{}
		for index := range states {
			state := &states[index]
			if strings.TrimSpace(state.PendingClaimID) != "" {
				if state.PendingClaimExpiresAt != nil && state.PendingClaimExpiresAt.After(now) {
					activeClaim = true
					continue
				}
				// A worker may have died after claiming the batch. Keep the
				// batch key, but enforce a durable retry delay before reclaiming it.
				state.PendingClaimID = ""
				state.PendingClaimedAt = nil
				state.PendingClaimExpiresAt = nil
				nextRetryAt := now.Add(config.RetryInterval)
				if state.NextRetryAt == nil || state.NextRetryAt.Before(nextRetryAt) {
					state.NextRetryAt = &nextRetryAt
				}
				if err := tx.Save(state).Error; err != nil {
					return err
				}
			}
			if strings.TrimSpace(state.PendingBatchKey) != "" {
				pendingKeys[state.PendingBatchKey] = struct{}{}
			}
		}
		if activeClaim {
			decision.RetrySkipped = 1
			return nil
		}
		if len(pendingKeys) > 1 {
			// This should not happen because a user group is claimed in one
			// transaction. Do not guess which external delivery is authoritative.
			decision.RetrySkipped = 1
			return nil
		}

		if len(pendingKeys) == 1 {
			var pendingKey string
			for key := range pendingKeys {
				pendingKey = key
			}
			pendingJobs := make([]*slurmOOMRiskJob, 0)
			sequenceByJob := map[string]int64{}
			blockedByRetry := false
			for index := range states {
				state := &states[index]
				if state.PendingBatchKey != pendingKey {
					continue
				}
				job, currentlyAtRisk := currentJobs[state.JobID]
				if !currentlyAtRisk {
					clearSlurmOOMPendingState(state)
					if err := tx.Save(state).Error; err != nil {
						return err
					}
					continue
				}
				if state.NextRetryAt != nil && state.NextRetryAt.After(now) {
					blockedByRetry = true
				}
				if state.PendingSequence <= 0 {
					state.PendingSequence = state.LastNotificationSequence + 1
					if err := tx.Save(state).Error; err != nil {
						return err
					}
				}
				sequenceByJob[state.JobID] = state.PendingSequence
				pendingJobs = append(pendingJobs, job)
			}
			if len(pendingJobs) > 0 {
				if blockedByRetry {
					decision.RetrySkipped = len(pendingJobs)
					return nil
				}
				sort.Slice(pendingJobs, func(i, j int) bool { return pendingJobs[i].JobID < pendingJobs[j].JobID })
				claim, err := persistSlurmOOMClaim(tx, group, pendingJobs, pendingKey, sequenceByJob, now, config.ClaimLease)
				if err != nil {
					return err
				}
				decision.Claim = claim
				return nil
			}
			// The old batch is no longer a current risk. The cleared rows are
			// deliberately allowed to enter a new batch below.
		}

		eligibleJobs := make([]*slurmOOMRiskJob, 0, len(group.Jobs))
		sequenceByJob := map[string]int64{}
		for index := range states {
			state := &states[index]
			job, currentlyAtRisk := currentJobs[state.JobID]
			if !currentlyAtRisk || strings.TrimSpace(state.PendingBatchKey) != "" {
				continue
			}
			if state.NextRetryAt != nil && state.NextRetryAt.After(now) {
				decision.RetrySkipped++
				continue
			}
			if state.LastNotificationAt != nil && (now.Before(*state.LastNotificationAt) || now.Sub(*state.LastNotificationAt) < config.Cooldown) {
				decision.CooldownSkipped++
				continue
			}
			eligibleJobs = append(eligibleJobs, job)
			sequenceByJob[state.JobID] = state.LastNotificationSequence + 1
		}
		if len(eligibleJobs) == 0 {
			return nil
		}
		sort.Slice(eligibleJobs, func(i, j int) bool { return eligibleJobs[i].JobID < eligibleJobs[j].JobID })
		batchKey := slurmOOMBatchKey(group.Source.Cluster.ID, group.User, sequenceByJob)
		claim, err := persistSlurmOOMClaim(tx, group, eligibleJobs, batchKey, sequenceByJob, now, config.ClaimLease)
		if err != nil {
			return err
		}
		decision.Claim = claim
		return nil
	})
	return decision, err
}

func persistSlurmOOMClaim(tx *gorm.DB, group slurmOOMNotificationGroup, jobs []*slurmOOMRiskJob, batchKey string, sequenceByJob map[string]int64, now time.Time, lease time.Duration) (*slurmOOMClaim, error) {
	claimID, err := newSlurmOOMClaimID()
	if err != nil {
		return nil, err
	}
	expiresAt := now.Add(lease)
	for _, job := range jobs {
		var state models.SlurmOOMRiskAlertState
		if err := tx.Where("cluster_id = ? AND job_id = ?", group.Source.Cluster.ID, job.JobID).First(&state).Error; err != nil {
			return nil, err
		}
		state.PendingBatchKey = batchKey
		state.PendingSequence = sequenceByJob[job.JobID]
		state.PendingClaimID = claimID
		claimedAt := now
		state.PendingClaimedAt = &claimedAt
		state.PendingClaimExpiresAt = &expiresAt
		state.LastAttemptAt = &claimedAt
		state.NextRetryAt = nil
		state.LastError = ""
		if err := tx.Save(&state).Error; err != nil {
			return nil, err
		}
	}
	return &slurmOOMClaim{
		ClusterID:   group.Source.Cluster.ID,
		ClusterCode: group.Source.Cluster.Code,
		User:        group.User,
		BatchKey:    batchKey,
		ClaimID:     claimID,
		Jobs:        jobs,
	}, nil
}

func clearSlurmOOMPendingState(state *models.SlurmOOMRiskAlertState) {
	state.PendingBatchKey = ""
	state.PendingSequence = 0
	state.PendingClaimID = ""
	state.PendingClaimedAt = nil
	state.PendingClaimExpiresAt = nil
	state.NextRetryAt = nil
}

func newSlurmOOMClaimID() (string, error) {
	value := make([]byte, 16)
	if _, err := rand.Read(value); err != nil {
		return "", fmt.Errorf("generate Slurm OOM risk claim id: %w", err)
	}
	return hex.EncodeToString(value), nil
}

func slurmOOMBatchKey(clusterID uint, user string, sequenceByJob map[string]int64) string {
	jobIDs := make([]string, 0, len(sequenceByJob))
	for jobID := range sequenceByJob {
		jobIDs = append(jobIDs, jobID)
	}
	sort.Strings(jobIDs)
	parts := make([]string, 0, len(jobIDs))
	for _, jobID := range jobIDs {
		parts = append(parts, fmt.Sprintf("%s:%d", jobID, sequenceByJob[jobID]))
	}
	payload := fmt.Sprintf("cluster=%d\x00user=%s\x00jobs=%s", clusterID, user, strings.Join(parts, ","))
	digest := sha256.Sum256([]byte(payload))
	return fmt.Sprintf("slurm-oom-risk:v1:%x", digest[:])
}

func sendSlurmOOMRiskClaim(ctx context.Context, claim *slurmOOMClaim, config slurmOOMRiskConfig) (uint, time.Time, error) {
	sender := NewExtensionNotificationSender(database.DB)
	result, err := sender.Send(ctx, extensions.NotificationRequest{
		ExtensionKey:          "slurm-oom-risk",
		RuleKey:               "slurm-oom-risk",
		GroupKey:              fmt.Sprintf("%d:%s", claim.ClusterID, claim.User),
		IdempotencyKey:        claim.BatchKey,
		Recipients:            []extensions.RecipientRef{{Type: "user", Key: strings.TrimSpace(claim.User)}},
		Subject:               fmt.Sprintf("%s（%d 个作业）", config.Subject, len(claim.Jobs)),
		Content:               slurmOOMRiskContent(claim, config),
		ContentType:           config.ContentType,
		RepeatIntervalSeconds: int(config.Cooldown / time.Second),
		Metadata: models.JSONB{
			"channel_key":         config.ChannelKey,
			"email_connector_key": config.EmailConnectorKey,
		},
	})
	if err != nil {
		return 0, time.Time{}, err
	}
	if !strings.EqualFold(strings.TrimSpace(result.Status), "success") {
		return 0, time.Time{}, fmt.Errorf("notification delivery did not succeed: %s", strings.TrimSpace(result.Status))
	}
	deliveryID := result.DeliveryID
	if deliveryID == 0 {
		return 0, time.Time{}, fmt.Errorf("notification delivery returned no delivery id")
	}
	var delivery models.AlertNotificationDelivery
	if err := database.DB.Where("id = ?", deliveryID).First(&delivery).Error; err != nil {
		return 0, time.Time{}, err
	}
	if !strings.EqualFold(strings.TrimSpace(delivery.Status), "success") {
		return 0, time.Time{}, fmt.Errorf("notification delivery %d has status %s", deliveryID, delivery.Status)
	}
	sentAt := time.Now().UTC()
	if result.SentAt != nil {
		sentAt = result.SentAt.UTC()
	} else if delivery.SentAt != nil {
		sentAt = delivery.SentAt.UTC()
	}
	return deliveryID, sentAt, nil
}

func loadSlurmOOMNotificationChannel(channelKey string) (models.AlertNotificationChannel, error) {
	var channel models.AlertNotificationChannel
	if err := database.DB.Where("(key = ? OR definition_key = ?) AND enabled = ?", strings.TrimSpace(channelKey), strings.TrimSpace(channelKey), true).Order("id DESC").First(&channel).Error; err != nil {
		return models.AlertNotificationChannel{}, fmt.Errorf("enabled notification channel not found: %s", channelKey)
	}
	return channel, nil
}

func resolveSlurmOOMRecipient(ctx context.Context, username string, connectorKey string) (string, error) {
	username = strings.TrimSpace(username)
	connectorKey = strings.TrimSpace(connectorKey)
	if username == "" || connectorKey == "" {
		return "", errors.New("OOM risk recipient or email connector is empty")
	}
	var config models.UserEmailSyncConfig
	if err := database.DB.Where("key = ? AND enabled = ?", connectorKey, true).First(&config).Error; err != nil {
		return "", fmt.Errorf("enabled email connector not found: %s", connectorKey)
	}
	endpoint, err := url.Parse(strings.TrimSpace(config.URL))
	if err != nil || endpoint.Scheme == "" || endpoint.Hostname() == "" {
		return "", fmt.Errorf("email connector %s has an invalid endpoint", connectorKey)
	}
	if endpoint.Scheme != "http" && endpoint.Scheme != "https" {
		return "", fmt.Errorf("email connector %s has an unsupported endpoint scheme", connectorKey)
	}
	// A loopback connector is the explicit development/test boundary. Do not
	// call the lookup service here: even a successful response for a real user
	// must never change the fixed development recipient.
	if storageQuotaAlertEndpointIsLoopback(endpoint) {
		return slurmOOMDevelopmentEmail, nil
	}
	integration := NewAutomationIntegration(database.DB)
	output, found, err := integration.ResolveUserEmail(ctx, username, connectorKey)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("user email not found from connector: %s", username)
	}
	address, err := mail.ParseAddress(strings.TrimSpace(fmt.Sprint(output["email"])))
	if err != nil || strings.TrimSpace(address.Address) == "" {
		return "", fmt.Errorf("connector returned an invalid email for user: %s", username)
	}
	return strings.TrimSpace(address.Address), nil
}

func finalizeSlurmOOMClaim(claim *slurmOOMClaim, sentAt time.Time, deliveryID uint) error {
	return database.DB.Transaction(func(tx *gorm.DB) error {
		var states []models.SlurmOOMRiskAlertState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("cluster_id = ? AND \"user\" = ? AND pending_batch_key = ?", claim.ClusterID, claim.User, claim.BatchKey).Find(&states).Error; err != nil {
			return err
		}
		for index := range states {
			state := &states[index]
			if state.PendingClaimID != claim.ClaimID {
				continue
			}
			state.LastNotificationSequence = state.PendingSequence
			state.PendingBatchKey = ""
			state.PendingSequence = 0
			state.PendingClaimID = ""
			state.PendingClaimedAt = nil
			state.PendingClaimExpiresAt = nil
			sent := sentAt.UTC()
			state.LastNotificationAt = &sent
			state.LastAttemptAt = &sent
			state.NextRetryAt = nil
			state.LastError = ""
			if deliveryID > 0 {
				id := deliveryID
				state.LastDeliveryID = &id
			}
			if err := tx.Save(state).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func failSlurmOOMClaim(claim *slurmOOMClaim, sendErr error, now time.Time, retryInterval time.Duration) error {
	return database.DB.Transaction(func(tx *gorm.DB) error {
		var states []models.SlurmOOMRiskAlertState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("cluster_id = ? AND \"user\" = ? AND pending_batch_key = ?", claim.ClusterID, claim.User, claim.BatchKey).Find(&states).Error; err != nil {
			return err
		}
		nextRetryAt := now.Add(retryInterval)
		for index := range states {
			state := &states[index]
			if state.PendingClaimID != claim.ClaimID {
				continue
			}
			state.PendingClaimID = ""
			state.PendingClaimedAt = nil
			state.PendingClaimExpiresAt = nil
			state.NextRetryAt = &nextRetryAt
			state.LastError = truncateNotificationText(sendErr.Error(), 4096)
			if err := tx.Save(state).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func slurmOOMClaimJobIDs(claim *slurmOOMClaim) string {
	jobIDs := make([]string, 0, len(claim.Jobs))
	for _, job := range claim.Jobs {
		jobIDs = append(jobIDs, job.JobID)
	}
	sort.Strings(jobIDs)
	return strings.Join(jobIDs, ",")
}

func cleanupSlurmOOMRiskStates(retention time.Duration, batchSize int, now time.Time) error {
	cutoff := now.Add(-retention)
	for {
		var ids []uint
		if err := database.DB.Model(&models.SlurmOOMRiskAlertState{}).
			Where("updated_at < ? AND COALESCE(pending_batch_key, '') = ''", cutoff).
			Order("id ASC").Limit(batchSize).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if err := database.DB.Where("id IN ?", ids).Delete(&models.SlurmOOMRiskAlertState{}).Error; err != nil {
			return err
		}
		if len(ids) < batchSize {
			return nil
		}
	}
}

func slurmOOMRiskContent(claim *slurmOOMClaim, config slurmOOMRiskConfig) string {
	jobs := make([]slurmOOMContentJob, 0, len(claim.Jobs))
	for _, job := range claim.Jobs {
		contentJob := slurmOOMContentJob{JobID: job.JobID, JobName: job.JobName, Partition: job.Partition}
		nodes := make([]string, 0, len(job.Nodes))
		for nodeName := range job.Nodes {
			nodes = append(nodes, nodeName)
		}
		sort.Strings(nodes)
		for _, nodeName := range nodes {
			node := job.Nodes[nodeName]
			contentJob.Nodes = append(contentJob.Nodes, slurmOOMContentNode{
				Node: node.Node, PredictedGrowthBytes: node.PredictedGrowthBytes,
				CurrentMemoryBytes: node.CurrentMemoryBytes, NodeMemoryUsageRatio: node.NodeMemoryUsageRatio,
				NodeMemoryAvailableBytes: node.NodeMemoryAvailableBytes,
			})
		}
		jobs = append(jobs, contentJob)
	}
	return slurmOOMRiskContentForJobs(claim.ClusterCode, claim.User, jobs, config.TrendWindow, config.Forecast)
}

func slurmOOMDurationText(duration time.Duration) string {
	if duration > 0 && duration%time.Hour == 0 {
		return fmt.Sprintf("%d 小时", int(duration/time.Hour))
	}
	if duration > 0 && duration%time.Minute == 0 {
		return fmt.Sprintf("%d 分钟", int(duration/time.Minute))
	}
	return duration.String()
}

func nonEmptySlurmOOMText(value string) string {
	if trimmed := strings.TrimSpace(value); trimmed != "" {
		return trimmed
	}
	return "未提供"
}

func slurmOOMBytesText(value float64) string {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return "未知"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%.0f %s", value, units[unit])
	}
	return fmt.Sprintf("%.2f %s", value, units[unit])
}
