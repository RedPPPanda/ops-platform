import request from './request'

export interface ClusterItem {
  id: number
  name: string
  code: string
  type: string
  environment: string
  status: string
  endpoint: string
  data_source_type: string
  description: string
  labels: Record<string, unknown>
  metadata: Record<string, unknown>
  created_at: string
  updated_at: string
}

export interface NodeItem {
  id: number
  cluster_id: number
  cluster?: ClusterItem
  hostname: string
  management_ip: string
  service_ip: string
  role: string
  status: string
  cpu_core_count: number
  memory_gb: number
  gpu_count: number
  os: string
  kernel: string
  arch: string
  description: string
  labels: Record<string, unknown>
  metadata: Record<string, unknown>
  last_observed_at?: string
  created_at: string
  updated_at: string
}

export interface ConfigStatus {
  source: string
  configured: boolean
  directory: string
  file_count: number
  message: string
}

export interface PageResponse<T> {
  items: T[]
  total: number
  page: number
  page_size: number
  config_status?: ConfigStatus
  role_counts?: ClusterRoleCount[]
}

export interface ClusterCapacity {
  node_count: number
  cpu_core: number
  memory_gb: number
  gpu_count: number
}

export interface ClusterCapacityBreakdown {
  compute: ClusterCapacity
  infrastructure: ClusterCapacity
  roles: Record<string, ClusterCapacity>
}

export interface ClusterStatusCount {
  status: string
  count: number
}

export interface ClusterRoleCount {
  role: string
  count: number
}

export interface ClusterDetail {
  cluster: ClusterItem
  capacity: ClusterCapacity
  capacity_breakdown?: ClusterCapacityBreakdown
  status_counts: ClusterStatusCount[]
  role_counts: ClusterRoleCount[]
}

export interface NodeStatusSnapshot {
  node_id: number
  cluster_id: number
  hostname: string
  status: string
  source: string
  observed_at?: string
  message: string
  metrics: Record<string, unknown>
}

export interface NodeMetricPanel {
  key: string
  title: string
  type: string
  unit: string
  value?: number
  status: string
  message: string
  observed_at?: string
}

export interface NodeMetricsResponse {
  node_id: number
  source: string
  observed_at?: string
  cache_key: string
  cache_hit: boolean
  panels: NodeMetricPanel[]
  hardware_health?: HardwareHealthSummary
}

export interface HardwareHealthEvidence {
  key: string
  title: string
  value?: number
  unit?: string
  status: string
  message?: string
  observed_at?: string
}

export interface HardwareHealthGroup {
  status: string
  items: HardwareHealthEvidence[]
  message?: string
}

export interface HardwareHealthSummary {
  status: string
  reasons: string[]
  evidence: HardwareHealthEvidence[]
  categories: Record<string, HardwareHealthGroup>
}

export interface SmartDiskItem {
  device: string
  model: string
  serial: string
  media_type: string
  health: string
  temperature?: number
  power_on_hours?: number
  media_errors?: number
  reallocated_sectors?: number
  pending_sectors?: number
  nvme_critical_warning?: number
}

export interface SmartDiskResponse {
  status: string
  reason?: string
  observed_at?: string | null
  items: SmartDiskItem[]
}

export interface NodeTableMetricValue {
  value?: number
  text?: string
  status: string
  message: string
  observed_at?: string
}

export interface NodeTableMetricColumn {
  key: string
  title: string
  unit: string
  type: string
  category?: string
  display_order?: number
}

export interface NodeTableMetricRow {
  node_id: number
  hostname: string
  values: Record<string, NodeTableMetricValue>
  hardware_health?: HardwareHealthSummary
}

export interface NodeTableMetricsResponse {
  cluster_id: number
  source: string
  observed_at?: string
  cache_key?: string
  cache_hit?: boolean
  columns: NodeTableMetricColumn[]
  rows: NodeTableMetricRow[]
}

export interface ClusterMetricsResponse {
  cluster_id: number
  source: string
  observed_at?: string
  cache_key: string
  cache_hit: boolean
  panels: NodeMetricPanel[]
}

export interface ClusterStatusSummary {
  cluster_id: number
  source: string
  observed_at?: string
  status_counts: ClusterStatusCount[]
  metrics: Record<string, unknown>
}

export interface ClusterMonitoringNode {
  id: number
  hostname: string
  management_ip: string
  role: string
  status: string
  last_observed_at?: string
  message: string
}

