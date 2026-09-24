export type AlertSeverity = 'info' | 'warning' | 'critical'

export const alertSeverityOptions: Array<{ label: string; value: AlertSeverity }> = [
  { label: '普通', value: 'info' },
  { label: '警告', value: 'warning' },
  { label: '严重', value: 'critical' },
]

export function normalizeAlertSeverity(value: unknown): AlertSeverity | 'unknown' {
  const normalized = String(value || '').trim().toLowerCase()
  if (normalized === 'info') return 'info'
  if (normalized === 'warning' || normalized === 'warn') return 'warning'
  if (normalized === 'critical' || normalized === 'fatal') return 'critical'
  return 'unknown'
}

export function severityText(value: unknown) {
  const normalized = normalizeAlertSeverity(value)
  if (normalized === 'info') return '普通'
  if (normalized === 'warning') return '警告'
  if (normalized === 'critical') return '严重'
  return '未知'
}

export function severityTagType(value: unknown): '' | 'success' | 'warning' | 'danger' | 'info' {
  const normalized = normalizeAlertSeverity(value)
  if (normalized === 'critical') return 'danger'
  if (normalized === 'warning') return 'warning'
  if (normalized === 'info') return 'info'
  return 'info'
}

export function severityRank(value: unknown) {
  const normalized = normalizeAlertSeverity(value)
  if (normalized === 'critical') return 3
  if (normalized === 'warning') return 2
  if (normalized === 'info') return 1
  return 0
}
