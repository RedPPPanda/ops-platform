import type { Ref } from 'vue'
import { reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  createAlertNotificationChannel,
  deleteAlertNotificationChannel,
  testAlertNotificationChannel,
  updateAlertNotificationChannel,
  type AlertNotificationChannelItem,
  type AlertNotificationChannelPayload,
} from '../../api/alertNotifications'
import {
  alertNotificationTemplateLooksLikeJSON,
  configListText,
  csvList,
  defaultChannelContext,
  errorMessage,
  parseJSONObject,
  platformTargetTypeText,
  prettyJSON,
} from './display'

export interface AlertNotificationChannelConfigForm {
  access_key: string
  action_url: string
  category: string
  content_type: string
  endpoint: string
  from: string
  method: string
  password: string
  security: string
  missing_recipient_action: string
  fallback_channel_key: string
  retry_attempts: number
  retry_delay_seconds: number
  respect_user_preferences: boolean
  provider: string
  recipients: string
  secret: string
  smtp_channel_key: string
  smtp_host: string
  smtp_port: number
  subject: string
  target_type: string
  template: string
  timeout_seconds: number
  url: string
  username: string
  template_id: string
  sign_name: string
}

interface AlertNotificationChannelEditorOptions {
  deliveryPage: Ref<number>
  loadAll: () => Promise<void>
  loadDeliveries: () => Promise<void>
}

