import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import ElementPlus from 'element-plus'

const mocks = vi.hoisted(() => ({
  getDataSources: vi.fn(),
  getMonitorDefinitions: vi.fn(),
  getMonitorFieldCatalog: vi.fn(),
  getMonitorSourceCatalog: vi.fn(),
  createMonitorDefinition: vi.fn(),
  updateMonitorDefinition: vi.fn(),
  previewMonitorDefinition: vi.fn(),
  validateMonitorDefinition: vi.fn(),
  compareMonitorDefinitionCurrentJobs: vi.fn(),
  publishMonitorDefinition: vi.fn(),
  getMonitorDefinitionDependencies: vi.fn(),
  getMonitorDefinitionRuns: vi.fn(),
  getMonitorDefinitionVersions: vi.fn(),
  getMonitorDefinitionDualReadSummary: vi.fn(),
  rollbackMonitorDefinitionVersion: vi.fn(),
  previewMonitorDefinitionRuntimeRows: vi.fn(),
  materializeMonitorDefinition: vi.fn(),
  getMonitorDefinitionCurrentRows: vi.fn(),
  exportPublishedMonitorDefinitions: vi.fn(),
  previewMonitorDefinitionImport: vi.fn(),
  importMonitorDefinitionsAsDrafts: vi.fn(),
  messageSuccess: vi.fn(),
  messageError: vi.fn(),
  messageWarning: vi.fn(),
  confirm: vi.fn(),
  routerPush: vi.fn(),
}))

vi.mock('vue-router', () => ({ useRouter: () => ({ push: mocks.routerPush }) }))
vi.mock('../src/api/datasources', () => ({ getDataSources: mocks.getDataSources }))
vi.mock('../src/api/monitorDefinitions', () => ({
  getMonitorDefinitions: mocks.getMonitorDefinitions,
  getMonitorFieldCatalog: mocks.getMonitorFieldCatalog,
  getMonitorSourceCatalog: mocks.getMonitorSourceCatalog,
  createMonitorDefinition: mocks.createMonitorDefinition,
  updateMonitorDefinition: mocks.updateMonitorDefinition,
  previewMonitorDefinition: mocks.previewMonitorDefinition,
  validateMonitorDefinition: mocks.validateMonitorDefinition,
  compareMonitorDefinitionCurrentJobs: mocks.compareMonitorDefinitionCurrentJobs,
  publishMonitorDefinition: mocks.publishMonitorDefinition,
  getMonitorDefinitionDependencies: mocks.getMonitorDefinitionDependencies,
  getMonitorDefinitionRuns: mocks.getMonitorDefinitionRuns,
  getMonitorDefinitionVersions: mocks.getMonitorDefinitionVersions,
  getMonitorDefinitionDualReadSummary: mocks.getMonitorDefinitionDualReadSummary,
  rollbackMonitorDefinitionVersion: mocks.rollbackMonitorDefinitionVersion,
  previewMonitorDefinitionRuntimeRows: mocks.previewMonitorDefinitionRuntimeRows,
  materializeMonitorDefinition: mocks.materializeMonitorDefinition,
  getMonitorDefinitionCurrentRows: mocks.getMonitorDefinitionCurrentRows,
  exportPublishedMonitorDefinitions: mocks.exportPublishedMonitorDefinitions,
  previewMonitorDefinitionImport: mocks.previewMonitorDefinitionImport,
  importMonitorDefinitionsAsDrafts: mocks.importMonitorDefinitionsAsDrafts,
}))
vi.mock('element-plus', async (importOriginal) => {
  const actual = await importOriginal<typeof import('element-plus')>()
  return {
    ...actual,
    ElMessage: {
      success: mocks.messageSuccess,
      error: mocks.messageError,
      warning: mocks.messageWarning,
    },
    ElMessageBox: { ...actual.ElMessageBox, confirm: mocks.confirm },
  }
})

import MonitorDefinitions from '../src/views/MonitorDefinitions.vue'

