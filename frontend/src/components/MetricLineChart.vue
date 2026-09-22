<template>
  <div class="metric-chart">
    <div class="metric-chart__header">
      <div class="metric-chart__title-wrap">
        <div class="metric-chart__title">{{ title }}</div>
        <div class="metric-chart__subtitle">{{ subtitleText }}</div>
      </div>
      <div class="metric-chart__value">{{ latestText }}</div>
    </div>
    <div class="metric-chart__legend" v-if="seriesList.length">
      <span v-for="item in seriesList" :key="item.name"><i :style="{ background: item.color }"></i>{{ item.name }}</span>
      <span>最小 {{ minText }}</span>
      <span>最大 {{ maxText }}</span>
    </div>
    <div class="metric-chart__body">
      <div ref="chartRef" class="metric-chart__canvas"></div>
      <div v-if="!hasChartData || loading || status === 'error'" class="metric-chart__empty">{{ emptyText }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, MarkAreaComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { MonitoringRangePoint } from '../api/monitoring'
import { formatBytes, formatNumber, formatRate } from '../utils/format'
import { safeMetricMessage } from '../utils/displayErrors'

echarts.use([LineChart, GridComponent, MarkAreaComponent, TooltipComponent, CanvasRenderer])

export interface MetricChartAnnotation {
  type: 'point' | 'area'
  start?: string
  end?: string
  peak_time?: string
  value?: number
  label?: string
  peak_id?: string
  severity?: string
  tooltip?: string
}

export interface MetricChartSeries {
  name: string
  points: MonitoringRangePoint[]
}

const props = defineProps<{
  title: string
  unit?: string
  points: MonitoringRangePoint[]
  series?: MetricChartSeries[]
  loading?: boolean
  status?: string
  message?: string
  emptyValue?: string
  legend?: string
  annotations?: MetricChartAnnotation[]
}>()

const emit = defineEmits<{
  (event: 'annotation-click', value: MetricChartAnnotation): void
}>()

const chartRef = ref<HTMLDivElement>()
let chart: echarts.ECharts | undefined
let resizeObserver: ResizeObserver | undefined
let renderFrame = 0
const chartColors = ['#2563eb', '#059669', '#f59e0b', '#7c3aed', '#dc2626', '#0891b2']

const legendLabel = computed(() => props.legend || props.title)
const seriesList = computed(() => {
  const source = props.series?.length ? props.series : [{ name: legendLabel.value, points: props.points }]
  return source
    .map((item, index) => ({
      name: item.name || legendLabel.value,
      color: chartColors[index % chartColors.length],
      values: item.points
        .map((point) => ({ ...point, value: Number(point.value) }))
        .filter((point) => Number.isFinite(point.value) && Number.isFinite(new Date(point.timestamp).getTime())),
    }))
    .filter((item) => item.values.length)
})
const values = computed(() => seriesList.value[0]?.values || [])
const hasChartData = computed(() => seriesList.value.some((item) => item.values.length))
const latest = computed(() => values.value[values.value.length - 1])
const minValue = computed(() => (values.value.length ? Math.min(...values.value.map((point) => point.value)) : undefined))
const maxValue = computed(() => (values.value.length ? Math.max(...values.value.map((point) => point.value)) : undefined))
const percentFractionDigits = computed(() => percentDigitsForRange(minValue.value, maxValue.value))
const minText = computed(() => (typeof minValue.value === 'number' ? formatValueWithUnit(minValue.value, props.unit || '') : '-'))
const maxText = computed(() => (typeof maxValue.value === 'number' ? formatValueWithUnit(maxValue.value, props.unit || '') : '-'))
const subtitleText = computed(() => {
  if (props.status === 'error') return safeMetricMessage(props.message, '查询失败') || '查询失败'
  if (props.status === 'no_data') return props.message || '暂无监控数据'
  if (!latest.value) return '暂无数据'
  return new Date(latest.value.timestamp).toLocaleString()
})
const latestText = computed(() => {
  if (props.loading) return '加载中'
  if (!latest.value) return props.emptyValue || '-'
  return formatValueWithUnit(latest.value.value, props.unit || '')
})
const emptyText = computed(() => {
  if (props.loading) return '加载中'
  if (props.status === 'error') return safeMetricMessage(props.message, '查询失败') || '查询失败'
  if (props.status === 'no_data') return props.message || '暂无监控数据'
  return '暂无数据'
})

const chartOption = computed(() => ({
  animation: true,
  animationDuration: 260,
  color: chartColors,
  tooltip: {
    trigger: 'axis',
    confine: true,
    appendToBody: true,
    backgroundColor: 'rgba(15, 23, 42, 0.92)',
    borderWidth: 0,
    padding: 0,
    extraCssText: 'max-width: min(720px, calc(100vw - 24px)); max-height: min(70vh, 640px); white-space: normal; z-index: 3000; border-radius: 8px; overflow: auto; box-shadow: 0 14px 32px rgba(15, 23, 42, 0.28);',
    textStyle: { color: '#f8fafc', fontSize: 12 },
    axisPointer: {
      type: 'line',
      lineStyle: { color: '#94a3b8', width: 1, type: 'dashed' },
    },
    position: tooltipPosition,
    formatter: (params: unknown) => formatTooltip(params, props.unit || ''),
    valueFormatter: (value: unknown) => formatValueWithUnit(chartValue(value), props.unit || ''),
  },
  grid: { left: 48, right: 18, top: 18, bottom: 34 },
  xAxis: {
    type: 'time',
    boundaryGap: false,
    axisLine: { lineStyle: { color: '#cbd5e1' } },
    axisTick: { show: false },
    axisLabel: {
      color: '#64748b',
      hideOverlap: true,
      formatter: (value: number) => new Date(value).toLocaleTimeString(),
    },
    splitLine: { show: false },
  },
  yAxis: {
    type: 'value',
    scale: true,
    axisLine: { show: false },
    axisTick: { show: false },
    axisLabel: {
      color: '#64748b',
      formatter: (value: number) => formatAxisValue(value, props.unit || ''),
    },
    splitLine: { lineStyle: { color: '#e5eaf2', type: 'dashed' } },
  },
  series: seriesList.value.map((item, index) => ({
    name: item.name,
    type: 'line',
    data: item.values.map((point) => [new Date(point.timestamp).getTime(), point.value]),
      smooth: 0.25,
      showSymbol: false,
    symbol: 'circle',
    symbolSize: 6,
    lineStyle: { width: index === 0 ? 2.2 : 1.8, color: item.color },
    areaStyle:
      index === 0
        ? {
            color: {
              type: 'linear',
              x: 0,
              y: 0,
              x2: 0,
              y2: 1,
              colorStops: [
                { offset: 0, color: 'rgba(37, 99, 235, 0.22)' },
                { offset: 1, color: 'rgba(37, 99, 235, 0.02)' },
              ],
            },
          }
        : undefined,
      emphasis: {
        focus: 'series',
        showSymbol: true,
      },
    markArea:
      index === 0
        ? {
            silent: false,
            itemStyle: { color: 'rgba(245, 158, 11, 0.12)' },
            label: { show: false },
            emphasis: { itemStyle: { color: 'rgba(245, 158, 11, 0.2)' } },
            data: areaAnnotations.value,
          }
        : undefined,
  })),
}))

const areaAnnotations = computed(() =>
  (props.annotations || [])
    .filter((item) => item.type === 'area')
    .map((item) => [
      {
        xAxis: new Date(item.start || item.peak_time || '').getTime(),
        name: '',
        peakId: item.peak_id,
        annotation: item,
      },
      {
        xAxis: new Date(item.end || item.peak_time || item.start || '').getTime(),
        peakId: item.peak_id,
        annotation: item,
      },
    ])
    .filter((item) => Number.isFinite(item[0].xAxis) && Number.isFinite(item[1].xAxis)),
)

function renderChart() {
  if (!chartRef.value) return
  if (!chartHasSize()) {
    return
  }
  if (!chart) chart = echarts.init(chartRef.value)
  chart.setOption(chartOption.value, true)
  chart.off('click')
  chart.on('click', handleChartClick)
  if (props.loading) chart.showLoading('default', { text: '加载中' })
  else chart.hideLoading()
  nextTick(resizeChart)
}

function resizeChart() {
  if (!chartHasSize()) return
  chart?.resize()
}

function chartHasSize() {
  const element = chartRef.value
  return !!element && element.clientWidth > 0 && element.clientHeight > 0
}

function scheduleRender() {
  if (renderFrame) return
  renderFrame = window.requestAnimationFrame(() => {
    renderFrame = 0
    renderChart()
  })
}

function handleChartClick(params: unknown) {
  const data = (params as { data?: { annotation?: MetricChartAnnotation } }).data
  if (data?.annotation) {
    emit('annotation-click', data.annotation)
    return
  }
  if (Array.isArray(data)) {
    const annotation = data.find((item) => item?.annotation)?.annotation
    if (annotation) emit('annotation-click', annotation)
  }
}

function tooltipPosition(point: number[], _params: unknown, _dom: HTMLElement, _rect: unknown, size: { contentSize?: number[]; viewSize?: number[] }) {
  const margin = 12
  const [contentWidth = 0, contentHeight = 0] = size.contentSize || []
  const [viewWidth = window.innerWidth, viewHeight = window.innerHeight] = size.viewSize || []
  const preferredLeft = point[0] + 16
  const preferredTop = point[1] - Math.min(contentHeight / 2, 220)
  const maxLeft = Math.max(margin, viewWidth - contentWidth - margin)
  const maxTop = Math.max(margin, viewHeight - Math.min(contentHeight, viewHeight - margin * 2) - margin)
  return {
    left: Math.min(Math.max(preferredLeft, margin), maxLeft),
    top: Math.min(Math.max(preferredTop, margin), maxTop),
  }
}

function formatTooltip(params: unknown, unit: string) {
  const items = Array.isArray(params) ? params : [params]
  const first = items[0] as { axisValue?: number | string; value?: unknown } | undefined
  const timestamp = tooltipTimestamp(first)
  const sections: string[] = []
  const header = timestamp ? `<div class="chart-tooltip__time">${escapeHtml(new Date(timestamp).toLocaleString())}</div>` : ''
  const metricRows: string[] = []
  for (const item of items) {
    const typed = item as { marker?: string; seriesName?: string; value?: unknown }
    const value = chartValue(typed.value)
    metricRows.push(
      `<div class="chart-tooltip__metric-row"><span class="chart-tooltip__metric-name">${typed.marker || ''}${escapeHtml(typed.seriesName || legendLabel.value)}</span><strong>${escapeHtml(formatValueWithUnit(value, unit))}</strong></div>`,
    )
  }
  if (metricRows.length) sections.push(`<div class="chart-tooltip__section chart-tooltip__section--primary">${metricRows.join('')}</div>`)
  const annotation = timestamp ? annotationAt(timestamp) : undefined
  if (annotation?.tooltip) {
    sections.push(formatAnnotationTooltip(annotation.tooltip))
  }
  return `<div class="chart-tooltip">${header}${sections.join('')}</div>`
}

function formatAnnotationTooltip(value: string) {
  const rows = value
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)
  const sections: string[] = []
  for (const row of rows) {
    const splitIndex = row.indexOf('：')
    const title = splitIndex > -1 ? row.slice(0, splitIndex) : '提示'
    const content = splitIndex > -1 ? row.slice(splitIndex + 1) : row
    if (title.includes('疑似来源')) {
      sections.push(formatListSection('疑似来源节点', content, 'node'))
    } else if (title.includes('Slurm')) {
      sections.push(formatListSection('Slurm 并行通信', content, 'job'))
    } else if (title.includes('存储侧参考')) {
      sections.push(formatListSection('存储侧参考', content, 'node'))
    } else {
      sections.push(formatKeyValueSection('峰段', title, content))
    }
  }
  return sections.join('')
}

