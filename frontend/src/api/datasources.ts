import request from './request'
import type { ClusterItem, PageResponse } from './assets'

export interface DataSourceItem {
  id: number
  definition_source?: string
  definition_key?: string
  name: string
  type: string
  url: string
  auth_type: string
  username?: string
  secret_set: boolean
  timeout_seconds: number
  status: string
  description: string
  config: Record<string, unknown>
  cluster_ids: number[]
  cluster_codes: string[]
  clusters?: ClusterItem[]
  last_checked_at?: string
  last_check_message: string
  created_at: string
  updated_at: string
}

export interface DataSourcePayload {
  name: string
  type: string
  url: string
  auth_type: string
  username: string
  password?: string
  token?: string
  timeout_seconds: number
  status: string
  description: string
  config: Record<string, unknown>
  cluster_codes: string[]
}

export interface DataSourceSyncResult {
  data_source_id: number
  clusters: Array<{
    cluster_id: number
    code: string
    online: number
    offline: number
    total: number
  }>
}

export interface DataSourceDiscoverResult {
  data_source_id: number
  clusters: Array<{
    cluster_id: number
    code: string
    created: number
    updated: number
    total: number
    diagnostics?: {
      query: string
      prometheus_result_count: number
      recognized_node_count: number
      discarded_result_count: number
    }
  }>
}

export async function getDataSources(params: {
  page: number
  page_size: number
  type?: string
  status?: string
  keyword?: string
}): Promise<PageResponse<DataSourceItem>> {
  return request.get('/api/v1/datasources', { params })
}

export async function createDataSource(data: DataSourcePayload): Promise<DataSourceItem> {
  return request.post('/api/v1/datasources', data)
}

export async function updateDataSource(id: number, data: DataSourcePayload): Promise<DataSourceItem> {
  return request.put(`/api/v1/datasources/${id}`, data)
}

export async function deleteDataSource(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/datasources/${id}`)
}

export async function checkDataSource(id: number): Promise<DataSourceItem> {
  return request.post(`/api/v1/datasources/${id}/check`)
}

export async function syncDataSourceStatus(id: number): Promise<DataSourceSyncResult> {
  return request.post(`/api/v1/datasources/${id}/sync-status`)
}

export async function discoverDataSourceNodes(id: number): Promise<DataSourceDiscoverResult> {
  return request.post(`/api/v1/datasources/${id}/discover-nodes`)
}
