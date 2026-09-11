import request from './request'

export interface LoginNodeGovernanceSummary {
  node_count: number
  healthy_node_count: number
  auto_cleanup_nodes: number
  observe_only_nodes: number
  violating_users: number
  max_cpu_percent: number
  max_memory_percent: number
  successful_cleanups: number
  failed_cleanups: number
  skipped_cleanups: number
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
  audit_enabled: boolean
  script_status: 'healthy' | 'stale' | 'offline' | 'unknown'
  last_run_at?: string
  observed_at?: string
  cpu_percent: number
  cpu_threshold_percent: number
  memory_percent: number
  memory_threshold_percent: number
  violating_users: number
  successful_cleanups: number
  failed_cleanups: number
  skipped_cleanups: number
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
  cpu_percent: number
  memory_percent: number
  process_count: number
  total_process_count: number
  actionable_process_count: number
  duration_seconds: number
  observed_at?: string
}

export interface LoginNodeGovernanceProcess {
  cluster_code: string
  hostname: string
  username: string
  uid: string
  command: string
  process_count: number
  cpu_core_percent: number
  cpu_host_percent: number
  memory_percent: number
  rss_bytes: number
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
  max_cpu_percent: number
  max_memory_percent: number
  max_duration_seconds: number
  max_total_processes: number
  max_actionable_processes: number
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
	history_requested_at?: string
	history_coverage_complete?: boolean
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
