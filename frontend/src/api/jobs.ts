import request from './request'

export interface JobMonitoringSummary {
  running_jobs: number
  active_users: number
  total_cpu: number
  total_memory: number
  total_read_bps: number
  total_write_bps: number
  total_processes: number
}

export interface JobMonitoringItem {
  job_id: string
  user: string
  nodes: string[]
  roles: string[]
  cpu: number
  memory: number
  read_bps: number
  write_bps: number
  processes: number
  observed_at?: string
}

export interface JobMonitoringResponse {
  cluster_id: number
  source: string
  cache_key: string
  cache_hit: boolean
  observed_at?: string
  rate_window: string
  summary: JobMonitoringSummary
  items: JobMonitoringItem[]
  top_cpu: JobMonitoringItem[]
  top_memory: JobMonitoringItem[]
  top_io: JobMonitoringItem[]
  message: string
}

export async function getJobMonitoring(params: {
  cluster_id: number
  user?: string
  node?: string
  sort?: string
  limit?: number
}): Promise<JobMonitoringResponse> {
  return request.get('/api/v1/jobs/metrics', { params })
}