function formatKeyValueSection(sectionTitle: string, label: string, value: string) {
  return `<div class="chart-tooltip__section"><div class="chart-tooltip__section-title">${escapeHtml(sectionTitle)}</div><div class="chart-tooltip__kv"><span>${escapeHtml(label)}</span><strong>${escapeHtml(value)}</strong></div></div>`
}

function formatListSection(title: string, value: string, kind: 'node' | 'job') {
  const items = value
    .split('；')
    .map((item) => item.trim())
    .filter(Boolean)
  if (!items.length) return ''
  const rows = items
    .map((item) => {
      if (item.startsWith('另有')) return `<div class="chart-tooltip__more">${escapeHtml(item)}</div>`
      return kind === 'node' ? formatNodeCandidateRow(item) : formatParallelJobRow(item)
    })
    .join('')
  return `<div class="chart-tooltip__section"><div class="chart-tooltip__section-title">${escapeHtml(title)}</div><div class="chart-tooltip__list">${rows}</div></div>`
}

function formatNodeCandidateRow(item: string) {
  const match = item.match(/^(\S+)\s+(.+?)(?:\s+\((.+)\))?$/)
  if (!match) return `<div class="chart-tooltip__list-row"><span>${escapeHtml(item)}</span></div>`
  return `<div class="chart-tooltip__list-row"><span class="chart-tooltip__name">${escapeHtml(match[1])}</span><strong>${escapeHtml(match[2])}</strong>${match[3] ? `<em>${escapeHtml(match[3])}</em>` : ''}</div>`
}

