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
WITH ordered AS (
	SELECT
		h.*,
		LAG(h.action) OVER (PARTITION BY h.fingerprint ORDER BY h.occurred_at, h.id) AS previous_action,
		MIN(h.occurred_at) FILTER (WHERE h.action = 'resolved') OVER (
			PARTITION BY h.fingerprint ORDER BY h.occurred_at, h.id ROWS BETWEEN CURRENT ROW AND UNBOUNDED FOLLOWING
		) AS next_resolved_at
	FROM alert_event_histories h
	WHERE h.cluster_id = ?
		AND (
			h.node_id IS NOT NULL
			OR h.metric_key ILIKE '%node%'
			OR h.title ILIKE '%节点%'
			OR h.title ILIKE '%Slurm%'
		)
), cycle_starts AS (
	SELECT * FROM ordered
	WHERE action IN ('firing', 'refiring')
		AND COALESCE(previous_action, 'resolved') NOT IN ('firing', 'refiring')
), node_alerts AS (
	SELECT
		s.alert_event_id AS id,
		s.fingerprint,
		COALESCE(NULLIF(s.hostname, ''), s.node_id::text, '-') AS node,
		COALESCE(NULLIF(ar.name, ''), NULLIF(ar.key, ''), s.metric_key, '-') AS rule_name,
		s.occurred_at AS first_fired_at,
		s.occurred_at AS last_fired_at,
		s.next_resolved_at AS resolved_at
	FROM cycle_starts s
	LEFT JOIN alert_rules ar ON ar.id = s.alert_rule_id
	WHERE s.occurred_at <= ?
		AND COALESCE(s.next_resolved_at, ?::timestamptz) >= ?
		AND (
			s.next_resolved_at IS NOT NULL
			OR EXISTS (
				SELECT 1 FROM alert_events current_event
				WHERE current_event.id = s.alert_event_id
					AND (current_event.status IN ('firing', 'pending') OR current_event.resolved_at > ?::timestamptz)
			)
		)
),
notice AS (
	SELECT a.fingerprint, a.first_fired_at,
		COUNT(d.id) FILTER (WHERE d.notify_action <> 'digest_member') AS notification_count
	FROM node_alerts a
	LEFT JOIN alert_notification_deliveries d ON d.alert_event_id = a.id
		AND d.status = 'success' AND d.sent_at >= a.first_fired_at
		AND d.sent_at <= COALESCE(a.resolved_at, ?::timestamptz)
	GROUP BY a.fingerprint, a.first_fired_at
),
ranked AS (
	SELECT *, ROW_NUMBER() OVER (PARTITION BY node ORDER BY last_fired_at DESC, id DESC) AS rn
	FROM node_alerts
)
`
	var total int64
	baseArgs := []any{clusterID, to, to, from, to, to}
	if err := database.DB.Raw(base+`SELECT COUNT(DISTINCT node) FROM node_alerts`, baseArgs...).Scan(&total).Error; err != nil {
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
	CASE WHEN COUNT(*) FILTER (WHERE a.resolved_at IS NULL) > 0 THEN 'firing' ELSE 'resolved' END AS status,
	COUNT(*) FILTER (WHERE a.resolved_at IS NOT NULL) AS resolved_count,
	COUNT(*) FILTER (WHERE a.resolved_at IS NULL) AS unresolved_count,
	AVG(EXTRACT(EPOCH FROM (a.resolved_at - a.first_fired_at))) FILTER (WHERE a.resolved_at IS NOT NULL) AS avg_recovery_seconds,
	MAX(a.resolved_at) AS last_resolved_at,
	SUM(GREATEST(EXTRACT(EPOCH FROM (LEAST(COALESCE(a.resolved_at, ?::timestamptz), ?::timestamptz) - GREATEST(a.first_fired_at, ?::timestamptz))), 0)) AS approx_duration_seconds
FROM node_alerts a
LEFT JOIN notice n ON n.fingerprint = a.fingerprint AND n.first_fired_at = a.first_fired_at
LEFT JOIN ranked r ON r.id = a.id
GROUP BY a.node
ORDER BY alert_count DESC, last_fired_at DESC
LIMIT ? OFFSET ?`
	queryArgs := append([]any{}, baseArgs...)
	queryArgs = append(queryArgs, to, to, from, pageSize, (page-1)*pageSize)
	err := database.DB.Raw(query, queryArgs...).Scan(&rows).Error
	return rows, total, err
}

