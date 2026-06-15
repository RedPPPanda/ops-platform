import type { Ref } from 'vue'
import { reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { AlertRuleItem } from '../../api/alertRules'
import {
  createAlertNotificationPolicy,
  deleteAlertNotificationPolicy,
  updateAlertNotificationPolicy,
  type AlertNotificationChannelItem,
  type AlertNotificationPolicyItem,
  type AlertNotificationPolicyPayload,
} from '../../api/alertNotifications'
import {
  csvList,
  errorMessage,
  parseJSONObject,
  prettyJSON,
  stringArrayFromValue,
} from './display'

export interface AlertNotificationOptionItem {
  label: string
  value: string
}

export interface AlertNotificationPolicyMatchForm {
  rule_key: string[]
  severity: string[]
  status: string[]
}

export interface AlertNotificationPolicyRouteDraft {
  channel_key: string
  on: string[]
  repeat_interval_seconds: number
  template: string
  contextText: string
}

interface AlertNotificationPolicyEditorOptions {
  alertRules: Ref<AlertRuleItem[]>
  channels: Ref<AlertNotificationChannelItem[]>
  loadAll: () => Promise<void>
}

export const alertNotificationSeverityOptions: AlertNotificationOptionItem[] = [
  { label: '普通', value: 'info' },
  { label: '警告', value: 'warning' },
  { label: '严重', value: 'critical' },
]

export const alertNotificationEventStatusOptions: AlertNotificationOptionItem[] = [
  { label: '触发中', value: 'firing' },
  { label: '已恢复', value: 'resolved' },
  { label: '已确认', value: 'acknowledged' },
]

export function useAlertNotificationPolicyEditor(options: AlertNotificationPolicyEditorOptions) {
  const savingPolicy = ref(false)
  const policyDialogVisible = ref(false)
  const editingPolicy = ref<AlertNotificationPolicyItem | null>(null)
  const policyClusterCodesText = ref('')
  const policyHostnamesText = ref('')

  const policyMatchForm = reactive<AlertNotificationPolicyMatchForm>({
    rule_key: [],
    severity: [],
    status: [],
  })

  const policyRoutes = ref<AlertNotificationPolicyRouteDraft[]>([])

  const policyForm = reactive<AlertNotificationPolicyPayload>({
    key: '',
    name: '',
    enabled: false,
    match: {},
    routes: { items: [] },
    priority: 100,
    repeat_interval_seconds: 1800,
    description: '',
  })

  function openCreatePolicy() {
    editingPolicy.value = null
    Object.assign(policyForm, { key: '', name: '', enabled: false, match: {}, routes: { items: [] }, priority: 100, repeat_interval_seconds: 1800, description: '' })
    resetPolicyEditor({ severity: ['critical'], status: ['firing', 'resolved'] }, { items: [defaultPolicyRoute()] })
    policyDialogVisible.value = true
  }

  function openEditPolicy(item: AlertNotificationPolicyItem) {
    editingPolicy.value = item
    Object.assign(policyForm, {
      key: item.definition_key || item.key,
      name: item.name,
      enabled: item.enabled,
      match: item.match || {},
      routes: item.routes || { items: [] },
      priority: item.priority || 100,
      repeat_interval_seconds: item.repeat_interval_seconds || 1800,
      description: item.description || '',
    })
    resetPolicyEditor(item.match || {}, item.routes || { items: [] })
    policyDialogVisible.value = true
  }

  async function savePolicy() {
    const match = buildPolicyMatch()
    let routes: Record<string, unknown>
    try {
      routes = buildPolicyRoutes()
    } catch (error) {
      ElMessage.error(`通知路由配置无效：${errorMessage(error)}`)
      return
    }
    const payload: AlertNotificationPolicyPayload = {
      ...policyForm,
      match,
      routes,
    }
    savingPolicy.value = true
    try {
      if (editingPolicy.value) {
        await updateAlertNotificationPolicy(editingPolicy.value.id, payload)
      } else {
        await createAlertNotificationPolicy(payload)
      }
      ElMessage.success('通知策略已保存')
      policyDialogVisible.value = false
      await options.loadAll()
    } finally {
      savingPolicy.value = false
    }
  }

  async function removePolicy(item: AlertNotificationPolicyItem) {
    await ElMessageBox.confirm(`确认删除通知策略 ${item.name}？`, '删除确认', { type: 'warning' })
    await deleteAlertNotificationPolicy(item.id)
    ElMessage.success('通知策略已删除')
    await options.loadAll()
  }

  function policyMatchSummary(value: Record<string, unknown>) {
    const match = value || {}
    const parts: string[] = []
    const rules = stringArrayFromValue(match.rule_key).map(ruleName).filter(Boolean)
    if (rules.length) parts.push(`规则 ${rules.join('、')}`)
    const severities = stringArrayFromValue(match.severity).map(severityText)
    if (severities.length) parts.push(`级别 ${severities.join('、')}`)
    const statuses = stringArrayFromValue(match.status).map(eventStatusText)
    if (statuses.length) parts.push(`状态 ${statuses.join('、')}`)
    const clusters = stringArrayFromValue(match.cluster_code)
    if (clusters.length) parts.push(`集群 ${clusters.join('、')}`)
    const hosts = stringArrayFromValue(match.hostname)
    if (hosts.length) parts.push(`对象 ${hosts.join('、')}`)
    return parts.join('；') || '全部告警'
  }

  function routeSummary(value: Record<string, unknown>) {
    const items = Array.isArray(value?.items) ? value.items : []
    if (!items.length) return '未配置路由'
    return items.map((item) => {
      const route = item as Record<string, unknown>
      const statuses = stringArrayFromValue(route.on).map(eventStatusText).join('、') || '触发中'
      return `${channelName(String(route.channel_key || ''))}（${statuses}）`
    }).join('；')
  }

  function resetPolicyEditor(match: Record<string, unknown>, routes: Record<string, unknown>) {
    policyMatchForm.rule_key = stringArrayFromValue(match.rule_key)
    policyMatchForm.severity = stringArrayFromValue(match.severity)
    policyMatchForm.status = stringArrayFromValue(match.status)
    policyClusterCodesText.value = stringArrayFromValue(match.cluster_code).join(', ')
    policyHostnamesText.value = stringArrayFromValue(match.hostname).join(', ')
    const items = Array.isArray(routes.items) ? routes.items : []
    policyRoutes.value = items.map((item) => {
      const route = item as Record<string, unknown>
      return {
        channel_key: String(route.channel_key || ''),
        on: stringArrayFromValue(route.on),
        repeat_interval_seconds: Number(route.repeat_interval_seconds || policyForm.repeat_interval_seconds || 1800),
        template: String(route.template || ''),
        contextText: prettyJSON(route.context || {}),
      }
    })
    if (!policyRoutes.value.length) {
      policyRoutes.value = [defaultPolicyRoute()]
    }
  }

  function defaultPolicyRoute(): AlertNotificationPolicyRouteDraft {
    return {
      channel_key: options.channels.value[0]?.key || '',
      on: ['firing', 'resolved'],
      repeat_interval_seconds: policyForm.repeat_interval_seconds || 1800,
      template: '',
      contextText: '{}',
    }
  }

  function addPolicyRoute() {
    policyRoutes.value.push(defaultPolicyRoute())
  }

  function removePolicyRoute(index: number) {
    policyRoutes.value.splice(index, 1)
  }

  function buildPolicyMatch() {
    const match: Record<string, unknown> = {}
    if (policyMatchForm.rule_key.length) match.rule_key = [...policyMatchForm.rule_key]
    if (policyMatchForm.severity.length) match.severity = [...policyMatchForm.severity]
    if (policyMatchForm.status.length) match.status = [...policyMatchForm.status]
    const clusters = csvList(policyClusterCodesText.value)
    if (clusters.length) match.cluster_code = clusters
    const hosts = csvList(policyHostnamesText.value)
    if (hosts.length) match.hostname = hosts
    return match
  }

  function buildPolicyRoutes() {
    const items = policyRoutes.value.map((route, index) => {
      if (!route.channel_key) {
        throw new Error(`第 ${index + 1} 条路由未选择通知通道`)
      }
      let context: Record<string, unknown> = {}
      if (route.contextText.trim()) {
        context = parseJSONObject(route.contextText)
      }
      const item: Record<string, unknown> = {
        channel_key: route.channel_key,
        on: route.on.length ? [...route.on] : ['firing'],
        repeat_interval_seconds: Number(route.repeat_interval_seconds || policyForm.repeat_interval_seconds || 1800),
      }
      if (route.template.trim()) item.template = route.template.trim()
      if (Object.keys(context).length) item.context = context
      return item
    })
    if (!items.length) {
      throw new Error('至少添加一条通知路由')
    }
    return { items }
  }

  function ruleLabel(rule: AlertRuleItem) {
    return `${rule.name || rule.key}（${rule.key}）`
  }

  function ruleName(key: string) {
    return options.alertRules.value.find((rule) => rule.key === key)?.name || key
  }

  function channelName(key: string) {
    return options.channels.value.find((channel) => channel.key === key)?.name || key || '-'
  }

  function severityText(value: string) {
    return alertNotificationSeverityOptions.find((item) => item.value === value)?.label || value
  }

  function eventStatusText(value: string) {
    return alertNotificationEventStatusOptions.find((item) => item.value === value)?.label || value
  }

  return {
    addPolicyRoute,
    editingPolicy,
    eventStatusOptions: alertNotificationEventStatusOptions,
    openCreatePolicy,
    openEditPolicy,
    policyClusterCodesText,
    policyDialogVisible,
    policyForm,
    policyHostnamesText,
    policyMatchForm,
    policyMatchSummary,
    policyRoutes,
    removePolicy,
    removePolicyRoute,
    routeSummary,
    ruleLabel,
    savePolicy,
    savingPolicy,
    severityOptions: alertNotificationSeverityOptions,
  }
}
