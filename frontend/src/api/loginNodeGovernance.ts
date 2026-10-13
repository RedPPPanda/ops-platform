import request from './request'

export interface LoginNodeGovernanceSummary {
  node_count: number
  healthy_node_count: number
  unknown_status_nodes: number
  auto_cleanup_nodes: number
  observe_only_nodes: number
  violating_users: number | null
  max_cpu_percent: number | null
  max_memory_percent: number | null
  successful_cleanups: number | null
  failed_cleanups: number | null
  skipped_cleanups: number | null
  unknown_mode_nodes: number
  last_cleanup_at?: string
  last_cleanup_result: string
  last_cleanup_reason: string
  last_successful_cleanup_at?: string
}

export interface LoginNodeGovernanceNode {
  cluster_code: string
  hostname: string
  instance: string
  action_mode: string
  audit_enabled: boolean | null
  script_status: 'healthy' | 'stale' | 'offline' | 'unknown'
  last_run_at?: string
  observed_at?: string
  cpu_percent: number | null
  cpu_threshold_percent: number | null
  memory_percent: number | null
  memory_threshold_percent: number | null
  violating_users: number | null
  successful_cleanups: number | null
  failed_cleanups: number | null
  skipped_cleanups: number | null
  last_cleanup_at?: string
  last_cleanup_result: string
  last_cleanup_reason: string
  last_successful_cleanup_at?: string
}

export interface LoginNodeGovernanceViolation {
  cluster_code: string
  hostname: string
  username: string
  uid: string
  reasons: string[]
  cpu_percent: number | null
  memory_percent: number | null
  process_count: number | null
  total_process_count: number | null
  actionable_process_count: number | null
  duration_seconds: number | null
  observed_at?: string
}

export interface LoginNodeGovernanceProcess {
  cluster_code: string
  hostname: string
  username: string
  uid: string
  command: string
  process_count: number
  cpu_core_percent: number | null
  cpu_host_percent: number | null
  memory_percent: number | null
  rss_bytes: number | null
  observed_at?: string
}

export interface LoginNodeGovernanceViolationHistory {
  cluster_code: string
  hostname: string
  username: string
  uid: string
  reasons: string[]
  started_at: string
  ended_at: string
  sample_count: number
  max_cpu_percent: number | null
  max_memory_percent: number | null
  max_duration_seconds: number | null
  max_total_processes: number | null
  max_actionable_processes: number | null
  handled_at?: string
}

export interface LoginNodeGovernanceCleanupHistory {
  cluster_code: string
  hostname: string
  action_at: string
  result: string
  reason: string
}

export interface LoginNodeGovernanceResponse {
  summary: LoginNodeGovernanceSummary
  nodes: LoginNodeGovernanceNode[]
  violations: LoginNodeGovernanceViolation[]
  processes: LoginNodeGovernanceProcess[]
  violation_history: LoginNodeGovernanceViolationHistory[]
  cleanup_history: LoginNodeGovernanceCleanupHistory[]
  history_started_at: string
  history_requested_at: string
  history_coverage_complete: boolean
  history_coverage_status: 'complete' | 'partial' | 'unknown'
  history_coverage_reasons: string[]
  history_expected_interval_seconds: number
  history_max_gap_seconds: number
  status: 'normal' | 'degraded' | 'no_data'
  message: string
  generated_at: string
}

export async function getLoginNodeGovernance(clusterID?: number): Promise<LoginNodeGovernanceResponse> {
  return request.get('/api/v1/monitoring/login-node-governance', {
    params: clusterID ? { cluster_id: clusterID } : undefined,
    timeout: 30000,
  })
}
