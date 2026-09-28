package jobs

import "ops-platform/backend/internal/models"

func defaultSourceConfig(kind string) models.JSONB {
	return models.JSONB{
		"kind":             kind,
		"data_source_keys": []string{},
		"cluster_codes":    []string{},
	}
}

func defaultSinkConfig(kind, target string, ttlSeconds int) models.JSONB {
	return models.JSONB{
		"kind":        kind,
		"target":      target,
		"ttl_seconds": ttlSeconds,
	}
}

func defaultPrometheusStatusSyncConfig() models.JSONB {
	return models.JSONB{
		"source":    defaultSourceConfig("prometheus"),
		"query":     models.JSONB{"mode": "status_sync", "template": "up{${cluster_label}=\"$cluster\"}"},
		"transform": models.JSONB{"mode": "none"},
		"sink":      defaultSinkConfig("cache", "cluster_summary", 120),
		"policy":    models.JSONB{"sync_cluster_status": true},
	}
}

func defaultMonitoringCacheWarmConfig() models.JSONB {
	return models.JSONB{
		"source":    defaultSourceConfig("prometheus"),
		"query":     models.JSONB{"mode": "monitoring_summary", "template": ""},
		"transform": models.JSONB{"mode": "none"},
		"sink":      defaultSinkConfig("cache", "monitoring_cache", 120),
		"policy": models.JSONB{
			"warm_cluster_monitoring":    true,
			"warm_node_table_metrics":    false,
			"use_template_cache_ttl":     true,
			"fallback_cache_ttl_seconds": 120,
		},
	}
}

func defaultPlatformVariableSampleConfig() models.JSONB {
	return models.JSONB{
		"source": defaultSourceConfig("prometheus"),
		"query": models.JSONB{
			"mode":                  "platform_variable_sampling",
			"template":              "",
			"variable_keys":         []string{},
			"source_types":          []string{},
			"parameter_kinds":       []string{},
			"runtime_types":         []string{},
			"subject_types":         []string{},
			"availability_contexts": []string{},
		},
		"transform": models.JSONB{"mode": "sample"},
		"sink": models.JSONB{
			"kind":                    "sample_table",
			"target":                  "platform_variable_samples",
			"ttl_seconds":             604800,
			"cleanup_expired_samples": false,
			"cleanup_batch_size":      500,
			"cleanup_max_batches":     1,
			"cleanup_max_duration_ms": 2000,
		},
		"policy": models.JSONB{
			"max_samples_per_variable": 1000,
			"respect_variable_refresh": true,
			"cleanup_expired_samples":  false,
			"cleanup_batch_size":       500,
			"cleanup_max_batches":      1,
			"cleanup_max_duration_ms":  2000,
		},
	}
}

func defaultPlatformVariableMaintenanceConfig() models.JSONB {
	return models.JSONB{
		"source":    defaultSourceConfig("database"),
		"query":     models.JSONB{"mode": "platform_variable_maintenance"},
		"transform": models.JSONB{"mode": "cleanup"},
		"sink":      defaultSinkConfig("database", "platform_variable_samples", 604800),
		"policy": models.JSONB{
			"cleanup_expired_samples":  true,
			"cleanup_disabled_samples": true,
			"cleanup_expired_latest":   true,
			"cleanup_disabled_latest":  true,
			"cleanup_batch_size":       5000,
			"cleanup_max_batches":      10,
			"cleanup_max_duration_ms":  30000,
		},
	}
}

