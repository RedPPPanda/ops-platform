export function safeMetricMessage(message?: string | null, fallback = '数据暂不可用') {
  const text = String(message || '').trim()
  if (!text) return ''
  const lower = text.toLowerCase()
  if (
    lower.includes('connection refused') ||
    lower.includes('no such host') ||
    lower.includes('network is unreachable') ||
    lower.includes('connection reset') ||
    lower.includes('i/o timeout') ||
    lower.includes('/api/v1/query') ||
    lower.includes('/api/v1/query_range')
  ) {
    return '数据源连接失败'
  }
  if (lower.includes('context deadline exceeded') || lower.includes('client.timeout') || lower.includes('timeout')) {
    return '数据源查询超时'
  }
  if (lower.includes('prometheus returned status')) return '数据源返回异常'
  if (lower.includes('parse error') || lower.includes('bad_data')) return '指标查询配置错误'
  if (text.length > 120) return fallback
  return text
}
