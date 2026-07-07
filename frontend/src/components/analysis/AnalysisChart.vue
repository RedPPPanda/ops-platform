<template>
  <div ref="chartRef" class="analysis-chart"></div>
</template>

<script setup lang="ts">
import * as echarts from 'echarts/core'
import { BarChart, PieChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { AnalysisPanelResult } from '../../api/analysis'
import { formatNumber } from '../../utils/format'

echarts.use([BarChart, PieChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer])

const props = defineProps<{
  panel: AnalysisPanelResult
}>()

const chartRef = ref<HTMLDivElement>()
let chart: echarts.ECharts | undefined

const option = computed(() => {
  const rows = props.panel.rows || []
  const unit = props.panel.unit || ''
  if (props.panel.visualization === 'pie') {
    return {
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
          data: rows.map((row) => ({ name: row.label, value: row.value })),
        },
      ],
    }
  }
  return {
    grid: { left: 42, right: 16, top: 20, bottom: 54 },
    tooltip: { trigger: 'axis', valueFormatter: (value: number) => formatValue(value, unit) },
    xAxis: { type: 'category', data: rows.map((row) => row.label), axisLabel: { interval: 0, rotate: rows.length > 5 ? 28 : 0 } },
    yAxis: { type: 'value' },
    series: [{ type: 'bar', data: rows.map((row) => row.value), barMaxWidth: 32 }],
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
  const digits = unit === 's' || unit === 'count' ? 0 : 1
  const suffix = unit === 'count' ? '' : unit
  return `${formatNumber(value, digits)}${suffix}`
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
