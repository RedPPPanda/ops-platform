<template>
  <div class="metric-chart">
    <div class="metric-chart__header">
      <div>
        <div class="metric-chart__title">{{ title }}</div>
        <div class="metric-chart__subtitle">{{ subtitleText }}</div>
      </div>
      <div class="metric-chart__value">{{ latestText }}</div>
    </div>
    <div class="metric-chart__body">
      <svg v-if="path" viewBox="0 0 360 150" preserveAspectRatio="none" role="img">
        <line x1="34" y1="20" x2="34" y2="124" class="axis" />
        <line x1="34" y1="124" x2="344" y2="124" class="axis" />
        <line x1="34" y1="72" x2="344" y2="72" class="grid" />
        <path :d="areaPath" class="area" />
        <path :d="path" class="line" />
      </svg>
      <div v-else class="metric-chart__empty">{{ emptyText }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { MonitoringRangePoint } from '../api/monitoring'

const props = defineProps<{
  title: string
  unit?: string
  points: MonitoringRangePoint[]
  loading?: boolean
  status?: string
  message?: string
}>()

const values = computed(() =>
  props.points
    .map((point) => ({ ...point, value: Number(point.value) }))
    .filter((point) => Number.isFinite(point.value)),
)

const latest = computed(() => values.value[values.value.length - 1])
const subtitleText = computed(() => {
  if (props.status === 'error') return props.message || '查询失败'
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
  if (props.status === 'error') return props.message || '查询失败'
  return '暂无数据'
})

const path = computed(() => {
  const normalized = normalizedPoints.value
  if (!normalized.length) return ''
  return normalized.map((point, index) => `${index === 0 ? 'M' : 'L'} ${point.x.toFixed(2)} ${point.y.toFixed(2)}`).join(' ')
})

const areaPath = computed(() => {
  const normalized = normalizedPoints.value
  if (!normalized.length || !path.value) return ''
  const first = normalized[0]
  const last = normalized[normalized.length - 1]
  return `${path.value} L ${last.x.toFixed(2)} 124 L ${first.x.toFixed(2)} 124 Z`
})

const normalizedPoints = computed(() => {
  const list = values.value
  if (!list.length) return []
  const min = Math.min(...list.map((point) => point.value))
  const max = Math.max(...list.map((point) => point.value))
  const range = max - min || 1
  const width = 310
  const height = 104
  const left = 34
  const top = 20
  const denominator = Math.max(list.length - 1, 1)

  return list.map((point, index) => ({
    x: left + (index / denominator) * width,
    y: top + (1 - (point.value - min) / range) * height,
  }))
})

function formatValue(value: number) {
  if (Math.abs(value) >= 1000) return value.toFixed(0)
  if (Math.abs(value) >= 100) return value.toFixed(1)
  if (Math.abs(value) >= 10) return value.toFixed(1)
  return value.toFixed(2)
}

function formatValueWithUnit(value: number, unit: string) {
  if (unit === 'B/s') {
    const units = ['B/s', 'KB/s', 'MB/s', 'GB/s', 'TB/s']
    let current = value
    let index = 0
    while (Math.abs(current) >= 1024 && index < units.length - 1) {
      current /= 1024
      index += 1
    }
    return `${formatValue(current)}${units[index]}`
  }
  return `${formatValue(value)}${unit}`
}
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
  padding: 14px;
  border-bottom: 1px solid var(--ops-border);
  background: var(--ops-surface-muted);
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
  height: 170px;
  padding: 10px 12px 12px;
}

.metric-chart svg {
  display: block;
  width: 100%;
  height: 100%;
}

.axis {
  stroke: #cbd5e1;
  stroke-width: 1;
}

.grid {
  stroke: #e5eaf2;
  stroke-width: 1;
  stroke-dasharray: 5 5;
}

.area {
  fill: rgba(31, 111, 235, 0.12);
}

.line {
  fill: none;
  stroke: var(--ops-primary);
  stroke-width: 2.5;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.metric-chart__empty {
  display: grid;
  height: 100%;
  place-items: center;
  color: var(--ops-text-muted);
  font-size: 13px;
}
</style>
