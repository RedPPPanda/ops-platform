import type { MonitoringRangePoint, MonitoringInstantSample } from '../../api/monitoring'
import type { MonitoringTemplateBlock } from '../../api/metricTemplates'

export interface StorageTrendDefinition {
  key: string
  title: string
  unit: string
  query: string
  variableKey?: string
  series_label?: string
  extra_queries?: StorageTrendExtraQuery[]
  cache_enabled?: boolean
  cache_mode?: 'prefer_cache' | 'cache_first'
  cache_ttl_seconds?: number
  stale_ttl_seconds?: number
}

export interface StorageTrendExtraQuery {
  key: string
  label: string
  query: string
  unit?: string
  variableKey?: string
}

export interface StorageTrendSeries {
  name: string
  points: MonitoringRangePoint[]
}

export interface StorageTrendCard extends StorageTrendDefinition {
  points: MonitoringRangePoint[]
  series?: StorageTrendSeries[]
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
