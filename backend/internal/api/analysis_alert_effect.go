package api

import (
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/database"

	"github.com/gin-gonic/gin"
)

func GetAlertEffectDetails(c *gin.Context) {
	clusterID := parseAnalysisUint(c.Query("cluster_id"))
	if clusterID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster_id is required"})
		return
	}
	from, to := alertEffectTimeRange(c)
	page, pageSize := pagination(c)
	kind := strings.TrimSpace(c.Param("kind"))
	var (
		items any
		total int64
		err   error
	)
	switch kind {
	case "nodes":
		items, total, err = alertEffectNodeDetails(clusterID, from, to, page, pageSize)
	case "users":
		items, total, err = alertEffectUserDetails(clusterID, from, to, page, pageSize)
	case "jobs":
		items, total, err = alertEffectJobDetails(clusterID, from, to, page, pageSize, strings.TrimSpace(c.Query("user")))
	case "notifications":
		items, total, err = alertEffectNotificationDetails(clusterID, from, to, page, pageSize)
	case "unresolved":
		items, total, err = alertEffectUnresolvedDetails(clusterID, from, to, page, pageSize)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported alert effect detail kind"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize, "from": from, "to": to})
}

func alertEffectTimeRange(c *gin.Context) (time.Time, time.Time) {
	analysisRange := defaultString(c.Query("range"), "30d")
	to := time.Now()
	from := to.Add(-analysisRangeDuration(analysisRange))
	if strings.TrimSpace(analysisRange) == "all" {
		from = time.Date(2000, 1, 1, 0, 0, 0, 0, time.Local)
	}
	if parsed, ok := parseAnalysisTime(c.Query("to")); ok {
		to = parsed
	}
	if parsed, ok := parseAnalysisTime(c.Query("from")); ok {
		from = parsed
	}
	return from, to
}

type AlertEffectNodeDetail struct {
	Node                  string     `json:"node"`
	AlertCount            int64      `json:"alert_count"`
	NotificationCount     int64      `json:"notification_count"`
	FirstFiredAt          time.Time  `json:"first_fired_at"`
	LastFiredAt           time.Time  `json:"last_fired_at"`
	LastRuleName          string     `json:"last_rule_name"`
	Status                string     `json:"status"`
	ResolvedCount         int64      `json:"resolved_count"`
	UnresolvedCount       int64      `json:"unresolved_count"`
	AvgRecoverySeconds    *float64   `json:"avg_recovery_seconds"`
	LastResolvedAt        *time.Time `json:"last_resolved_at"`
	ApproxDurationSeconds *float64   `json:"approx_duration_seconds"`
}