func defaultJobMonitoringArchiveConfig() models.JSONB {
	return models.JSONB{
		"source":    defaultSourceConfig("prometheus"),
		"query":     models.JSONB{"mode": "job_monitoring_archive", "template": ""},
		"transform": models.JSONB{"mode": "job_lifecycle"},
		"sink":      defaultSinkConfig("database", "job_archive", 604800),
		"accounting": models.JSONB{
			"enabled":           true,
			"selector_labels":   []string{"site", "cluster"},
			"info_metric":       "cluster_ext_slurm_acct_job_info",
			"submit_metric":     "cluster_ext_slurm_acct_job_submit_timestamp_seconds",
			"start_metric":      "cluster_ext_slurm_acct_job_start_timestamp_seconds",
			"end_metric":        "cluster_ext_slurm_acct_job_end_timestamp_seconds",
			"elapsed_metric":    "cluster_ext_slurm_acct_job_elapsed_seconds",
			"alloc_cpus_metric": "cluster_ext_slurm_acct_job_alloc_cpus",
		},
		"backfill": defaultJobBackfillSection(false),
		"policy":   defaultJobArchivePolicy(),
	}
}

func defaultJobAccountingArchiveConfig() models.JSONB {
	config := defaultJobMonitoringArchiveConfig()
	config["query"] = models.JSONB{"mode": "job_accounting_archive", "template": ""}
	config["policy"].(models.JSONB)["archive_current"] = false
	config["policy"].(models.JSONB)["archive_events"] = false
	config["policy"].(models.JSONB)["archive_history"] = false
	config["policy"].(models.JSONB)["archive_accounting"] = true
	return config
}

func defaultJobHistoryBackfillConfig() models.JSONB {
	config := defaultJobMonitoringArchiveConfig()
	config["query"] = models.JSONB{"mode": "job_history_backfill", "template": ""}
	config["backfill"] = defaultJobBackfillSection(true)
	config["policy"].(models.JSONB)["run_backfill_inline"] = true
	return config
}

func defaultJobArchiveCleanupConfig() models.JSONB {
	return models.JSONB{
		"source":    defaultSourceConfig("database"),
		"query":     models.JSONB{"mode": "job_archive_cleanup", "template": ""},
		"transform": models.JSONB{"mode": "cleanup"},
		"sink":      defaultSinkConfig("database", "job_archive", 604800),
		"policy": models.JSONB{
			"archive_current":               false,
			"archive_events":                false,
			"archive_history":               false,
			"cleanup_expired":               true,
			"retention_seconds":             604800,
			"sample_retention_seconds":      604800,
			"node_sample_retention_seconds": 604800,
			"max_jobs_per_cluster":          5000,
			"cleanup_batch_size":            5000,
		},
	}
}

func defaultJobBackfillSection(enabled bool) models.JSONB {
	return models.JSONB{
		"enabled":                     enabled,
		"max_jobs_per_run":            20,
		"lookback_seconds":            604800,
		"max_window_seconds":          86400,
		"step_seconds":                300,
		"active_gap_enabled":          true,
		"max_active_gap_jobs_per_run": 50,
		"active_gap_min_seconds":      900,
		"active_gap_lookback_seconds": 21600,
	}
}

func defaultJobArchivePolicy() models.JSONB {
	return models.JSONB{
		"archive_current":                      true,
		"archive_events":                       true,
		"archive_history":                      true,
		"archive_accounting":                   false,
		"archive_missing_as_history":           true,
		"archive_samples":                      true,
		"archive_node_samples":                 true,
		"history_sample_interval_seconds":      300,
		"node_history_sample_interval_seconds": 900,
		"run_backfill_inline":                  false,
		"missing_history_grace_seconds":        120,
		"missing_final_state":                  "ENDED",
		"cleanup_expired":                      false,
		"retention_seconds":                    604800,
		"sample_retention_seconds":             604800,
		"node_sample_retention_seconds":        604800,
		"max_jobs_per_cluster":                 5000,
		"cleanup_batch_size":                   5000,
	}
}

