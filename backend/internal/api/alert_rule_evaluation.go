package api

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func evaluateClusterAlertRules(ctx context.Context, cluster models.Cluster, now time.Time, activeFingerprints map[string]struct{}, matchedFingerprints map[string]struct{}, evaluatedRuleIDs map[uint]struct{}, options AlertEvaluationOptions) AlertEvaluationResult {
	result := AlertEvaluationResult{}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil || !ok {
		result.Errors++
		return result
	}
	if !alertDataSourceAllowed(dataSource, options.DataSourceKeys) {
		return result
	}

	var dbRules []models.AlertRule
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND rule_type = ? AND data_source_id IN (?)", alertRuleDefinitionSource, true, "promql", clusterAlertDataSourceIDs(cluster.ID)).
		Order("priority ASC, id ASC").
		Find(&dbRules).Error; err != nil {
		result.Errors++
		return result
	}

	var nodes []models.Node
	_ = database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error
	nodeByHostname := map[string]models.Node{}
	for _, node := range nodes {
		nodeByHostname[node.Hostname] = node
	}

	instanceLabel := metricLabelName(config, "instance", "instance")
	for _, dbRule := range dbRules {
		if !alertRuleAllowed(dbRule, options.RuleKeys) {
			continue
		}
		rule, applies := alertRuleForCluster(dbRule, cluster, nodes)
		if !applies {
			continue
		}
		result.Evaluated++

		query := renderMetricQueryForCluster(rule.Query, cluster, "", "")
		queryResult, err := queryPrometheus(ctx, dataSource, query)
		if err != nil {
			result.Errors++
			continue
		}
		evaluatedRuleIDs[dbRule.ID] = struct{}{}

		for _, item := range queryResult.Data.Result {
			value := normalizeMetricValue(rule.Unit, prometheusSampleValue(item))
			if !monitoringRuleMatched(value, rule.Operator, rule.Threshold) {
				continue
			}
			hostname := hostnameFromInstance(item.Metric[instanceLabel])
			if hostname == "" {
				hostname = item.Metric["hostname"]
			}
			if len(rule.Hostnames) > 0 {
				if _, ok := rule.Hostnames[hostname]; !ok {
					continue
				}
			}

			var nodeID *uint
			if node, ok := nodeByHostname[hostname]; ok {
				id := node.ID
				nodeID = &id
			}
			fingerprint := alertFingerprint(dbRule.ID, cluster.ID, hostname, rule.Key)
			matchedFingerprints[fingerprint] = struct{}{}
			state, firing, err := updateMetricAlertRuleState(dbRule, cluster.ID, nodeID, hostname, item.Metric, fingerprint, now)
			if err != nil {
				result.Errors++
				continue
			}
			if !firing {
				continue
			}
			activeFingerprints[fingerprint] = struct{}{}
			if state.FiredAt == nil {
				firedAt := now
				state.FiredAt = &firedAt
				_ = database.DB.Save(&state).Error
			}
			if err := upsertAlertEvent(dbRule, cluster.ID, nodeID, hostname, fingerprint, value, now); err == nil {
				result.Firing++
			} else {
				result.Errors++
			}
		}
	}
	return result
}

