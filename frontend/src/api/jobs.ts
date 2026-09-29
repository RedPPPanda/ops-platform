import request from './request'
import type { NodeItem } from './assets'

export type JobMonitoringSummary = Record<string, unknown>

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
  fallback_fields?: string[]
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

export interface JobMonitoringDeviceValueSource {
  support_query: string
  identity_label: string
  value_label?: string
}

export interface JobMonitoringDeviceMapping {
  key: string
  identity_label: string
  index_source: JobMonitoringDeviceValueSource
  utilization_source: JobMonitoringDeviceValueSource
  fallback_index_labels?: string[]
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
  fields?: JobMonitoringColumn[]
  queries: JobMonitoringQuery[]
  derived_fields: JobMonitoringDerivedField[]
  aggregation_rules?: unknown[]
  device_mappings?: JobMonitoringDeviceMapping[]
  support_queries?: JobMonitoringSupportQuery[]
  top_configs?: JobMonitoringTopConfig[]
  summary_configs?: JobMonitoringSummaryConfig[]
  sort_options?: JobMonitoringSortOption[]
  health_labels?: JobMonitoringValueLabel[]
  allocation_accuracy_labels?: JobMonitoringValueLabel[]
  valid_job_states?: string[]
  node_relation?: JobMonitoringNodeRelation
  node_detail?: JobNodeDetailConfig
}

export interface JobMonitoringNodeRelation {
  source_variable: string
  source_field: string
  match_fields: string[]
  normalizers: string[]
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
  data_status: 'fresh' | 'stale' | 'unavailable'
  data_age_seconds: number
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

export interface JobNodeResolveItem {
  name: string
  matched_by: string
  node: NodeItem
}

export interface JobNodeResolveResponse {
  cluster_id: number
  job_id: string
  source_variable: string
  source_field: string
  requested_nodes: string[]
  matched_nodes: JobNodeResolveItem[]
  unmatched_nodes: string[]
  total: number
  matched: number
  relation: JobMonitoringNodeRelation
}

export interface JobNodeDetailConfig {
  enabled: boolean
  title?: string
  columns?: JobNodeDetailColumn[]
}

export interface JobNodeDetailColumn {
  key: string
  title?: string
  type?: string
  unit?: string
  width?: number
  min_width?: number
}

export interface JobNodeDetailValue {
  value?: number
  text?: string
  status: string
  message?: string
  observed_at?: string
}

export interface JobNodeDetailRow {
  name: string
  matched_by: string
  node: NodeItem
  values: Record<string, JobNodeDetailValue>
}

export interface JobNodeDetailResponse {
  cluster_id: number
  job_id: string
  source: string
  source_variable: string
  source_field: string
  requested_nodes: string[]
  matched_nodes: JobNodeResolveItem[]
  unmatched_nodes: string[]
  columns: JobNodeDetailColumn[]
  rows: JobNodeDetailRow[]
  relation: JobMonitoringNodeRelation
  message?: string
}

export async function getJobMonitoring(params: {
  cluster_id: number
  job_id?: string
  user?: string
  node?: string
  state?: string
  sort?: string
  sort_order?: 'asc' | 'desc'
  page?: number
  page_size?: number
  limit?: number
}): Promise<JobMonitoringResponse> {
  return request.get('/api/v1/jobs/metrics', { params })
}

export async function resolveJobNodes(params: {
  cluster_id: number
  job_id: string
  nodes?: string
}): Promise<JobNodeResolveResponse> {
  return request.get('/api/v1/jobs/nodes/resolve', { params })
}

export async function getJobNodeDetails(params: {
  cluster_id: number
  job_id: string
  nodes?: string
  observed_at?: string
}): Promise<JobNodeDetailResponse> {
  return request.get('/api/v1/jobs/nodes/detail', { params })
}