function formatParallelJobRow(item: string) {
  const match = item.match(/^(\S+)\s+(\S+)\s+\[(.+)\]$/)
  if (!match) return `<div class="chart-tooltip__list-row"><span>${escapeHtml(item)}</span></div>`
  return `<div class="chart-tooltip__list-row chart-tooltip__list-row--stacked"><div><span class="chart-tooltip__name">${escapeHtml(match[1])}</span><strong>${escapeHtml(match[2])}</strong></div><em>${escapeHtml(match[3])}</em></div>`
}

function tooltipTimestamp(item?: { axisValue?: number | string; value?: unknown }) {
  const raw = Array.isArray(item?.value) ? item?.value[0] : item?.axisValue
  const timestamp = typeof raw === 'number' ? raw : new Date(String(raw || '')).getTime()
  return Number.isFinite(timestamp) ? timestamp : undefined
}

function annotationAt(timestamp: number) {
  return (props.annotations || []).find((annotation) => {
    const start = new Date(annotation.start || annotation.peak_time || '').getTime()
    const end = new Date(annotation.end || annotation.peak_time || annotation.start || '').getTime()
    if (!Number.isFinite(start) || !Number.isFinite(end)) return false
    return timestamp >= Math.min(start, end) && timestamp <= Math.max(start, end)
  })
}