export interface ClusterMetricAlert {
  key: string
  title: string
  hostname: string
  value?: number
  unit: string
  severity: string
  observed_at?: string
  message: string
}

export interface ClusterMonitoringSummary {
  cluster_id: number
  source: string
  observed_at?: string
  status_counts: ClusterStatusCount[]
  offline_nodes: ClusterMonitoringNode[]
  stale_nodes: ClusterMonitoringNode[]
  unknown_nodes: ClusterMonitoringNode[]
  old_observed_nodes: ClusterMonitoringNode[]
  metric_alerts: ClusterMetricAlert[]
}

export type ClusterPayload = Omit<ClusterItem, 'id' | 'created_at' | 'updated_at'>
export type NodePayload = Omit<NodeItem, 'id' | 'cluster' | 'last_observed_at' | 'created_at' | 'updated_at'>

export interface NodeImportReport {
  created: number
  updated: number
  skipped: number
  errors: string[]
}

export async function getClusters(params: {
  page: number
  page_size: number
  status?: string
  keyword?: string
}): Promise<PageResponse<ClusterItem>> {
  return request.get('/api/v1/assets/clusters', { params })
}

export async function getCluster(id: number): Promise<ClusterDetail> {
  return request.get(`/api/v1/assets/clusters/${id}`)
}

export async function getClusterStatus(id: number): Promise<ClusterStatusSummary> {
  return request.get(`/api/v1/assets/clusters/${id}/status`)
}

export async function getClusterMetrics(id: number): Promise<ClusterMetricsResponse> {
  return request.get(`/api/v1/assets/clusters/${id}/metrics`)
}

export async function getClusterMonitoring(id: number): Promise<ClusterMonitoringSummary> {
  return request.get(`/api/v1/assets/clusters/${id}/monitoring`)
}

export async function getClusterNodeTableMetrics(id: number, nodeIds: number[]): Promise<NodeTableMetricsResponse> {
  return request.get(`/api/v1/assets/clusters/${id}/node-table-metrics`, {
    params: { node_ids: nodeIds.join(',') },
  })
}

export async function getClusterNodes(
  id: number,
  params: {
    page: number
    page_size: number
    status?: string
    role?: string
    monitoring?: string
    keyword?: string
    slurm_state?: string
    sort_by?: string
    sort_order?: string
  },
): Promise<PageResponse<NodeItem>> {
  return request.get(`/api/v1/assets/clusters/${id}/nodes`, { params })
}

export async function createCluster(data: ClusterPayload): Promise<ClusterItem> {
  return request.post('/api/v1/assets/clusters', data)
}

export async function updateCluster(id: number, data: ClusterPayload): Promise<ClusterItem> {
  return request.put(`/api/v1/assets/clusters/${id}`, data)
}

export async function deleteCluster(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/assets/clusters/${id}`)
}

export async function getNodes(params: {
  page: number
  page_size: number
  cluster_id?: number
  status?: string
  role?: string
  keyword?: string
  sort_by?: string
  sort_order?: string
}): Promise<PageResponse<NodeItem>> {
  return request.get('/api/v1/assets/nodes', { params })
}

export async function getNode(id: number): Promise<NodeItem> {
  return request.get(`/api/v1/assets/nodes/${id}`)
}

export async function getNodeStatus(id: number): Promise<NodeStatusSnapshot> {
  return request.get(`/api/v1/assets/nodes/${id}/status`)
}

export async function getNodeMetrics(id: number): Promise<NodeMetricsResponse> {
  return request.get(`/api/v1/assets/nodes/${id}/metrics`)
}

export async function getNodeSmart(id: number): Promise<SmartDiskResponse> {
  return request.get(`/api/v1/assets/nodes/${id}/smart`)
}

export async function createNode(data: NodePayload): Promise<NodeItem> {
  return request.post('/api/v1/assets/nodes', data)
}

export async function updateNode(id: number, data: NodePayload): Promise<NodeItem> {
  return request.put(`/api/v1/assets/nodes/${id}`, data)
}

export async function deleteNode(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/assets/nodes/${id}`)
}

export async function exportNodes(params: {
  cluster_id?: number
  status?: string
  keyword?: string
  sort_by?: string
  sort_order?: string
}): Promise<Blob> {
  return request.get('/api/v1/assets/nodes/export', { params, responseType: 'blob' })
}

export async function importNodes(file: File): Promise<NodeImportReport> {
  const data = new FormData()
  data.append('file', file)
  return request.post('/api/v1/assets/nodes/import', data)
}
