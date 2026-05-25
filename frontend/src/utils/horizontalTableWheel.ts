const TABLE_SCROLL_SELECTOR = '.el-table, .table-scroll'
const INTERACTIVE_SELECTOR = 'input, textarea, select, [contenteditable="true"], .el-select-dropdown, .el-picker-panel'

function isElement(value: EventTarget | null): value is Element {
  return value instanceof Element
}

function hasHorizontalOverflow(element: HTMLElement) {
  return element.scrollWidth > element.clientWidth + 1
}

function canScrollHorizontally(element: HTMLElement, delta: number) {
  if (!hasHorizontalOverflow(element)) return false
  if (delta < 0) return element.scrollLeft > 0
  if (delta > 0) return element.scrollLeft + element.clientWidth < element.scrollWidth - 1
  return false
}

function findHorizontalScroller(table: Element) {
  const candidates = [
    table.matches('.table-scroll') ? table : null,
    table.querySelector('.el-scrollbar__wrap'),
    table.querySelector('.el-table__body-wrapper'),
    table.querySelector('.el-table__inner-wrapper'),
  ].filter(Boolean) as HTMLElement[]

  return candidates.find(hasHorizontalOverflow) || null
}

export function installHorizontalTableWheel() {
  window.addEventListener(
    'wheel',
    (event) => {
      if (event.defaultPrevented || event.ctrlKey || !isElement(event.target)) return
      if (event.target.closest(INTERACTIVE_SELECTOR)) return

      const table = event.target.closest(TABLE_SCROLL_SELECTOR)
      if (!table) return

      const scroller = findHorizontalScroller(table)
      if (!scroller) return

      const horizontalDelta = Math.abs(event.deltaX) > Math.abs(event.deltaY) ? event.deltaX : event.deltaY
      if (!canScrollHorizontally(scroller, horizontalDelta)) return

      event.preventDefault()
      scroller.scrollLeft += horizontalDelta
    },
    { passive: false },
  )
}
