import request from './request'
import type { ClusterItem, PageResponse } from './assets'

export interface JobArchiveBaseQuery {
  page?: number
  page_size?: number
  cluster_id?: number
  job_id?: string
  user?: string
  partition?: string
  sort_by?: string
  sort_order?: 'asc' | 'desc'
}

export interface JobArchiveCurrentQuery extends JobArchiveBaseQuery {
  state?: string
  active?: boolean
}

export interface JobArchiveHistoryQuery extends JobArchiveBaseQuery {
  final_state?: string
}

export interface JobArchiveEventQuery extends JobArchiveBaseQuery {
  event_type?: string
  to_state?: string
}

export interface JobArchiveSampleQuery extends JobArchiveBaseQuery {
  from?: string
  to?: string
  limit?: number
  node?: string
  step?: string
}

export interface JobArchiveCurrent {
  id: number
  cluster_id: number
  cluster?: ClusterItem
  job_id: string
  user: string
  job_name: string
  state: string
  reason: string
  partition: string
  health: string
  health_message: string
  cpu: number
  allocated_cpu?: number
  memory: number
  allocated_memory?: number
  read_bps: number
  write_bps: number
  processes: number
  allocated_gpu?: number
  gpu_memory: number
  gpu_processes: number
  gpu_usage_percent?: number
  submit_time?: string
  start_time?: string
  elapsed_seconds?: number
  queue_seconds?: number
  first_observed_at: string
  last_observed_at: string
  last_seen_at: string
  active: boolean
  terminal: boolean
  labels?: Record<string, unknown>
  values?: Record<string, unknown>
  record_type?: string
  record_type_label?: string
  record_note?: string
}

export interface JobArchiveHistory {
  id: number
  cluster_id: number
  cluster?: ClusterItem
  job_id: string
  user: string
  job_name: string
  final_state: string
  reason: string
  partition: string
  health: string
  submit_time?: string
  start_time?: string
  end_observed_at: string
  first_observed_at: string
  last_seen_at: string
  labels?: Record<string, unknown>
  values?: Record<string, unknown>
  record_type?: string
  record_type_label?: string
  record_note?: string
}

export interface JobArchiveEvent {
  id: number
  cluster_id: number
  cluster?: ClusterItem
  job_id: string
  event_type: string
  from_state: string
  to_state: string
  reason: string
  health: string
  from_health?: string
  to_health?: string
  message: string
  observed_at: string
  created_at: string
}

export interface JobArchiveSample {
  id: number
  cluster_id: number
  job_id: string
  user: string
  job_name: string
  state: string
  reason: string
  partition: string
  health: string
  health_message: string
  cpu: number
  allocated_cpu?: number
  memory: number
  allocated_memory?: number
  read_bps: number
  write_bps: number
  processes: number
  allocated_gpu?: number
  gpu_memory: number
  gpu_processes: number
  gpu_usage_percent?: number
  elapsed_seconds?: number
  queue_seconds?: number
  labels?: Record<string, unknown>
  values?: Record<string, unknown>
  observed_at: string
  created_at: string
}

export interface JobNodeArchiveSample {
  id: number
  cluster_id: number
  job_id: string
  node: string
  user: string
  partition: string
  state: string
  allocated_cpu?: number
  allocated_memory?: number
  allocated_gpu?: number
  cpu: number
  memory: number
  gpu_memory: number
  gpu_processes: number
  gres: string
  estimated: boolean
  matched_asset: boolean
  labels?: Record<string, unknown>
  values?: Record<string, unknown>
  observed_at: string
  created_at: string
}

export interface ListResponse<T> {
  items: T[]
  total: number
  limit: number
  resolutions?: string[]
  step_seconds?: number
	truncated?: boolean
}

export interface MonitoringRangePoint {
  timestamp: string
  value: number
}

export interface MonitoringRangeSeries {
  metric: Record<string, string>
  points: MonitoringRangePoint[]
}

export interface JobArchiveNodeUtilizationMetric {
  key: string
  title: string
  unit: string
  rendered_query: string
  status: string
  message?: string
  series: MonitoringRangeSeries[]
}

export interface JobArchiveNodeUtilization {
  cluster_id: number
  job_id: string
  nodes: string[]
  from: string
  to: string
  step: string
  metrics: JobArchiveNodeUtilizationMetric[]
  message?: string
	truncated?: boolean
}

export interface JobArchiveGPUDetailValue {
  value?: number
  text?: string
  status: string
  message?: string
  observed_at?: string
}

export interface JobArchiveGPUDetailColumn {
  key: string
  title: string
  type?: string
  unit?: string
  width?: number
  min_width?: number
}

export interface JobArchiveGPUDetailRow {
  key: string
  node: string
  instance: string
  uuid: string
  labels: Record<string, string>
  values: Record<string, JobArchiveGPUDetailValue>
  observed_at?: string
}

export interface JobArchiveGPUDetailQuery {
  key: string
  title: string
  rendered_query: string
  status: string
  message?: string
}

export interface JobArchiveGPUDetail {
  cluster_id: number
  job_id: string
  from: string
  to: string
  step: string
  columns: JobArchiveGPUDetailColumn[]
  rows: JobArchiveGPUDetailRow[]
  queries: JobArchiveGPUDetailQuery[]
  message?: string
	truncated?: boolean
}

export function getJobArchiveCurrent(params: JobArchiveCurrentQuery) {
  return request.get<PageResponse<JobArchiveCurrent>, PageResponse<JobArchiveCurrent>>('/api/v1/jobs/archive/current', { params })
}

export function getJobArchiveHistory(params: JobArchiveHistoryQuery) {
  return request.get<PageResponse<JobArchiveHistory>, PageResponse<JobArchiveHistory>>('/api/v1/jobs/archive/history', { params })
}

export function getJobArchiveEvents(params: JobArchiveEventQuery) {
  return request.get<PageResponse<JobArchiveEvent>, PageResponse<JobArchiveEvent>>('/api/v1/jobs/archive/events', { params })
}

export function getJobArchiveSamples(params: JobArchiveSampleQuery) {
  return request.get<ListResponse<JobArchiveSample>, ListResponse<JobArchiveSample>>('/api/v1/jobs/archive/samples', { params })
}

export function getJobArchiveNodeSamples(params: JobArchiveSampleQuery) {
  return request.get<ListResponse<JobNodeArchiveSample>, ListResponse<JobNodeArchiveSample>>('/api/v1/jobs/archive/node-samples', { params })
}

export function getJobArchiveNodeUtilization(params: JobArchiveSampleQuery) {
  return request.get<JobArchiveNodeUtilization, JobArchiveNodeUtilization>('/api/v1/jobs/archive/node-utilization', { params, timeout: 45000 })
}

export function getJobArchiveGPUDetail(params: JobArchiveSampleQuery) {
  return request.get<JobArchiveGPUDetail, JobArchiveGPUDetail>('/api/v1/jobs/archive/gpu-detail', { params, timeout: 45000 })
}
