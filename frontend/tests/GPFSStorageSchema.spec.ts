import { describe, expect, it } from 'vitest'
import type { MonitoringPanelGroup } from '../src/api/metricTemplates'
import { createGPFSProviderUISchema, mergeGPFSProviderRuntime } from '../src/modules/storageMonitoring/gpfsSchema'

describe('GPFS Provider UI schema', () => {
  it('keeps the mature GPFS block structure without runtime bindings', () => {
    const group = createGPFSProviderUISchema()
    const blocks = group.blocks

    expect(blocks.filter((block) => block.display_type === 'line_chart')).toHaveLength(10)
    expect(blocks.map((block) => block.key)).toEqual([
      'gpfs_read_bps',
      'gpfs_write_bps',
      'gpfs_overall_bps',
      'gpfs_read_iops',
      'gpfs_write_iops',
      'gpfs_overall_iops',
      'gpfs_pool_data_usage',
      'gpfs_pool_metadata_usage',
      'gpfs_pool_data_free',
      'gpfs_pool_metadata_free',
      'gpfs_storage_pools',
      'gpfs_quota_usage',
      'gpfs_pdisk_status',
    ])
    expect(blocks.filter((block) => block.display_type === 'table')).toHaveLength(3)
    expect(blocks.every((block) => !block.query && !block.variable_key && !block.data_source && !block.queries)).toBe(true)
    expect(blocks.find((block) => block.key === 'gpfs_quota_usage')?.columns?.some((column) => column.key === 'fileset')).toBe(true)
    expect(blocks.find((block) => block.key === 'gpfs_pdisk_status')?.columns?.some((column) => column.key === 'recovery_group')).toBe(true)
    expect(blocks.find((block) => block.key === 'gpfs_read_bps')?.series_label).toBe('服务端总量')
  })

  it('injects runtime bindings without removing fixed GPFS blocks', () => {
    const runtimeGroup: MonitoringPanelGroup = {
      type: 'storage_panel',
      title: '运行时存储监控',
      description: '运行时模板描述',
      blocks: [
        {
          key: 'gpfs_read_bps',
          title: '运行时读吞吐',
          type: 'line_chart',
          variable_key: 'gpfs.cluster.read_bps',
        },
        {
          key: 'runtime_only_block',
          title: '运行时扩展区域',
          type: 'table',
          queries: { info: { variable_key: 'gpfs.runtime.info' } },
        },
      ],
    }

    const group = mergeGPFSProviderRuntime([runtimeGroup])

    expect(group.title).toBe('运行时存储监控')
    expect(group.blocks.map((block) => block.key)).toEqual(expect.arrayContaining([
      'gpfs_read_bps',
      'gpfs_storage_pools',
      'gpfs_quota_usage',
      'gpfs_pdisk_status',
      'runtime_only_block',
    ]))
    expect(group.blocks.find((block) => block.key === 'gpfs_read_bps')?.variable_key).toBe('gpfs.cluster.read_bps')
  })
})
