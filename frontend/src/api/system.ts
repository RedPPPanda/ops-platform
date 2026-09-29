import request from './request'

export interface HealthComponent {
  status: 'ok' | 'error' | 'not_initialized'
  error?: string
}

export interface HealthStatus {
  service: string
  version: string
  git_commit?: string
  build_time?: string
  status: 'ok' | 'degraded'
  postgres: HealthComponent
  redis: HealthComponent
}

export interface OverviewCapacity {
  node_count: number
  cpu_core: number
  memory_gb: number
  gpu_count: number
}

export interface OverviewStatusCount {
  status: string
  count: number
}

export interface SystemOverview {
  source: string
  observed_at: string
  cluster_count: number
  capacity: OverviewCapacity
  status_counts: OverviewStatusCount[]
}

export interface CacheEntry {
  key: string
  kind: string
  purpose: string
  ttl_seconds: number
  size_bytes: number
  preview?: unknown
  preview_text: string
}

export interface CacheEntriesResponse {
  items: CacheEntry[]
  total: number
  status: string
}

export interface ScheduledTask {
  id: number
  key: string
  name: string
  type: string
  enabled: boolean
  interval_seconds: number
  config: Record<string, unknown>
  dependencies: ScheduledTaskDependency[]
  status: string
  last_started_at?: string
  last_finished_at?: string
  last_duration_ms: number
  last_message: string
  last_error: string
  run_count: number
  fail_count: number
  created_at: string
  updated_at: string
}

export interface ScheduledTaskDependency {
  key: string
  title: string
  status: 'ok' | 'error' | 'never_synced' | string
  items: number
  last_error?: string
  blocking: boolean
}

export interface ScheduledTaskTypeMetadata {
  type: string
  label: string
  default_interval_seconds: number
  default_config: Record<string, unknown>
  default_source?: 'config' | 'code' | string
  dependencies: ScheduledTaskDependency[]
}

export interface ScheduledTasksResponse {
  items: ScheduledTask[]
  total: number
}

export interface ScheduledTaskTypesResponse {
  items: ScheduledTaskTypeMetadata[]
  total: number
}

export interface ScheduledTaskConfigPackage {
  items: ScheduledTaskPayload[]
  total?: number
}

export type ScheduledTaskPayload = Pick<ScheduledTask, 'key' | 'name' | 'type' | 'enabled' | 'interval_seconds' | 'config'>

export interface ScheduledTaskValidationResponse {
  valid: boolean
  error?: string
  normalized_config?: Record<string, unknown>
  task?: ScheduledTaskPayload
}

export interface ConfigProjectionStatus {
  key: string
  title: string
  directory: string
  status: 'ok' | 'error' | 'never_synced' | string
  last_attempt_at?: string
  last_success_at?: string
  last_error?: string
  items: number
  sync_count?: number
  fail_count?: number
}

export interface ConfigProjectionStatusResponse {
  items: ConfigProjectionStatus[]
  total: number
}

export interface ConfigModuleMetadata {
  key: string
  title: string
  directory: string
  visible: boolean
  can_sync: boolean
  can_diagnose: boolean
  sync_scope: string
  diagnostic_key: string
  children?: string[]
  dependencies?: string[]
}

export interface ConfigModuleMetadataResponse {
  items: ConfigModuleMetadata[]
  total: number
}

export interface ConfigProjectionSyncEvent {
  id: number
  key: string
  title: string
  directory: string
  status: 'ok' | 'error' | string
  items: number
  error?: string
  created_at: string
}

export interface ConfigProjectionSyncEventResponse {
  items: ConfigProjectionSyncEvent[]
  total: number
}

export interface ConfigDiagnosticSummary {
  key: string
  title: string
  errors: number
  warnings: number
}

export interface ConfigDiagnosticItem {
  level: string
  module?: string
  category: string
  code: string
  scope: string
  key: string
  path?: string
  message: string
  suggestion?: string
  detail?: Record<string, unknown>
}

export interface ConfigDiagnosticsResponse {
  status: string
  generated_at: string
  counts: Record<string, number>
  projections: ConfigProjectionStatus[]
  summaries: ConfigDiagnosticSummary[]
  errors: ConfigDiagnosticItem[]
  warnings: ConfigDiagnosticItem[]
}

export interface ConfigProjectionSyncResponse {
  synced: boolean
  scope: string
  items: ConfigProjectionStatus[]
}

export async function getHealth(): Promise<HealthStatus> {
  return request.get('/health')
}

export async function getSystemOverview(): Promise<SystemOverview> {
  return request.get('/api/v1/system/overview')
}

export async function getCacheEntries(params: { pattern?: string; limit?: number }): Promise<CacheEntriesResponse> {
  return request.get('/api/v1/system/cache', { params })
}

export async function getScheduledTasks(): Promise<ScheduledTasksResponse> {
  return request.get('/api/v1/system/tasks')
}

export async function getScheduledTaskTypes(): Promise<ScheduledTaskTypesResponse> {
  return request.get('/api/v1/system/tasks/types')
}

export async function getConfigProjections(): Promise<ConfigProjectionStatusResponse> {
  return request.get('/api/v1/system/config/projections')
}

export async function getConfigModules(): Promise<ConfigModuleMetadataResponse> {
  return request.get('/api/v1/system/config/modules')
}

export async function getConfigProjectionEvents(params: { key?: string; status?: string; limit?: number }): Promise<ConfigProjectionSyncEventResponse> {
  return request.get('/api/v1/system/config/projections/events', { params })
}

export async function getConfigDiagnostics(): Promise<ConfigDiagnosticsResponse> {
  return request.get('/api/v1/system/config/diagnostics')
}

export async function syncConfigProjections(scope: string): Promise<ConfigProjectionSyncResponse> {
  return request.post('/api/v1/system/config/projections/sync', { scope })
}

export async function exportScheduledTasks(): Promise<ScheduledTaskConfigPackage> {
  return request.get('/api/v1/system/tasks/export')
}

export async function importScheduledTasks(data: ScheduledTaskConfigPackage): Promise<{ imported: number }> {
  return request.post('/api/v1/system/tasks/import', data)
}

export async function validateScheduledTask(data: ScheduledTaskPayload): Promise<ScheduledTaskValidationResponse> {
  return request.post('/api/v1/system/tasks/validate', data)
}

export async function createScheduledTask(data: ScheduledTaskPayload): Promise<ScheduledTask> {
  return request.post('/api/v1/system/tasks', data)
}

export async function updateScheduledTask(id: number, data: ScheduledTaskPayload): Promise<ScheduledTask> {
  return request.put(`/api/v1/system/tasks/${id}`, data)
}

export async function runScheduledTask(id: number): Promise<{ status: string; message?: string; error?: string }> {
  return request.post(`/api/v1/system/tasks/${id}/run`)
}

export async function deleteScheduledTask(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/system/tasks/${id}`)
}
