<template>
  <div ref="chartRef" class="analysis-chart" :style="{ height: `${chartHeight}px` }"></div>
</template>

<script setup lang="ts">
import * as echarts from 'echarts/core'
import { BarChart, LineChart, PieChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { AnalysisPanelResult } from '../../api/analysis'
import { formatNumber } from '../../utils/format'

echarts.use([BarChart, LineChart, PieChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer])

const props = defineProps<{
  panel: AnalysisPanelResult
}>()

const chartRef = ref<HTMLDivElement>()
let chart: echarts.ECharts | undefined

const chartHeight = computed(() => {
  if (props.panel.visualization !== 'horizontal_bar') return 280
  return Math.max(280, (props.panel.rows?.length || 0) * 30 + 72)
})

const option = computed(() => {
  const rows = props.panel.rows || []
  const unit = props.panel.unit || ''
  const primaryColor = panelColor(props.panel.key)
  const axisStyle = { color: '#64748b', fontSize: 11 }
  const splitLine = { lineStyle: { color: '#edf1f6', type: 'dashed' } }
  if (props.panel.visualization === 'pie') {
    return {
      color: ['#1f6feb', '#7c3aed', '#d97706', '#059669', '#dc2626', '#0891b2', '#64748b'],
      tooltip: {
        trigger: 'item',
        formatter: (params: { marker?: string; name?: string; value?: number; percent?: number }) => {
          const percent = typeof params.percent === 'number' ? ` (${formatNumber(params.percent, 1)}%)` : ''
          return `${params.marker || ''}${params.name || '-'}：${formatValue(Number(params.value || 0), unit)}${percent}`
        },
      },
      legend: { bottom: 0, type: 'scroll' },
      series: [
        {
          type: 'pie',
          radius: ['44%', '70%'],
          center: ['50%', '42%'],
          label: { formatter: '{b}: {d}%' },
          itemStyle: { borderColor: '#ffffff', borderWidth: 2 },
          emphasis: { scaleSize: 5 },
          data: rows.map((row) => ({ name: row.label, value: Number(row.value ?? 0) })),
        },
      ],
    }
  }
  if (props.panel.visualization === 'horizontal_bar') {
    return {
      grid: { left: 118, right: 34, top: 12, bottom: 30, containLabel: false },
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, valueFormatter: (value: number) => formatValue(value, unit) },
      xAxis: { type: 'value', axisLabel: { ...axisStyle, formatter: (value: number) => formatAxisValue(value, unit) }, splitLine },
      yAxis: {
        type: 'category',
        inverse: true,
        data: rows.map((row) => row.label),
        axisLabel: { ...axisStyle, width: 106, overflow: 'truncate' },
        axisTick: { show: false },
        axisLine: { show: false },
      },
      series: [{
        type: 'bar',
        data: rows.map((row) => ({
          value: Number(row.value ?? 0),
          label: unit === '%' && Number(row.value ?? 0) >= 85
            ? { position: 'insideRight', color: '#ffffff' }
            : { position: 'right', color: '#475569' },
        })),
        barMaxWidth: 18,
        itemStyle: { color: primaryColor, borderRadius: [0, 4, 4, 0] },
        label: { show: true, position: 'right', formatter: (params: { value: number }) => formatValue(Number(params.value || 0), unit) },
      }],
    }
  }
  if (props.panel.visualization === 'line') {
    return {
      grid: { left: 52, right: 22, top: 20, bottom: 48 },
      tooltip: {
        trigger: 'axis',
        formatter: (params: Array<{ dataIndex: number; marker?: string; axisValue?: string; value?: number }>) => {
          const point = params[0]
          if (!point) return ''
          const row = rows[point.dataIndex]
          const details = trendPointContext(props.panel.key, row?.fields)
          return `${point.axisValue || row?.label || '-'}<br/>${point.marker || ''}${formatValue(Number(point.value || 0), unit)}${details ? `<br/>${details}` : ''}`
        },
      },
      xAxis: {
        type: 'category',
        boundaryGap: false,
        data: rows.map((row) => row.label),
        axisLabel: { ...axisStyle, hideOverlap: true },
        axisTick: { show: false },
        axisLine: { lineStyle: { color: '#d7dee8' } },
      },
      yAxis: {
        type: 'value',
        min: unit === '%' ? 0 : undefined,
        max: unit === '%' ? 100 : undefined,
        axisLabel: { ...axisStyle, formatter: (value: number) => formatAxisValue(value, unit) },
        splitLine,
      },
      series: [{
        type: 'line',
        data: rows.map((row) => Number(row.value ?? 0)),
        smooth: true,
        showSymbol: rows.length <= 14,
        symbolSize: 7,
        lineStyle: { color: primaryColor, width: 2 },
        itemStyle: { color: primaryColor },
        areaStyle: { color: primaryColor, opacity: 0.08 },
      }],
    }
  }
  return {
    grid: { left: 42, right: 16, top: 20, bottom: 54 },
    tooltip: { trigger: 'axis', valueFormatter: (value: number) => formatValue(value, unit) },
    xAxis: { type: 'category', data: rows.map((row) => row.label), axisLabel: { ...axisStyle, interval: 0, rotate: rows.length > 5 ? 28 : 0 }, axisTick: { show: false } },
    yAxis: { type: 'value', axisLabel: axisStyle, splitLine },
    series: [{ type: 'bar', data: rows.map((row) => Number(row.value ?? 0)), barMaxWidth: 32, itemStyle: { color: primaryColor, borderRadius: [4, 4, 0, 0] } }],
  }
})

function renderChart() {
  if (!chartRef.value) return
  if (!chart) chart = echarts.init(chartRef.value)
  chart.setOption(option.value, true)
}

function resizeChart() {
  chart?.resize()
}

function formatValue(value: number, unit: string) {
  if (unit === 's') return formatDuration(value)
  const digits = unit === 's' || unit === 'count' ? 0 : 1
  const suffix = unit === 'count' ? '' : unit
  return `${formatNumber(value, digits)}${suffix}`
}

function formatAxisValue(value: number, unit: string) {
  if (unit === 's') return formatDuration(value)
  return formatValue(value, unit)
}

function formatDuration(value: number) {
  if (!Number.isFinite(value) || value <= 0) return '0s'
  if (value >= 86400) return `${formatNumber(value / 86400, 1)}d`
  if (value >= 3600) return `${formatNumber(value / 3600, 1)}h`
  if (value >= 60) return `${formatNumber(value / 60, 0)}m`
  return `${formatNumber(value, 0)}s`
}

function trendPointContext(panelKey: string, fields?: Record<string, unknown>) {
  if (!fields) return ''
  const integer = (key: string) => formatNumber(Number(fields[key] || 0), 0)
  if (panelKey === 'job_abnormal_rate_trend') {
    return `${integer('abnormal_jobs')} 个异常 / ${integer('total_jobs')} 个作业`
  }
  if (panelKey === 'notification_recovery_rate_trend') {
    return `${integer('recovered')} 个恢复 / ${integer('notified')} 个已通知告警`
  }
  return ''
}

function panelColor(panelKey: string) {
  if (panelKey.includes('duration')) return '#7c3aed'
  if (panelKey.includes('recovery')) return '#059669'
  if (panelKey.includes('abnormal')) return '#d97706'
  return '#1f6feb'
}

onMounted(() => {
  renderChart()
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
.analysis-chart {
  width: 100%;
  height: 280px;
}
</style>
