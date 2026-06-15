package jobs

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm/clause"
)

type userLoginBuildState struct {
	knownFrom       map[string]bool
	currentSessions int
	historySessions int
	loginNodes      map[string]bool
	lastLoginAt     *time.Time
	labels          models.JSONB
	values          models.JSONB
}

func archiveUserLogins(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	sourceConfig := taskSection(config, "source")
	queryConfig := taskSection(config, "query")
	sinkConfig := taskSection(config, "sink")
	policyConfig := taskSection(config, "policy")

	if err := api.SyncDataSourceConfigProjection(); err != nil {
		return taskRunResult{}, err
	}
	var dataSources []models.DataSource
	query := database.DB.Preload("Clusters").Where("definition_source = ? AND type = ?", "config_file", "prometheus")
	if keys := taskSectionStringSet(sourceConfig, "data_source_keys"); len(keys) > 0 {
		query = query.Where("definition_key IN ?", mapStringKeys(keys))
	}
	if err := query.Find(&dataSources).Error; err != nil {
		return taskRunResult{}, err
	}
	if len(dataSources) == 0 {
		return taskRunResult{}, fmt.Errorf("no prometheus data sources matched for user login archive")
	}

	clusterCodes := taskSectionStringSet(sourceConfig, "cluster_codes")
	now := time.Now()
	cacheTTL := time.Duration(taskSectionInt(sinkConfig, "cache_ttl_seconds", 600)) * time.Second
	if cacheTTL < time.Minute {
		cacheTTL = time.Minute
	}

	var clusters int
	var snapshots int
	var sessions int
	for _, dataSource := range dataSources {
		for _, cluster := range dataSource.Clusters {
			if len(clusterCodes) > 0 {
				if _, ok := clusterCodes[cluster.Code]; !ok {
					continue
				}
			}
			result, err := collectUserLoginAudit(ctx, dataSource, cluster, queryConfig, policyConfig, now)
			if err != nil {
				return taskRunResult{}, fmt.Errorf("%s: %w", cluster.Code, err)
			}
			if err := upsertUserLoginSnapshots(result.Snapshots); err != nil {
				return taskRunResult{}, fmt.Errorf("%s: %w", cluster.Code, err)
			}
			if err := replaceUserLoginSessions(cluster.ID, result.Sessions); err != nil {
				return taskRunResult{}, fmt.Errorf("%s: %w", cluster.Code, err)
			}
			warmUserLoginAuditCache(ctx, cluster.ID, result, cacheTTL)
			clusters++
			snapshots += len(result.Snapshots)
			sessions += len(result.Sessions)
		}
	}

	if taskSectionBool(policyConfig, "cleanup_expired", true) {
		retention := time.Duration(taskSectionInt(policyConfig, "retention_seconds", 604800)) * time.Second
		sessionRetention := time.Duration(taskSectionInt(policyConfig, "session_retention_seconds", 86400)) * time.Second
		batchSize := taskSectionInt(policyConfig, "cleanup_batch_size", 5000)
		if retention > 0 && batchSize > 0 {
			database.DB.Where("last_collected_at < ?", now.Add(-retention)).Limit(batchSize).Delete(&models.UserLoginSnapshot{})
		}
		if sessionRetention > 0 && batchSize > 0 {
			database.DB.Where("last_collected_at < ?", now.Add(-sessionRetention)).Limit(batchSize).Delete(&models.UserLoginSession{})
		}
	}
	return taskRunResult{Message: fmt.Sprintf("archived user login audit clusters=%d snapshots=%d sessions=%d cache_ttl=%s", clusters, snapshots, sessions, cacheTTL)}, nil
}

type userLoginAuditCollection struct {
	Snapshots []models.UserLoginSnapshot `json:"snapshots"`
	Sessions  []models.UserLoginSession  `json:"sessions"`
	Summary   map[string]any             `json:"summary"`
}