function escapeHtml(value: string) {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function chartValue(value: unknown) {
  if (Array.isArray(value)) {
    const parsed = Number(value[1])
    return Number.isFinite(parsed) ? parsed : 0
  }
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}

function formatAxisValue(value: number, unit: string) {
  if (unit === 'B/s') return formatRate(value)
  if (unit === 'B') return formatBytes(value)
  if (unit === '%') return formatPercentValue(value, percentFractionDigits.value)
  return formatNumber(value, 1)
}

function formatValue(value: number) {
  return formatNumber(value, 1)
}

function formatValueWithUnit(value: number, unit: string) {
  if (unit === 'B/s') return formatRate(value)
  if (unit === 'B') return formatBytes(value)
  if (unit === '%') return formatPercentValue(value, percentFractionDigits.value)
  return unit ? `${formatValue(value)} ${unit}` : formatValue(value)
}

function formatPercentValue(value: number, fractionDigits: number) {
  return `${formatNumber(value, fractionDigits)}%`
}

function percentDigitsForRange(min?: number, max?: number) {
  const candidates = [Math.abs(min ?? 0), Math.abs(max ?? 0)].filter((value) => Number.isFinite(value))
  const extent = Math.max(...candidates, 0)
  if (extent > 0 && extent < 0.01) return 4
  if (extent < 0.1) return 3
  if (extent < 1) return 2
  if (extent < 10) return 1
  return 0
}

onMounted(() => {
  nextTick(scheduleRender)
  if (chartRef.value) {
    resizeObserver = new ResizeObserver(() => {
      if (!chart) scheduleRender()
      else resizeChart()
    })
    resizeObserver.observe(chartRef.value)
  }
  window.addEventListener('resize', resizeChart)
})

onBeforeUnmount(() => {
  if (renderFrame) window.cancelAnimationFrame(renderFrame)
  resizeObserver?.disconnect()
  window.removeEventListener('resize', resizeChart)
  chart?.dispose()
  chart = undefined
})

watch(chartOption, scheduleRender, { deep: true })
watch(() => props.loading, scheduleRender)
</script>

<style scoped>
.metric-chart {
  min-width: 0;
  border: 1px solid var(--ops-border);
  border-radius: var(--ops-radius);
  background: var(--ops-surface);
  overflow: hidden;
}

.metric-chart__header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 14px 12px;
  border-bottom: 1px solid var(--ops-border);
  background: var(--ops-surface-muted);
}

