import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useStorageMonitoringPage } from '../src/modules/storageMonitoring/useStorageMonitoringPage'

const mocks = vi.hoisted(() => ({
  getClusters: vi.fn(),
  getMonitoringPanelGroups: vi.fn(),
  getStorageQuotaSnapshots: vi.fn(),
  queryMonitoringInstant: vi.fn(),
  queryMonitoringRange: vi.fn(),
  getGPFSIOAttribution: vi.fn(),
  messageError: vi.fn(),
}))

vi.mock('../src/api/assets', () => ({ getClusters: mocks.getClusters }))
vi.mock('../src/api/metricTemplates', async () => {
  const actual = await vi.importActual<typeof import('../src/api/metricTemplates')>('../src/api/metricTemplates')
  return { ...actual, getMonitoringPanelGroups: mocks.getMonitoringPanelGroups }
})
vi.mock('../src/api/monitoring', async () => {
  const actual = await vi.importActual<typeof import('../src/api/monitoring')>('../src/api/monitoring')
  return {
    ...actual,
    getGPFSIOAttribution: mocks.getGPFSIOAttribution,
    getStorageQuotaSnapshots: mocks.getStorageQuotaSnapshots,
    queryMonitoringInstant: mocks.queryMonitoringInstant,
    queryMonitoringRange: mocks.queryMonitoringRange,
  }
})
vi.mock('element-plus', () => ({ ElMessage: { error: mocks.messageError } }))

const cluster = { id: 1, code: 'cluster-1', name: 'Cluster 1' }

describe('useStorageMonitoringPage GPFS schema/runtime separation', () => {
  beforeEach(() => {
    window.localStorage.clear()
    vi.clearAllMocks()
    mocks.getStorageQuotaSnapshots.mockResolvedValue({ items: [] })
    mocks.queryMonitoringInstant.mockResolvedValue({ status: 'ok', samples: [] })
    mocks.queryMonitoringRange.mockResolvedValue({ status: 'ok', message: '', series: [{ points: [] }] })
  })

  it('creates the complete GPFS schema before the template request resolves', async () => {
    let resolveTemplate: ((value: { groups: [] }) => void) | undefined
    mocks.getMonitoringPanelGroups.mockReturnValueOnce(new Promise((resolve) => {
      resolveTemplate = resolve
    }))

    const page = useStorageMonitoringPage()
    page.selectedClusterID.value = cluster.id
    page.handleProviderModeChange('gpfs')

    expect(page.resolvedProvider.value).toBe('gpfs')
    expect(page.activeGroup.value?.blocks).toHaveLength(13)
    expect(page.activeTableBlocks.value).toHaveLength(3)
    expect(page.templateLoading.value).toBe(true)
    expect(page.storagePanelSource.value).toBe('schema')

    resolveTemplate?.({ groups: [] })
    await flushPromises()
  })

  it('keeps the complete schema and reports a template load error', async () => {
    mocks.getMonitoringPanelGroups.mockRejectedValueOnce(new Error('template unavailable'))

    const page = useStorageMonitoringPage()
    page.selectedClusterID.value = cluster.id
    page.handleProviderModeChange('gpfs')
    await flushPromises()

    expect(page.activeGroup.value?.blocks).toHaveLength(13)
    expect(page.activeTableBlocks.value).toHaveLength(3)
    expect(page.templateLoadError.value).toBe(true)
    expect(page.storagePanelSource.value).toBe('schema')
    expect(page.storageStatus.value.text).toBe('配置加载失败')
    expect(mocks.messageError).toHaveBeenCalledWith('加载存储监控配置失败')
    expect(mocks.queryMonitoringRange).not.toHaveBeenCalled()
    expect(mocks.queryMonitoringInstant).not.toHaveBeenCalled()
  })

  it('keeps all blocks in no-data state when the template is empty', async () => {
    mocks.getMonitoringPanelGroups.mockResolvedValueOnce({ groups: [] })

    const page = useStorageMonitoringPage()
    page.selectedClusterID.value = cluster.id
    page.handleProviderModeChange('gpfs')
    await flushPromises()

    expect(page.activeGroup.value?.blocks).toHaveLength(13)
    expect(page.templateLoaded.value).toBe(true)
    expect(page.templateLoadError.value).toBe(false)
    expect(page.trendCards.value).toHaveLength(10)
    expect(page.trendCards.value.every((card) => card.status === 'no_data')).toBe(true)
    expect(page.storageStatus.value.text).toBe('未接入')
    expect(mocks.queryMonitoringRange).not.toHaveBeenCalled()
    expect(mocks.queryMonitoringInstant).not.toHaveBeenCalled()
  })

  it('merges runtime bindings while preserving the fixed GPFS blocks', async () => {
    mocks.getMonitoringPanelGroups.mockResolvedValueOnce({
      groups: [{
        type: 'storage_panel',
        title: 'GPFS 运行时模板',
        description: '运行时描述',
        blocks: [
          { key: 'gpfs_read_bps', title: '读吞吐', type: 'line_chart', variable_key: 'gpfs.cluster.read_bps' },
          {
            key: 'gpfs_storage_pools',
            title: 'Storage Pool',
            type: 'table',
            queries: { info: { variable_key: 'gpfs.table.storage_pool.info' } },
          },
        ],
      }],
    })
    mocks.queryMonitoringRange.mockResolvedValueOnce({
      status: 'ok',
      message: '',
      series: [{ points: [{ timestamp: '2026-09-23T00:00:00Z', value: 1 }] }],
    })

    const page = useStorageMonitoringPage()
    page.selectedClusterID.value = cluster.id
    page.handleProviderModeChange('gpfs')
    await flushPromises()

    const readBlock = page.activeGroup.value?.blocks.find((block) => block.key === 'gpfs_read_bps')
    expect(page.activeGroup.value?.blocks).toHaveLength(13)
    expect(readBlock?.variable_key).toBe('gpfs.cluster.read_bps')
    expect(page.activeTableBlocks.value.map((block) => block.key)).toEqual([
      'gpfs_storage_pools',
      'gpfs_quota_usage',
      'gpfs_pdisk_status',
    ])
    expect(mocks.queryMonitoringRange).toHaveBeenCalledWith(expect.objectContaining({ variable_key: 'gpfs.cluster.read_bps' }))
    expect(mocks.queryMonitoringInstant).toHaveBeenCalledWith(expect.objectContaining({ variable_key: 'gpfs.table.storage_pool.info' }))
    expect(page.dataAvailable.value).toBe(true)
  })

  it('keeps Auto without a provider as the only generic empty state', async () => {
    mocks.getClusters.mockResolvedValueOnce({ items: [cluster] })
    mocks.getMonitoringPanelGroups.mockResolvedValueOnce({ groups: [] })

    const page = useStorageMonitoringPage()
    await page.loadClusters()

    expect(page.providerMode.value).toBe('auto')
    expect(page.resolvedProvider.value).toBeUndefined()
    expect(page.activeGroup.value).toBeUndefined()
    expect(page.storagePanelSource.value).toBe('none')
  })

  it('does not request GPFS data in the Lustre empty-state path', () => {
    const page = useStorageMonitoringPage()
    page.selectedClusterID.value = cluster.id
    page.handleProviderModeChange('lustre')

    expect(page.resolvedProvider.value).toBe('lustre')
    expect(page.activeGroup.value).toBeUndefined()
    expect(mocks.getMonitoringPanelGroups).not.toHaveBeenCalled()
  })
})
