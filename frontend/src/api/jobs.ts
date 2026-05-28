import request from './request'

export interface JobMonitoringSummary {
  running_jobs: number
  active_users: number
  total_cpu: number
  total_allocated_cpu: number
  total_memory: number
  total_read_bps: number
  total_write_bps: number
  total_processes: number
  total_allocated_gpu: number
  total_gpu_memory: number
  total_gpu_processes: number
  idle_jobs: number
  overloaded_jobs: number
  unbounded_memory_jobs: number
}

export interface JobMonitoringColumn {
  key: string
  variable_key?: string
  title: string
  enabled: boolean
  formatter?: string
  value_type?: string
  unit?: string
  width?: number
  min_width?: number
  fixed?: string
  sortable?: boolean
  sort_key?: string
  tooltip_template?: string
  tooltip_variables?: JobMonitoringTooltipVariable[]
}

export interface JobMonitoringTooltipVariable {
  name: string
  title?: string
  source: string
  format?: string
  join?: string
}

export interface JobMonitoringQuery {
  kind: string
  variable_key?: string
  title: string
  query: string
  enabled: boolean
  description?: string
}

export interface JobMonitoringDerivedField {
  key: string
  title?: string
  type: string
  expression?: string
  template?: string
  default_value?: string
  rules?: JobMonitoringDerivedRule[]
}

export interface JobMonitoringDerivedRule {
  field?: string
  operator?: string
  value?: string
  result?: string
  template?: string
  skip?: boolean
}

export interface JobMonitoringSupportQuery {
  kind: string
  variable_key?: string
  title?: string
  query: string
  labels?: Record<string, string>
  enabled: boolean
}

export interface JobMonitoringTopConfig {
  key: string
  title?: string
  sort_by: string
  formatter?: string
  metric_title?: string
  limit: number
  positive_only: boolean
  enabled: boolean
}

export interface JobMonitoringSummaryConfig {
  key: string
  variable_key?: string
  title?: string
  target: string
  op: string
  field?: string
  value?: string
  formatter?: string
  unit?: string
  value_type?: string
  emphasis?: string
  enabled: boolean
}

export interface JobMonitoringSortOption {
  label: string
  value: string
}

export interface JobMonitoringValueLabel {
  value: string
  label: string
  type?: string
}

export interface JobMonitoringConfig {
  idle_cpu_usage_percent: number
  overloaded_cpu_usage_percent: number
  show_unbounded_memory: boolean
  columns: JobMonitoringColumn[]
  queries: JobMonitoringQuery[]
  derived_fields: JobMonitoringDerivedField[]
  aggregation_rules?: unknown[]
  support_queries?: JobMonitoringSupportQuery[]
  top_configs?: JobMonitoringTopConfig[]
  summary_configs?: JobMonitoringSummaryConfig[]
  sort_options?: JobMonitoringSortOption[]
  health_labels?: JobMonitoringValueLabel[]
  allocation_accuracy_labels?: JobMonitoringValueLabel[]
}

export interface JobMonitoringRecord {
  id: string
  labels: Record<string, unknown>
  values: Record<string, unknown>
  status?: string
  observed_at?: string
}

export interface JobMonitoringResponse {
  cluster_id: number
  source: string
  cache_key: string
  cache_hit: boolean
  observed_at?: string
  rate_window: string
  total: number
  page: number
  page_size: number
  summary: JobMonitoringSummary
  summary_values?: Record<string, unknown>
  config: JobMonitoringConfig
  records: JobMonitoringRecord[]
  top_results: Record<string, JobMonitoringRecord[]>
  message: string
}

export async function getJobMonitoring(params: {
  cluster_id: number
  user?: string
  node?: string
  sort?: string
  sort_order?: 'asc' | 'desc'
  page?: number
  page_size?: number
  limit?: number
}): Promise<JobMonitoringResponse> {
  return request.get('/api/v1/jobs/metrics', { params })
}
