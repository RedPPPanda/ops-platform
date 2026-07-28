import { onScopeDispose } from 'vue'

export const searchDebounceDelay = 1000

/**
 * Delays a side effect until typing has paused. The pending callback is
 * cancelled automatically when its component scope is disposed.
 */
export function useDebouncedCallback<Args extends unknown[]>(callback: (...args: Args) => void, delay = searchDebounceDelay) {
  let timer: ReturnType<typeof setTimeout> | undefined

  const cancel = () => {
    if (timer === undefined) return
    clearTimeout(timer)
    timer = undefined
  }

  const debounced = (...args: Args) => {
    cancel()
    timer = setTimeout(() => {
      timer = undefined
      callback(...args)
    }, delay)
  }

  onScopeDispose(cancel)
  return debounced
}
