import type { MonitoringRangePoint, MonitoringInstantSample } from '../../api/monitoring'
import type { MonitoringTemplateBlock } from '../../api/metricTemplates'

export interface StorageTrendDefinition {
  key: string
  title: string
  unit: string
  query: string
  cache_enabled?: boolean
  cache_mode?: 'prefer_cache' | 'cache_first'
  cache_ttl_seconds?: number
  stale_ttl_seconds?: number
}

export interface StorageTrendCard extends StorageTrendDefinition {
  points: MonitoringRangePoint[]
  status: string
  message: string
}

export interface StorageTrendGroup {
  type: string
  title: string
  description: string
  blocks: MonitoringTemplateBlock[]
}

export type StorageTableBlockRow = Record<string, string | number | undefined>

export type StorageTableBlockSampleGroups = Record<string, MonitoringInstantSample[]>

export interface StorageTableBlockSort {
  prop: string
  order: 'ascending' | 'descending' | null
}
