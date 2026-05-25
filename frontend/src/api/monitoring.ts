import request from './request'

export interface MonitoringRangePoint {
  timestamp: string
  value: number
}

export interface MonitoringRangeSeries {
  metric: Record<string, string>
  points: MonitoringRangePoint[]
}

export interface MonitoringRangeResponse {
  data_source_id: number
  cluster_id?: number
  node_id?: number
  rendered_query: string
  result_type: string
  series: MonitoringRangeSeries[]
  status: string
  message: string
  cache_key: string
  cache_hit: boolean
  cached_at?: string
}

export interface MonitoringRangeParams {
  data_source_id?: number
  cluster_id?: number
  node_id?: number
  query: string
  start: string
  end: string
  step: string
  unit?: string
}

export interface MonitoringInstantSample {
  metric: Record<string, string>
  value: number
  observed_at?: string
}

export interface MonitoringInstantResponse {
  data_source_id: number
  cluster_id?: number
  node_id?: number
  rendered_query: string
  result_type: string
  samples: MonitoringInstantSample[]
  status: string
  message: string
}

export interface MonitoringInstantParams {
  data_source_id?: number
  cluster_id?: number
  node_id?: number
  query: string
  unit?: string
}

export async function queryMonitoringRange(params: MonitoringRangeParams): Promise<MonitoringRangeResponse> {
  return request.get('/api/v1/monitoring/query-range', { params, timeout: 45000 })
}

export async function queryMonitoringInstant(params: MonitoringInstantParams): Promise<MonitoringInstantResponse> {
  return request.get('/api/v1/monitoring/query', { params, timeout: 30000 })
}
