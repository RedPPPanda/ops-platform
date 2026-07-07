import type { Ref } from 'vue'
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { ClusterItem, NodeItem } from '../../api/assets'
import type { DataSourceItem } from '../../api/datasources'
import {
  getPlatformVariableMetadata,
  type PlatformVariableDerivedRule,
  type PlatformVariableItem,
  type PlatformVariableValueOption,
} from '../../api/platformVariables'
import {
  createAlertRule,
  deleteAlertRule,
  updateAlertRule,
  type AlertRuleItem,
  type AlertRulePayload,
} from '../../api/alertRules'

interface AlertRuleEditorOptions {
  clusters: Ref<ClusterItem[]>
  dataSources: Ref<DataSourceItem[]>
  loadData: () => Promise<void>
  nodes: Ref<NodeItem[]>
  variables: Ref<PlatformVariableItem[]>
}

export function useAlertRuleEditor(options: AlertRuleEditorOptions) {
  const saving = ref(false)
  const metadataLoading = ref(false)
  const dialogVisible = ref(false)
  const editing = ref<AlertRuleItem | null>(null)
  const variableValueOptions = ref<PlatformVariableValueOption[]>([])
  const derivedRules = ref<PlatformVariableDerivedRule[]>([])
  const selectorText = ref('{}')
  const groupByText = ref('{}')

  const form = reactive<AlertRulePayload>({
    name: '',
    key: '',
    rule_type: 'variable',
    data_source_key: undefined,
    variable_key: undefined,
    scope_type: 'cluster',
    cluster_code: undefined,
    node_hostname: undefined,
    selector: {},
    query: '',
    operator: '>',
    threshold: 0,
    value_string: '',
    for_seconds: 0,
    group_by: {},
    severity: 'warning',
    unit: '',
    limit: 10,
    priority: 100,
    enabled: true,
    description: '',
  })

  const selectedVariable = computed(() => options.variables.value.find((item) => item.key === form.variable_key))
  const selectedVariableValueType = computed(() => selectedVariable.value?.value_type || 'number')

  function openCreate() {
    editing.value = null
    Object.assign(form, {
      name: '',
      key: '',
      rule_type: 'variable',
      data_source_key: options.dataSources.value[0]?.definition_key,
      variable_key: options.variables.value[0]?.key,
      scope_type: 'cluster',
      cluster_code: options.clusters.value[0]?.code,
      node_hostname: undefined,
      selector: {},
      query: '',
      operator: '==',
      threshold: 0,
      value_string: '',
      for_seconds: 0,
      group_by: {},
      severity: 'warning',
      unit: '',
      limit: 10,
      priority: 100,
      enabled: true,
      description: '',
    })
    selectorText.value = '{}'
    groupByText.value = '{}'
    dialogVisible.value = true
    loadVariableMetadata()
  }

  function openEdit(item: AlertRuleItem) {
    editing.value = item
    Object.assign(form, {
      name: item.name,
      key: item.key,
      rule_type: item.rule_type || 'promql',
      data_source_key: item.data_source?.definition_key || item.data_source_key,
      variable_key: item.variable?.key || item.variable_key,
      scope_type: item.scope_type,
      cluster_code: item.cluster?.code || item.cluster_code,
      node_hostname: item.node?.hostname || item.node_hostname,
      selector: item.selector || {},
      query: item.query,
      operator: item.operator || '>',
      threshold: item.threshold,
      value_string: item.value_string || '',
      for_seconds: item.for_seconds || 0,
      group_by: item.group_by || {},
      severity: item.severity || 'warning',
      unit: item.unit || '',
      limit: item.limit || 10,
      priority: item.priority || 100,
      enabled: item.enabled,
      description: item.description || '',
    })
    selectorText.value = JSON.stringify(item.selector || {}, null, 2)
    groupByText.value = JSON.stringify(item.group_by || {}, null, 2)
    dialogVisible.value = true
    loadVariableMetadata()
  }

  async function loadVariableMetadata() {
    variableValueOptions.value = []
    derivedRules.value = []
    if (form.rule_type !== 'variable' || !selectedVariable.value) return
    metadataLoading.value = true
    try {
      const res = await getPlatformVariableMetadata(selectedVariable.value.id)
      variableValueOptions.value = res.value_options || []
      derivedRules.value = res.derived_rules || []
    } catch {
      variableValueOptions.value = []
      derivedRules.value = []
    } finally {
      metadataLoading.value = false
    }
  }

  async function save() {
    let selector: Record<string, unknown> = {}
    try {
      selector = JSON.parse(selectorText.value || '{}')
    } catch {
      ElMessage.error('标签选择必须是合法 JSON')
      return
    }
    if (!selector || typeof selector !== 'object' || Array.isArray(selector)) {
      ElMessage.error('标签选择必须是 JSON 对象')
      return
    }
    let groupBy: Record<string, unknown> = {}
    try {
      groupBy = JSON.parse(groupByText.value || '{}')
    } catch {
      ElMessage.error('分组配置必须是合法 JSON')
      return
    }
    if (!groupBy || typeof groupBy !== 'object' || Array.isArray(groupBy)) {
      ElMessage.error('分组配置必须是 JSON 对象')
      return
    }

    const payload = { ...form, selector, group_by: groupBy }
    if (payload.scope_type !== 'cluster') payload.cluster_code = undefined
    if (payload.scope_type !== 'node') payload.node_hostname = undefined
    if (payload.scope_type !== 'label') payload.selector = {}
    if (payload.rule_type === 'promql') {
      payload.variable_key = undefined
      payload.value_string = ''
      payload.group_by = {}
    } else if (payload.rule_type === 'job_idle_window') {
      payload.data_source_key = undefined
      payload.variable_key = undefined
      payload.query = ''
      payload.value_string = ''
      payload.group_by = {}
    } else {
      payload.data_source_key = undefined
      payload.query = ''
      if (selectedVariableValueType.value === 'number') payload.value_string = ''
    }

    saving.value = true
    try {
      if (editing.value) {
        await updateAlertRule(editing.value.id, payload)
      } else {
        await createAlertRule(payload)
      }
      ElMessage.success('告警规则已保存')
      dialogVisible.value = false
      await options.loadData()
    } catch {
      ElMessage.error('保存告警规则失败')
    } finally {
      saving.value = false
    }
  }

  async function remove(item: AlertRuleItem) {
    try {
      await ElMessageBox.confirm(`确认删除告警规则 ${item.name}？`, '删除告警规则', { type: 'warning' })
      await deleteAlertRule(item.id)
      ElMessage.success('告警规则已删除')
      await options.loadData()
    } catch (error) {
      if (error !== 'cancel') ElMessage.error('删除告警规则失败')
    }
  }

  watch([() => form.variable_key, () => form.rule_type], () => {
    loadVariableMetadata()
  })

  return {
    derivedRules,
    dialogVisible,
    editing,
    form,
    groupByText,
    metadataLoading,
    openCreate,
    openEdit,
    remove,
    save,
    saving,
    selectedVariable,
    selectedVariableValueType,
    selectorText,
    variableValueOptions,
  }
}
