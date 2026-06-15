<template>
  <div ref="chartRef" class="job-archive-trend-chart"></div>
</template>

<script setup lang="ts">
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TitleComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { formatBytes, formatNumber } from '../../utils/format'

echarts.use([LineChart, GridComponent, LegendComponent, TitleComponent, TooltipComponent, CanvasRenderer])

const props = defineProps<{
  title: string
  unit?: string
  points: Array<Record<string, unknown>>
  fields: Array<{ key: string; label: string; nullIfZero?: boolean; connectNulls?: boolean }>
}>()

const chartRef = ref<HTMLDivElement>()
let chart: echarts.ECharts | undefined

const chartPoints = computed(() =>
  props.points
    .map((item) => ({ item, timestamp: timestampValue(item.observed_at) }))
    .filter((point): point is { item: Record<string, unknown>; timestamp: number } => typeof point.timestamp === 'number' && Number.isFinite(point.timestamp)),
)

const option = computed(() => {
  return {
    title: {
      text: props.title,
      left: 4,
      top: 0,
      textStyle: { fontSize: 13, fontWeight: 600 },
    },
    tooltip: {
      trigger: 'axis',
      valueFormatter: (value: unknown) => formatValue(chartValue(value), props.unit || ''),
    },
    legend: { top: 24, type: 'scroll' },
    grid: { left: 52, right: 18, top: 60, bottom: 36 },
    xAxis: {
      type: 'time',
      axisLabel: {
        hideOverlap: true,
        formatter: (value: number) => formatTime(value),
      },
    },
    yAxis: {
      type: 'value',
      name: axisUnit(props.unit || ''),
      axisLabel: { formatter: (value: number) => formatAxisValue(value, props.unit || '') },
    },
    series: props.fields.map((field) => ({
      name: field.label,
      type: 'line',
      showSymbol: false,
      smooth: true,
      connectNulls: field.connectNulls === true,
      data: chartPoints.value.map((point) => [
        point.timestamp,
        nullableNumberValue(point.item[field.key], field.nullIfZero),
      ]),
    })),
  }
})

function renderChart() {
  if (!chartRef.value) return
  if (!chart) chart = echarts.init(chartRef.value)
  chart.setOption(option.value, true)
  nextTick(resizeChart)
}

function resizeChart() {
  chart?.resize()
}

function nullableNumberValue(value: unknown, nullIfZero = false) {
  if (value === undefined || value === null || value === '') return null
  const parsed = Number(value)
  if (nullIfZero && parsed === 0) return null
  return Number.isFinite(parsed) ? parsed : null
}

function timestampValue(value: unknown) {
  if (value instanceof Date) {
    const timestamp = value.getTime()
    return Number.isFinite(timestamp) ? timestamp : null
  }
  if (typeof value === 'number') return Number.isFinite(value) ? value : null
  if (typeof value === 'string' && value.trim() !== '') {
    const timestamp = new Date(value).getTime()
    return Number.isFinite(timestamp) ? timestamp : null
  }
  return null
}

function formatValue(value: number, unit: string) {
  const normalized = normalizeUnit(unit)
  if (normalized === 'bytes') return formatBytes(value)
  if (normalized === 'percent') return `${formatNumber(value, 1)}%`
  if (normalized === 'rate') return `${formatBytes(value)}/s`
  if (normalized === 'cores') return `${formatNumber(value, 1)} cores`
  if (normalized === 'count') return formatNumber(value, 0)
  return `${formatNumber(value, 2)}${unit ? ` ${unit}` : ''}`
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
  const normalized = normalizeUnit(unit)
  if (normalized === 'bytes') return formatBytes(value)
  if (normalized === 'percent') return `${formatNumber(value, 0)}%`
  if (normalized === 'rate') return `${formatBytes(value)}/s`
  if (normalized === 'cores') return formatNumber(value, 0)
  if (normalized === 'count') return formatNumber(value, 0)
  return formatNumber(value, 1)
}

function axisUnit(unit: string) {
  const normalized = normalizeUnit(unit)
  if (normalized === 'percent') return '%'
  if (normalized === 'rate') return ''
  if (normalized === 'bytes') return ''
  if (normalized === 'cores') return 'cores'
  if (normalized === 'count') return ''
  return unit
}

function normalizeUnit(unit: string) {
  const lower = unit.toLowerCase()
  if (['b', 'byte', 'bytes'].includes(lower)) return 'bytes'
  if (['%', 'percent', 'ratio_percent'].includes(lower)) return 'percent'
  if (['b/s', 'bytes/s', 'byte/s'].includes(lower)) return 'rate'
  if (['core', 'cores'].includes(lower)) return 'cores'
  if (['count', 'counts'].includes(lower)) return 'count'
  return lower
}

function formatTime(value: unknown) {
  if (!value) return '-'
  const timestamp = typeof value === 'number' ? value : new Date(String(value)).getTime()
  if (!Number.isFinite(timestamp)) return '-'
  return new Date(timestamp).toLocaleTimeString()
}

onMounted(() => {
  nextTick(renderChart)
  window.addEventListener('resize', resizeChart)
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', resizeChart)
  chart?.dispose()
  chart = undefined
})

watch(option, renderChart, { deep: true })
</script>

<style scoped>
.job-archive-trend-chart {
  width: 100%;
  height: 260px;
}
</style>
