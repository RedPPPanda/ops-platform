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

type AnalysisLoadScope = 'overview' | 'nodes' | 'gpus'

export function useJobArchiveAnalysis() {
  const analysisLoading = ref(false)
  const analysisDrawerVisible = ref(false)
  const analysisTab = ref<'trends' | 'nodes' | 'gpus' | 'events'>('trends')
  const analysisRangeMode = ref('24h')
  const analysisTimeRange = ref<[string, string] | null>(null)
  const selectedJob = ref<ArchiveJob | null>(null)
  const samples = ref<JobArchiveSample[]>([])
  const nodeSamples = ref<JobNodeArchiveSample[]>([])
  const nodeUtilization = ref<JobArchiveNodeUtilization | null>(null)
  const gpuDetail = ref<JobArchiveGPUDetail | null>(null)
  const analysisEvents = ref<JobArchiveEvent[]>([])
  const analysisScrollTop = ref(0)
  const loadedAnalysisScopes = ref<Record<AnalysisLoadScope, boolean>>({
    overview: false,
    nodes: false,
    gpus: false,
  })
  let analysisLoadSeq = 0

  const analysisRangeOptions = [
    { label: '近 1 小时', value: '1h' },
    { label: '近 6 小时', value: '6h' },
    { label: '近 24 小时', value: '24h' },
    { label: '作业周期', value: 'job_lifecycle' },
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

  const usesHourlyRollup = computed(() => samples.value.some((item) => item.values?.['rollup.resolution'] === '1h'))

  const executionRows = computed(() => {
    const values = selectedJob.value?.values || {}
    return [
      { key: 'job.workdir', label: '执行目录', candidates: ['job.workdir', 'workdir'] },
      { key: 'job.command', label: '执行命令', candidates: ['job.command', 'command'] },
      { key: 'job.stdout', label: '标准输出', candidates: ['job.stdout', 'stdout'] },
      { key: 'job.stderr', label: '标准错误', candidates: ['job.stderr', 'stderr'] },
    ]
      .map((item) => ({ ...item, value: displayValue(firstValue(values, item.candidates)) }))
      .filter((item) => item.value !== '-')
  })

  const sampleStats = computed(() => {
    const cpuAvg = weightedSampleAverage(samples.value, (item) => item.cpu)
    const cpuMax = maximum(samples.value.map((item) => sampleMaximum(item, 'cpu', item.cpu)))
    const allocatedCPU = maximum(samples.value.map((item) => positiveNumber(item.allocated_cpu)))
    const memoryAvg = weightedSampleAverage(samples.value, (item) => item.memory)
    const memoryMax = maximum(samples.value.map((item) => sampleMaximum(item, 'memory', item.memory)))
    const allocatedMemory = maximum(samples.value.map((item) => positiveNumber(item.allocated_memory)))
    const readMax = maximum(samples.value.map((item) => sampleMaximum(item, 'read_bps', item.read_bps)))
    const writeMax = maximum(samples.value.map((item) => sampleMaximum(item, 'write_bps', item.write_bps)))
    const gpuMemoryMax = maximum(samples.value.map((item) => sampleMaximum(item, 'gpu_memory', item.gpu_memory)))
    const gpuProcessesMax = maximum(samples.value.map((item) => sampleMaximum(item, 'gpu_processes', item.gpu_processes)))
    const gpuUsageAvg = weightedSampleAverage(samples.value, (item) => item.gpu_usage_percent)
    const gpuUsageMax = maximum(samples.value.map((item) => sampleMaximum(item, 'gpu_usage_percent', item.gpu_usage_percent)))
    return {
      cpuAvg,
      cpuMax,
      allocatedCPU,
      cpuUsageAvg: ratio(cpuAvg, allocatedCPU),
      memoryAvg,
      memoryMax,
      allocatedMemory,
      memoryUsageAvg: ratio(memoryAvg, allocatedMemory),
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
    { key: 'cpu_max', label: '峰值 CPU 使用', value: formatNumberValue(sampleStats.value.cpuMax), hint: `申请 CPU ${formatNumberValue(sampleStats.value.allocatedCPU)}` },
    { key: 'memory_avg', label: '平均内存使用', value: formatBytesValue(sampleStats.value.memoryAvg), hint: `平均利用率 ${formatPercentValue(sampleStats.value.memoryUsageAvg)}` },
    { key: 'memory_max', label: '峰值内存使用', value: formatBytesValue(sampleStats.value.memoryMax), hint: `申请内存 ${formatBytesValue(sampleStats.value.allocatedMemory)}` },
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
    analysisRangeMode.value = '24h'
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
    const seq = ++analysisLoadSeq
    analysisLoading.value = true
    resetAnalysisData()
    try {
      await loadAnalysisOverview(row, seq)
      await ensureAnalysisTabData(seq)
    } catch {
      if (isCurrentAnalysisRequest(row, seq)) {
        ElMessage.error('加载作业详细信息失败')
      }
    } finally {
      if (isCurrentAnalysisRequest(row, seq)) {
        analysisLoading.value = false
      }
    }
  }

  function resetAnalysisData() {
    samples.value = []
    nodeSamples.value = []
    nodeUtilization.value = null
    gpuDetail.value = null
    analysisEvents.value = []
    loadedAnalysisScopes.value = {
      overview: false,
      nodes: false,
      gpus: false,
    }
  }

  async function loadAnalysisOverview(row: ArchiveJob, seq: number) {
    const params = analysisQueryParams(row, analysisSampleLimit())
    const [sampleRes, eventRes] = await Promise.all([
      getJobArchiveSamples(params),
      getJobArchiveEvents({ page: 1, page_size: 200, cluster_id: row.cluster_id, job_id: row.job_id }),
    ])
    if (!isCurrentAnalysisRequest(row, seq)) return
    samples.value = sampleRes.items
    analysisEvents.value = eventRes.items
    loadedAnalysisScopes.value.overview = true
  }

  async function ensureAnalysisTabData(seq = analysisLoadSeq) {
    const row = selectedJob.value
    if (!row) return
    if (analysisTab.value === 'nodes' && !loadedAnalysisScopes.value.nodes) {
      await loadNodeAnalysis(row, seq)
    }
    if (analysisTab.value === 'gpus' && !loadedAnalysisScopes.value.gpus) {
      await loadGPUAnalysis(row, seq)
    }
  }

  async function loadNodeAnalysis(row: ArchiveJob, seq: number) {
    analysisLoading.value = true
    try {
      const params = analysisQueryParams(row, nodeSampleLimit())
      const [nodeSampleRes, nodeUtilizationRes] = await Promise.all([
        getJobArchiveNodeSamples(params),
        getJobArchiveNodeUtilization(params),
      ])
      if (!isCurrentAnalysisRequest(row, seq)) return
      nodeSamples.value = nodeSampleRes.items
      nodeUtilization.value = nodeUtilizationRes
      loadedAnalysisScopes.value.nodes = true
    } catch {
      if (isCurrentAnalysisRequest(row, seq)) {
        ElMessage.error('加载节点占用失败')
      }
    } finally {
      if (isCurrentAnalysisRequest(row, seq)) {
        analysisLoading.value = false
      }
    }
  }

  async function loadGPUAnalysis(row: ArchiveJob, seq: number) {
    analysisLoading.value = true
    try {
      const params = analysisQueryParams(row, analysisSampleLimit())
      const detail = await getJobArchiveGPUDetail(params)
      if (!isCurrentAnalysisRequest(row, seq)) return
      gpuDetail.value = detail
      loadedAnalysisScopes.value.gpus = true
    } catch {
      if (isCurrentAnalysisRequest(row, seq)) {
        ElMessage.error('加载 GPU 占用失败')
      }
    } finally {
      if (isCurrentAnalysisRequest(row, seq)) {
        analysisLoading.value = false
      }
    }
  }

  function analysisQueryParams(row: ArchiveJob, limit: number) {
    return {
      cluster_id: row.cluster_id,
      job_id: row.job_id,
      limit,
      from: analysisTimeRange.value?.[0],
      to: analysisTimeRange.value?.[1],
    }
  }

  function analysisSampleLimit() {
    if (analysisRangeMode.value === 'job_lifecycle') return 5000
    return 2400
  }

  function nodeSampleLimit() {
    if (analysisRangeMode.value === 'job_lifecycle') return 8000
    return 5000
  }

  function isCurrentAnalysisRequest(row: ArchiveJob, seq: number) {
    return analysisLoadSeq === seq && selectedJob.value?.cluster_id === row.cluster_id && selectedJob.value?.job_id === row.job_id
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
    ensureAnalysisTabData()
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
    usesHourlyRollup,
  }
}

function sampleWeight(item: JobArchiveSample) {
  const value = Number(item.values?.['rollup.sample_count'])
  return Number.isFinite(value) && value > 0 ? value : 1
}

function weightedSampleAverage(items: JobArchiveSample[], valueOf: (item: JobArchiveSample) => unknown) {
  let total = 0
  let weightTotal = 0
  for (const item of items) {
    const value = Number(valueOf(item))
    if (!Number.isFinite(value)) continue
    const weight = sampleWeight(item)
    total += value * weight
    weightTotal += weight
  }
  return weightTotal > 0 ? total / weightTotal : undefined
}

function sampleMaximum(item: JobArchiveSample, key: string, fallback: unknown) {
  const rollupValue = Number(item.values?.[`rollup.${key}_max`])
  if (Number.isFinite(rollupValue)) return rollupValue
  const value = Number(fallback)
  return Number.isFinite(value) ? value : undefined
}

function firstValue(values: Record<string, unknown>, keys: string[]) {
  for (const key of keys) {
    const value = values[key]
    if (value !== undefined && value !== null && value !== '') return value
  }
  return undefined
}
