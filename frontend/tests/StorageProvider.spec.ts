import { beforeEach, describe, expect, it } from 'vitest'
import type { MonitoringPanelGroup } from '../src/api/metricTemplates'
import {
  detectStorageProviderKeys,
  readStoredProviderModeForCluster,
  readStoredResolvedProviderForCluster,
  storeProviderForCluster,
  storeProviderModeForCluster,
} from '../src/modules/storageMonitoring/providers'

function storageGroup(blocks: MonitoringPanelGroup['blocks']): MonitoringPanelGroup {
  return {
    type: 'storage_panel',
    title: '存储和文件系统监控',
    description: '',
    blocks,
  }
}

describe('Storage Provider detection', () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  it('detects providers from storage panel data instead of cluster names', () => {
    expect(detectStorageProviderKeys([storageGroup([{ key: 'gpfs_read_bps', title: '', type: 'line_chart', variable_key: 'gpfs.cluster.read_bps' }])])).toEqual(['gpfs'])
    expect(detectStorageProviderKeys([storageGroup([{ key: 'lustre_read_bps', title: '', type: 'line_chart', query: 'lustre_read_bytes_total' }])])).toEqual(['lustre'])
    expect(detectStorageProviderKeys([storageGroup([{ key: 'custom_storage_metric', title: '', type: 'line_chart' }])])).toEqual([])
  })

  it('keeps the last provider selection by cluster', () => {
    storeProviderForCluster(22, 'lustre')
    storeProviderForCluster(25, 'gpfs')

    expect(readStoredResolvedProviderForCluster(22)).toBe('lustre')
    expect(readStoredResolvedProviderForCluster(25)).toBe('gpfs')
    expect(readStoredResolvedProviderForCluster(99)).toBeUndefined()
  })

  it('stores Auto/manual mode independently from the resolved provider', () => {
    storeProviderModeForCluster(22, 'auto')
    storeProviderForCluster(22, 'gpfs')

    expect(readStoredProviderModeForCluster(22)).toBe('auto')
    expect(readStoredResolvedProviderForCluster(22)).toBe('gpfs')
  })
})
