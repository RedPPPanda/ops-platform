import request from './request'

export interface HealthComponent {
  status: 'ok' | 'error' | 'not_initialized'
  error?: string
}

export interface HealthStatus {
  service: string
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

export interface ScheduledTasksResponse {
  items: ScheduledTask[]
  total: number
}

export interface ScheduledTaskConfigPackage {
  items: ScheduledTaskPayload[]
  total?: number
}

export type ScheduledTaskPayload = Pick<ScheduledTask, 'key' | 'name' | 'type' | 'enabled' | 'interval_seconds' | 'config'>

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

export async function exportScheduledTasks(): Promise<ScheduledTaskConfigPackage> {
  return request.get('/api/v1/system/tasks/export')
}

export async function importScheduledTasks(data: ScheduledTaskConfigPackage): Promise<{ imported: number }> {
  return request.post('/api/v1/system/tasks/import', data)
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