func evaluateVariableAlertRules(now time.Time, activeFingerprints map[string]struct{}, matchedFingerprints map[string]struct{}, evaluatedRuleIDs map[uint]struct{}, options AlertEvaluationOptions) AlertEvaluationResult {
	result := AlertEvaluationResult{}
	var rules []models.AlertRule
	if err := database.DB.Preload("Variable").
		Where("definition_source = ? AND enabled = ? AND rule_type = ? AND variable_id IS NOT NULL", alertRuleDefinitionSource, true, "variable").
		Order("priority ASC, id ASC").
		Find(&rules).Error; err != nil {
		result.Errors++
		return result
	}

	for _, rule := range rules {
		if options.SkipJobHealthRules && isJobHealthRuleKey(rule.Key, rule.DefinitionKey) {
			continue
		}
		if !alertRuleAllowed(rule, options.RuleKeys) {
			continue
		}
		if rule.Variable == nil {
			result.Errors++
			continue
		}
		if !alertVariableAllowed(*rule.Variable, options.VariableKeys) {
			continue
		}
		result.Evaluated++
		samples, err := samplesForVariableRule(rule, now)
		if err != nil {
			log.Printf("alert rule %s source unavailable: %v", rule.Key, err)
			result.Errors++
			continue
		}
		// Only a successfully and completely read source may resolve states
		// that were not matched in this pass.
		evaluatedRuleIDs[rule.ID] = struct{}{}
		for _, sample := range samples {
			if !sampleMatchesAlertRuleScope(sample, rule) {
				continue
			}
			matched, numericValue, textValue := variableAlertRuleMatched(rule, *rule.Variable, sample)
			if !matched {
				// Non-matching states and events are resolved in one bounded pass
				// after every successfully evaluated rule. Avoid one state lookup
				// for every healthy object in the full current set.
				continue
			}
			fingerprint := variableAlertFingerprint(rule, sample)
			matchedFingerprints[fingerprint] = struct{}{}
			state, firing, err := updateAlertRuleState(rule, sample, fingerprint, true, now)
			if err != nil {
				result.Errors++
				continue
			}
			if !firing {
				continue
			}
			if sample.ClusterID == nil {
				continue
			}
			hostname := variableAlertHostname(sample)
			activeFingerprints[fingerprint] = struct{}{}
			if state.FiredAt == nil {
				firedAt := now
				state.FiredAt = &firedAt
				_ = database.DB.Save(&state).Error
			}
			message := variableAlertEventMessage(rule, *rule.Variable, sample, textValue)
			if err := upsertAlertEventWithMessage(rule, *sample.ClusterID, sample.NodeID, hostname, fingerprint, numericValue, textValue, message, ensureJSONB(sample.Labels), now); err == nil {
				result.Firing++
			} else {
				result.Errors++
			}
		}
	}
	return result
}

type jobIdleWindowCandidate struct {
	ClusterID         uint
	JobID             string
	User              string
	JobName           string
	Partition         string
	State             string
	ElapsedSeconds    *float64
	Samples           int
	IdleSamples       int
	IdleRatio         float64
	CoverageSeconds   float64
	FirstObservedAt   time.Time
	LastObservedAt    time.Time
	LastHealth        string
	LastHealthMessage string
}

