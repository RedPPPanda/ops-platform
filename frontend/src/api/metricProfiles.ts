import request from './request'
import type { ClusterItem, NodeItem, PageResponse } from './assets'
import type { DataSourceItem } from './datasources'

export interface MetricProfileItem {
  id: number
  name: string
  data_source_id: number
  data_source?: DataSourceItem
  scope_type: 'global' | 'cluster' | 'node'
  cluster_id?: number
  cluster?: ClusterItem
  node_id?: number
  node?: NodeItem
  priority: number
  enabled: boolean
  config: Record<string, unknown>
  description: string
  created_at: string
  updated_at: string
}

export type MetricProfilePayload = Omit<MetricProfileItem, 'id' | 'data_source' | 'cluster' | 'node' | 'created_at' | 'updated_at'>

export async function getMetricProfiles(params: {
  page: number
  page_size: number
  data_source_id?: number
  scope_type?: string
  keyword?: string
}): Promise<PageResponse<MetricProfileItem>> {
  return request.get('/api/v1/metric-profiles', { params })
}

export async function createMetricProfile(data: MetricProfilePayload): Promise<MetricProfileItem> {
  return request.post('/api/v1/metric-profiles', data)
}

export async function updateMetricProfile(id: number, data: MetricProfilePayload): Promise<MetricProfileItem> {
  return request.put(`/api/v1/metric-profiles/${id}`, data)
}

export async function deleteMetricProfile(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/metric-profiles/${id}`)
}
