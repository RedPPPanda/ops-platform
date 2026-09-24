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
  cache_stale?: boolean
  cached_at?: string
  fresh_until?: string
	requested_from?: string
	requested_to?: string
	actual_from?: string
	actual_to?: string
	coverage_complete?: boolean
}

export interface MonitoringRangeParams {
  data_source_id?: number
  cluster_id?: number
  node_id?: number
  query: string
  variable_key?: string
  start: string
  end: string
  step: string
  unit?: string
  cache_enabled?: boolean
  cache_mode?: 'prefer_cache' | 'cache_first'
  cache_ttl_seconds?: number
  stale_ttl_seconds?: number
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
  cache_key?: string
  cache_hit?: boolean
  cache_stale?: boolean
  cached_at?: string
  fresh_until?: string
}

export interface MonitoringInstantParams {
  data_source_id?: number
  cluster_id?: number
  node_id?: number
  query: string
	variable_key?: string
  unit?: string
  cache_enabled?: boolean
  cache_mode?: 'prefer_cache' | 'cache_first'
  cache_ttl_seconds?: number
  stale_ttl_seconds?: number
}

export interface GPFSIOAttributionParams {
  cluster_id: number
  metric: 'read_bps' | 'write_bps' | 'read_iops' | 'write_iops'
  start: string
  end: string
  step: string
  peak_limit?: number
  top_nodes?: number
}

export interface GPFSIOAnnotation {
  type: 'point' | 'area'
  start: string
  end: string
  peak_time: string
  value: number
  label: string
  peak_id: string
  top_node: string
  severity: string
  tooltip: string
}

export interface GPFSIOPeakNode {
  node: string
  role: 'gpfs_reference' | 'compute_candidate' | string
  gpfs_value: number
  gpfs_share: number
  ib_value: number
  ib_direction: string
  ib_matched: boolean
  ib_gpfs_ratio?: number
  active_jobs?: number
  active_processes?: number
  parallel_risk?: boolean
  parallel_job_ids?: string[]
  jobs?: []
  confidence: string
  reason: string
}

export interface GPFSIOParallelJob {
  job_id: string
  user: string
  nodes: string[]
  node_count: number
  processes: number
  ib_value: number
  confidence: string
  reason: string
}

export interface GPFSIOPeak {
  id: string
  kind: string
  start: string
  end: string
  peak_time: string
  peak_value: number
  average: number
  duration_seconds: number
  baseline: number
  nodes: GPFSIOPeakNode[]
  parallel_jobs?: GPFSIOParallelJob[]
  confidence: string
  reason: string
  annotations?: GPFSIOAnnotation[]
}

export interface GPFSIOAttributionResponse {
  data_source_id: number
  cluster_id: number
  cluster_code: string
  metric: string
  start: string
  end: string
  step: string
  rendered_query: string
  peaks: GPFSIOPeak[]
  status: string
  message: string
}

export async function queryMonitoringRange(params: MonitoringRangeParams): Promise<MonitoringRangeResponse> {
  return request.get('/api/v1/monitoring/query-range', { params, timeout: 45000 })
}

export async function queryMonitoringInstant(params: MonitoringInstantParams): Promise<MonitoringInstantResponse> {
  return request.get('/api/v1/monitoring/query', { params, timeout: 30000 })
}

export interface StorageQuotaSnapshot {
  cluster_id: number
  filesystem: string
  fileset: string
  quota_scope?: string | null
  object_name: string
  object_id: string
  block_usage_bytes?: number | null
  block_quota_bytes?: number | null
  block_limit_bytes?: number | null
  block_usage_ratio?: number | null
  files_usage?: number | null
  files_quota?: number | null
  files_limit?: number | null
  files_usage_ratio?: number | null
  observed_at?: string | null
}

export async function getStorageQuotaSnapshots(clusterID: number): Promise<{
  items: StorageQuotaSnapshot[]
  total: number
  status: string
  message: string
  source: string
}> {
  return request.get('/api/v1/monitoring/storage-quotas', { params: { cluster_id: clusterID } })
}

export async function getGPFSIOAttribution(params: GPFSIOAttributionParams): Promise<GPFSIOAttributionResponse> {
  return request.get('/api/v1/storage/gpfs/io-attribution', { params, timeout: 60000 })
}

export interface StorageAlertItem {
  event_id?: number
  cluster_id: number
  cluster: string
  provider: string
  filesystem: string
  fileset: string
  object_type: string
  object_name: string
  node: string
  metric: string
  current_value?: number
  unit: string
  threshold?: number
  severity: string
  status: string
  first_fired_at?: string
  last_fired_at?: string
  evidence: Record<string, unknown>
}

export interface StorageAlertsResponse {
  status: string
  reason?: string
  items: StorageAlertItem[]
  total: number
  page: number
  page_size: number
}

export async function getStorageAlerts(params: {
  page: number
  page_size: number
  provider?: string
  cluster_id?: number
  status?: string
  severity?: string
}): Promise<StorageAlertsResponse> {
  return request.get('/api/v1/monitoring/storage-alerts', { params })
}