func evaluateJobIdleWindowAlertRules(now time.Time, activeFingerprints map[string]struct{}, matchedFingerprints map[string]struct{}, evaluatedRuleIDs map[uint]struct{}, options AlertEvaluationOptions) AlertEvaluationResult {
	result := AlertEvaluationResult{}
	var rules []models.AlertRule
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND rule_type = ?", alertRuleDefinitionSource, true, "job_idle_window").
		Order("priority ASC, id ASC").
		Find(&rules).Error; err != nil {
		result.Errors++
		return result
	}
	for _, rule := range rules {
		if options.SkipJobHealthRules && isJobHealthRuleKey(rule.Key, rule.DefinitionKey) {
			continue
		}
		if !alertRuleAllowed(rule, options.RuleKeys) {
			continue
		}
		result.Evaluated++

		windowSeconds := configInt(rule.Selector, "window_seconds", 3600)
		if windowSeconds <= 0 {
			windowSeconds = 3600
		}
		minSamples := configInt(rule.Selector, "min_samples", 6)
		if minSamples <= 0 {
			minSamples = 1
		}
		ratioThreshold := configFloat(rule.Selector, "idle_ratio_threshold", rule.Threshold)
		if ratioThreshold <= 0 {
			ratioThreshold = 0.8
		}
		if ratioThreshold > 1 {
			ratioThreshold = ratioThreshold / 100
		}
		minCoverageRatio := configFloat(rule.Selector, "min_coverage_ratio", 0.8)
		if minCoverageRatio > 1 {
			minCoverageRatio = minCoverageRatio / 100
		}
		if minCoverageRatio < 0 {
			minCoverageRatio = 0
		}
		if minCoverageRatio > 1 {
			minCoverageRatio = 1
		}
		minCoverageSeconds := float64(windowSeconds) * minCoverageRatio
		minElapsedSeconds := configInt(rule.Selector, "min_elapsed_seconds", windowSeconds)

		candidates, err := jobIdleWindowCandidates(rule, now.Add(-time.Duration(windowSeconds)*time.Second), now, minSamples, ratioThreshold, minCoverageSeconds, minElapsedSeconds)
		if err != nil {
			log.Printf("alert rule %s history source unavailable: %v", rule.Key, err)
			result.Errors++
			continue
		}
		// A failed history query must not turn every existing alert into a
		// synthetic recovery.
		evaluatedRuleIDs[rule.ID] = struct{}{}
		for _, item := range candidates {
			fingerprint := alertFingerprint(rule.ID, item.ClusterID, item.JobID, rule.Key)
			matchedFingerprints[fingerprint] = struct{}{}
			labels := models.JSONB{
				"job_id":              item.JobID,
				"user":                item.User,
				"job_name":            item.JobName,
				"partition":           item.Partition,
				"state":               item.State,
				"samples":             item.Samples,
				"idle_samples":        item.IdleSamples,
				"idle_ratio":          item.IdleRatio,
				"coverage_seconds":    item.CoverageSeconds,
				"min_coverage_ratio":  minCoverageRatio,
				"window_seconds":      windowSeconds,
				"first_observed_at":   item.FirstObservedAt.Format(time.RFC3339),
				"last_observed_at":    item.LastObservedAt.Format(time.RFC3339),
				"last_health":         item.LastHealth,
				"last_health_message": item.LastHealthMessage,
			}
			if nodes := jobCurrentNodeText(item.ClusterID, item.JobID); nodes != "" {
				labels["node"] = nodes
				labels["nodes"] = nodes
			}
			if item.ElapsedSeconds != nil {
				labels["elapsed_seconds"] = *item.ElapsedSeconds
			}
			clusterID := item.ClusterID
			state, firing, err := updateGenericAlertRuleState(rule, &clusterID, nil, "job", item.JobID, labels, fingerprint, true, now)
			if err != nil {
				result.Errors++
				continue
			}
			if !firing {
				continue
			}
			activeFingerprints[fingerprint] = struct{}{}
			if state.FiredAt == nil {
				firedAt := now
				state.FiredAt = &firedAt
				_ = database.DB.Save(&state).Error
			}
			message := jobIdleWindowAlertMessage(item, windowSeconds, ratioThreshold)
			if err := upsertAlertEventWithMessage(rule, item.ClusterID, nil, item.JobID, fingerprint, item.IdleRatio*100, "", message, labels, now); err == nil {
				result.Firing++
			} else {
				result.Errors++
			}
		}
	}
	return result
}

func isJobHealthRuleKey(keys ...string) bool {
	for _, key := range keys {
		switch strings.TrimSpace(key) {
		case "job-health-idle-window-ratio", "job-health-overloaded-sustained":
			return true
		}
	}
	return false
}

