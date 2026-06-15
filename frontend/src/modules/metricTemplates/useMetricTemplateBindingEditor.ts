import { reactive, ref, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import {
  createMetricTemplateBinding,
  updateMetricTemplateBinding,
  type MetricTemplateBindingItem,
  type MetricTemplateBindingPayload,
  type MetricTemplateItem,
} from '../../api/metricTemplates'

interface UseMetricTemplateBindingEditorOptions {
  loadData: () => void | Promise<void>
  saving: Ref<boolean>
  templates: Ref<MetricTemplateItem[]>
}

export function useMetricTemplateBindingEditor(options: UseMetricTemplateBindingEditorOptions) {
  const bindingDialogVisible = ref(false)
  const editingBinding = ref<MetricTemplateBindingItem | null>(null)
  const selectorText = ref('{}')
  const bindingForm = reactive<MetricTemplateBindingPayload>({
    template_key: '',
    target_type: 'global',
    cluster_code: undefined,
    node_hostname: undefined,
    role: '',
    selector: {},
    priority: 100,
    enabled: true,
  })

  function openBindingCreate() {
    editingBinding.value = null
    Object.assign(bindingForm, {
      template_key: options.templates.value[0]?.definition_key || '',
      target_type: 'global',
      cluster_code: undefined,
      node_hostname: undefined,
      role: '',
      selector: {},
      priority: 100,
      enabled: true,
    })
    selectorText.value = '{}'
    bindingDialogVisible.value = true
  }

  function openBindingEdit(item: MetricTemplateBindingItem) {
    editingBinding.value = item
    Object.assign(bindingForm, {
      template_key: item.template?.definition_key || item.template_key || '',
      target_type: item.target_type,
      cluster_code: item.cluster?.code || item.cluster_code,
      node_hostname: item.node?.hostname || item.node_hostname,
      role: item.role,
      selector: item.selector || {},
      priority: item.priority,
      enabled: item.enabled,
    })
    selectorText.value = JSON.stringify(item.selector || {}, null, 2)
    bindingDialogVisible.value = true
  }

  async function saveBinding() {
    let selector: Record<string, unknown> = {}
    if (bindingForm.target_type === 'label') {
      try {
        selector = JSON.parse(selectorText.value || '{}')
      } catch (error) {
        ElMessage.error('选择器必须是合法 JSON')
        return
      }
    }
    const payload = normalizedBindingPayload({ ...bindingForm, selector })
    options.saving.value = true
    try {
      if (editingBinding.value) await updateMetricTemplateBinding(editingBinding.value.id, payload)
      else await createMetricTemplateBinding(payload)
      ElMessage.success('绑定已保存')
      bindingDialogVisible.value = false
      await options.loadData()
    } catch (error) {
      ElMessage.error('保存绑定失败')
    } finally {
      options.saving.value = false
    }
  }

  function normalizedBindingPayload(payload: MetricTemplateBindingPayload) {
    if (payload.target_type !== 'cluster' && payload.target_type !== 'label') payload.cluster_code = undefined
    if (payload.target_type !== 'node') payload.node_hostname = undefined
    if (payload.target_type !== 'role') payload.role = ''
    return payload
  }

  return {
    bindingDialogVisible,
    bindingForm,
    editingBinding,
    openBindingCreate,
    openBindingEdit,
    saveBinding,
    selectorText,
  }
}