const definition = {
  id: 7,
  key: 'job.scheduler_info',
  name: '作业调度信息',
  description: '',
  data_source_id: 1,
  source_mode: 'promql' as const,
  metric_name: '',
  query: 'scheduler_info',
  selector: {},
  sample_interval_seconds: 60,
  stale_after_seconds: 180,
  retention_seconds: 604800,
  max_series: 5000,
  max_retention_samples: 5000000,
  sensitive_fields_confirmed: false,
  storage_policy: 'current' as const,
  identity_strategy: 'direct' as const,
  published_version_id: 102,
  status: 'published',
  enabled: true,
  field_mappings: [
    { field_key: 'job.id', display_name: '作业 ID', source_kind: 'label' as const, source_key: 'job_id', value_type: 'string', unit: '', role: 'identity', required: true, unique_key_part: true, missing_policy: 'reject', default_value: '', ignored_values: [], ignore_when: [], conflict_policy: 'reject', priority: 10 },
    { field_key: 'job.state', display_name: '状态', source_kind: 'label' as const, source_key: 'state', value_type: 'string', unit: '', role: 'attribute', required: false, unique_key_part: false, missing_policy: 'skip_field', default_value: '', ignored_values: [], ignore_when: [], conflict_policy: 'replace', priority: 20 },
  ],
  consumer_bindings: [{ consumer_key: 'job_monitoring.current', title: '作业当前监控', enabled: true, priority: 100 }],
  created_at: '2026-08-30T00:00:00Z',
  updated_at: '2026-08-30T00:00:00Z',
}

function buttonByText(root: VueWrapper | DOMWrapper<Element>, text: string) {
  const button = root.findAll('button').find((item) => item.text().trim() === text)
  if (!button) throw new Error(`button not found: ${text}`)
  return button
}

async function mountPage() {
  const wrapper = mount(MonitorDefinitions, {
    attachTo: document.body,
    global: { plugins: [ElementPlus] },
  })
  await flushPromises()
  return wrapper
}