func jobIdleWindowCandidates(rule models.AlertRule, cutoff, upperBound time.Time, minSamples int, ratioThreshold float64, minCoverageSeconds float64, minElapsedSeconds int) ([]jobIdleWindowCandidate, error) {
	query := database.DB.Table("job_currents AS c").
		Select(`c.cluster_id, c.job_id, c."user", c.job_name, c.partition, c.state, c.elapsed_seconds,
			COUNT(s.id) AS samples,
			COUNT(s.id) FILTER (WHERE lower(s.health) = 'idle') AS idle_samples,
			(COUNT(s.id) FILTER (WHERE lower(s.health) = 'idle')::float / NULLIF(COUNT(s.id), 0)) AS idle_ratio,
			EXTRACT(EPOCH FROM (MAX(s.observed_at) - MIN(s.observed_at))) AS coverage_seconds,
			MIN(s.observed_at) AS first_observed_at,
			MAX(s.observed_at) AS last_observed_at,
			MAX(c.health) AS last_health,
			MAX(c.health_message) AS last_health_message`).
		Joins(`JOIN job_history_samples AS s ON s.cluster_id = c.cluster_id AND
			(s.job_id = c.job_id OR s.labels->>'array_display_id' = c.job_id OR s.values->>'array_display_id' = c.job_id OR
			 s.labels->>'internal_job_id' = NULLIF(c.labels->>'internal_job_id', '') OR s.values->>'internal_job_id' = NULLIF(c.values->>'internal_job_id', '') OR
			 s.job_id = NULLIF(c.labels->>'internal_job_id', '') OR s.job_id = NULLIF(c.values->>'internal_job_id', ''))`).
		Where("c.active = ? AND upper(c.state) IN ? AND upper(s.state) IN ? AND s.observed_at >= ? AND s.observed_at <= ? AND s.created_at <= ?",
			true,
			jobIdleWindowRunningStates(),
			jobIdleWindowRunningStates(),
			cutoff,
			upperBound,
			upperBound,
		).
		Where("s.values->>'data_quality' = ? AND s.values->>'data_quality.cpu' IN ? AND s.values->>'data_quality.memory' IN ? AND s.values->>'data_quality.processes' IN ?",
			"ok", []string{"observed", "observed_zero"}, []string{"observed", "observed_zero"}, []string{"observed", "observed_zero"}).
		Where(`coalesce(c."user", '') <> ''`).
		Where("COALESCE(c.elapsed_seconds, 0) >= ?", minElapsedSeconds).
		Group(`c.cluster_id, c.job_id, c."user", c.job_name, c.partition, c.state, c.elapsed_seconds`).
		Having(`COUNT(s.id) >= ?
				AND (COUNT(s.id) FILTER (WHERE lower(s.health) = 'idle')::float / NULLIF(COUNT(s.id), 0)) >= ?
				AND EXTRACT(EPOCH FROM (MAX(s.observed_at) - MIN(s.observed_at))) >= ?`, minSamples, ratioThreshold, minCoverageSeconds).
		Order("idle_ratio DESC, idle_samples DESC")
	if rule.ClusterID != nil {
		query = query.Where("c.cluster_id = ?", *rule.ClusterID)
	}
	var rows []jobIdleWindowCandidate
	return rows, query.Scan(&rows).Error
}

func jobIdleWindowAlertMessage(item jobIdleWindowCandidate, windowSeconds int, ratioThreshold float64) string {
	return fmt.Sprintf("作业 %s 最近 %.0f 分钟运行态低利用采样占比 %.1f%%，超过阈值 %.1f%%（%d/%d 个采样点，采样范围 %s 至 %s）；当前状态 %s",
		item.JobID,
		float64(windowSeconds)/60,
		item.IdleRatio*100,
		ratioThreshold*100,
		item.IdleSamples,
		item.Samples,
		item.FirstObservedAt.Format("2006-01-02 15:04:05"),
		item.LastObservedAt.Format("2006-01-02 15:04:05"),
		defaultString(item.LastHealth, "-"),
	)
}

func alertRuleAllowed(rule models.AlertRule, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	if _, ok := allowed[rule.DefinitionKey]; ok {
		return true
	}
	_, ok := allowed[rule.Key]
	return ok
}

func alertDataSourceAllowed(dataSource models.DataSource, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	if _, ok := allowed[dataSource.DefinitionKey]; ok {
		return true
	}
	_, ok := allowed[dataSource.Name]
	return ok
}

func alertVariableAllowed(variable models.PlatformVariable, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	_, ok := allowed[variable.Key]
	return ok
}