export function useAlertNotificationChannelEditor(options: AlertNotificationChannelEditorOptions) {
  const savingChannel = ref(false)
  const testingChannelId = ref<number | null>(null)
  const channelDialogVisible = ref(false)
  const editingChannel = ref<AlertNotificationChannelItem | null>(null)
  const channelHeadersText = ref('{}')
  const channelContextText = ref('{}')
  const channelToText = ref('')
  const channelCcText = ref('')
  const channelUsernamesText = ref('')
  const channelRolesText = ref('')
  const channelUserLabelKeysText = ref('')

  const channelForm = reactive<AlertNotificationChannelPayload>({
    key: '',
    name: '',
    type: 'webhook',
    enabled: false,
    config: {},
    description: '',
  })

  const channelConfig = reactive<AlertNotificationChannelConfigForm>({
    access_key: '',
    url: '',
    method: 'POST',
    content_type: 'application/json',
    timeout_seconds: 5,
    template: '[{{severity}}] {{rule_name}} {{status}}：{{message}}',
    smtp_host: '',
    smtp_port: 25,
    security: 'starttls',
    username: '',
    endpoint: '',
    provider: '',
    recipients: '',
    secret: '',
    template_id: '',
    sign_name: '',
    password: '',
    from: '',
    subject: '运维平台告警通知',
    target_type: 'event_user',
    category: 'alert',
    action_url: '/alert-events',
    smtp_channel_key: 'ops-email',
    missing_recipient_action: 'skip',
    fallback_channel_key: '',
    retry_attempts: 1,
    retry_delay_seconds: 2,
    respect_user_preferences: true,
  })

  function openCreateChannel() {
    editingChannel.value = null
    Object.assign(channelForm, { key: '', name: '', type: 'webhook', enabled: false, config: {}, description: '' })
    resetChannelConfig({})
    channelHeadersText.value = '{}'
    channelContextText.value = prettyJSON(defaultChannelContext())
    channelToText.value = ''
    channelCcText.value = ''
    channelUsernamesText.value = ''
    channelRolesText.value = ''
    channelUserLabelKeysText.value = 'user, job_user, owner, username, account'
    channelDialogVisible.value = true
  }

  function openEditChannel(item: AlertNotificationChannelItem) {
    editingChannel.value = item
    Object.assign(channelForm, {
      key: item.definition_key || item.key,
      name: item.name,
      type: item.type,
      enabled: item.enabled,
      config: item.config || {},
      description: item.description || '',
    })
    const config = item.config || {}
    resetChannelConfig(config)
    channelHeadersText.value = prettyJSON(config.headers || {})
    channelContextText.value = prettyJSON(config.context || defaultChannelContext())
    channelToText.value = configListText(config.to)
    channelCcText.value = configListText(config.cc)
    channelUsernamesText.value = configListText(config.usernames)
    channelRolesText.value = configListText(config.roles)
    channelUserLabelKeysText.value = configListText(config.event_user_label_keys || config.recipient_user_fields) || 'user, job_user, owner, username, account'
    channelDialogVisible.value = true
  }

  async function saveChannel() {
    let headers: Record<string, unknown>
    let context: Record<string, unknown>
    try {
      headers = parseJSONObject(channelHeadersText.value)
      context = parseJSONObject(channelContextText.value)
    } catch (error) {
      ElMessage.error(`通道 JSON 无效：${errorMessage(error)}`)
      return
    }
    const payload: AlertNotificationChannelPayload = {
      ...channelForm,
      config: buildChannelConfig(headers, context),
    }
    savingChannel.value = true
    try {
      if (editingChannel.value) {
        await updateAlertNotificationChannel(editingChannel.value.id, payload)
      } else {
        await createAlertNotificationChannel(payload)
      }
      ElMessage.success('通知通道已保存')
      channelDialogVisible.value = false
      await options.loadAll()
    } finally {
      savingChannel.value = false
    }
  }

  async function removeChannel(item: AlertNotificationChannelItem) {
    await ElMessageBox.confirm(`确认删除通知通道 ${item.name}？`, '删除确认', { type: 'warning' })
    await deleteAlertNotificationChannel(item.id)
    ElMessage.success('通知通道已删除')
    await options.loadAll()
  }

  async function testChannel(item: AlertNotificationChannelItem) {
    await ElMessageBox.confirm(`确认验证通知通道 ${item.name} 的配置？`, '验证通知通道配置', { type: 'info' })
    testingChannelId.value = item.id
    try {
      const result = await testAlertNotificationChannel(item.id)
      ElMessage.success(`配置验证成功，响应 ${result.response_status || '-'}`)
    } catch (error) {
      ElMessage.error(`配置验证失败：${errorMessage(error)}`)
    } finally {
      testingChannelId.value = null
      options.deliveryPage.value = 1
      await options.loadDeliveries()
    }
  }

  function resetChannelConfig(config: Record<string, unknown>) {
    Object.assign(channelConfig, {
      url: String(config.url || ''),
      access_key: String(config.access_key || ''),
      method: String(config.method || 'POST'),
      content_type: String(config.content_type || (channelForm.type === 'email' ? 'text/plain; charset=UTF-8' : 'application/json')),
      endpoint: String(config.endpoint || ''),
      timeout_seconds: Number(config.timeout_seconds || (channelForm.type === 'email' ? 10 : 5)),
      template: String(config.template || '[{{severity}}] {{rule_name}} {{status}}：{{message}}'),
      smtp_host: String(config.smtp_host || ''),
      smtp_port: Number(config.smtp_port || 25),
      security: String(config.security || 'starttls'),
      username: String(config.username || ''),
      password: String(config.password || ''),
      from: String(config.from || ''),
      subject: String(config.subject || '运维平台告警通知'),
      target_type: String(config.target_type || 'event_user'),
      category: String(config.category || 'alert'),
      action_url: String(config.action_url || '/alert-events'),
      smtp_channel_key: String(config.smtp_channel_key || 'ops-email'),
      missing_recipient_action: String(config.missing_recipient_action || 'skip'),
      fallback_channel_key: String(config.fallback_channel_key || ''),
      retry_attempts: Number(config.retry_attempts || 1),
      retry_delay_seconds: Number(config.retry_delay_seconds || 2),
      respect_user_preferences: typeof config.respect_user_preferences === 'boolean' ? config.respect_user_preferences : true,
      provider: String(config.provider || ''),
      recipients: configListText(config.recipients),
      secret: String(config.secret || ''),
      template_id: String(config.template_id || ''),
      sign_name: String(config.sign_name || ''),
    })
  }

  function onChannelTypeChange() {
    if (channelForm.type === 'platform') {
      channelConfig.content_type = 'text/plain; charset=UTF-8'
      channelConfig.template = '【{{severity}}】{{rule_name}}\n状态：{{status}}\n对象：{{subject}}\n说明：{{message}}'
      channelConfig.target_type = 'event_user'
      channelConfig.category = 'alert'
      channelConfig.action_url = '/alert-events'
      return
    }
    if (channelForm.type === 'user_email') {
      channelConfig.content_type = 'text/plain; charset=UTF-8'
      channelConfig.timeout_seconds = 10
      channelConfig.smtp_channel_key = channelConfig.smtp_channel_key || 'ops-email'
      channelConfig.missing_recipient_action = channelConfig.missing_recipient_action || 'skip'
      channelConfig.retry_attempts = channelConfig.retry_attempts || 1
      channelConfig.retry_delay_seconds = channelConfig.retry_delay_seconds || 2
      channelConfig.subject = '运维平台用户告警通知'
      channelConfig.template = '【{{severity}}】{{rule_name}}\n状态：{{status}}\n用户：{{user}}\n对象：{{subject}}\n说明：{{message}}'
      return
    }
    if (channelForm.type === 'sms') {
      channelConfig.content_type = 'application/json'
      channelConfig.timeout_seconds = 10
      channelConfig.template = '【{{severity}}】{{rule_name}}\n状态：{{status}}\n对象：{{subject}}\n说明：{{message}}'
      return
    }
    if (channelForm.type === 'email') {
      channelConfig.content_type = 'text/plain; charset=UTF-8'
      channelConfig.timeout_seconds = 10
      if (!channelConfig.template || alertNotificationTemplateLooksLikeJSON(channelConfig.template)) {
        channelConfig.template = '【{{severity}}】{{rule_name}}\n状态：{{status}}\n对象：{{subject}}\n说明：{{message}}'
      }
      return
    }
    channelConfig.content_type = 'application/json'
    channelConfig.timeout_seconds = 5
  }

  function buildChannelConfig(headers: Record<string, unknown>, context: Record<string, unknown>) {
    if (channelForm.type === 'platform') {
      return {
        target_type: channelConfig.target_type || 'event_user',
        usernames: csvList(channelUsernamesText.value),
        roles: csvList(channelRolesText.value),
        event_user_label_keys: csvList(channelUserLabelKeysText.value),
        category: channelConfig.category || 'alert',
        action_url: channelConfig.action_url || '/alert-events',
        template: channelConfig.template,
        context,
      }
    }
    if (channelForm.type === 'email') {
      return {
        smtp_host: channelConfig.smtp_host,
        smtp_port: channelConfig.smtp_port,
        security: channelConfig.security,
        username: channelConfig.username,
        password: channelConfig.password,
        from: channelConfig.from,
        to: csvList(channelToText.value),
        cc: csvList(channelCcText.value),
        subject: channelConfig.subject,
        content_type: channelConfig.content_type || 'text/plain; charset=UTF-8',
        timeout_seconds: channelConfig.timeout_seconds || 10,
        template: channelConfig.template,
        context,
      }
    }
    if (channelForm.type === 'user_email') {
      return {
        smtp_channel_key: channelConfig.smtp_channel_key || 'ops-email',
        recipient_user_fields: csvList(channelUserLabelKeysText.value),
        missing_recipient_action: channelConfig.missing_recipient_action || 'skip',
        fallback_channel_key: channelConfig.fallback_channel_key || '',
        retry_attempts: channelConfig.retry_attempts || 1,
        retry_delay_seconds: channelConfig.retry_delay_seconds || 2,
        respect_user_preferences: channelConfig.respect_user_preferences,
        subject: channelConfig.subject || '运维平台用户告警通知',
        content_type: channelConfig.content_type || 'text/plain; charset=UTF-8',
        timeout_seconds: channelConfig.timeout_seconds || 10,
        template: channelConfig.template,
        context,
      }
    }
    if (channelForm.type === 'sms') {
      return {
        provider: channelConfig.provider,
        endpoint: channelConfig.endpoint,
        access_key: channelConfig.access_key,
        secret: channelConfig.secret,
        template_id: channelConfig.template_id,
        sign_name: channelConfig.sign_name,
        recipients: csvList(channelConfig.recipients),
        content_type: channelConfig.content_type || 'application/json',
        timeout_seconds: channelConfig.timeout_seconds || 10,
        template: channelConfig.template,
        context,
      }
    }
    return {
      url: channelConfig.url,
      method: channelConfig.method,
      content_type: channelConfig.content_type || 'application/json',
      timeout_seconds: channelConfig.timeout_seconds || 5,
      template: channelConfig.template,
      headers,
      context,
    }
  }

  function channelTargetText(item: AlertNotificationChannelItem) {
    if (item.type === 'platform') {
      const targetType = String(item.config?.target_type || 'event_user')
      const users = configListText(item.config?.usernames)
      const roles = configListText(item.config?.roles)
      const parts = [platformTargetTypeText(targetType), users ? `用户 ${users}` : '', roles ? `角色 ${roles}` : ''].filter(Boolean)
      return parts.join(' / ') || '站内消息'
    }
    if (item.type === 'email') {
      const to = configListText(item.config?.to)
      const host = String(item.config?.smtp_host || '')
      return to ? `${to}${host ? ` / ${host}` : ''}` : host || '未配置'
    }
    if (item.type === 'user_email') {
      const smtp = String(item.config?.smtp_channel_key || '')
      const fields = configListText(item.config?.recipient_user_fields)
      return `${smtp || '未配置 SMTP'}${fields ? ` / 字段 ${fields}` : ''}`
    }
    if (item.type === 'sms') {
      const provider = String(item.config?.provider || '')
      const recipients = configListText(item.config?.recipients)
      return `${provider || '未配置服务提供方'}${recipients ? ` / ${recipients}` : ''}`
    }
    const url = String(item.config?.url || '')
    return url || '未配置'
  }

  return {
    channelCcText,
    channelConfig,
    channelContextText,
    channelDialogVisible,
    channelForm,
    channelHeadersText,
    channelRolesText,
    channelTargetText,
    channelToText,
    channelUserLabelKeysText,
    channelUsernamesText,
    editingChannel,
    onChannelTypeChange,
    openCreateChannel,
    openEditChannel,
    removeChannel,
    saveChannel,
    savingChannel,
    testChannel,
    testingChannelId,
  }
}
