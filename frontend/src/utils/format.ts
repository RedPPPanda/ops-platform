export function formatNumber(value?: number, fractionDigits = 1) {
  if (!isFiniteNumber(value)) return '-'
  return value.toFixed(fractionDigits)
}

export function formatInteger(value?: number) {
  if (!isFiniteNumber(value)) return '-'
  return value.toFixed(0)
}

export function formatCores(value?: number) {
  const text = formatNumber(value, 1)
  return text === '-' ? text : `${text} cores`
}

export function formatOptionalCores(value?: number) {
  if (!isFiniteNumber(value)) return '-'
  return formatCores(value)
}

export function formatGPUCount(value?: number) {
  if (!isFiniteNumber(value)) return '-'
  return `${value.toFixed(0)} GPUs`
}

export function formatOptionalGPUCount(value?: number) {
  if (!isFiniteNumber(value) || value <= 0) return '-'
  return formatGPUCount(value)
}

export function formatPercent(value?: number) {
  const text = formatNumber(value, 1)
  return text === '-' ? text : `${text}%`
}

export function formatBytes(value?: number) {
  if (!isFiniteNumber(value)) return '-'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']
  let next = value
  let index = 0
  while (Math.abs(next) >= 1024 && index < units.length - 1) {
    next /= 1024
    index += 1
  }
  const digits = index === 0 ? 0 : 1
  return `${next.toFixed(digits)} ${units[index]}`
}

export function formatOptionalBytes(value?: number) {
  if (!isFiniteNumber(value) || value <= 0) return '-'
  return formatBytes(value)
}

export function formatRate(value?: number) {
  const text = formatBytes(value)
  return text === '-' ? text : `${text}/s`
}

export function formatDurationSeconds(value?: number) {
  if (!isFiniteNumber(value) || value < 0) return '-'
  let remaining = Math.round(value)
  const days = Math.floor(remaining / 86400)
  remaining %= 86400
  const hours = Math.floor(remaining / 3600)
  remaining %= 3600
  const minutes = Math.floor(remaining / 60)
  const seconds = remaining % 60
  const time = [hours, minutes, seconds].map((item) => String(item).padStart(2, '0')).join(':')
  return days > 0 ? `${days}d ${time}` : time
}

export function isFiniteNumber(value?: number): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}
