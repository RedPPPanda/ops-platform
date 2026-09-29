import request from './request'
import type { ClusterItem, NodeItem, PageResponse } from './assets'

export interface MetricTemplateItem {
  id: number
  definition_source?: string
  definition_key?: string
  name: string
  type: string
  enabled: boolean
  config: Record<string, unknown>
  description: string
  created_at: string
  updated_at: string
}

export interface MetricTemplateBindingItem {
  id: number
  definition_source?: string
  definition_key?: string
  template_id: number
  template_key?: string
  template?: MetricTemplateItem
  target_type: string
  cluster_id?: number
  cluster_code?: string
  cluster?: ClusterItem
  node_id?: number
  node_hostname?: string
  node?: NodeItem
  role: string
  selector: Record<string, unknown>
  priority: number
  enabled: boolean
  created_at: string
  updated_at: string
}

export interface MonitoringTemplatePanel {
  key: string
  title: string
  type: string
  unit: string
  query: string
  node_query: string
  cache_enabled?: boolean
  cache_mode?: 'prefer_cache' | 'cache_first'
  cache_ttl_seconds?: number
  stale_ttl_seconds?: number
}

export interface MonitoringTableColumn {
  key: string
  title: string
  source?: 'label' | 'metric' | 'computed'
  label?: string
  query?: string
  format?: string
  compute?: string
  fields?: string[]
  numerator?: string
  denominator?: string
  value_map?: Record<string, string>
  sortable?: boolean
  width?: number | string
  min_width?: number | string
}

export interface MonitoringTemplateBlock {
  key: string
  title: string
  description?: string
  type: string
  display_type?: string
  data_source?: 'platform_variable' | 'storage_quota'
  variable_key?: string
  series_label?: string
  attribution_enabled?: boolean
  unit?: string
  query?: string
  node_query?: string
  extra_queries?: Array<{
    key?: string
    label?: string
    query?: string
    unit?: string
    variable_key?: string
  }>
  row_key?: string[]
  min_uid?: number
  uid_field?: string
  queries?: Record<string, string | { variable_key?: string; query?: string }>
  columns?: MonitoringTableColumn[]
  height?: number | string
  page_size?: number
  page_sizes?: number[]
  default_sort?: {
    prop?: string
    order?: 'ascending' | 'descending'
  }
  cache_enabled?: boolean
  cache_mode?: 'prefer_cache' | 'cache_first'
  cache_ttl_seconds?: number
  stale_ttl_seconds?: number
}

export interface MonitoringPanelGroup {
  type: string
  title: string
  description: string
  blocks: MonitoringTemplateBlock[]
}

export interface ImportMonitoringTemplatesResponse {
  cluster_id: number
  created_templates: number
  created_bindings: number
  updated_bindings: number
  disabled_bindings: number
  skipped_templates: number
  template_ids: number[]
  messages: string[]
}

export interface DiagnoseMetricTemplatePayload {
  template_id: number
  panel_key: string
  cluster_id?: number
  node_id?: number
  scope: 'cluster' | 'node'
}

export interface DiagnoseMetricTemplateSample {
  metric: Record<string, string>
  value: number
  observed_at?: string
}

export interface DiagnoseMetricTemplateResponse {
  template_id: number
  panel_key: string
  panel_title: string
  scope: string
  data_source_id: number
  data_source: string
  rendered_query: string
  result_type: string
  sample_count: number
  status: string
  message: string
  latest_at?: string
  samples: DiagnoseMetricTemplateSample[]
}

export type MetricTemplatePayload = Omit<MetricTemplateItem, 'id' | 'created_at' | 'updated_at'>
export interface MetricTemplateBindingPayload {
  template_key: string
  target_type: string
  cluster_code?: string
  node_hostname?: string
  role: string
  selector: Record<string, unknown>
  priority: number
  enabled: boolean
}

export async function getMetricTemplates(params: {
  page: number
  page_size: number
  type?: string
  keyword?: string
}): Promise<PageResponse<MetricTemplateItem>> {
  return request.get('/api/v1/metric-templates', { params })
}

export async function getMonitoringPanelGroups(clusterID: number): Promise<{ groups: MonitoringPanelGroup[] }> {
  return request.get('/api/v1/metric-templates/monitoring-panels', { params: { cluster_id: clusterID } })
}

export async function importMonitoringPanelTemplates(
  clusterID: number,
  options?: { source?: string; replace_bindings?: boolean },
): Promise<ImportMonitoringTemplatesResponse> {
  return request.post('/api/v1/metric-templates/import-monitoring-panels', {
    cluster_id: clusterID,
    source: options?.source,
    replace_bindings: options?.replace_bindings,
  })
}

export async function diagnoseMetricTemplate(data: DiagnoseMetricTemplatePayload): Promise<DiagnoseMetricTemplateResponse> {
  return request.post('/api/v1/metric-templates/diagnose', data)
}

export async function createMetricTemplate(data: MetricTemplatePayload): Promise<MetricTemplateItem> {
  return request.post('/api/v1/metric-templates', data)
}

export async function updateMetricTemplate(id: number, data: MetricTemplatePayload): Promise<MetricTemplateItem> {
  return request.put(`/api/v1/metric-templates/${id}`, data)
}

export async function deleteMetricTemplate(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/metric-templates/${id}`)
}

export async function getMetricTemplateBindings(params: {
  page: number
  page_size: number
  type?: string
  target_type?: string
}): Promise<PageResponse<MetricTemplateBindingItem>> {
  return request.get('/api/v1/metric-templates/bindings', { params })
}

export async function createMetricTemplateBinding(data: MetricTemplateBindingPayload): Promise<MetricTemplateBindingItem> {
  return request.post('/api/v1/metric-templates/bindings', data)
}

export async function updateMetricTemplateBinding(id: number, data: MetricTemplateBindingPayload): Promise<MetricTemplateBindingItem> {
  return request.put(`/api/v1/metric-templates/bindings/${id}`, data)
}

export async function deleteMetricTemplateBinding(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/metric-templates/bindings/${id}`)
}