describe('MonitorDefinitions', () => {
  beforeEach(() => {
    mocks.getDataSources.mockResolvedValue({ items: [{ id: 1, key: 'prometheus-main', name: 'Prometheus Main' }], total: 1 })
    mocks.getMonitorFieldCatalog.mockResolvedValue({ items: [{ field_key: 'job.id', display_name: '作业 ID', value_type: 'string', unit: '', role: 'identity', definition_keys: [], platform_variable_key: 'job.id', mapping_count: 1, available_for_mapping: true, inconsistent: false }], total: 1 })
    mocks.getMonitorDefinitions.mockResolvedValue({ items: [definition], total: 1 })
    mocks.previewMonitorDefinition.mockResolvedValue({ query: 'metric{site="hanhai22"}', sample_count: 1, samples: [{ labels: { site: 'hanhai22' }, value: 1, mapped: { 'cluster.code': 'hanhai22' }, rejected: false, conversion_errors: 0, defaulted_fields: 0, ignored_fields: 0 }] })
    mocks.validateMonitorDefinition.mockResolvedValue({ valid: false, issues: ['唯一键字段缺失'], query: 'scheduler_info', sample_count: 1, estimated_daily_samples: 1440 })
    mocks.publishMonitorDefinition.mockResolvedValue({ status: 'published', diagnostics: { valid: true }, runtime_effect: 'published_snapshot_switched' })
    mocks.getMonitorDefinitionDependencies.mockResolvedValue({
      items: [],
      draft_items: [{ direction: 'downstream', target_type: 'consumer', target_key: 'job_monitoring.current', title: '作业当前监控', metadata: {} }],
      active_items: [{ direction: 'downstream', target_type: 'consumer', target_key: 'job_monitoring.current', title: '作业当前监控', metadata: {} }],
      active_version: { id: 102, monitor_definition_id: 7, version: 2, snapshot: {}, status: 'published', created_by: 'admin', created_at: '2026-08-30T00:00:00Z' },
      total: 1,
    })
    mocks.getMonitorDefinitionRuns.mockResolvedValue({ items: [], total: 0 })
    mocks.getMonitorDefinitionDualReadSummary.mockResolvedValue({ total_runs: 2, successful_runs: 2, abnormal_runs: 0, matched: 10, mismatched: 0, missing_in_platform: 0 })
    mocks.getMonitorDefinitionVersions.mockResolvedValue({ items: [
      { id: 102, monitor_definition_id: 7, version: 2, snapshot: {}, status: 'published', created_by: 'admin', created_at: '2026-08-30T00:00:00Z' },
      { id: 101, monitor_definition_id: 7, version: 1, snapshot: {}, status: 'history', created_by: 'admin', created_at: '2026-08-29T00:00:00Z' },
    ], total: 2, published_version_id: 102 })
    mocks.confirm.mockResolvedValue('confirm')
    mocks.rollbackMonitorDefinitionVersion.mockResolvedValue({ status: 'draft', restored_version: 1, runtime_effect: 'published_runtime_unchanged' })
  })

  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('opens a new definition, switches source mode, and previews the current form', async () => {
    const wrapper = await mountPage()
    expect(wrapper.text()).toContain('指标与字段')
    expect(wrapper.text()).toContain('字段目录')
    expect(wrapper.text()).toContain('采集来源')
    await buttonByText(wrapper, '新增指标').trigger('click')
    await flushPromises()

    const body = new DOMWrapper(document.body)
    const promqlRadio = body.find('input[value="promql"]')
    expect(promqlRadio.exists()).toBe(true)
    await promqlRadio.setValue(true)
    await flushPromises()
    expect(body.find('textarea[placeholder="填写完整 PromQL"]').exists()).toBe(true)

    const vm = wrapper.vm as unknown as { form: { name: string; key: string; data_source_id: number; query: string }; selectorRows: Array<{ key: string; value: string }> }
    vm.form.name = '测试指标'
    vm.form.key = 'custom.test_metric'
    vm.form.data_source_id = 1
    vm.form.query = 'metric{site="$cluster"}'
    vm.selectorRows.push({ key: 'site', value: 'hanhai22' })
    await buttonByText(body, '执行预览').trigger('click')
    await flushPromises()

    expect(mocks.previewMonitorDefinition).toHaveBeenCalledOnce()
    expect(mocks.previewMonitorDefinition.mock.calls[0][0]).toMatchObject({ source_mode: 'promql', selector: { site: 'hanhai22' } })
    expect(document.body.textContent).toContain('1 条样本')
    expect(document.body.textContent).toContain('cluster.code')
    await buttonByText(body, '下一步').trigger('click')
    await flushPromises()
    expect(document.body.textContent).toContain('将任意标签或样本值映射为稳定的平台字段')
    wrapper.unmount()
  })

  it('publishes the selected draft and reloads the list', async () => {
    const wrapper = await mountPage()
    await buttonByText(wrapper, '发布').trigger('click')
    await flushPromises()

    expect(mocks.publishMonitorDefinition).toHaveBeenCalledWith(7)
    expect(mocks.getMonitorDefinitions).toHaveBeenCalledTimes(2)
    expect(mocks.messageSuccess).toHaveBeenCalledWith('已发布并原子切换到新运行版本')
    wrapper.unmount()
  })

  it('shows mapping validation failures without publishing', async () => {
    const wrapper = await mountPage()
    const vm = wrapper.vm as unknown as { handleRowAction: (command: string, item: typeof definition) => void }
    vm.handleRowAction('validate', definition)
    await flushPromises()

    expect(mocks.validateMonitorDefinition).toHaveBeenCalledWith(7)
    expect(mocks.messageError).toHaveBeenCalledWith('唯一键字段缺失')
    expect(mocks.publishMonitorDefinition).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('shows the active and draft consumer impact before changes are published', async () => {
    const wrapper = await mountPage()
    const vm = wrapper.vm as unknown as { handleRowAction: (command: string, item: typeof definition) => void }
    vm.handleRowAction('dependencies', definition)
    await flushPromises()

    expect(mocks.getMonitorDefinitionDependencies).toHaveBeenCalledWith(7)
    expect(document.body.textContent).toContain('当前运行关系（v2）')
    expect(document.body.textContent).toContain('编辑草稿关系')
    expect(document.body.textContent).toContain('job_monitoring.current')
    wrapper.unmount()
  })

  it('confirms that restoring history creates a draft without switching runtime', async () => {
    const wrapper = await mountPage()
    const vm = wrapper.vm as unknown as { handleRowAction: (command: string, item: typeof definition) => void }
    vm.handleRowAction('runs', definition)
    await flushPromises()

    const body = new DOMWrapper(document.body)
    const restoreButtons = body.findAll('button').filter((item) => item.text().trim() === '恢复为草稿' && !(item.element as HTMLButtonElement).disabled)
    expect(restoreButtons).toHaveLength(1)
    await restoreButtons[0].trigger('click')
    await flushPromises()

    expect(mocks.confirm).toHaveBeenCalledWith(expect.stringContaining('当前运行版本不会变化'), '恢复历史版本', expect.any(Object))
    expect(mocks.rollbackMonitorDefinitionVersion).toHaveBeenCalledWith(7, 1)
    expect(mocks.messageSuccess).toHaveBeenCalledWith('已将 v1 恢复为草稿，当前运行版本未变化')
    wrapper.unmount()
  })
})