func collectUserLoginAudit(ctx context.Context, dataSource models.DataSource, cluster models.Cluster, queryConfig models.JSONB, policyConfig models.JSONB, collectedAt time.Time) (userLoginAuditCollection, error) {
	states := map[string]*userLoginBuildState{}
	addKnownUsersFromDatabase(cluster.ID, states)

	selector := userLoginSelector(cluster.Code, queryConfig)
	activeQuery := fmt.Sprintf("sum by (user) (max by (user,instance) (%s{%s}))", taskSectionString(queryConfig, "session_metric", "node_ext_user_login_sessions"), selector)
	historyQuery := fmt.Sprintf("sum by (user) (max by (user,instance) (%s{%s}))", taskSectionString(queryConfig, "history_sessions_metric", "node_ext_user_login_history_sessions"), selector)
	lastLoginQuery := fmt.Sprintf("max by (user) (%s{%s})", taskSectionString(queryConfig, "last_login_metric", "node_ext_user_last_login_timestamp_seconds"), selector)
	nodesQuery := fmt.Sprintf("max by (user,instance) (%s{%s})", taskSectionString(queryConfig, "session_metric", "node_ext_user_login_sessions"), selector)
	sessionInfoQuery := fmt.Sprintf("%s{%s}", taskSectionString(queryConfig, "session_info_metric", "node_ext_user_login_session_info"), selector)
	sessionStartQuery := fmt.Sprintf("%s{%s}", taskSectionString(queryConfig, "session_start_metric", "node_ext_user_login_session_start_timestamp_seconds"), selector)
	totalQuery := fmt.Sprintf("sum(max by (instance) (%s{%s}))", taskSectionString(queryConfig, "session_total_metric", "node_ext_user_login_sessions_total"), selector)
	zombieMetric := strings.TrimSpace(taskSectionString(queryConfig, "zombie_process_metric", "node_ext_user_zombie_processes_total"))
	zombieQuery := fmt.Sprintf("sum(max by (instance) (%s{%s}))", zombieMetric, selector)

	activeTotal := 0
	if err := collectUserMetricInt(ctx, dataSource, activeQuery, states, "login_metric", func(state *userLoginBuildState, value int) {
		state.currentSessions = value
		activeTotal += value
	}); err != nil {
		return userLoginAuditCollection{}, err
	}
	if err := collectUserMetricInt(ctx, dataSource, historyQuery, states, "login_metric", func(state *userLoginBuildState, value int) {
		state.historySessions = value
	}); err != nil {
		return userLoginAuditCollection{}, err
	}
	if err := collectUserLastLogin(ctx, dataSource, lastLoginQuery, states); err != nil {
		return userLoginAuditCollection{}, err
	}
	if err := collectUserLoginNodes(ctx, dataSource, nodesQuery, states); err != nil {
		return userLoginAuditCollection{}, err
	}
	sessions, err := collectCurrentLoginSessions(ctx, dataSource, cluster.ID, sessionInfoQuery, sessionStartQuery, collectedAt)
	if err != nil {
		return userLoginAuditCollection{}, err
	}

	inactiveDays := taskSectionInt(policyConfig, "inactive_threshold_days", 90)
	if inactiveDays <= 0 {
		inactiveDays = 90
	}
	snapshots := userLoginSnapshotsFromStates(cluster.ID, states, inactiveDays, collectedAt)
	sessionTotal := querySingleInt(ctx, dataSource, totalQuery)
	zombieTotal := querySingleInt(ctx, dataSource, zombieQuery)
	summary := userLoginSummary(snapshots, len(sessions), sessionTotal, activeTotal, zombieTotal, collectedAt)
	return userLoginAuditCollection{Snapshots: snapshots, Sessions: sessions, Summary: summary}, nil
}

func addKnownUsersFromDatabase(clusterID uint, states map[string]*userLoginBuildState) {
	var quotaUsers []string
	_ = database.DB.Model(&models.StorageQuotaSample{}).
		Where("cluster_id = ? AND object_type = ? AND object_name <> ''", clusterID, "user").
		Distinct("object_name").
		Pluck("object_name", &quotaUsers).Error
	for _, username := range quotaUsers {
		userLoginState(states, username).knownFrom["gpfs_quota"] = true
	}

	var currentUsers []string
	_ = database.DB.Model(&models.JobCurrent{}).
		Where("cluster_id = ? AND user <> ''", clusterID).
		Distinct("\"user\"").
		Pluck("user", &currentUsers).Error
	for _, username := range currentUsers {
		userLoginState(states, username).knownFrom["job_current"] = true
	}

	var historyUsers []string
	_ = database.DB.Model(&models.JobHistory{}).
		Where("cluster_id = ? AND user <> ''", clusterID).
		Distinct("\"user\"").
		Pluck("user", &historyUsers).Error
	for _, username := range historyUsers {
		userLoginState(states, username).knownFrom["job_history"] = true
	}
}

func collectUserMetricInt(ctx context.Context, dataSource models.DataSource, query string, states map[string]*userLoginBuildState, source string, apply func(*userLoginBuildState, int)) error {
	result, err := queryPrometheus(ctx, dataSource, query)
	if err != nil {
		return err
	}
	for _, sample := range result.Data.Result {
		username := strings.TrimSpace(sample.Metric["user"])
		if username == "" {
			continue
		}
		state := userLoginState(states, username)
		state.knownFrom[source] = true
		apply(state, int(sampleValue(sample)))
	}
	return nil
}

