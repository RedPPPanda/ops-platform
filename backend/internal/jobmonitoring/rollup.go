package jobmonitoring

import (
	"time"

	"gorm.io/gorm"
)

// rollupJobResourceHours materializes every complete hour before fine-grained
// samples are eligible for deletion. Missing historical buckets are included
// so Prometheus backfills can be compacted on the next cleanup run. The two
// most recent complete hours are refreshed to absorb delayed samples.
func rollupJobResourceHours(db *gorm.DB, completeBefore time.Time) error {
	if err := db.Exec(jobResourceHourlyRollupSQL, completeBefore, completeBefore.Add(-2*time.Hour)).Error; err != nil {
		return err
	}
	return db.Exec(jobNodeResourceHourlyRollupSQL, completeBefore, completeBefore.Add(-2*time.Hour)).Error
}

const jobResourceHourlyRollupSQL = `
WITH candidate_hours AS (
    SELECT DISTINCT s.cluster_id, s.job_id, date_trunc('hour', s.observed_at) AS window_start
    FROM job_history_samples s
    LEFT JOIN job_resource_hourly_rollups r
      ON r.cluster_id = s.cluster_id
     AND r.job_id = s.job_id
     AND r.window_start = date_trunc('hour', s.observed_at)
    WHERE s.observed_at < ?
      AND (s.observed_at >= ? OR r.id IS NULL)
), aggregated AS (
    SELECT
        s.cluster_id,
        s.job_id,
        (array_agg(s."user" ORDER BY s.observed_at DESC, s.id DESC))[1] AS "user",
        (array_agg(s.job_name ORDER BY s.observed_at DESC, s.id DESC))[1] AS job_name,
        (array_agg(s.state ORDER BY s.observed_at DESC, s.id DESC))[1] AS state,
        (array_agg(s.reason ORDER BY s.observed_at DESC, s.id DESC))[1] AS reason,
        (array_agg(s.partition ORDER BY s.observed_at DESC, s.id DESC))[1] AS partition,
        (array_agg(s.health ORDER BY s.observed_at DESC, s.id DESC))[1] AS health,
        (array_agg(s.health_message ORDER BY s.observed_at DESC, s.id DESC))[1] AS health_message,
        AVG(s.cpu) AS cpu,
        MAX(s.allocated_cpu) AS allocated_cpu,
        AVG(s.memory) AS memory,
        MAX(s.allocated_memory) AS allocated_memory,
        AVG(s.read_bps) AS read_bps,
        AVG(s.write_bps) AS write_bps,
        AVG(s.processes) AS processes,
        MAX(s.allocated_gpu) AS allocated_gpu,
        AVG(s.gpu_memory) AS gpu_memory,
        AVG(s.gpu_processes) AS gpu_processes,
        AVG(s.gpu_usage_percent) AS gpu_usage_percent,
        MAX(s.elapsed_seconds) AS elapsed_seconds,
        MAX(s.queue_seconds) AS queue_seconds,
        COUNT(*)::integer AS sample_count,
        COALESCE((array_agg(s.labels ORDER BY s.observed_at DESC, s.id DESC))[1], '{}'::jsonb) AS labels,
        jsonb_build_object(
            'rollup.resolution', '1h',
            'rollup.sample_count', COUNT(*),
            'rollup.cpu_max', MAX(s.cpu),
            'rollup.cpu_p95', percentile_cont(0.95) WITHIN GROUP (ORDER BY s.cpu),
            'rollup.memory_max', MAX(s.memory),
            'rollup.memory_p95', percentile_cont(0.95) WITHIN GROUP (ORDER BY s.memory),
            'rollup.read_bps_max', MAX(s.read_bps),
            'rollup.write_bps_max', MAX(s.write_bps),
            'rollup.processes_max', MAX(s.processes),
            'rollup.gpu_memory_max', MAX(s.gpu_memory),
            'rollup.gpu_processes_max', MAX(s.gpu_processes),
            'rollup.gpu_usage_percent_max', MAX(s.gpu_usage_percent)
        ) AS values,
        c.window_start,
        MAX(s.observed_at) AS window_end
    FROM candidate_hours c
    JOIN job_history_samples s
      ON s.cluster_id = c.cluster_id
     AND s.job_id = c.job_id
     AND s.observed_at >= c.window_start
     AND s.observed_at < c.window_start + interval '1 hour'
    GROUP BY s.cluster_id, s.job_id, c.window_start
)
INSERT INTO job_resource_hourly_rollups (
    cluster_id, job_id, "user", job_name, state, reason, partition, health, health_message,
    cpu, allocated_cpu, memory, allocated_memory, read_bps, write_bps, processes,
    allocated_gpu, gpu_memory, gpu_processes, gpu_usage_percent, elapsed_seconds, queue_seconds,
    sample_count, labels, values, window_start, window_end, created_at, updated_at
)
SELECT
    cluster_id, job_id, "user", job_name, state, reason, partition, health, health_message,
    cpu, allocated_cpu, memory, allocated_memory, read_bps, write_bps, processes,
    allocated_gpu, gpu_memory, gpu_processes, gpu_usage_percent, elapsed_seconds, queue_seconds,
    sample_count, labels, values, window_start, window_end, NOW(), NOW()
FROM aggregated
ON CONFLICT (cluster_id, job_id, window_start) DO UPDATE SET
    "user" = EXCLUDED."user",
    job_name = EXCLUDED.job_name,
    state = EXCLUDED.state,
    reason = EXCLUDED.reason,
    partition = EXCLUDED.partition,
    health = EXCLUDED.health,
    health_message = EXCLUDED.health_message,
    cpu = EXCLUDED.cpu,
    allocated_cpu = EXCLUDED.allocated_cpu,
    memory = EXCLUDED.memory,
    allocated_memory = EXCLUDED.allocated_memory,
    read_bps = EXCLUDED.read_bps,
    write_bps = EXCLUDED.write_bps,
    processes = EXCLUDED.processes,
    allocated_gpu = EXCLUDED.allocated_gpu,
    gpu_memory = EXCLUDED.gpu_memory,
    gpu_processes = EXCLUDED.gpu_processes,
    gpu_usage_percent = EXCLUDED.gpu_usage_percent,
    elapsed_seconds = EXCLUDED.elapsed_seconds,
    queue_seconds = EXCLUDED.queue_seconds,
    sample_count = EXCLUDED.sample_count,
    labels = EXCLUDED.labels,
    values = EXCLUDED.values,
    window_end = EXCLUDED.window_end,
    updated_at = NOW()`

