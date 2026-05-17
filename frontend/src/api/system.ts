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

export async function getCacheEntries(params: { pattern?: string; limit?: number }): Promise<CacheEntriesResponse> {
  return request.get('/api/v1/system/cache', { params })
}