type AlertEffectUserDetail struct {
	User               string     `json:"user"`
	TotalJobs          int64      `json:"total_jobs"`
	AbnormalJobs       int64      `json:"abnormal_jobs"`
	AbnormalRate       *float64   `json:"abnormal_rate"`
	CoverageComplete   bool       `json:"coverage_complete"`
	AbnormalTimeRatio  *float64   `json:"abnormal_time_ratio"`
	AbnormalSeconds    float64    `json:"abnormal_seconds"`
	RuntimeSeconds     float64    `json:"runtime_seconds"`
	RuntimeCovered     bool       `json:"runtime_covered"`
	NotificationCount  int64      `json:"notification_count"`
	ResolvedAlerts     int64      `json:"resolved_alerts"`
	UnresolvedAlerts   int64      `json:"unresolved_alerts"`
	AvgRecoverySeconds *float64   `json:"avg_recovery_seconds"`
	FirstFiredAt       *time.Time `json:"first_fired_at"`
	LastFiredAt        *time.Time `json:"last_fired_at"`
}

func alertEffectUserDetails(clusterID uint, from time.Time, to time.Time, page int, pageSize int) ([]AlertEffectUserDetail, int64, error) {
	base := `
WITH job_rows AS (
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(last_seen_at, ?::timestamptz) AS run_end
	FROM job_currents
	WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) < ? AND last_seen_at >= ?
	UNION
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(end_observed_at, ?::timestamptz) AS run_end
	FROM job_histories
	WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) < ? AND end_observed_at >= ?
), job_identities AS (
	SELECT DISTINCT username, job_id
	FROM job_rows
	WHERE COALESCE(job_id, '') <> ''
), job_multiranges AS (
	SELECT username, job_id, range_agg(tstzrange(run_start, run_end, '[)')) AS ranges
	FROM job_rows WHERE run_end > run_start
	GROUP BY username, job_id
), jobs AS (
	SELECT username, job_id, unnest(ranges) AS run_range
	FROM job_multiranges
),
ordered_alerts AS (
	SELECT
		h.*,
		LAG(h.action) OVER (PARTITION BY h.fingerprint ORDER BY h.occurred_at, h.id) AS previous_action,
		MIN(h.occurred_at) FILTER (WHERE h.action = 'resolved') OVER (
			PARTITION BY h.fingerprint ORDER BY h.occurred_at, h.id ROWS BETWEEN CURRENT ROW AND UNBOUNDED FOLLOWING
		) AS next_resolved_at
	FROM alert_event_histories h
	WHERE h.cluster_id = ?
		AND COALESCE(NULLIF(h.labels->>'job_id', ''), h.hostname, '') <> ''
		AND NULLIF(h.labels->>'job_id', '') IS NOT NULL
), cycle_starts AS (
	SELECT * FROM ordered_alerts
	WHERE action IN ('firing', 'refiring')
		AND COALESCE(previous_action, 'resolved') NOT IN ('firing', 'refiring')
), alerts AS (
	SELECT
		s.alert_event_id AS id,
		s.fingerprint,
		COALESCE(NULLIF(s.labels->>'user', ''), NULLIF(s.labels->>'job_user', ''), NULLIF(s.labels->>'owner', ''), '-') AS username,
		COALESCE(NULLIF(s.labels->>'job_id', ''), s.hostname) AS job_id,
		s.occurred_at AS first_fired_at,
		s.occurred_at AS last_fired_at,
		GREATEST(s.occurred_at, ?::timestamptz) AS alert_start,
		LEAST(COALESCE(s.next_resolved_at, ?::timestamptz), ?::timestamptz) AS alert_end,
		s.next_resolved_at AS resolved_at,
		CASE WHEN s.next_resolved_at IS NOT NULL AND s.next_resolved_at <= ?
			THEN 'resolved' ELSE 'firing' END AS status
	FROM cycle_starts s
	WHERE s.occurred_at <= ?
		AND COALESCE(s.next_resolved_at, ?::timestamptz) >= ?
		AND (
			s.next_resolved_at IS NOT NULL
			OR EXISTS (
				SELECT 1 FROM alert_events current_event
				WHERE current_event.id = s.alert_event_id
					AND (current_event.status IN ('firing', 'pending') OR current_event.resolved_at > ?::timestamptz)
			)
		)
),
notice AS (
	SELECT a.fingerprint, a.first_fired_at,
		COUNT(d.id) FILTER (WHERE d.notify_action <> 'digest_member') AS notification_count,
		MIN(d.sent_at) AS first_notified_at
	FROM alerts a
	LEFT JOIN alert_notification_deliveries d ON d.alert_event_id = a.id
		AND d.status = 'success' AND d.sent_at >= a.first_fired_at
		AND d.sent_at <= COALESCE(a.resolved_at, ?::timestamptz)
	GROUP BY a.fingerprint, a.first_fired_at
),
	totals AS (
		SELECT
			username,
			COUNT(DISTINCT job_id) AS total_jobs,
			SUM(EXTRACT(EPOCH FROM (upper(run_range) - lower(run_range)))) AS runtime_seconds
		FROM jobs
		GROUP BY username
	),
	known_totals AS (
		SELECT username, COUNT(DISTINCT job_id) AS total_jobs
		FROM (
			SELECT username, job_id FROM job_identities
			UNION
			SELECT DISTINCT username, job_id FROM alerts WHERE username <> '-' AND COALESCE(job_id, '') <> ''
		) known_jobs
		GROUP BY username
	),
	coverage AS (
		SELECT a.username,
			COUNT(*) FILTER (WHERE j.job_id IS NULL) = 0 AS coverage_complete
		FROM (SELECT DISTINCT username, job_id FROM alerts WHERE username <> '-') a
		LEFT JOIN job_identities j
			ON j.username = a.username AND j.job_id = a.job_id
		GROUP BY a.username
	),
	runtime_coverage AS (
		SELECT a.username,
			COUNT(*) FILTER (WHERE j.job_id IS NULL) = 0 AS runtime_covered
		FROM (SELECT DISTINCT username, job_id FROM alerts WHERE username <> '-') a
		LEFT JOIN (SELECT DISTINCT username, job_id FROM jobs) j
			ON j.username = a.username AND j.job_id = a.job_id
		GROUP BY a.username
	),
	alert_job_overlaps AS (
		SELECT a.username, a.job_id,
			tstzrange(GREATEST(a.alert_start, lower(j.run_range)), LEAST(a.alert_end, upper(j.run_range)), '[)') AS overlap_range
		FROM alerts a
		JOIN jobs j ON j.username = a.username AND j.job_id = a.job_id
			AND a.alert_start < upper(j.run_range) AND a.alert_end > lower(j.run_range)
	),
	abnormal_multiranges AS (
		SELECT username, job_id, range_agg(overlap_range) AS ranges
		FROM alert_job_overlaps WHERE NOT isempty(overlap_range)
		GROUP BY username, job_id
	),
	abnormal_ranges AS (
		SELECT username, job_id, unnest(ranges) AS abnormal_range
		FROM abnormal_multiranges
	),
	abnormal_duration AS (
		SELECT username,
			SUM(EXTRACT(EPOCH FROM (upper(abnormal_range) - lower(abnormal_range)))) AS abnormal_seconds
		FROM abnormal_ranges GROUP BY username
	),
	agg AS (
		SELECT
			a.username,
			COUNT(DISTINCT a.job_id) AS abnormal_jobs,
			COUNT(*) FILTER (WHERE a.resolved_at IS NOT NULL OR a.status = 'resolved') AS resolved_alerts,
			COUNT(*) FILTER (WHERE a.resolved_at IS NULL AND a.status <> 'resolved') AS unresolved_alerts,
			COALESCE(SUM(n.notification_count), 0) AS notification_count,
			AVG(EXTRACT(EPOCH FROM (a.resolved_at - n.first_notified_at))) FILTER (WHERE a.resolved_at IS NOT NULL AND n.first_notified_at IS NOT NULL AND a.resolved_at >= n.first_notified_at) AS avg_recovery_seconds,
			MIN(a.first_fired_at) AS first_fired_at,
			MAX(a.last_fired_at) AS last_fired_at
		FROM alerts a
		LEFT JOIN notice n ON n.fingerprint = a.fingerprint AND n.first_fired_at = a.first_fired_at
		WHERE a.username <> '-'
		GROUP BY a.username
		)
	`
	var total int64
	countArgs := []any{from, to, clusterID, to, from, from, to, clusterID, to, from, clusterID, from, to, to, to, to, to, from, to, to}
	if err := database.DB.Raw(base+`SELECT COUNT(*) FROM agg`, countArgs...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []AlertEffectUserDetail{}
	query := base + `
SELECT
	a.username AS "user",
	COALESCE(kt.total_jobs, 0) AS total_jobs,
	a.abnormal_jobs,
	CASE WHEN COALESCE(c.coverage_complete, false) AND COALESCE(kt.total_jobs, 0) > 0
		THEN a.abnormal_jobs::float / kt.total_jobs::float * 100 ELSE NULL END AS abnormal_rate,
	COALESCE(c.coverage_complete, false) AS coverage_complete,
	CASE WHEN COALESCE(rc.runtime_covered, false) AND COALESCE(t.runtime_seconds, 0) > 0
		THEN COALESCE(ad.abnormal_seconds, 0) / t.runtime_seconds * 100 ELSE NULL END AS abnormal_time_ratio,
	COALESCE(ad.abnormal_seconds, 0) AS abnormal_seconds,
	COALESCE(t.runtime_seconds, 0) AS runtime_seconds,
	COALESCE(rc.runtime_covered, false) AND COALESCE(t.runtime_seconds, 0) > 0 AS runtime_covered,
	a.notification_count,
	a.resolved_alerts,
	a.unresolved_alerts,
	a.avg_recovery_seconds,
	a.first_fired_at,
	a.last_fired_at
FROM agg a
LEFT JOIN totals t ON t.username = a.username
LEFT JOIN known_totals kt ON kt.username = a.username
LEFT JOIN coverage c ON c.username = a.username
LEFT JOIN runtime_coverage rc ON rc.username = a.username
LEFT JOIN abnormal_duration ad ON ad.username = a.username
ORDER BY abnormal_time_ratio DESC, abnormal_rate DESC NULLS LAST, abnormal_jobs DESC
LIMIT ? OFFSET ?`
	queryArgs := append([]any{}, countArgs...)
	queryArgs = append(queryArgs, pageSize, (page-1)*pageSize)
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
	RuntimeCovered    bool       `json:"runtime_covered"`
	AbnormalTimeRatio float64    `json:"abnormal_time_ratio"`
}

func alertEffectJobDetails(clusterID uint, from time.Time, to time.Time, page int, pageSize int, userFilter string) ([]AlertEffectJobDetail, int64, error) {
	base := `
WITH job_rows AS (
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(last_seen_at, ?::timestamptz) AS run_end
	FROM job_currents
	WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) < ? AND last_seen_at >= ?
	UNION
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(end_observed_at, ?::timestamptz) AS run_end
	FROM job_histories
	WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) < ? AND end_observed_at >= ?
), job_multiranges AS (
	SELECT username, job_id, range_agg(tstzrange(run_start, run_end, '[)')) AS ranges
	FROM job_rows WHERE run_end > run_start
	GROUP BY username, job_id
), jobs AS (
	SELECT username, job_id, unnest(ranges) AS run_range
	FROM job_multiranges
),
ordered_alerts AS (
	SELECT
		h.*,
		LAG(h.action) OVER (PARTITION BY h.fingerprint ORDER BY h.occurred_at, h.id) AS previous_action,
		MIN(h.occurred_at) FILTER (WHERE h.action = 'resolved') OVER (
			PARTITION BY h.fingerprint ORDER BY h.occurred_at, h.id ROWS BETWEEN CURRENT ROW AND UNBOUNDED FOLLOWING
		) AS next_resolved_at
	FROM alert_event_histories h
	WHERE h.cluster_id = ?
		AND COALESCE(NULLIF(h.labels->>'job_id', ''), h.hostname, '') <> ''
		AND NULLIF(h.labels->>'job_id', '') IS NOT NULL
), cycle_starts AS (
	SELECT * FROM ordered_alerts
	WHERE action IN ('firing', 'refiring')
		AND COALESCE(previous_action, 'resolved') NOT IN ('firing', 'refiring')
), alerts AS (
	SELECT
		s.alert_event_id AS id,
		s.fingerprint,
		COALESCE(NULLIF(s.labels->>'job_id', ''), s.hostname) AS job_id,
		COALESCE(NULLIF(s.labels->>'user', ''), NULLIF(s.labels->>'job_user', ''), NULLIF(s.labels->>'owner', ''), '-') AS username,
		COALESCE(NULLIF(ar.name, ''), NULLIF(ar.key, ''), s.metric_key, '-') AS rule_name,
		COALESCE(NULLIF(s.labels->>'partition', ''), '-') AS partition,
		COALESCE(NULLIF(s.labels->>'node', ''), NULLIF(s.labels->>'nodes', ''), '-') AS node,
		s.occurred_at AS first_fired_at,
		s.occurred_at AS last_fired_at,
		GREATEST(s.occurred_at, ?::timestamptz) AS alert_start,
		LEAST(COALESCE(s.next_resolved_at, ?::timestamptz), ?::timestamptz) AS alert_end,
		s.next_resolved_at AS resolved_at,
		CASE WHEN s.next_resolved_at IS NOT NULL AND s.next_resolved_at <= ? THEN 'resolved' ELSE 'firing' END AS status
	FROM cycle_starts s
	LEFT JOIN alert_rules ar ON ar.id = s.alert_rule_id
	WHERE s.occurred_at <= ? AND COALESCE(s.next_resolved_at, ?::timestamptz) >= ?
		AND (
			s.next_resolved_at IS NOT NULL
			OR EXISTS (
				SELECT 1 FROM alert_events current_event
				WHERE current_event.id = s.alert_event_id
					AND (current_event.status IN ('firing', 'pending') OR current_event.resolved_at > ?::timestamptz)
			)
		)
),
notice AS (
	SELECT a.fingerprint, a.first_fired_at,
		COUNT(d.id) FILTER (WHERE d.notify_action <> 'digest_member') AS notification_count,
		MIN(d.sent_at) AS first_notified_at, MAX(d.sent_at) AS last_notified_at
	FROM alerts a
	LEFT JOIN alert_notification_deliveries d ON d.alert_event_id = a.id
		AND d.status = 'success' AND d.sent_at >= a.first_fired_at
		AND d.sent_at <= COALESCE(a.resolved_at, ?::timestamptz)
	GROUP BY a.fingerprint, a.first_fired_at
),
job_runtime AS (
	SELECT username, job_id, SUM(EXTRACT(EPOCH FROM (upper(run_range) - lower(run_range)))) AS runtime_seconds
	FROM jobs
	GROUP BY username, job_id
), alert_job_overlaps AS (
	SELECT a.username, a.job_id,
		tstzrange(GREATEST(a.alert_start, lower(j.run_range)), LEAST(a.alert_end, upper(j.run_range)), '[)') AS overlap_range
	FROM alerts a
	JOIN jobs j ON j.username = a.username AND j.job_id = a.job_id
		AND a.alert_start < upper(j.run_range) AND a.alert_end > lower(j.run_range)
), abnormal_multiranges AS (
	SELECT username, job_id, range_agg(overlap_range) AS ranges
	FROM alert_job_overlaps WHERE NOT isempty(overlap_range)
	GROUP BY username, job_id
), abnormal_ranges AS (
	SELECT username, job_id, unnest(ranges) AS abnormal_range
	FROM abnormal_multiranges
), abnormal_duration AS (
	SELECT username, job_id,
		SUM(EXTRACT(EPOCH FROM (upper(abnormal_range) - lower(abnormal_range)))) AS abnormal_seconds
	FROM abnormal_ranges GROUP BY username, job_id
)
`
	filterSQL := ""
	args := []any{from, to, clusterID, to, from, from, to, clusterID, to, from, clusterID, from, to, to, to, to, to, from, to, to}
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
	COALESCE(MAX(ad.abnormal_seconds), 0) AS abnormal_seconds,
	COALESCE(MAX(jr.runtime_seconds), 0) AS runtime_seconds,
	COALESCE(MAX(jr.runtime_seconds), 0) > 0 AS runtime_covered,
	CASE WHEN COALESCE(MAX(jr.runtime_seconds), 0) > 0 THEN COALESCE(MAX(ad.abnormal_seconds), 0) / MAX(jr.runtime_seconds) * 100 ELSE 0 END AS abnormal_time_ratio
FROM alerts a
LEFT JOIN notice n ON n.fingerprint = a.fingerprint AND n.first_fired_at = a.first_fired_at
LEFT JOIN job_runtime jr ON jr.username = a.username AND jr.job_id = a.job_id
LEFT JOIN abnormal_duration ad ON ad.username = a.username AND ad.job_id = a.job_id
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
WITH selected_cluster AS (
	SELECT code, name FROM clusters WHERE id = ?
), deliveries AS (
	SELECT
		COALESCE(NULLIF(d.recipient_type, ''), NULLIF(c.type, ''), '-') AS recipient_type,
		COALESCE(NULLIF(d.recipient_key, ''), d.channel_key, '-') AS recipient_key,
		COALESCE(NULLIF(d.channel_type, ''), NULLIF(c.type, ''), d.channel_key, '-') AS channel_type,
		d.status,
		CASE WHEN e.id IS NOT NULL THEN GREATEST(d.alert_count, 1) ELSE 0 END AS alert_count,
		d.sent_at,
		d.created_at
	FROM alert_notification_deliveries d
	LEFT JOIN alert_notification_channels c ON c.id = d.channel_id
	LEFT JOIN alert_events e ON e.id = d.alert_event_id
	CROSS JOIN selected_cluster sc
	WHERE d.created_at >= ? AND d.created_at <= ?
		AND d.notify_action <> 'digest_member'
		AND (
			e.cluster_id = ?
			OR (e.id IS NULL AND (
				COALESCE(d.request_payload, '') ILIKE '%' || sc.code || '%'
				OR COALESCE(d.request_payload, '') ILIKE '%' || sc.name || '%'
			))
		)
)
`
	var total int64
	if err := database.DB.Raw(base+`SELECT COUNT(*) FROM (SELECT 1 FROM deliveries GROUP BY recipient_type, recipient_key, channel_type) t`, clusterID, from, to, clusterID).Scan(&total).Error; err != nil {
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
	err := database.DB.Raw(query, clusterID, from, to, clusterID, pageSize, (page-1)*pageSize).Scan(&rows).Error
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
WITH ordered AS (
	SELECT h.*,
		LAG(h.action) OVER (PARTITION BY h.fingerprint ORDER BY h.occurred_at, h.id) AS previous_action
	FROM alert_event_histories h
	WHERE h.cluster_id = ? AND h.occurred_at <= ?
), cycle_starts AS (
	SELECT * FROM ordered
	WHERE action IN ('firing', 'refiring')
		AND COALESCE(previous_action, 'resolved') NOT IN ('firing', 'refiring')
		AND occurred_at >= ? AND occurred_at <= ?
), unresolved_cycles AS (
	SELECT s.* FROM cycle_starts s
	WHERE EXISTS (
		SELECT 1 FROM alert_events current_event
		WHERE current_event.id = s.alert_event_id
			AND (current_event.status IN ('firing', 'pending') OR current_event.resolved_at > ?::timestamptz)
	)
	AND NOT EXISTS (
		SELECT 1 FROM alert_event_histories r
		WHERE r.cluster_id = s.cluster_id AND r.fingerprint = s.fingerprint
			AND r.action = 'resolved' AND r.occurred_at > s.occurred_at AND r.occurred_at <= ?
	)
), notice AS (
	SELECT s.fingerprint, s.occurred_at AS first_fired_at,
		COUNT(d.id) FILTER (WHERE d.notify_action <> 'digest_member') AS notification_count,
		MIN(d.sent_at) AS first_notified_at, MAX(d.sent_at) AS last_notified_at
	FROM unresolved_cycles s
	LEFT JOIN alert_notification_deliveries d ON d.alert_event_id = s.alert_event_id
		AND d.status = 'success' AND d.sent_at >= s.occurred_at AND d.sent_at <= ?
	GROUP BY s.fingerprint, s.occurred_at
), unresolved AS (
	SELECT
		COALESCE(e.alert_event_id, 0) AS alert_event_id,
		COALESCE(NULLIF(e.labels->>'job_id', ''), NULLIF(e.hostname, ''), e.node_id::text, '-') AS object_key,
		COALESCE(NULLIF(e.labels->>'user', ''), NULLIF(e.labels->>'job_user', ''), NULLIF(e.labels->>'owner', ''), '-') AS "user",
		COALESCE(NULLIF(ar.name, ''), NULLIF(ar.key, ''), e.metric_key, '-') AS rule_name,
		e.severity,
		e.occurred_at AS first_fired_at,
		COALESCE((SELECT MAX(f.occurred_at) FROM alert_event_histories f
			WHERE f.cluster_id = e.cluster_id AND f.fingerprint = e.fingerprint
				AND f.action IN ('firing', 'refiring') AND f.occurred_at >= e.occurred_at AND f.occurred_at <= ?), e.occurred_at) AS last_fired_at,
		n.first_notified_at,
		n.last_notified_at,
		COALESCE(n.notification_count, 0) AS notification_count,
		EXTRACT(EPOCH FROM (? - e.occurred_at)) AS duration_seconds,
		'firing' AS status
	FROM unresolved_cycles e
	LEFT JOIN alert_rules ar ON ar.id = e.alert_rule_id
	LEFT JOIN notice n ON n.fingerprint = e.fingerprint AND n.first_fired_at = e.occurred_at
)
`
	baseArgs := []any{clusterID, to, from, to, to, to, to, to, to}
	var total int64
	if err := database.DB.Raw(base+`SELECT COUNT(*) FROM unresolved`, baseArgs...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []AlertEffectUnresolvedDetail{}
	query := base + `
SELECT *
FROM unresolved
ORDER BY duration_seconds DESC, last_fired_at DESC
LIMIT ? OFFSET ?`
	queryArgs := append([]any{}, baseArgs...)
	queryArgs = append(queryArgs, pageSize, (page-1)*pageSize)
	err := database.DB.Raw(query, queryArgs...).Scan(&rows).Error
	return rows, total, err
}
