<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">调度任务</h1>
        <p class="page-subtitle">后台同步、缓存预热和周期任务运行状态</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建任务</el-button>
      </el-space>
    </div>

    <div class="stat-grid">
      <div class="stat-card">
        <div class="stat-label">任务数</div>
        <div class="stat-value">{{ tasks.length }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">启用</div>
        <div class="stat-value">{{ enabledCount }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">运行中</div>
        <div class="stat-value">{{ runningCount }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">失败</div>
        <div class="stat-value">{{ failedCount }}</div>
      </div>
    </div>

    <section class="panel">
      <div class="panel-body">
        <el-table :data="tasks" v-loading="loading" border>
          <el-table-column prop="name" label="任务" min-width="170" />
          <el-table-column prop="type" label="类型" min-width="170" />
          <el-table-column label="配置摘要" min-width="260">
            <template #default="{ row }">{{ configSummary(row) }}</template>
          </el-table-column>
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <el-tag :type="statusType(row.status)">{{ statusText(row.status) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="启用" width="90">
            <template #default="{ row }">
              <el-switch v-model="row.enabled" :loading="savingID === row.id" @change="saveTask(row)" />
            </template>
          </el-table-column>
          <el-table-column label="周期" width="150">
            <template #default="{ row }">
              <el-input-number v-model="row.interval_seconds" :min="30" :max="86400" :step="30" controls-position="right" size="small" @change="saveTask(row)" />
            </template>
          </el-table-column>
          <el-table-column label="最近开始" min-width="170">
            <template #default="{ row }">{{ formatTime(row.last_started_at) }}</template>
          </el-table-column>
          <el-table-column label="最近完成" min-width="170">
            <template #default="{ row }">{{ formatTime(row.last_finished_at) }}</template>
          </el-table-column>
          <el-table-column label="耗时" width="100">
            <template #default="{ row }">{{ formatDuration(row.last_duration_ms) }}</template>
          </el-table-column>
          <el-table-column label="次数" width="110">
            <template #default="{ row }">{{ row.run_count }} / {{ row.fail_count }}</template>
          </el-table-column>
          <el-table-column label="结果" min-width="240" show-overflow-tooltip>
            <template #default="{ row }">{{ row.last_error || row.last_message || '-' }}</template>
          </el-table-column>
          <el-table-column label="操作" width="210" fixed="right">
            <template #default="{ row }">
              <el-space>
                <el-button size="small" @click="openConfig(row)">配置</el-button>
                <el-button size="small" :loading="runningID === row.id" @click="runNow(row)">执行</el-button>
                <el-button size="small" type="danger" @click="removeTask(row)">删除</el-button>
              </el-space>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </section>

    <el-dialog v-model="configDialogVisible" :title="editingTask ? '任务配置' : '新建任务'" width="860px">
      <div class="task-config">
        <div class="config-header">
          <div>
            <div class="config-title">{{ configForm.name || '新建调度任务' }}</div>
            <div class="config-subtitle">{{ taskDescriptionByType(configForm.type) }}</div>
          </div>
          <el-tag>{{ configForm.type }}</el-tag>
        </div>
        <div class="config-summary">{{ configSummaryFrom(configForm.type, parsedConfigForSummary) }}</div>
        <el-form label-width="90px">
          <div class="form-grid">
            <el-form-item label="名称">
              <el-input v-model="configForm.name" />
            </el-form-item>
            <el-form-item label="Key">
              <el-input v-model="configForm.key" />
            </el-form-item>
            <el-form-item label="类型">
              <el-select v-model="configForm.type" class="full-width" :disabled="Boolean(editingTask)" @change="handleTypeChange">
                <el-option v-for="item in taskTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
              </el-select>
            </el-form-item>
            <el-form-item label="周期">
              <el-input-number v-model="configForm.interval_seconds" :min="30" :max="86400" :step="30" controls-position="right" />
            </el-form-item>
          </div>
          <el-form-item label="启用">
            <el-switch v-model="configForm.enabled" />
          </el-form-item>
          <el-form-item label="配置 JSON">
            <el-input v-model="configText" type="textarea" :rows="14" />
          </el-form-item>
        </el-form>
        <div class="config-help">
          <div class="config-help-title">配置逻辑</div>
          <div v-for="item in configHelpByType(configForm.type)" :key="item">{{ item }}</div>
        </div>
      </div>
      <template #footer>
        <el-button @click="configDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="savingID === editingTask?.id || creating" @click="saveConfig">{{ editingTask ? '保存配置' : '创建任务' }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { createScheduledTask, deleteScheduledTask, getScheduledTasks, runScheduledTask, updateScheduledTask, type ScheduledTask } from '../api/system'

const loading = ref(false)
const savingID = ref<number>()
const runningID = ref<number>()
const creating = ref(false)
const tasks = ref<ScheduledTask[]>([])
const configDialogVisible = ref(false)
const editingTask = ref<ScheduledTask | null>(null)
const configText = ref('{}')
const configForm = reactive({
  key: '',
  name: '',
  type: 'prometheus_status_sync',
  enabled: true,
  interval_seconds: 60,
})

const taskTypeOptions = [
  { label: 'Prometheus 状态同步', value: 'prometheus_status_sync' },
  { label: '监控缓存预热', value: 'monitoring_cache_warmup' },
  { label: '平台变量采样', value: 'platform_variable_sampling' },
]

const parsedConfigForSummary = computed(() => {
  try {
    return JSON.parse(configText.value || '{}')
  } catch {
    return {}
  }
})

const enabledCount = computed(() => tasks.value.filter((item) => item.enabled).length)
const runningCount = computed(() => tasks.value.filter((item) => item.status === 'running').length)
const failedCount = computed(() => tasks.value.filter((item) => item.status === 'failed').length)

async function loadData() {
  loading.value = true
  try {
    const res = await getScheduledTasks()
    tasks.value = res.items
  } catch {
    ElMessage.error('加载调度任务失败')
  } finally {
    loading.value = false
  }
}

async function saveTask(row: ScheduledTask) {
  savingID.value = row.id
  try {
    await updateScheduledTask(row.id, {
      key: row.key,
      name: row.name,
      type: row.type,
      enabled: row.enabled,
      interval_seconds: row.interval_seconds,
      config: row.config || {},
    })
    ElMessage.success('任务已更新')
    await loadData()
  } catch {
    ElMessage.error('更新任务失败')
  } finally {
    savingID.value = undefined
  }
}

function openCreate() {
  editingTask.value = null
  configForm.type = 'prometheus_status_sync'
  configForm.key = uniqueTaskKey('prometheus_status_sync')
  configForm.name = 'Prometheus 状态同步'
  configForm.enabled = true
  configForm.interval_seconds = 60
  configText.value = JSON.stringify(defaultTaskConfig(configForm.type), null, 2)
  configDialogVisible.value = true
}

function openConfig(row: ScheduledTask) {
  editingTask.value = row
  configForm.key = row.key
  configForm.name = row.name
  configForm.type = row.type
  configForm.enabled = row.enabled
  configForm.interval_seconds = row.interval_seconds
  configText.value = JSON.stringify(row.config || defaultTaskConfig(row.type), null, 2)
  configDialogVisible.value = true
}

function handleTypeChange(type: string) {
  configText.value = JSON.stringify(defaultTaskConfig(type), null, 2)
  configForm.key = uniqueTaskKey(type)
  configForm.name = taskTypeOptions.find((item) => item.value === type)?.label || ''
}

async function saveConfig() {
  let config: Record<string, unknown>
  try {
    config = JSON.parse(configText.value || '{}')
  } catch {
    ElMessage.error('配置必须是合法 JSON')
    return
  }
  if (!configForm.key.trim() || !configForm.name.trim()) {
    ElMessage.error('名称和 Key 不能为空')
    return
  }
  const payload = {
    key: configForm.key.trim(),
    name: configForm.name.trim(),
    type: configForm.type,
    enabled: configForm.enabled,
    interval_seconds: configForm.interval_seconds,
    config,
  }
  savingID.value = editingTask.value?.id
  creating.value = !editingTask.value
  try {
    if (editingTask.value) await updateScheduledTask(editingTask.value.id, payload)
    else await createScheduledTask(payload)
    ElMessage.success(editingTask.value ? '任务配置已保存' : '任务已创建')
    configDialogVisible.value = false
    await loadData()
  } catch {
    ElMessage.error('保存任务配置失败')
  } finally {
    savingID.value = undefined
    creating.value = false
  }
}

async function runNow(row: ScheduledTask) {
  runningID.value = row.id
  try {
    const res = await runScheduledTask(row.id)
    if (res.status === 'error') {
      ElMessage.warning(res.error || '任务执行失败')
    } else {
      ElMessage.success(res.message || '任务已执行')
    }
    await loadData()
  } catch {
    ElMessage.error('执行任务失败')
  } finally {
    runningID.value = undefined
  }
}

async function removeTask(row: ScheduledTask) {
  try {
    await ElMessageBox.confirm(`确认删除调度任务 ${row.name}？`, '删除调度任务', { type: 'warning' })
    await deleteScheduledTask(row.id)
    ElMessage.success('任务已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除任务失败')
  }
}

function statusType(status: string) {
  if (status === 'success') return 'success'
  if (status === 'running') return 'warning'
  if (status === 'failed') return 'danger'
  return 'info'
}

function statusText(status: string) {
  if (status === 'success') return '成功'
  if (status === 'running') return '运行中'
  if (status === 'failed') return '失败'
  return '空闲'
}

function formatTime(value?: string) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function formatDuration(value: number) {
  if (!value) return '-'
  if (value < 1000) return `${value}ms`
  return `${(value / 1000).toFixed(1)}s`
}

function configSummary(task: ScheduledTask) {
  return configSummaryFrom(task.type, task.config || {})
}

function configSummaryFrom(type: string, config: Record<string, unknown>) {
  if (type === 'prometheus_status_sync') {
    return `数据源：${scopeText(config.data_source_ids)}；集群：${scopeText(config.cluster_ids)}；状态同步：${booleanText(config.sync_cluster_status, true)}；TTL：${numberText(config.cache_ttl_seconds, 120)}s`
  }
  if (type === 'monitoring_cache_warmup') {
    return `集群：${scopeText(config.cluster_ids)}；集群监控：${booleanText(config.warm_cluster_monitoring, true)}；节点表格：${booleanText(config.warm_node_table_metrics, false)}；TTL：${booleanText(config.use_template_cache_ttl, true) ? '模板配置' : `${numberText(config.fallback_cache_ttl_seconds, 120)}s`}`
  }
  if (type === 'platform_variable_sampling') {
    return `变量：${scopeText(config.variable_ids)}；集群：${scopeText(config.cluster_ids)}；来源：${scopeText(config.source_types)}；单变量上限：${numberText(config.max_samples_per_variable, 1000)}`
  }
  return JSON.stringify(config)
}

function taskDescriptionByType(type: string) {
  if (type === 'prometheus_status_sync') return '按配置的数据源和集群周期查询 Prometheus，刷新集群状态缓存。'
  if (type === 'monitoring_cache_warmup') return '按配置的集群提前构建监控页缓存，减少用户打开页面时的等待。'
  if (type === 'platform_variable_sampling') return '按平台变量配置周期采样变量值，写入变量样本表，供告警、分析和报表复用。'
  return '自定义后台任务。'
}

function configHelpByType(type: string) {
  if (type === 'prometheus_status_sync') {
    return [
      '执行逻辑：调度器按周期扫描启用任务，读取 data_source_ids 和 cluster_ids 后，查询对应 Prometheus 的 up/status 查询，并写入 Redis 集群状态缓存。',
      'data_source_ids: 空数组表示全部 Prometheus 数据源，填写 ID 数组表示仅同步指定数据源。',
      'cluster_ids: 空数组表示数据源绑定的全部集群，填写 ID 数组表示仅同步指定集群。',
      'sync_cluster_status: 是否刷新集群状态缓存。',
      'cache_ttl_seconds: 写入 Redis 的状态缓存 TTL。',
    ]
  }
  if (type === 'monitoring_cache_warmup') {
    return [
      '执行逻辑：调度器按周期读取 cluster_ids，调用监控页同一套后端构建逻辑，把结果提前写入 Redis，前端打开监控页时优先命中缓存。',
      'cluster_ids: 空数组表示全部集群，填写 ID 数组表示仅预热指定集群。',
      'warm_cluster_monitoring: 是否预热监控页集群健康缓存。',
      'warm_node_table_metrics: 预留开关，后续用于节点健康表格缓存预热。',
      'use_template_cache_ttl: 是否使用模板/数据源中的缓存 TTL。',
      'fallback_cache_ttl_seconds: 不使用模板 TTL 时的兜底 TTL。',
    ]
  }
  if (type === 'platform_variable_sampling') {
    return [
      '执行逻辑：调度器读取启用的平台变量，按变量自身 refresh_seconds 判断是否需要采样，然后调用变量来源适配器写入 platform_variable_samples。',
      'cluster_ids: 空数组表示全部集群，填写 ID 数组表示仅采样指定集群。',
      'variable_ids: 空数组表示全部启用变量，填写 ID 数组表示仅采样指定变量。',
      'source_types: 空数组表示全部来源，可填写 job_monitoring、node_health、transform、datasource、scheduler、promql 等来源类型；promql 表示原始 Prometheus 查询变量。',
      'max_samples_per_variable: 单个变量每个集群最多写入多少条样本，避免大表一次性写入过多。',
      'respect_variable_refresh: 是否遵守变量自身 refresh_seconds。',
      'cleanup_expired_samples: 是否清理超过变量 retention_seconds 的样本。',
    ]
  }
  return ['配置 JSON 会原样传给任务执行器。']
}

function defaultTaskConfig(type: string) {
  if (type === 'prometheus_status_sync') {
    return {
      data_source_ids: [],
      cluster_ids: [],
      sync_cluster_status: true,
      cache_ttl_seconds: 120,
    }
  }
  if (type === 'monitoring_cache_warmup') {
    return {
      cluster_ids: [],
      warm_cluster_monitoring: true,
      warm_node_table_metrics: false,
      use_template_cache_ttl: true,
      fallback_cache_ttl_seconds: 120,
    }
  }
  if (type === 'platform_variable_sampling') {
    return {
      cluster_ids: [],
      variable_ids: [],
      source_types: [],
      max_samples_per_variable: 1000,
      respect_variable_refresh: true,
      cleanup_expired_samples: true,
      cleanup_batch_size: 5000,
    }
  }
  return {}
}

function uniqueTaskKey(type: string) {
  const base = type
  if (!tasks.value.some((item) => item.key === base)) return base
  return `${base}_${Date.now()}`
}

function scopeText(value: unknown) {
  return Array.isArray(value) && value.length ? value.join(', ') : '全部'
}

function booleanText(value: unknown, fallback: boolean) {
  const next = typeof value === 'boolean' ? value : fallback
  return next ? '开启' : '关闭'
}

function numberText(value: unknown, fallback: number) {
  const next = Number(value)
  return Number.isFinite(next) && next > 0 ? next : fallback
}

onMounted(loadData)
</script>

<style scoped>
.task-config {
  display: grid;
  gap: 14px;
}

.config-header {
  display: flex;
  justify-content: space-between;
  gap: 16px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 14px;
}

.full-width {
  width: 100%;
}

.config-title {
  color: var(--ops-text);
  font-size: 16px;
  font-weight: 650;
}

.config-subtitle,
.config-summary,
.config-help {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.config-help {
  border-top: 1px solid var(--ops-border);
  padding-top: 10px;
  display: grid;
  gap: 4px;
}

.config-help-title {
  color: var(--ops-text);
  font-weight: 650;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
