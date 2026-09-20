import type { MonitoringPanelGroup } from '../../api/metricTemplates'

export type StorageProviderKey = 'gpfs' | 'lustre'
export type StorageProviderMode = 'auto' | StorageProviderKey

const storageProviderSelectionStorageKey = 'ops.storage_monitoring.provider_by_cluster'
const storageProviderModeStorageKey = 'ops.storage_monitoring.provider_mode_by_cluster'

export interface StorageProviderDefinition {
  key: StorageProviderKey
  title: string
  enabled: boolean
  dataAvailable: boolean
  capabilities: string[]
  detectionMarkers: string[]
}

export const storageProviders: readonly StorageProviderDefinition[] = [
  {
    key: 'gpfs',
    title: 'GPFS / IBM Storage Scale',
    enabled: true,
    dataAvailable: true,
    capabilities: ['overview', 'storage_pool', 'quota', 'pdisk', 'io_attribution'],
    detectionMarkers: ['gpfs', 'cluster_ext_gpfs_api'],
  },
  {
    key: 'lustre',
    title: 'Lustre',
    enabled: true,
    dataAvailable: false,
    capabilities: ['overview', 'filesystem', 'ost', 'mdt', 'client'],
    detectionMarkers: ['lustre'],
  },
]

export function getStorageProvider(key: StorageProviderKey | undefined) {
  if (!key) return undefined
  return storageProviders.find((provider) => provider.key === key)
}

export function detectStorageProviderKeys(groups: MonitoringPanelGroup[]): StorageProviderKey[] {
  const storageGroups = groups.filter((group) => group.type === 'storage_panel')
  return storageProviders
    .filter((provider) => provider.enabled && storageGroups.some((group) => providerMatchesGroup(provider, group)))
    .map((provider) => provider.key)
}

export function filterStorageGroupsByProvider(groups: MonitoringPanelGroup[], providerKey: StorageProviderKey | undefined) {
  const provider = getStorageProvider(providerKey)
  if (!provider) return []
  return groups.filter((group) => group.type === 'storage_panel' && providerMatchesGroup(provider, group))
}

export function readStoredResolvedProviderForCluster(clusterID: number): StorageProviderKey | undefined {
  if (typeof window === 'undefined') return undefined
  try {
    const values = JSON.parse(window.localStorage.getItem(storageProviderSelectionStorageKey) || '{}') as Record<string, unknown>
    const value = values[String(clusterID)]
    return isStorageProviderKey(value) ? value : undefined
  } catch {
    return undefined
  }
}

export function storeProviderForCluster(clusterID: number, provider: StorageProviderKey) {
  if (typeof window === 'undefined') return
  let values: Record<string, unknown> = {}
  try {
    const stored = JSON.parse(window.localStorage.getItem(storageProviderSelectionStorageKey) || '{}')
    if (stored && typeof stored === 'object' && !Array.isArray(stored)) values = stored as Record<string, unknown>
  } catch {
    values = {}
  }
  values[String(clusterID)] = provider
  window.localStorage.setItem(storageProviderSelectionStorageKey, JSON.stringify(values))
}

export function readStoredProviderModeForCluster(clusterID: number): StorageProviderMode | undefined {
  if (typeof window === 'undefined') return undefined
  try {
    const values = JSON.parse(window.localStorage.getItem(storageProviderModeStorageKey) || '{}') as Record<string, unknown>
    const value = values[String(clusterID)]
    return isStorageProviderMode(value) ? value : undefined
  } catch {
    return undefined
  }
}

export function storeProviderModeForCluster(clusterID: number, mode: StorageProviderMode) {
  if (typeof window === 'undefined') return
  let values: Record<string, unknown> = {}
  try {
    const stored = JSON.parse(window.localStorage.getItem(storageProviderModeStorageKey) || '{}')
    if (stored && typeof stored === 'object' && !Array.isArray(stored)) values = stored as Record<string, unknown>
  } catch {
    values = {}
  }
  values[String(clusterID)] = mode
  window.localStorage.setItem(storageProviderModeStorageKey, JSON.stringify(values))
}

function providerMatchesGroup(provider: StorageProviderDefinition, group: MonitoringPanelGroup) {
  const source = flattenStrings(group).join(' ').toLowerCase()
  return provider.detectionMarkers.some((marker) => source.includes(marker.toLowerCase()))
}

function flattenStrings(value: unknown): string[] {
  if (typeof value === 'string') return [value]
  if (Array.isArray(value)) return value.flatMap((item) => flattenStrings(item))
  if (!value || typeof value !== 'object') return []
  return Object.values(value).flatMap((item) => flattenStrings(item))
}

function isStorageProviderKey(value: unknown): value is StorageProviderKey {
  return storageProviders.some((provider) => provider.key === value)
}

function isStorageProviderMode(value: unknown): value is StorageProviderMode {
  return value === 'auto' || isStorageProviderKey(value)
}
