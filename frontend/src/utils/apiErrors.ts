import type { DataSourceDiscoverResult } from '../api/datasources'

interface APIErrorShape {
  response?: {
    status?: number
    data?: unknown
  }
  message?: string
}

interface ErrorPayload {
  error?: unknown
  message?: unknown
  dependencies?: unknown
}

interface ClusterDependencyPayload {
  resource?: unknown
  count?: unknown
}

function errorPayload(error: unknown): { status?: number; data: ErrorPayload; message?: string } {
  const value = (error || {}) as APIErrorShape
  const data = value.response?.data
  return {
    status: value.response?.status,
    data: data && typeof data === 'object' ? data as ErrorPayload : {},
    message: value.message,
  }
}

function errorText(value: unknown) {
  return typeof value === 'string' ? value.trim() : ''
}

export function discoverDataSourceErrorMessage(error: unknown) {
  const { status, data, message } = errorPayload(error)
  const backendError = errorText(data.error)
  if (backendError === 'data source has no bound clusters') {
    return '当前数据源尚未绑定集群，请先编辑数据源并选择关联集群。'
  }
  if (status === 502 && backendError) return `Prometheus 查询失败：${backendError}`
  return backendError || errorText(data.message) || errorText(message) || '发现节点失败'
}

export function discoverDataSourceResultMessage(result: DataSourceDiscoverResult) {
  const clusters = result.clusters || []
  const created = clusters.reduce((sum, cluster) => sum + cluster.created, 0)
  const updated = clusters.reduce((sum, cluster) => sum + cluster.updated, 0)
  const emptyClusters = clusters.filter((cluster) => cluster.total === 0)

  if (clusters.length > 0 && emptyClusters.length === clusters.length) {
    const diagnostic = emptyClusters.map((cluster) => cluster.diagnostics).find(Boolean)
    if (diagnostic?.prometheus_result_count === 0) {
      return {
        type: 'warning' as const,
        message: 'Prometheus 查询成功，但未返回节点数据。请检查集群标签和发现查询配置。',
      }
    }
    return {
      type: 'warning' as const,
      message: 'Prometheus 查询成功，但未识别到可用节点。请检查集群标签、发现查询和节点标识标签配置。',
    }
  }

  return {
    type: 'success' as const,
    message: `已新增 ${created} 个节点，更新 ${updated} 个节点`,
  }
}

export function deleteClusterErrorMessage(error: unknown) {
  const { status, data, message } = errorPayload(error)
  const dependencies = Array.isArray(data.dependencies)
    ? data.dependencies.filter((item): item is ClusterDependencyPayload => Boolean(item && typeof item === 'object'))
    : []
  if (status === 409 || data.error === 'cluster has dependent records') {
    const summary = dependencies
      .map((item) => {
        const resource = errorText(item.resource)
        const count = typeof item.count === 'number' ? item.count : Number(item.count)
        return resource && Number.isFinite(count) ? `${resource}：${count}` : ''
      })
      .filter(Boolean)
    if (summary.length > 0) return `该集群仍有关联数据，暂时无法删除。关联资源：${summary.join('；')}`
    return '该集群仍有关联数据，暂时无法删除。'
  }
  return errorText(data.error) || errorText(data.message) || errorText(message) || '删除集群失败'
}