.metric-chart__title-wrap {
  min-width: 0;
}

.metric-chart__title {
  color: var(--ops-text);
  font-size: 14px;
  font-weight: 700;
}

.metric-chart__subtitle {
  margin-top: 5px;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.metric-chart__value {
  flex: 0 0 auto;
  color: var(--ops-text);
  font-size: 18px;
  font-weight: 700;
  white-space: nowrap;
}

.metric-chart__body {
  position: relative;
  height: 190px;
  padding: 8px 10px 10px;
}

.metric-chart__canvas {
  width: 100%;
  height: 100%;
}

.metric-chart__legend {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  padding: 10px 14px 0;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.metric-chart__legend span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.metric-chart__legend i {
  width: 8px;
  height: 8px;
  border-radius: 999px;
  background: #2563eb;
}

.metric-chart__empty {
  position: absolute;
  inset: 8px 10px 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--ops-text-muted);
  font-size: 13px;
  pointer-events: none;
  background: rgba(255, 255, 255, 0.72);
}

:global(.chart-tooltip) {
  min-width: 260px;
  color: #f8fafc;
  font-size: 12px;
  line-height: 1.45;
}

:global(.chart-tooltip__time) {
  padding: 9px 12px;
  border-bottom: 1px solid rgba(148, 163, 184, 0.22);
  color: #cbd5e1;
}

:global(.chart-tooltip__section) {
  padding: 10px 12px;
  border-top: 1px solid rgba(148, 163, 184, 0.16);
}

:global(.chart-tooltip__section:first-child),
:global(.chart-tooltip__time + .chart-tooltip__section) {
  border-top: 0;
}

:global(.chart-tooltip__section--primary) {
  background: rgba(15, 23, 42, 0.3);
}

:global(.chart-tooltip__section-title) {
  margin-bottom: 7px;
  color: #93c5fd;
  font-weight: 700;
}

:global(.chart-tooltip__metric-row),
:global(.chart-tooltip__kv),
:global(.chart-tooltip__list-row) {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

:global(.chart-tooltip__metric-row + .chart-tooltip__metric-row),
:global(.chart-tooltip__list-row + .chart-tooltip__list-row),
:global(.chart-tooltip__more) {
  margin-top: 6px;
}

:global(.chart-tooltip__metric-name),
:global(.chart-tooltip__kv span),
:global(.chart-tooltip__name) {
  color: #e2e8f0;
}

:global(.chart-tooltip strong) {
  color: #ffffff;
  font-weight: 700;
  white-space: nowrap;
}

:global(.chart-tooltip em) {
  color: #cbd5e1;
  font-style: normal;
  font-size: 11px;
}

:global(.chart-tooltip__list-row--stacked) {
  align-items: flex-start;
  flex-direction: column;
  gap: 3px;
}

:global(.chart-tooltip__list-row--stacked > div) {
  display: flex;
  justify-content: space-between;
  gap: 14px;
  width: 100%;
}

:global(.chart-tooltip__more) {
  color: #94a3b8;
}
</style>