const jobNodeResourceHourlyRollupSQL = `
WITH candidate_hours AS (
    SELECT DISTINCT s.cluster_id, s.job_id, s.node, date_trunc('hour', s.observed_at) AS window_start
    FROM job_node_history_samples s
    LEFT JOIN job_node_resource_hourly_rollups r
      ON r.cluster_id = s.cluster_id
     AND r.job_id = s.job_id
     AND r.node = s.node
     AND r.window_start = date_trunc('hour', s.observed_at)
    WHERE s.observed_at < ?
      AND (s.observed_at >= ? OR r.id IS NULL)
), aggregated AS (
    SELECT
        s.cluster_id,
        s.job_id,
        s.node,
        (array_agg(s."user" ORDER BY s.observed_at DESC, s.id DESC))[1] AS "user",
        (array_agg(s.partition ORDER BY s.observed_at DESC, s.id DESC))[1] AS partition,
        (array_agg(s.state ORDER BY s.observed_at DESC, s.id DESC))[1] AS state,
        MAX(s.allocated_cpu) AS allocated_cpu,
        MAX(s.allocated_memory) AS allocated_memory,
        MAX(s.allocated_gpu) AS allocated_gpu,
        AVG(s.cpu) AS cpu,
        AVG(s.memory) AS memory,
        AVG(s.gpu_memory) AS gpu_memory,
        AVG(s.gpu_processes) AS gpu_processes,
        (array_agg(s.gres ORDER BY s.observed_at DESC, s.id DESC))[1] AS gres,
        bool_or(s.estimated) AS estimated,
        bool_or(s.matched_asset) AS matched_asset,
        COUNT(*)::integer AS sample_count,
        COALESCE((array_agg(s.labels ORDER BY s.observed_at DESC, s.id DESC))[1], '{}'::jsonb) AS labels,
        jsonb_build_object(
            'rollup.resolution', '1h',
            'rollup.sample_count', COUNT(*),
            'rollup.cpu_max', MAX(s.cpu),
            'rollup.cpu_p95', percentile_cont(0.95) WITHIN GROUP (ORDER BY s.cpu),
            'rollup.memory_max', MAX(s.memory),
            'rollup.memory_p95', percentile_cont(0.95) WITHIN GROUP (ORDER BY s.memory),
            'rollup.gpu_memory_max', MAX(s.gpu_memory),
            'rollup.gpu_processes_max', MAX(s.gpu_processes)
        ) AS values,
        c.window_start,
        MAX(s.observed_at) AS window_end
    FROM candidate_hours c
    JOIN job_node_history_samples s
      ON s.cluster_id = c.cluster_id
     AND s.job_id = c.job_id
     AND s.node = c.node
     AND s.observed_at >= c.window_start
     AND s.observed_at < c.window_start + interval '1 hour'
    GROUP BY s.cluster_id, s.job_id, s.node, c.window_start
)
INSERT INTO job_node_resource_hourly_rollups (
    cluster_id, job_id, node, "user", partition, state, allocated_cpu, allocated_memory,
    allocated_gpu, cpu, memory, gpu_memory, gpu_processes, gres, estimated, matched_asset,
    sample_count, labels, values, window_start, window_end, created_at, updated_at
)
SELECT
    cluster_id, job_id, node, "user", partition, state, allocated_cpu, allocated_memory,
    allocated_gpu, cpu, memory, gpu_memory, gpu_processes, gres, estimated, matched_asset,
    sample_count, labels, values, window_start, window_end, NOW(), NOW()
FROM aggregated
ON CONFLICT (cluster_id, job_id, node, window_start) DO UPDATE SET
    "user" = EXCLUDED."user",
    partition = EXCLUDED.partition,
    state = EXCLUDED.state,
    allocated_cpu = EXCLUDED.allocated_cpu,
    allocated_memory = EXCLUDED.allocated_memory,
    allocated_gpu = EXCLUDED.allocated_gpu,
    cpu = EXCLUDED.cpu,
    memory = EXCLUDED.memory,
    gpu_memory = EXCLUDED.gpu_memory,
    gpu_processes = EXCLUDED.gpu_processes,
    gres = EXCLUDED.gres,
    estimated = EXCLUDED.estimated,
    matched_asset = EXCLUDED.matched_asset,
    sample_count = EXCLUDED.sample_count,
    labels = EXCLUDED.labels,
    values = EXCLUDED.values,
    window_end = EXCLUDED.window_end,
    updated_at = NOW()`
