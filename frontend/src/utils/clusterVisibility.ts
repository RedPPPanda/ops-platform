import type { ClusterItem } from '../api/assets'

export const LEGACY_CLUSTER_CODE = 'local-cluster'

export function isVisibleOperationalCluster(cluster?: Pick<ClusterItem, 'code'> | null) {
  return String(cluster?.code || '').trim().toLowerCase() !== LEGACY_CLUSTER_CODE
}

export function filterVisibleOperationalClusters<T extends Pick<ClusterItem, 'code'>>(clusters: T[]) {
  return clusters.filter(isVisibleOperationalCluster)
}
