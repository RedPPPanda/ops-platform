import { computed, nextTick, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import {
  getJobArchiveEvents,
  getJobArchiveGPUDetail,
  getJobArchiveNodeSamples,
  getJobArchiveNodeUtilization,
  getJobArchiveSamples,
  type JobArchiveEvent,
  type JobArchiveGPUDetail,
  type JobArchiveNodeUtilization,
  type JobArchiveSample,
  type JobNodeArchiveSample,
} from '../../api/jobArchive'
import {
  average,
  defaultAnalysisTimeRange,
  displayValue,
  formatBytesValue,
  formatNumberValue,
  formatPercentValue,
  maximum,
  normalizeTrendSample,
  positiveNumber,
  rangeForMode,
  rangeMetricPanel,
  ratio,
  validTime,
} from './display'
import type { ArchiveJob } from './types'

export function useJobArchiveAnalysis() {
  const analysisLoading = ref(false)
  const analysisDrawerVisible = ref(false)
  const analysisTab = ref<'trends' | 'nodes' | 'gpus' | 'events'>('trends')
  const analysisRangeMode = ref('job_lifecycle')
  const analysisTimeRange = ref<[string, string] | null>(null)
  const selectedJob = ref<ArchiveJob | null>(null)
  const samples = ref<JobArchiveSample[]>([])
  const nodeSamples = ref<JobNodeArchiveSample[]>([])
  const nodeUtilization = ref<JobArchiveNodeUtilization | null>(null)
  const gpuDetail = ref<JobArchiveGPUDetail | null>(null)
  const analysisEvents = ref<JobArchiveEvent[]>([])
  const analysisScrollTop = ref(0)

  const analysisRangeOptions = [
    { label: '作业周期', value: 'job_lifecycle' },
    { label: '近 1 小时', value: '1h' },
    { label: '近 6 小时', value: '6h' },
    { label: '近 24 小时', value: '24h' },
    { label: '自定义', value: 'custom' },
  ]
  const analysisTabOptions = [
    { label: '资源趋势', value: 'trends' },
    { label: '节点占用', value: 'nodes' },
    { label: 'GPU 占用', value: 'gpus' },
    { label: '事件流水', value: 'events' },
  ]

  const latestNodeRows = computed(() => {
    const latest = new Map<string, JobNodeArchiveSample>()
    for (const item of nodeSamples.value) {
      const previous = latest.get(item.node)
      if (!previous || new Date(item.observed_at).getTime() >= new Date(previous.observed_at).getTime()) {
        latest.set(item.node, item)
      }
    }
    return Array.from(latest.values()).sort((a, b) => a.node.localeCompare(b.node))
  })

  const trendSamples = computed(() =>
    samples.value
      .filter((item) => validTime(item.observed_at))
      .map((item) => normalizeTrendSample(item)),
  )

  const executionRows = computed(() => {
    const values = selectedJob.value?.values || {}
    return [
      { key: 'job.workdir', label: '执行目录' },
      { key: 'job.command', label: '执行命令' },
      { key: 'job.stdout', label: '标准输出' },
      { key: 'job.stderr', label: '标准错误' },
    ]
      .map((item) => ({ ...item, value: displayValue(values[item.key]) }))
      .filter((item) => item.value !== '-')
  })

  const sampleStats = computed(() => {
    const cpuAvg = average(samples.value.map((item) => item.cpu))
    const cpuMax = maximum(samples.value.map((item) => item.cpu))
    const allocatedCPUAvg = average(samples.value.map((item) => item.allocated_cpu))
    const memoryAvg = average(samples.value.map((item) => item.memory))
    const memoryMax = maximum(samples.value.map((item) => item.memory))
    const allocatedMemoryAvg = average(samples.value.map((item) => positiveNumber(item.allocated_memory)))
    const readMax = maximum(samples.value.map((item) => item.read_bps))
    const writeMax = maximum(samples.value.map((item) => item.write_bps))
    const gpuMemoryMax = maximum(samples.value.map((item) => item.gpu_memory))
    const gpuProcessesMax = maximum(samples.value.map((item) => item.gpu_processes))
    const gpuUsageAvg = average(samples.value.map((item) => item.gpu_usage_percent))
    const gpuUsageMax = maximum(samples.value.map((item) => item.gpu_usage_percent))
    return {
      cpuAvg,
      cpuMax,
      allocatedCPUAvg,
      cpuUsageAvg: ratio(cpuAvg, allocatedCPUAvg),
      memoryAvg,
      memoryMax,
      allocatedMemoryAvg,
      memoryUsageAvg: ratio(memoryAvg, allocatedMemoryAvg),
      readMax,
      writeMax,
      gpuMemoryMax,
      gpuProcessesMax,
      gpuUsageAvg,
      gpuUsageMax,
    }
  })

  const resourceSummaryRows = computed(() => [
    { key: 'cpu_avg', label: '平均 CPU 使用', value: formatNumberValue(sampleStats.value.cpuAvg), hint: `平均利用率 ${formatPercentValue(sampleStats.value.cpuUsageAvg)}` },
    { key: 'cpu_max', label: '峰值 CPU 使用', value: formatNumberValue(sampleStats.value.cpuMax), hint: `平均申请 ${formatNumberValue(sampleStats.value.allocatedCPUAvg)}` },
    { key: 'memory_avg', label: '平均内存使用', value: formatBytesValue(sampleStats.value.memoryAvg), hint: `平均利用率 ${formatPercentValue(sampleStats.value.memoryUsageAvg)}` },
    { key: 'memory_max', label: '峰值内存使用', value: formatBytesValue(sampleStats.value.memoryMax), hint: `平均申请 ${formatBytesValue(sampleStats.value.allocatedMemoryAvg)}` },
    { key: 'gpu_usage', label: '任务 GPU 利用率', value: formatPercentValue(sampleStats.value.gpuUsageAvg), hint: `峰值 ${formatPercentValue(sampleStats.value.gpuUsageMax)}` },
    { key: 'gpu_max', label: 'GPU 占用峰值', value: `${formatBytesValue(sampleStats.value.gpuMemoryMax)} / ${formatNumberValue(sampleStats.value.gpuProcessesMax)}`, hint: '显存 / 进程' },
  ])

  const nodeUtilizationPanels = computed(() => (nodeUtilization.value?.metrics || [])
    .filter((metric) => metric.status === 'normal' && metric.series.length)
    .map((metric) => rangeMetricPanel(metric)))

  const gpuDetailRows = computed(() => gpuDetail.value?.rows || [])
  const gpuDetailColumns = computed(() => gpuDetail.value?.columns || [])

  async function openJobAnalysis(row: ArchiveJob) {
    selectedJob.value = row
    analysisDrawerVisible.value = true
    analysisLoading.value = true
    analysisTab.value = 'trends'
    analysisRangeMode.value = 'job_lifecycle'
    analysisTimeRange.value = defaultAnalysisTimeRange(row)
    await loadJobAnalysis(row)
  }

  async function reloadJobAnalysis() {
    if (!selectedJob.value) return
    if (analysisRangeMode.value !== 'custom') {
      analysisTimeRange.value = rangeForMode(selectedJob.value, analysisRangeMode.value)
    }
    await loadJobAnalysis(selectedJob.value)
  }

  async function onAnalysisTimeRangeChange() {
    analysisRangeMode.value = 'custom'
    await reloadJobAnalysis()
  }

  async function loadJobAnalysis(row: ArchiveJob) {
    analysisLoading.value = true
    samples.value = []
    nodeSamples.value = []
    nodeUtilization.value = null
    gpuDetail.value = null
    analysisEvents.value = []
    try {
      const params = {
        cluster_id: row.cluster_id,
        job_id: row.job_id,
        limit: 5000,
        from: analysisTimeRange.value?.[0],
        to: analysisTimeRange.value?.[1],
      }
      const [sampleRes, nodeSampleRes, nodeUtilizationRes, gpuDetailRes, eventRes] = await Promise.all([
        getJobArchiveSamples(params),
        getJobArchiveNodeSamples(params),
        getJobArchiveNodeUtilization(params),
        getJobArchiveGPUDetail(params),
        getJobArchiveEvents({ page: 1, page_size: 200, cluster_id: row.cluster_id, job_id: row.job_id }),
      ])
      samples.value = sampleRes.items
      nodeSamples.value = nodeSampleRes.items
      nodeUtilization.value = nodeUtilizationRes
      gpuDetail.value = gpuDetailRes
      analysisEvents.value = eventRes.items
    } catch {
      ElMessage.error('加载作业详细信息失败')
    } finally {
      analysisLoading.value = false
    }
  }

  function analysisScrollContainer() {
    return document.querySelector('.job-analysis-drawer .el-drawer__body') as HTMLElement | null
  }

  function rememberAnalysisScroll() {
    analysisScrollTop.value = analysisScrollContainer()?.scrollTop || 0
  }

  function restoreAnalysisScroll() {
    const top = analysisScrollTop.value
    nextTick(() => {
      const container = analysisScrollContainer()
      if (!container) return
      container.scrollTop = top
      window.requestAnimationFrame(() => {
        container.scrollTop = top
      })
    })
  }

  watch(analysisTab, () => {
    restoreAnalysisScroll()
  }, { flush: 'post' })

  return {
    analysisDrawerVisible,
    analysisEvents,
    analysisLoading,
    analysisRangeMode,
    analysisRangeOptions,
    analysisTab,
    analysisTabOptions,
    analysisTimeRange,
    executionRows,
    gpuDetail,
    gpuDetailColumns,
    gpuDetailRows,
    latestNodeRows,
    nodeSamples,
    nodeUtilizationPanels,
    onAnalysisTimeRangeChange,
    openJobAnalysis,
    reloadJobAnalysis,
    rememberAnalysisScroll,
    resourceSummaryRows,
    restoreAnalysisScroll,
    samples,
    selectedJob,
    trendSamples,
  }
}
