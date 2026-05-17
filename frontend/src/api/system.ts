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

export async function getHealth(): Promise<HealthStatus> {
  return request.get('/health')
}

export async function getSystemOverview(): Promise<SystemOverview> {
  return request.get('/api/v1/system/overview')
}

export async function getCacheEntries(params: { pattern?: string; limit?: number }): Promise<CacheEntriesResponse> {
  return request.get('/api/v1/system/cache', { params })
}
