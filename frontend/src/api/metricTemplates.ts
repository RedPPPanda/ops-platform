import request from './request'
import type { ClusterItem, NodeItem, PageResponse } from './assets'

export interface MetricTemplateItem {
  id: number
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
  template_id: number
  template?: MetricTemplateItem
  target_type: string
  cluster_id?: number
  cluster?: ClusterItem
  node_id?: number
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
}

export interface MonitoringPanelGroup {
  type: string
  title: string
  description: string
  panels: MonitoringTemplatePanel[]
}

export interface ImportMonitoringTemplatesResponse {
  cluster_id: number
  created_templates: number
  created_bindings: number
  skipped_templates: number
  template_ids: number[]
  messages: string[]
}

export interface MigrateMetricProfilesResponse {
  scanned_profiles: number
  created_templates: number
  updated_templates: number
  created_bindings: number
  updated_bindings: number
  skipped_configs: number
  template_ids: number[]
  messages: string[]
  dry_run: boolean
}

export type MetricTemplatePayload = Omit<MetricTemplateItem, 'id' | 'created_at' | 'updated_at'>
export type MetricTemplateBindingPayload = Omit<MetricTemplateBindingItem, 'id' | 'template' | 'cluster' | 'node' | 'created_at' | 'updated_at'>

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

export async function importMonitoringPanelTemplates(clusterID: number): Promise<ImportMonitoringTemplatesResponse> {
  return request.post('/api/v1/metric-templates/import-monitoring-panels', { cluster_id: clusterID })
}

export async function migrateMetricProfilesToTemplates(): Promise<MigrateMetricProfilesResponse> {
  return request.post('/api/v1/metric-templates/migrate-profiles', {})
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
