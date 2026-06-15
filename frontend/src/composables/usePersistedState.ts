export function readStoredNumber(key: string) {
  if (typeof window === 'undefined') return undefined
  const value = Number(window.localStorage.getItem(key))
  return Number.isFinite(value) && value > 0 ? value : undefined
}

export function readStoredNonNegativeNumber(key: string) {
  if (typeof window === 'undefined') return undefined
  const value = Number(window.localStorage.getItem(key))
  return Number.isFinite(value) && value >= 0 ? value : undefined
}

export function readStoredString(key: string, fallback = '') {
  if (typeof window === 'undefined') return fallback
  const value = window.localStorage.getItem(key)
  return value || fallback
}

export function writeStoredNumber(key: string, value?: number) {
  if (typeof window === 'undefined' || value === undefined || !Number.isFinite(value)) return
  window.localStorage.setItem(key, String(value))
}

export function writeStoredString(key: string, value: string) {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(key, value)
}
