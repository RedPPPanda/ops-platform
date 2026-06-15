import request from './request'
import type { ClusterItem, PageResponse } from './assets'

export interface UserLoginSnapshot {
  id: number
  cluster_id: number
  cluster?: ClusterItem
  username: string
  known_from: string
  current_sessions: number
  history_sessions: number
  login_nodes: string
  last_login_at?: string
  days_since_last_login?: number
  status: string
  status_message: string
  inactive_threshold_days: number
  observed_at: string
  last_collected_at: string
}

export interface UserLoginSession {
  id: number
  cluster_id: number
  cluster?: ClusterItem
  username: string
  instance: string
  tty: string
  source: string
  session: string
  start_at?: string
  duration_seconds?: number
  observed_at: string
  last_collected_at: string
}

export interface UserLoginSummary {
  known_users: number
  online_users: number
  recent_users: number
  inactive_users: number
  no_record_users: number
  current_sessions: number
  session_rows: number
  zombie_processes_total: number
  observed_at?: string
  source: string
  cache_hit: boolean
}

export interface UserLoginNodeDiagnostic {
  instance: string
  session_rows: number
  user_count: number
  jobs: string[]
  last_observed_at?: string
}

export interface UserLoginDiagnostic {
  cluster_id: number
  cluster_name: string
  cluster_code: string
  known_users: number
  current_sessions: number
  status_counts: Record<string, number>
  login_nodes: UserLoginNodeDiagnostic[]
  duplicate_scrape: boolean
  last_observed_at?: string
  messages: string[]
}

export async function getUserLoginSummary(params?: { cluster_id?: number }) {
  return request.get<unknown, UserLoginSummary>('/api/v1/user-login-audit/summary', { params })
}

export async function getUserLoginSnapshots(params: {
  page?: number
  page_size?: number
  cluster_id?: number
  status?: string
  keyword?: string
  sort_by?: string
  sort_order?: string
}) {
  return request.get<unknown, PageResponse<UserLoginSnapshot>>('/api/v1/user-login-audit/snapshots', { params })
}

export async function getUserLoginSessions(params: {
  page?: number
  page_size?: number
  cluster_id?: number
  user?: string
  keyword?: string
}) {
  return request.get<unknown, PageResponse<UserLoginSession>>('/api/v1/user-login-audit/sessions', { params })
}

export async function getUserLoginDiagnostics(params?: { cluster_id?: number }) {
  return request.get<unknown, { items: UserLoginDiagnostic[]; total: number }>('/api/v1/user-login-audit/diagnostics', { params })
}
