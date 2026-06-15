<template>
  <div class="metric-chart">
    <div class="metric-chart__header">
      <div class="metric-chart__title-wrap">
        <div class="metric-chart__title">{{ title }}</div>
        <div class="metric-chart__subtitle">{{ subtitleText }}</div>
      </div>
      <div class="metric-chart__value">{{ latestText }}</div>
    </div>
    <div class="metric-chart__legend" v-if="values.length">
      <span><i></i>{{ legendLabel }}</span>
      <span>最小 {{ minText }}</span>
      <span>最大 {{ maxText }}</span>
    </div>
    <div class="metric-chart__body">
      <div ref="chartRef" class="metric-chart__canvas"></div>
      <div v-if="!values.length || loading || status === 'error'" class="metric-chart__empty">{{ emptyText }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { MonitoringRangePoint } from '../api/monitoring'
import { formatBytes, formatNumber, formatPercent, formatRate } from '../utils/format'
import { safeMetricMessage } from '../utils/displayErrors'

echarts.use([LineChart, GridComponent, TooltipComponent, CanvasRenderer])

const props = defineProps<{
  title: string
  unit?: string
  points: MonitoringRangePoint[]
  loading?: boolean
  status?: string
  message?: string
  legend?: string
}>()

const chartRef = ref<HTMLDivElement>()
let chart: echarts.ECharts | undefined
let resizeObserver: ResizeObserver | undefined
let renderFrame = 0

const values = computed(() =>
  props.points
    .map((point) => ({ ...point, value: Number(point.value) }))
    .filter((point) => Number.isFinite(point.value) && Number.isFinite(new Date(point.timestamp).getTime())),
)

const latest = computed(() => values.value[values.value.length - 1])
const minValue = computed(() => (values.value.length ? Math.min(...values.value.map((point) => point.value)) : undefined))
const maxValue = computed(() => (values.value.length ? Math.max(...values.value.map((point) => point.value)) : undefined))
const legendLabel = computed(() => props.legend || props.title)
const minText = computed(() => (typeof minValue.value === 'number' ? formatValueWithUnit(minValue.value, props.unit || '') : '-'))
const maxText = computed(() => (typeof maxValue.value === 'number' ? formatValueWithUnit(maxValue.value, props.unit || '') : '-'))
const subtitleText = computed(() => {
  if (props.status === 'error') return safeMetricMessage(props.message, '查询失败') || '查询失败'
  if (!latest.value) return '暂无数据'
  return new Date(latest.value.timestamp).toLocaleString()
})
const latestText = computed(() => {
  if (props.loading) return '加载中'
  if (!latest.value) return '-'
  return formatValueWithUnit(latest.value.value, props.unit || '')
})
const emptyText = computed(() => {
  if (props.loading) return '加载中'
  if (props.status === 'error') return safeMetricMessage(props.message, '查询失败') || '查询失败'
  return '暂无数据'
})

const chartOption = computed(() => ({
  animation: true,
  animationDuration: 260,
  color: ['#2563eb'],
  tooltip: {
    trigger: 'axis',
    confine: true,
    backgroundColor: 'rgba(15, 23, 42, 0.92)',
    borderWidth: 0,
    padding: [8, 10],
    textStyle: { color: '#f8fafc', fontSize: 12 },
    axisPointer: {
      type: 'line',
      lineStyle: { color: '#94a3b8', width: 1, type: 'dashed' },
    },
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
  series: [
    {
      name: legendLabel.value,
      type: 'line',
      data: values.value.map((point) => [new Date(point.timestamp).getTime(), point.value]),
      smooth: 0.25,
      showSymbol: false,
      symbol: 'circle',
      symbolSize: 6,
      lineStyle: { width: 2.2, color: '#2563eb' },
      areaStyle: {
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
      },
      emphasis: {
        focus: 'series',
        showSymbol: true,
      },
    },
  ],
}))

function renderChart() {
  if (!chartRef.value) return
  if (!chartHasSize()) {
    return
  }
  if (!chart) chart = echarts.init(chartRef.value)
  chart.setOption(chartOption.value, true)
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
  if (unit === '%') return `${formatNumber(value, 0)}%`
  return formatNumber(value, 1)
}

function formatValue(value: number) {
  return formatNumber(value, 1)
}

function formatValueWithUnit(value: number, unit: string) {
  if (unit === 'B/s') return formatRate(value)
  if (unit === 'B') return formatBytes(value)
  if (unit === '%') return formatPercent(value)
  return unit ? `${formatValue(value)} ${unit}` : formatValue(value)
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
</style>
