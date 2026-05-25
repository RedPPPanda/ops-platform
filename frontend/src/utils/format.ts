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

export function isFiniteNumber(value?: number): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}
