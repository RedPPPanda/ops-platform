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

export async function getHealth(): Promise<HealthStatus> {
  return request.get('/health')
}