func collectUserLastLogin(ctx context.Context, dataSource models.DataSource, query string, states map[string]*userLoginBuildState) error {
	result, err := queryPrometheus(ctx, dataSource, query)
	if err != nil {
		return err
	}
	for _, sample := range result.Data.Result {
		username := strings.TrimSpace(sample.Metric["user"])
		seconds := sampleValue(sample)
		if username == "" || seconds <= 0 {
			continue
		}
		timestamp := time.Unix(int64(seconds), 0)
		state := userLoginState(states, username)
		state.knownFrom["login_metric"] = true
		if state.lastLoginAt == nil || timestamp.After(*state.lastLoginAt) {
			state.lastLoginAt = &timestamp
		}
	}
	return nil
}

func collectUserLoginNodes(ctx context.Context, dataSource models.DataSource, query string, states map[string]*userLoginBuildState) error {
	result, err := queryPrometheus(ctx, dataSource, query)
	if err != nil {
		return err
	}
	for _, sample := range result.Data.Result {
		username := strings.TrimSpace(sample.Metric["user"])
		instance := strings.TrimSpace(sample.Metric["instance"])
		if username == "" || instance == "" || sampleValue(sample) <= 0 {
			continue
		}
		state := userLoginState(states, username)
		state.knownFrom["login_metric"] = true
		state.loginNodes[instance] = true
	}
	return nil
}

func collectCurrentLoginSessions(ctx context.Context, dataSource models.DataSource, clusterID uint, infoQuery string, startQuery string, collectedAt time.Time) ([]models.UserLoginSession, error) {
	starts := map[string]time.Time{}
	startResult, err := queryPrometheus(ctx, dataSource, startQuery)
	if err != nil {
		return nil, err
	}
	for _, sample := range startResult.Data.Result {
		seconds := sampleValue(sample)
		if seconds <= 0 {
			continue
		}
		starts[userLoginSessionKey(sample.Metric)] = time.Unix(int64(seconds), 0)
	}

	infoResult, err := queryPrometheus(ctx, dataSource, infoQuery)
	if err != nil {
		return nil, err
	}
	itemsByKey := map[string]*models.UserLoginSession{}
	jobsByKey := map[string]map[string]bool{}
	for _, sample := range infoResult.Data.Result {
		username := strings.TrimSpace(sample.Metric["user"])
		if username == "" || sampleValue(sample) <= 0 {
			continue
		}
		key := userLoginSessionKey(sample.Metric)
		var startAt *time.Time
		if value, ok := starts[key]; ok {
			value := value
			startAt = &value
		}
		var duration *float64
		if startAt != nil {
			value := collectedAt.Sub(*startAt).Seconds()
			if value >= 0 {
				duration = &value
			}
		}
		item, ok := itemsByKey[key]
		if !ok {
			item = &models.UserLoginSession{
				ClusterID:       clusterID,
				Username:        username,
				Instance:        strings.TrimSpace(sample.Metric["instance"]),
				TTY:             strings.TrimSpace(sample.Metric["tty"]),
				Source:          strings.TrimSpace(sample.Metric["source"]),
				Session:         strings.TrimSpace(sample.Metric["session"]),
				StartAt:         startAt,
				DurationSeconds: duration,
				Labels:          labelsToJSONB(sample.Metric),
				ObservedAt:      collectedAt,
				LastCollectedAt: collectedAt,
			}
			itemsByKey[key] = item
			jobsByKey[key] = map[string]bool{}
		}
		if job := strings.TrimSpace(sample.Metric["job"]); job != "" {
			jobsByKey[key][job] = true
		}
	}
	items := make([]models.UserLoginSession, 0, len(itemsByKey))
	for key, item := range itemsByKey {
		if jobs := sortedBoolKeys(jobsByKey[key]); len(jobs) > 0 {
			item.Labels["scrape_jobs"] = strings.Join(jobs, ",")
		}
		items = append(items, *item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Username == items[j].Username {
			return items[i].Instance < items[j].Instance
		}
		return items[i].Username < items[j].Username
	})
	return items, nil
}