func alertEffectNodeDetails(clusterID uint, from time.Time, to time.Time, page int, pageSize int) ([]AlertEffectNodeDetail, int64, error) {
	base := `
WITH node_alerts AS (
	SELECT
		e.id,
		COALESCE(NULLIF(e.hostname, ''), e.node_id::text, '-') AS node,
		COALESCE(NULLIF(ar.name, ''), NULLIF(ar.key, ''), e.metric_key, '-') AS rule_name,
		e.status,
		COALESCE(e.first_fired_at, e.created_at) AS first_fired_at,
		COALESCE(e.last_fired_at, e.updated_at) AS last_fired_at,
		e.resolved_at
	FROM alert_events e
	LEFT JOIN alert_rules ar ON ar.id = e.alert_rule_id
	WHERE e.cluster_id = ?
		AND (
			e.node_id IS NOT NULL
			OR e.metric_key ILIKE '%node%'
			OR e.title ILIKE '%节点%'
			OR e.title ILIKE '%Slurm%'
		)
		AND COALESCE(e.first_fired_at, e.created_at) <= ?
		AND COALESCE(e.resolved_at, e.last_fired_at, e.updated_at) >= ?
),
notice AS (
	SELECT alert_event_id, COUNT(*) AS notification_count
	FROM alert_notification_deliveries
	WHERE status = 'success'
	GROUP BY alert_event_id
),
ranked AS (
	SELECT *, ROW_NUMBER() OVER (PARTITION BY node ORDER BY last_fired_at DESC, id DESC) AS rn
	FROM node_alerts
)
`
	var total int64
	if err := database.DB.Raw(base+`SELECT COUNT(DISTINCT node) FROM node_alerts`, clusterID, to, from).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []AlertEffectNodeDetail{}
	query := base + `
SELECT
	a.node,
	COUNT(*) AS alert_count,
	COALESCE(SUM(n.notification_count), 0) AS notification_count,
	MIN(a.first_fired_at) AS first_fired_at,
	MAX(a.last_fired_at) AS last_fired_at,
	MAX(r.rule_name) FILTER (WHERE r.rn = 1) AS last_rule_name,
	CASE WHEN COUNT(*) FILTER (WHERE a.resolved_at IS NULL OR a.status <> 'resolved') > 0 THEN 'firing' ELSE 'resolved' END AS status,
	COUNT(*) FILTER (WHERE a.resolved_at IS NOT NULL OR a.status = 'resolved') AS resolved_count,
	COUNT(*) FILTER (WHERE a.resolved_at IS NULL AND a.status <> 'resolved') AS unresolved_count,
	AVG(EXTRACT(EPOCH FROM (a.resolved_at - a.first_fired_at))) FILTER (WHERE a.resolved_at IS NOT NULL) AS avg_recovery_seconds,
	MAX(a.resolved_at) AS last_resolved_at,
	SUM(EXTRACT(EPOCH FROM (COALESCE(a.resolved_at, LEAST(a.last_fired_at, ?)) - a.first_fired_at))) AS approx_duration_seconds
FROM node_alerts a
LEFT JOIN notice n ON n.alert_event_id = a.id
LEFT JOIN ranked r ON r.id = a.id
GROUP BY a.node
ORDER BY alert_count DESC, last_fired_at DESC
LIMIT ? OFFSET ?`
	err := database.DB.Raw(query, clusterID, to, from, to, pageSize, (page-1)*pageSize).Scan(&rows).Error
	return rows, total, err
}

type AlertEffectUserDetail struct {
	User               string     `json:"user"`
	TotalJobs          int64      `json:"total_jobs"`
	AbnormalJobs       int64      `json:"abnormal_jobs"`
	AbnormalRate       float64    `json:"abnormal_rate"`
	AbnormalTimeRatio  float64    `json:"abnormal_time_ratio"`
	AbnormalSeconds    float64    `json:"abnormal_seconds"`
	RuntimeSeconds     float64    `json:"runtime_seconds"`
	NotificationCount  int64      `json:"notification_count"`
	ResolvedAlerts     int64      `json:"resolved_alerts"`
	UnresolvedAlerts   int64      `json:"unresolved_alerts"`
	AvgRecoverySeconds *float64   `json:"avg_recovery_seconds"`
	FirstFiredAt       *time.Time `json:"first_fired_at"`
	LastFiredAt        *time.Time `json:"last_fired_at"`
}

