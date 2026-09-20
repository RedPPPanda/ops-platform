import { describe, expect, it } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import GenericConfigEditor from '../src/extensions/GenericConfigEditor.vue'

const extension = {
  key: 'test-extension', name: 'Test Extension', version: '1.0.0', provider: 'test', enabled: true,
  cluster: '', current_mode: 'legacy', shadow_enabled: false, notification_failure_count: 0,
  config: { current: {}, default: {}, schema: { version: 'v1', fields: [] } },
  runtime: { enabled: true, cluster: '', status: 'success', last_duration_ms: 0, last_message: '', last_error: '', run_count: 0, fail_count: 0, active_state_count: 0, firing_state_count: 0, partial_data_count: 0, query_failure_count: 0 },
} as any

describe('GenericConfigEditor', () => {
  it('renders labels and metadata from the extension schema', async () => {
    const wrapper = mount(GenericConfigEditor, {
      props: {
        extension,
        canEdit: true,
        current: { enabled: true, quota_scope: 'filesystem', fileset: '', check_interval_seconds: 1200 },
        defaults: { enabled: true, quota_scope: '', fileset: '', check_interval_seconds: 600 },
        schema: {
          version: 'v1',
          description: 'Schema supplied by the extension',
          fields: [
            { key: 'enabled', label: 'Custom enabled label', type: 'boolean', default: true, description: 'Custom help text', order: 10 },
            { key: 'quota_scope', label: 'Scope', type: 'enum', default: '', options: [{ value: '', label: 'All' }, { value: 'filesystem', label: 'Filesystem' }], order: 20 },
            { key: 'fileset', label: 'Fileset', type: 'string', default: '', visible_when: { key: 'quota_scope', operator: '!=', value: 'filesystem' }, order: 30 },
            { key: 'check_interval_seconds', label: 'Interval', type: 'duration', default: 600, order: 40 },
          ],
        },
      },
      global: { plugins: [ElementPlus] },
    })
    await flushPromises()

    expect(wrapper.text()).toContain('Custom enabled label')
    expect(wrapper.text()).toContain('Custom help text')
    expect(wrapper.text()).toContain('Runtime key: check_interval_seconds')
    expect(wrapper.text()).toContain('00:20:00')
    expect(wrapper.find('.field-group .el-form-item[style*="display: none"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('emits schema keys without changing runtime duration units', async () => {
    const wrapper = mount(GenericConfigEditor, {
      props: {
        extension,
        canEdit: true,
        current: { interval_seconds: 1200 },
        defaults: { interval_seconds: 600 },
        schema: { version: 'v1', fields: [{ key: 'interval_seconds', label: 'Interval', type: 'duration', default: 600, order: 1 }] },
      },
      global: { plugins: [ElementPlus] },
    })
    await flushPromises()
    const saveButton = wrapper.findAll('button').find((button) => button.text().includes('保存配置'))
    expect(saveButton).toBeTruthy()
    await saveButton!.trigger('click')
    expect(wrapper.emitted('save')?.[0]?.[0]).toEqual({ interval_seconds: 1200 })
    wrapper.unmount()
  })
})