func userLoginSnapshotsFromStates(clusterID uint, states map[string]*userLoginBuildState, inactiveThresholdDays int, collectedAt time.Time) []models.UserLoginSnapshot {
	items := make([]models.UserLoginSnapshot, 0, len(states))
	for username, state := range states {
		if strings.TrimSpace(username) == "" {
			continue
		}
		status, message, days := userLoginStatus(state, inactiveThresholdDays, collectedAt)
		items = append(items, models.UserLoginSnapshot{
			ClusterID:             clusterID,
			Username:              username,
			KnownFrom:             strings.Join(sortedBoolKeys(state.knownFrom), ","),
			CurrentSessions:       state.currentSessions,
			HistorySessions:       state.historySessions,
			LoginNodes:            strings.Join(sortedBoolKeys(state.loginNodes), ","),
			LastLoginAt:           state.lastLoginAt,
			DaysSinceLastLogin:    days,
			Status:                status,
			StatusMessage:         message,
			InactiveThresholdDays: inactiveThresholdDays,
			Labels:                state.labels,
			Values:                state.values,
			ObservedAt:            collectedAt,
			LastCollectedAt:       collectedAt,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Status == items[j].Status {
			return items[i].Username < items[j].Username
		}
		return items[i].Status < items[j].Status
	})
	return items
}

func userLoginStatus(state *userLoginBuildState, inactiveThresholdDays int, now time.Time) (string, string, *float64) {
	if state.currentSessions > 0 {
		return "online", "当前在登录节点存在会话", nil
	}
	if state.lastLoginAt == nil {
		return "no_record", "用户存在于平台数据中，但当前登录历史窗口内没有登录记录", nil
	}
	days := now.Sub(*state.lastLoginAt).Hours() / 24
	if days >= float64(inactiveThresholdDays) {
		return "inactive", fmt.Sprintf("最近 %.1f 天未登录，超过阈值 %d 天", days, inactiveThresholdDays), &days
	}
	return "recent", fmt.Sprintf("最近 %.1f 天内登录过", days), &days
}

func userLoginSummary(snapshots []models.UserLoginSnapshot, sessionRows int, sessionTotal int, activeTotal int, zombieTotal int, observedAt time.Time) map[string]any {
	counts := map[string]int{}
	for _, item := range snapshots {
		counts[item.Status]++
	}
	return map[string]any{
		"known_users":            len(snapshots),
		"online_users":           counts["online"],
		"recent_users":           counts["recent"],
		"inactive_users":         counts["inactive"],
		"no_record_users":        counts["no_record"],
		"session_rows":           sessionRows,
		"session_total":          sessionTotal,
		"active_user_sessions":   activeTotal,
		"zombie_processes_total": zombieTotal,
		"observed_at":            observedAt,
	}
}

func upsertUserLoginSnapshots(items []models.UserLoginSnapshot) error {
	if len(items) == 0 {
		return nil
	}
	return database.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "cluster_id"}, {Name: "username"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"known_from",
			"current_sessions",
			"history_sessions",
			"login_nodes",
			"last_login_at",
			"days_since_last_login",
			"status",
			"status_message",
			"inactive_threshold_days",
			"labels",
			"values",
			"observed_at",
			"last_collected_at",
			"updated_at",
		}),
	}).Create(&items).Error
}

func replaceUserLoginSessions(clusterID uint, items []models.UserLoginSession) error {
	if err := database.DB.Where("cluster_id = ?", clusterID).Delete(&models.UserLoginSession{}).Error; err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	return database.DB.Create(&items).Error
}

func warmUserLoginAuditCache(ctx context.Context, clusterID uint, collection userLoginAuditCollection, ttl time.Duration) {
	payload := map[string]any{
		"summary":   collection.Summary,
		"cached_at": time.Now(),
	}
	_ = cache.SetJSON(ctx, cache.UserLoginAuditKey(clusterID), payload, ttl)
}

func userLoginSelector(clusterCode string, config models.JSONB) string {
	label := taskSectionString(config, "selector_label", "site")
	roleRegex := taskSectionString(config, "login_role_regex", "login")
	parts := []string{
		fmt.Sprintf(`%s="%s"`, label, escapePromLabelValue(clusterCode)),
		fmt.Sprintf(`role=~"%s"`, escapePromLabelValue(roleRegex)),
	}
	if instanceRegex := strings.TrimSpace(taskSectionString(config, "instance_regex", "")); instanceRegex != "" {
		parts = append(parts, fmt.Sprintf(`instance=~"%s"`, escapePromLabelValue(instanceRegex)))
	}
	return strings.Join(parts, ",")
}

func userLoginState(states map[string]*userLoginBuildState, username string) *userLoginBuildState {
	username = strings.TrimSpace(username)
	if state, ok := states[username]; ok {
		return state
	}
	state := &userLoginBuildState{
		knownFrom:  map[string]bool{},
		loginNodes: map[string]bool{},
		labels:     models.JSONB{},
		values:     models.JSONB{},
	}
	states[username] = state
	return state
}

func sortedBoolKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key, ok := range values {
		if ok && strings.TrimSpace(key) != "" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

func userLoginSessionKey(labels map[string]string) string {
	return strings.Join([]string{
		labels["user"],
		labels["tty"],
		labels["source"],
		labels["session"],
		labels["instance"],
	}, "\x00")
}

func querySingleInt(ctx context.Context, dataSource models.DataSource, query string) int {
	result, err := queryPrometheus(ctx, dataSource, query)
	if err != nil || len(result.Data.Result) == 0 {
		return 0
	}
	return int(sampleValue(result.Data.Result[0]))
}