func defaultStorageQuotaArchiveConfig() models.JSONB {
	return models.JSONB{
		"source": defaultSourceConfig("prometheus"),
		"query": models.JSONB{
			"mode":               "storage_quota_archive",
			"info_metric":        "cluster_ext_gpfs_api_quota_info",
			"block_usage_metric": "cluster_ext_gpfs_api_quota_block_usage_bytes",
			"block_quota_metric": "cluster_ext_gpfs_api_quota_block_quota_bytes",
			"block_limit_metric": "cluster_ext_gpfs_api_quota_block_limit_bytes",
			"files_usage_metric": "cluster_ext_gpfs_api_quota_files_usage",
			"files_quota_metric": "cluster_ext_gpfs_api_quota_files_quota",
			"files_limit_metric": "cluster_ext_gpfs_api_quota_files_limit",
		},
		"transform": models.JSONB{"mode": "quota_table"},
		"sink": models.JSONB{
			"kind":              "database",
			"target":            "storage_quota_samples",
			"ttl_seconds":       604800,
			"cache_ttl_seconds": 600,
		},
		"policy": models.JSONB{
			"cleanup_expired":    true,
			"retention_seconds":  604800,
			"cleanup_batch_size": 5000,
		},
	}
}

func defaultExtensionEvaluationConfig() models.JSONB {
	return models.JSONB{
		"extension_key":  "job-health-alert",
		"execution_mode": "legacy",
		"source":         models.JSONB{"kind": "database", "cluster_codes": []string{}},
		"query":          models.JSONB{"rule_keys": []string{}},
		"policy":         models.JSONB{"enabled": true, "notification_enabled": false, "cooldown_seconds": 0},
	}
}

func defaultUserLoginArchiveConfig() models.JSONB {
	return models.JSONB{
		"source": defaultSourceConfig("prometheus"),
		"query": models.JSONB{
			"mode":                    "user_login_archive",
			"selector_label":          "site",
			"login_role_regex":        "login",
			"session_total_metric":    "node_ext_user_login_sessions_total",
			"session_metric":          "node_ext_user_login_sessions",
			"session_info_metric":     "node_ext_user_login_session_info",
			"session_start_metric":    "node_ext_user_login_session_start_timestamp_seconds",
			"history_sessions_metric": "node_ext_user_login_history_sessions",
			"last_login_metric":       "node_ext_user_last_login_timestamp_seconds",
			"zombie_process_metric":   "node_ext_user_zombie_processes_total",
		},
		"transform": models.JSONB{"mode": "user_login_snapshot"},
		"sink": models.JSONB{
			"kind":              "database",
			"target":            "user_login_snapshots",
			"ttl_seconds":       604800,
			"cache_ttl_seconds": 600,
		},
		"policy": models.JSONB{
			"inactive_threshold_days":   90,
			"cleanup_expired":           true,
			"retention_seconds":         604800,
			"session_retention_seconds": 86400,
			"cleanup_batch_size":        5000,
		},
	}
}

func defaultAlertRuleEvaluationConfig() models.JSONB {
	return models.JSONB{
		"source":    defaultSourceConfig("prometheus"),
		"query":     models.JSONB{"mode": "alert_rule_evaluation", "rule_keys": []string{}, "variable_keys": []string{}},
		"transform": models.JSONB{"mode": "stateful_threshold"},
		"sink":      defaultSinkConfig("database", "alert_events", 120),
		"policy":    models.JSONB{"evaluate_promql_rules": true, "evaluate_variable_rules": true},
	}
}

func defaultAlertNotificationConfig() models.JSONB {
	return models.JSONB{
		"source":    defaultSourceConfig("database"),
		"query":     models.JSONB{"mode": "alert_events", "policy_keys": []string{}, "channel_keys": []string{}, "statuses": []string{"firing", "acknowledged", "resolved"}},
		"transform": models.JSONB{"mode": "policy_match"},
		"sink":      defaultSinkConfig("notification_delivery", "alert_notification_deliveries", 120),
		"policy":    models.JSONB{"enabled": true, "limit": 200},
	}
}

func defaultUserEmailSyncTaskConfig() models.JSONB {
	return models.JSONB{
		"source":    defaultSourceConfig("database"),
		"query":     models.JSONB{"mode": "user_email_sync", "template": ""},
		"transform": models.JSONB{"mode": "map"},
		"sink":      defaultSinkConfig("database", "user_email_mappings", 0),
		"policy":    models.JSONB{"enabled": true},
	}
}