func alertEffectUserDetails(clusterID uint, from time.Time, to time.Time, page int, pageSize int) ([]AlertEffectUserDetail, int64, error) {
	base := `
WITH jobs AS (
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(last_seen_at, ?::timestamptz) AS run_end
	FROM job_currents
	WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) <= ? AND last_seen_at >= ?
	UNION
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(end_observed_at, ?::timestamptz) AS run_end
	FROM job_histories
	WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) <= ? AND end_observed_at >= ?
),
alerts AS (
	SELECT
		e.id,
		COALESCE(NULLIF(e.labels->>'user', ''), NULLIF(e.labels->>'job_user', ''), NULLIF(e.labels->>'owner', ''), '-') AS username,
		COALESCE(NULLIF(e.labels->>'job_id', ''), e.hostname) AS job_id,
		COALESCE(e.first_fired_at, e.created_at) AS first_fired_at,
		COALESCE(e.last_fired_at, e.updated_at) AS last_fired_at,
		GREATEST(COALESCE(e.first_fired_at, e.created_at), ?::timestamptz) AS alert_start,
		LEAST(COALESCE(e.resolved_at, e.last_fired_at, e.updated_at), ?::timestamptz) AS alert_end,
		e.resolved_at,
		e.status
	FROM alert_events e
	WHERE e.cluster_id = ?
		AND COALESCE(e.first_fired_at, e.created_at) <= ?
		AND COALESCE(e.resolved_at, e.last_fired_at, e.updated_at) >= ?
		AND COALESCE(NULLIF(e.labels->>'job_id', ''), e.hostname, '') <> ''
		AND (e.labels->>'job_id' IS NOT NULL OR e.metric_key ILIKE '%job%' OR e.title ILIKE '%作业%')
),
notice AS (
	SELECT alert_event_id, COUNT(*) AS notification_count, MIN(sent_at) AS first_notified_at
	FROM alert_notification_deliveries
	WHERE status = 'success'
	GROUP BY alert_event_id
),
	totals AS (
		SELECT
			username,
			COUNT(DISTINCT job_id) AS total_jobs,
			SUM(GREATEST(EXTRACT(EPOCH FROM (run_end - run_start)), 0)) AS runtime_seconds
		FROM jobs
		GROUP BY username
	),
	job_runtime AS (
		SELECT
			username,
			job_id,
			SUM(GREATEST(EXTRACT(EPOCH FROM (run_end - run_start)), 0)) AS runtime_seconds
		FROM jobs
		GROUP BY username, job_id
	),
	agg AS (
		SELECT
			a.username,
			COUNT(DISTINCT a.job_id) FILTER (WHERE j.job_id IS NOT NULL) AS abnormal_jobs,
			COUNT(*) FILTER (WHERE a.resolved_at IS NOT NULL OR a.status = 'resolved') AS resolved_alerts,
			COUNT(*) FILTER (WHERE a.resolved_at IS NULL AND a.status <> 'resolved') AS unresolved_alerts,
			SUM(GREATEST(EXTRACT(EPOCH FROM (a.alert_end - a.alert_start)), 0)) FILTER (WHERE COALESCE(jr.runtime_seconds, 0) > 0) AS abnormal_seconds,
			COALESCE(SUM(n.notification_count), 0) AS notification_count,
			AVG(EXTRACT(EPOCH FROM (a.resolved_at - n.first_notified_at))) FILTER (WHERE a.resolved_at IS NOT NULL AND n.first_notified_at IS NOT NULL AND a.resolved_at >= n.first_notified_at) AS avg_recovery_seconds,
			MIN(a.first_fired_at) AS first_fired_at,
			MAX(a.last_fired_at) AS last_fired_at
		FROM alerts a
		LEFT JOIN notice n ON n.alert_event_id = a.id
		LEFT JOIN jobs j ON j.username = a.username AND j.job_id = a.job_id
		LEFT JOIN job_runtime jr ON jr.username = a.username AND jr.job_id = a.job_id
		GROUP BY a.username
		)
	`
	var total int64
	countArgs := []any{from, to, clusterID, to, from, from, to, clusterID, to, from, from, to, clusterID, to, from}
	if err := database.DB.Raw(base+`SELECT COUNT(*) FROM agg`, countArgs...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []AlertEffectUserDetail{}
	query := base + `
SELECT
	a.username AS "user",
	COALESCE(t.total_jobs, 0) AS total_jobs,
	a.abnormal_jobs,
	CASE WHEN COALESCE(t.total_jobs, 0) > 0 THEN a.abnormal_jobs::float / t.total_jobs::float * 100 ELSE 0 END AS abnormal_rate,
	CASE WHEN COALESCE(t.runtime_seconds, 0) > 0 THEN COALESCE(a.abnormal_seconds, 0) / t.runtime_seconds * 100 ELSE 0 END AS abnormal_time_ratio,
	COALESCE(a.abnormal_seconds, 0) AS abnormal_seconds,
	COALESCE(t.runtime_seconds, 0) AS runtime_seconds,
	a.notification_count,
	a.resolved_alerts,
	a.unresolved_alerts,
	a.avg_recovery_seconds,
	a.first_fired_at,
	a.last_fired_at
FROM agg a
LEFT JOIN totals t ON t.username = a.username
ORDER BY abnormal_time_ratio DESC, abnormal_rate DESC, abnormal_jobs DESC
LIMIT ? OFFSET ?`
	queryArgs := []any{from, to, clusterID, to, from, from, to, clusterID, to, from, from, to, clusterID, to, from, pageSize, (page - 1) * pageSize}
	err := database.DB.Raw(query, queryArgs...).Scan(&rows).Error
	return rows, total, err
}

type AlertEffectJobDetail struct {
	JobID             string     `json:"job_id"`
	User              string     `json:"user"`
	RuleName          string     `json:"rule_name"`
	Partition         string     `json:"partition"`
	Node              string     `json:"node"`
	AlertCount        int64      `json:"alert_count"`
	NotificationCount int64      `json:"notification_count"`
	FirstFiredAt      time.Time  `json:"first_fired_at"`
	LastFiredAt       time.Time  `json:"last_fired_at"`
	FirstNotifiedAt   *time.Time `json:"first_notified_at"`
	LastNotifiedAt    *time.Time `json:"last_notified_at"`
	ResolvedAt        *time.Time `json:"resolved_at"`
	Status            string     `json:"status"`
	RecoverySeconds   *float64   `json:"recovery_seconds"`
	AbnormalSeconds   float64    `json:"abnormal_seconds"`
	RuntimeSeconds    float64    `json:"runtime_seconds"`
	AbnormalTimeRatio float64    `json:"abnormal_time_ratio"`
}

func alertEffectJobDetails(clusterID uint, from time.Time, to time.Time, page int, pageSize int, userFilter string) ([]AlertEffectJobDetail, int64, error) {
	base := `
WITH jobs AS (
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(last_seen_at, ?::timestamptz) AS run_end
	FROM job_currents
	WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) <= ? AND last_seen_at >= ?
	UNION
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(end_observed_at, ?::timestamptz) AS run_end
	FROM job_histories
	WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) <= ? AND end_observed_at >= ?
),
alerts AS (
	SELECT
		e.id,
		COALESCE(NULLIF(e.labels->>'job_id', ''), e.hostname) AS job_id,
		COALESCE(NULLIF(e.labels->>'user', ''), NULLIF(e.labels->>'job_user', ''), NULLIF(e.labels->>'owner', ''), '-') AS username,
		COALESCE(NULLIF(ar.name, ''), NULLIF(ar.key, ''), e.metric_key, '-') AS rule_name,
		COALESCE(NULLIF(e.labels->>'partition', ''), '-') AS partition,
		COALESCE(NULLIF(e.labels->>'node', ''), NULLIF(e.labels->>'nodes', ''), '-') AS node,
		COALESCE(e.first_fired_at, e.created_at) AS first_fired_at,
		COALESCE(e.last_fired_at, e.updated_at) AS last_fired_at,
		GREATEST(COALESCE(e.first_fired_at, e.created_at), ?::timestamptz) AS alert_start,
		LEAST(COALESCE(e.resolved_at, e.last_fired_at, e.updated_at), ?::timestamptz) AS alert_end,
		e.resolved_at,
		e.status
	FROM alert_events e
	LEFT JOIN alert_rules ar ON ar.id = e.alert_rule_id
	WHERE e.cluster_id = ?
		AND COALESCE(e.first_fired_at, e.created_at) <= ?
		AND COALESCE(e.resolved_at, e.last_fired_at, e.updated_at) >= ?
		AND COALESCE(NULLIF(e.labels->>'job_id', ''), e.hostname, '') <> ''
		AND (e.labels->>'job_id' IS NOT NULL OR e.metric_key ILIKE '%job%' OR e.title ILIKE '%作业%')
),
notice AS (
	SELECT alert_event_id, COUNT(*) AS notification_count, MIN(sent_at) AS first_notified_at, MAX(sent_at) AS last_notified_at
	FROM alert_notification_deliveries
	WHERE status = 'success'
	GROUP BY alert_event_id
),
job_runtime AS (
	SELECT username, job_id, SUM(GREATEST(EXTRACT(EPOCH FROM (run_end - run_start)), 0)) AS runtime_seconds
	FROM jobs
	GROUP BY username, job_id
)
`
	filterSQL := ""
	args := []any{from, to, clusterID, to, from, from, to, clusterID, to, from, from, to, clusterID, to, from}
	if strings.TrimSpace(userFilter) != "" {
		filterSQL = ` WHERE username = ?`
		args = append(args, userFilter)
	}
	var total int64
	if err := database.DB.Raw(base+`SELECT COUNT(DISTINCT job_id) FROM alerts`+filterSQL, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []AlertEffectJobDetail{}
	query := base + `
SELECT
	a.job_id,
	MAX(a.username) AS "user",
	(ARRAY_AGG(a.rule_name ORDER BY a.last_fired_at DESC))[1] AS rule_name,
	MAX(a.partition) AS partition,
	MAX(a.node) AS node,
	COUNT(*) AS alert_count,
	COALESCE(SUM(n.notification_count), 0) AS notification_count,
	MIN(a.first_fired_at) AS first_fired_at,
	MAX(a.last_fired_at) AS last_fired_at,
	MIN(n.first_notified_at) AS first_notified_at,
	MAX(n.last_notified_at) AS last_notified_at,
	MAX(a.resolved_at) AS resolved_at,
	CASE WHEN COUNT(*) FILTER (WHERE a.resolved_at IS NULL AND a.status <> 'resolved') > 0 THEN 'firing' ELSE 'resolved' END AS status,
	AVG(EXTRACT(EPOCH FROM (a.resolved_at - n.first_notified_at))) FILTER (WHERE a.resolved_at IS NOT NULL AND n.first_notified_at IS NOT NULL AND a.resolved_at >= n.first_notified_at) AS recovery_seconds,
	SUM(GREATEST(EXTRACT(EPOCH FROM (a.alert_end - a.alert_start)), 0)) FILTER (WHERE COALESCE(jr.runtime_seconds, 0) > 0) AS abnormal_seconds,
	COALESCE(MAX(jr.runtime_seconds), 0) AS runtime_seconds,
	CASE WHEN COALESCE(MAX(jr.runtime_seconds), 0) > 0 THEN COALESCE(SUM(GREATEST(EXTRACT(EPOCH FROM (a.alert_end - a.alert_start)), 0)) FILTER (WHERE COALESCE(jr.runtime_seconds, 0) > 0), 0) / MAX(jr.runtime_seconds) * 100 ELSE 0 END AS abnormal_time_ratio
FROM alerts a
LEFT JOIN notice n ON n.alert_event_id = a.id
LEFT JOIN job_runtime jr ON jr.username = a.username AND jr.job_id = a.job_id
` + strings.Replace(filterSQL, "username", "a.username", 1) + `
GROUP BY a.job_id
ORDER BY abnormal_time_ratio DESC, alert_count DESC, last_fired_at DESC
LIMIT ? OFFSET ?`
	queryArgs := append([]any{}, args...)
	queryArgs = append(queryArgs, pageSize, (page-1)*pageSize)
	err := database.DB.Raw(query, queryArgs...).Scan(&rows).Error
	return rows, total, err
}

type AlertEffectNotificationDetail struct {
	RecipientType string     `json:"recipient_type"`
	RecipientKey  string     `json:"recipient_key"`
	ChannelType   string     `json:"channel_type"`
	DeliveryCount int64      `json:"delivery_count"`
	AlertCount    int64      `json:"alert_count"`
	SuccessCount  int64      `json:"success_count"`
	FailedCount   int64      `json:"failed_count"`
	FirstSentAt   *time.Time `json:"first_sent_at"`
	LastSentAt    *time.Time `json:"last_sent_at"`
}

func alertEffectNotificationDetails(clusterID uint, from time.Time, to time.Time, page int, pageSize int) ([]AlertEffectNotificationDetail, int64, error) {
	base := `
WITH deliveries AS (
	SELECT
		COALESCE(NULLIF(d.recipient_type, ''), NULLIF(c.type, ''), '-') AS recipient_type,
		COALESCE(NULLIF(d.recipient_key, ''), d.channel_key, '-') AS recipient_key,
		COALESCE(NULLIF(d.channel_type, ''), NULLIF(c.type, ''), d.channel_key, '-') AS channel_type,
		d.status,
		GREATEST(d.alert_count, 1) AS alert_count,
		d.sent_at,
		d.created_at
	FROM alert_notification_deliveries d
	LEFT JOIN alert_notification_channels c ON c.id = d.channel_id
	LEFT JOIN alert_events e ON e.id = d.alert_event_id
	WHERE d.created_at >= ? AND d.created_at <= ?
		AND (e.cluster_id = ? OR e.cluster_id IS NULL)
)
`
	var total int64
	if err := database.DB.Raw(base+`SELECT COUNT(*) FROM (SELECT 1 FROM deliveries GROUP BY recipient_type, recipient_key, channel_type) t`, from, to, clusterID).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []AlertEffectNotificationDetail{}
	query := base + `
SELECT
	recipient_type,
	recipient_key,
	channel_type,
	COUNT(*) AS delivery_count,
	COALESCE(SUM(alert_count), 0) AS alert_count,
	COUNT(*) FILTER (WHERE status = 'success') AS success_count,
	COUNT(*) FILTER (WHERE status = 'failed') AS failed_count,
	MIN(sent_at) AS first_sent_at,
	MAX(sent_at) AS last_sent_at
FROM deliveries
GROUP BY recipient_type, recipient_key, channel_type
ORDER BY delivery_count DESC, alert_count DESC
LIMIT ? OFFSET ?`
	err := database.DB.Raw(query, from, to, clusterID, pageSize, (page-1)*pageSize).Scan(&rows).Error
	return rows, total, err
}

type AlertEffectUnresolvedDetail struct {
	AlertEventID      uint       `json:"alert_event_id"`
	ObjectKey         string     `json:"object_key"`
	User              string     `json:"user"`
	RuleName          string     `json:"rule_name"`
	Severity          string     `json:"severity"`
	FirstFiredAt      time.Time  `json:"first_fired_at"`
	LastFiredAt       time.Time  `json:"last_fired_at"`
	FirstNotifiedAt   *time.Time `json:"first_notified_at"`
	LastNotifiedAt    *time.Time `json:"last_notified_at"`
	NotificationCount int64      `json:"notification_count"`
	DurationSeconds   float64    `json:"duration_seconds"`
	Status            string     `json:"status"`
}

func alertEffectUnresolvedDetails(clusterID uint, from time.Time, to time.Time, page int, pageSize int) ([]AlertEffectUnresolvedDetail, int64, error) {
	base := `
WITH notice AS (
	SELECT alert_event_id, COUNT(*) AS notification_count, MIN(sent_at) AS first_notified_at, MAX(sent_at) AS last_notified_at
	FROM alert_notification_deliveries
	WHERE status = 'success'
	GROUP BY alert_event_id
),
unresolved AS (
	SELECT
		e.id AS alert_event_id,
		COALESCE(NULLIF(e.labels->>'job_id', ''), NULLIF(e.hostname, ''), e.node_id::text, '-') AS object_key,
		COALESCE(NULLIF(e.labels->>'user', ''), NULLIF(e.labels->>'job_user', ''), NULLIF(e.labels->>'owner', ''), '-') AS "user",
		COALESCE(NULLIF(ar.name, ''), NULLIF(ar.key, ''), e.metric_key, '-') AS rule_name,
		e.severity,
		COALESCE(e.first_fired_at, e.created_at) AS first_fired_at,
		COALESCE(e.last_fired_at, e.updated_at) AS last_fired_at,
		n.first_notified_at,
		n.last_notified_at,
		COALESCE(n.notification_count, 0) AS notification_count,
		EXTRACT(EPOCH FROM (? - COALESCE(e.first_fired_at, e.created_at))) AS duration_seconds,
		e.status
	FROM alert_events e
	LEFT JOIN alert_rules ar ON ar.id = e.alert_rule_id
	LEFT JOIN notice n ON n.alert_event_id = e.id
	WHERE e.cluster_id = ?
		AND e.status <> 'resolved'
		AND e.resolved_at IS NULL
		AND COALESCE(e.first_fired_at, e.created_at) <= ?
		AND COALESCE(e.last_fired_at, e.updated_at) >= ?
)
`
	var total int64
	if err := database.DB.Raw(base+`SELECT COUNT(*) FROM unresolved`, to, clusterID, to, from).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []AlertEffectUnresolvedDetail{}
	query := base + `
SELECT *
FROM unresolved
ORDER BY duration_seconds DESC, last_fired_at DESC
LIMIT ? OFFSET ?`
	err := database.DB.Raw(query, to, clusterID, to, from, pageSize, (page-1)*pageSize).Scan(&rows).Error
	return rows, total, err
}
