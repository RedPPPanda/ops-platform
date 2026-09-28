import type { ClusterMonitoringNode, ClusterMonitoringSummary } from '../../api/assets'

export function monitoringIssueNodes(current: ClusterMonitoringSummary | null): ClusterMonitoringNode[] {
  if (!current) return []
  const items = [...current.offline_nodes, ...current.stale_nodes, ...current.unknown_nodes, ...current.old_observed_nodes]
  const seen = new Set<number>()
  return items.filter((item) => {
    if (seen.has(item.id)) return false
    seen.add(item.id)
    return true
  })
}

export function monitoringLevel(current: ClusterMonitoringSummary | null) {
  if (!current) return { text: '无数据', type: 'info' as const }
  if (current.source === 'unavailable') return { text: '数据暂不可用', type: 'warning' as const }
  if (current.offline_nodes.length || current.metric_alerts.some((item) => item.severity === 'critical')) {
    return { text: '需要关注', type: 'danger' as const }
  }
  if (current.stale_nodes.length || current.unknown_nodes.length || current.old_observed_nodes.length || current.metric_alerts.length) {
    return { text: '存在波动', type: 'warning' as const }
  }
  return { text: '正常', type: 'success' as const }
}
