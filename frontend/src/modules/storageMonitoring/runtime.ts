export async function runWithConcurrency<T, R>(items: T[], limit: number, worker: (item: T) => Promise<R>): Promise<R[]> {
  const results: R[] = []
  let nextIndex = 0
  const workerCount = Math.min(Math.max(limit, 1), items.length)
  await Promise.all(
    Array.from({ length: workerCount }, async () => {
      while (nextIndex < items.length) {
        const currentIndex = nextIndex
        nextIndex += 1
        results[currentIndex] = await worker(items[currentIndex])
      }
    }),
  )
  return results
}

export function trendWindow(value: string) {
	const now = new Date()
	const hours = value === '24h' ? 24 : value === '6h' ? 6 : 1
	const step = hours >= 24 ? '15m' : hours >= 6 ? '5m' : '1m'
	const end = alignDateToStep(now, step)
	const start = new Date(end.getTime() - hours * 60 * 60 * 1000)
	return { start: start.toISOString(), end: end.toISOString(), step }
}

function alignDateToStep(value: Date, step: string) {
	const stepMs = step === '15m' ? 15 * 60 * 1000 : step === '5m' ? 5 * 60 * 1000 : 60 * 1000
	return new Date(Math.floor(value.getTime() / stepMs) * stepMs)
}

export function storedNumber(key: string) {
  if (typeof window === 'undefined') return undefined
  const value = Number(window.localStorage.getItem(key))
  return Number.isFinite(value) && value > 0 ? value : undefined
}

export function storedString(key: string, fallback: string) {
  if (typeof window === 'undefined') return fallback
  return window.localStorage.getItem(key) || fallback
}

export function storeNumber(key: string, value: number) {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(key, String(value))
}
