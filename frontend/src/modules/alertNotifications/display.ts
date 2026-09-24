export function parseJSONObject(text: string): Record<string, unknown> {
  const parsed = JSON.parse(text || '{}')
  if (!parsed || Array.isArray(parsed) || typeof parsed !== 'object') {
    throw new Error('必须是 JSON 对象')
  }
  return parsed as Record<string, unknown>
}

export function prettyJSON(value: unknown) {
  return JSON.stringify(value || {}, null, 2)
}

export function defaultChannelContext() {
  return {
    job_id: 'event.labels.job_id',
    user: 'event.labels.user',
    partition: 'event.labels.partition',
    node: 'event.hostname',
    subject: 'event.labels.subject_key',
  }
}

export function platformTargetTypeText(value: string) {
  if (value === 'event_and_fixed') return '事件用户+固定对象'
  if (value === 'fixed') return '固定对象'
  return '事件所属用户'
}

export function configListText(value: unknown) {
  if (Array.isArray(value)) {
    return value.map((item) => String(item)).filter(Boolean).join(', ')
  }
  return String(value || '')
}

export function alertNotificationTemplateLooksLikeJSON(value: string) {
  const text = value.trim()
  return text.startsWith('{') || text.startsWith('[')
}

export function stringArrayFromValue(value: unknown) {
  if (Array.isArray(value)) {
    return value.map((item) => String(item)).filter(Boolean)
  }
  if (typeof value === 'string' && value.trim()) {
    return [value.trim()]
  }
  return []
}

export function csvList(value: string) {
  return value.split(',').map((item) => item.trim()).filter(Boolean)
}

export function deliveryStatusType(status: string) {
  if (status === 'success') return 'success'
  if (status === 'failed') return 'danger'
  return 'info'
}

export function deliveryStatusText(status: string) {
  if (status === 'success') return '成功'
  if (status === 'failed') return '失败'
  if (status === 'pending') return '待发送'
  return status || '-'
}

export function timeText(value?: string) {
  return value ? new Date(value).toLocaleString() : '-'
}

export function errorMessage(error: unknown) {
  const responseData = (error as { response?: { data?: { error?: string; message?: string } } })?.response?.data
  if (responseData?.message) return responseData.message
  if (responseData?.error) return responseData.error
  return error instanceof Error ? error.message : String(error)
}
