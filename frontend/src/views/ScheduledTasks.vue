<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">调度任务</h1>
        <p class="page-subtitle">通过显式配置管理后台同步、缓存预热和周期任务</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button @click="triggerImport">导入配置</el-button>
        <el-button :disabled="!tasks.length" @click="exportTasks">导出配置</el-button>
        <el-button type="primary" :disabled="!hasPrometheusDataSources" @click="openCreate">新建配置</el-button>
      </el-space>
    </div>

    <el-alert
      v-if="!hasPrometheusDataSources"
      type="warning"
      :closable="false"
      show-icon
      title="当前没有 Prometheus 数据源"
      description="调度任务依赖数据源才能产生有效工作；没有导入的配置包或没有 Prometheus 数据源时，任务不会自动生成。"
    />

    <div class="stat-grid">
      <div class="stat-card">
        <div class="stat-label">任务数</div>
        <div class="stat-value">{{ tasks.length }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">Prometheus 数据源</div>
        <div class="stat-value">{{ prometheusDataSourceCount }}</div>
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
        <el-tabs v-model="activeTaskView">
          <el-tab-pane label="配置定义" name="definition">
            <el-table :data="tasks" v-loading="loading" border>
              <el-table-column prop="name" label="任务" min-width="170" />
              <el-table-column prop="key" label="Key" min-width="190" show-overflow-tooltip />
              <el-table-column prop="type" label="类型" min-width="170" />
              <el-table-column label="数据源/范围" min-width="260">
                <template #default="{ row }">{{ scopeSummary(row.type, row.config || {}) }}</template>
              </el-table-column>
              <el-table-column label="依赖配置" min-width="220">
                <template #default="{ row }">
                  <ScheduledTaskDependencyTags :items="row.dependencies || []" />
                </template>
              </el-table-column>
              <el-table-column label="配置摘要" min-width="340" show-overflow-tooltip>
                <template #default="{ row }">{{ configSummary(row) }}</template>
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
              <el-table-column label="操作" width="150" fixed="right">
                <template #default="{ row }">
                  <el-space>
                    <el-button size="small" @click="openConfig(row)">配置</el-button>
                    <el-button size="small" type="danger" @click="removeTask(row)">删除</el-button>
                  </el-space>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>
          <el-tab-pane label="运行状态" name="runtime">
            <el-table :data="tasks" v-loading="loading" border>
              <el-table-column prop="name" label="任务" min-width="170" />
              <el-table-column prop="key" label="Key" min-width="190" show-overflow-tooltip />
              <el-table-column label="状态" width="110">
                <template #default="{ row }">
                  <el-tag :type="statusType(row.status)">{{ statusText(row.status) }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="依赖状态" min-width="240">
                <template #default="{ row }">
                  <ScheduledTaskDependencyTags :items="row.dependencies || []" status-mode empty-text="无外部配置依赖" effect="light" />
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
              <el-table-column label="结果" min-width="280" show-overflow-tooltip>
                <template #default="{ row }">{{ row.last_error || row.last_message || '-' }}</template>
              </el-table-column>
              <el-table-column label="操作" width="100" fixed="right">
                <template #default="{ row }">
                  <el-button size="small" :loading="runningID === row.id" @click="runNow(row)">执行</el-button>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>
        </el-tabs>
      </div>
    </section>

    <input ref="importInput" class="hidden-input" type="file" accept="application/json" @change="handleImportFile" />

    <el-dialog v-model="configDialogVisible" :title="editingTask ? '配置编辑' : '新建配置'" width="920px">
      <div class="task-config">
        <div class="config-header">
          <div>
            <div class="config-title">{{ configForm.name || '新建调度配置' }}</div>
          </div>
          <el-tag>{{ configForm.type }}</el-tag>
        </div>
        <el-form label-width="140px">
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

          <ScheduledTaskSourceSection :draft="taskDraft" :scope="taskScope" :data-sources="dataSources" :clusters="clusterOptions" />

          <ScheduledTaskQuerySection
            :task-type="configForm.type"
            :draft="taskDraft"
            :scope="taskScope"
            :platform-variables="platformVariableOptions"
            :source-types="sourceTypeOptions"
            :usages="usageOptions"
          />

          <ScheduledTaskExecutionSection :task-type="configForm.type" :draft="taskDraft" :transform-options="transformOptions" :sink-kind-options="sinkKindOptions" />
        </el-form>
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
import { getClusters, type ClusterItem } from '../api/assets'
import { getDataSources, type DataSourceItem } from '../api/datasources'
import { getPlatformVariables, type PlatformVariableItem } from '../api/platformVariables'
import {
  createScheduledTask,
  deleteScheduledTask,
  exportScheduledTasks,
  getScheduledTaskTypes,
  getScheduledTasks,
  importScheduledTasks,
  runScheduledTask,
  updateScheduledTask,
  validateScheduledTask,
  type ScheduledTask,
  type ScheduledTaskPayload,
  type ScheduledTaskTypeMetadata,
} from '../api/system'
import ScheduledTaskDependencyTags from '../modules/scheduledTasks/ScheduledTaskDependencyTags.vue'
import ScheduledTaskExecutionSection from '../modules/scheduledTasks/ScheduledTaskExecutionSection.vue'
import ScheduledTaskQuerySection from '../modules/scheduledTasks/ScheduledTaskQuerySection.vue'
import ScheduledTaskSourceSection from '../modules/scheduledTasks/ScheduledTaskSourceSection.vue'
import { configSummaryFrom, scopeSummary } from '../modules/scheduledTasks/taskConfig'
import { sinkKindOptions, sourceTypeOptions, staticTaskTypeOptions, transformOptions, usageOptions, type ScheduledTaskType } from '../modules/scheduledTasks/taskTypes'
import { useScheduledTaskDraft } from '../modules/scheduledTasks/useScheduledTaskDraft'

const loading = ref(false)
const savingID = ref<number>()
const runningID = ref<number>()
const creating = ref(false)
const activeTaskView = ref<'definition' | 'runtime'>('definition')
const tasks = ref<ScheduledTask[]>([])
const taskTypes = ref<ScheduledTaskTypeMetadata[]>([])
const { taskDraft, taskScope, hydrateTaskDraft, buildTaskConfig, taskTypeDefaultInterval } = useScheduledTaskDraft(taskTypes)
const dataSources = ref<DataSourceItem[]>([])
const clusters = ref<ClusterItem[]>([])
const platformVariables = ref<PlatformVariableItem[]>([])
const configDialogVisible = ref(false)
const editingTask = ref<ScheduledTask | null>(null)
const importInput = ref<HTMLInputElement | null>(null)
const configForm = reactive<{
  key: string
  name: string
  type: ScheduledTaskType
  enabled: boolean
  interval_seconds: number
}>({
  key: '',
  name: '',
  type: 'prometheus_status_sync',
  enabled: true,
  interval_seconds: 60,
})

const prometheusDataSourceCount = computed(() => dataSources.value.filter((item) => item.type === 'prometheus').length)
const hasPrometheusDataSources = computed(() => prometheusDataSourceCount.value > 0)
const taskTypeOptions = computed(() => {
  if (!taskTypes.value.length) return staticTaskTypeOptions
  return taskTypes.value.map((item) => ({ label: item.label || item.type, value: item.type }))
})
const enabledCount = computed(() => tasks.value.filter((item) => item.enabled).length)
const runningCount = computed(() => tasks.value.filter((item) => item.status === 'running').length)
const failedCount = computed(() => tasks.value.filter((item) => item.status === 'failed').length)
const clusterOptions = computed(() => [...clusters.value].sort((left, right) => clusterOptionLabel(left).localeCompare(clusterOptionLabel(right), 'zh-Hans-CN')))
const platformVariableOptions = computed(() =>
  [...platformVariables.value].sort((left, right) => {
    const leftScore = left.priority || 0
    const rightScore = right.priority || 0
    if (leftScore !== rightScore) return leftScore - rightScore
    return `${left.key}`.localeCompare(`${right.key}`, 'zh-Hans-CN')
  }),
)

async function loadData() {
  loading.value = true
  try {
    const taskRes = await getScheduledTasks()
    tasks.value = taskRes.items
    try {
      const taskTypeRes = await getScheduledTaskTypes()
      taskTypes.value = taskTypeRes.items
    } catch {
      taskTypes.value = []
    }
    try {
      const dataSourceRes = await getDataSources({ page: 1, page_size: 200, type: 'prometheus' })
      dataSources.value = dataSourceRes.items
    } catch {
      dataSources.value = []
    }
    try {
      const clusterRes = await getClusters({ page: 1, page_size: 500 })
      clusters.value = clusterRes.items
    } catch {
      clusters.value = []
    }
    try {
      const variableRes = await getPlatformVariables({ page: 1, page_size: 500, enabled: true })
      platformVariables.value = variableRes.items
    } catch {
      platformVariables.value = []
    }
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
  if (!hasPrometheusDataSources.value) {
    ElMessage.warning('请先添加 Prometheus 数据源，再创建调度任务')
    return
  }
  editingTask.value = null
  configForm.type = 'prometheus_status_sync'
  configForm.key = ''
  configForm.name = ''
  configForm.enabled = true
  configForm.interval_seconds = taskTypeDefaultInterval(configForm.type, 60)
  hydrateTaskDraft(configForm.type)
  configDialogVisible.value = true
}

function openConfig(row: ScheduledTask) {
  editingTask.value = row
  configForm.key = row.key
  configForm.name = row.name
  configForm.type = row.type as ScheduledTaskType
  configForm.enabled = row.enabled
  configForm.interval_seconds = row.interval_seconds
  hydrateTaskDraft(row.type as ScheduledTaskType, row.config || {})
  configDialogVisible.value = true
}

function handleTypeChange() {
  if (!editingTask.value) {
    configForm.interval_seconds = taskTypeDefaultInterval(configForm.type, configForm.interval_seconds || 60)
  }
  hydrateTaskDraft(configForm.type)
}

async function saveConfig() {
  if (!configForm.key.trim() || !configForm.name.trim()) {
    ElMessage.error('名称和 Key 不能为空')
    return
  }
  if (taskScope.source === 'selected' && taskDraft.source.data_source_keys.length === 0) {
    ElMessage.error('请至少选择一个 Prometheus 数据源')
    return
  }
  if (taskScope.cluster === 'selected' && taskDraft.source.cluster_codes.length === 0) {
    ElMessage.error('请至少选择一个集群')
    return
  }
  if (configForm.type === 'platform_variable_sampling' || configForm.type === 'alert_rule_evaluation') {
    if (taskScope.variables === 'selected' && taskDraft.query.variable_keys.length === 0) {
      ElMessage.error('请至少选择一个平台参数')
      return
    }
  }
  if (configForm.type === 'platform_variable_sampling') {
    if (taskScope.sourceTypes === 'selected' && taskDraft.query.source_types.length === 0) {
      ElMessage.error('请至少选择一个来源类型')
      return
    }
    if (taskScope.usages === 'selected' && taskDraft.query.usages.length === 0) {
      ElMessage.error('请至少选择一个用途')
      return
    }
  }
  if (configForm.type === 'prometheus_status_sync' && !taskDraft.query.template.trim()) {
    ElMessage.error('请填写 PromQL 模板')
    return
  }
  const payload = {
    key: configForm.key.trim(),
    name: configForm.name.trim(),
    type: configForm.type,
    enabled: configForm.enabled,
    interval_seconds: configForm.interval_seconds,
    config: buildTaskConfig(configForm.type),
  }
  savingID.value = editingTask.value?.id
  creating.value = !editingTask.value
  try {
    const validation = await validateScheduledTask(payload)
    if (!validation.valid) {
      ElMessage.error(validation.error || '任务配置校验失败')
      return
    }
    const normalizedPayload = {
      ...payload,
      config: validation.normalized_config || payload.config,
    }
    if (editingTask.value) await updateScheduledTask(editingTask.value.id, normalizedPayload)
    else await createScheduledTask(normalizedPayload)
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

function triggerImport() {
  importInput.value?.click()
}

async function handleImportFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  try {
    const text = await file.text()
    const raw = JSON.parse(text)
    const items = normalizeTaskPackage(raw)
    if (items.length === 0) {
      ElMessage.warning('未找到可导入的任务配置')
      return
    }
    const res = await importScheduledTasks({ items })
    const imported = Number(res.imported || 0)
    if (imported === 0) {
      ElMessage.warning('未找到可导入的任务配置')
      return
    }
    ElMessage.success(`已导入 ${imported} 个任务配置`)
    await loadData()
  } catch {
    ElMessage.error('导入配置失败')
  }
}

async function exportTasks() {
  try {
    const res = await exportScheduledTasks()
    const payload = JSON.stringify(res.items || [], null, 2)
    const blob = new Blob([payload], { type: 'application/json;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = 'scheduled-tasks-config.json'
    link.click()
    URL.revokeObjectURL(url)
  } catch {
    ElMessage.error('导出配置失败')
  }
}

function normalizeTaskPackage(raw: unknown): ScheduledTaskPayload[] {
  const items = Array.isArray(raw) ? raw : (raw as { items?: unknown } | null | undefined)?.items
  if (!Array.isArray(items)) return []
  return items
    .map((item) => {
      if (!item || typeof item !== 'object') return null
      const record = item as Record<string, unknown>
      const key = String(record.key || '').trim()
      const name = String(record.name || '').trim()
      const type = String(record.type || '').trim()
      if (!key || !name || !type) return null
      return {
        key,
        name,
        type,
        enabled: Boolean(record.enabled ?? true),
        interval_seconds: Number(record.interval_seconds || 60),
        config: record.config && typeof record.config === 'object' ? (record.config as Record<string, unknown>) : {},
      }
    })
    .filter((item): item is ScheduledTaskPayload => Boolean(item))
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
  if (status === 'degraded') return 'warning'
  if (status === 'failed') return 'danger'
  return 'info'
}

function statusText(status: string) {
  if (status === 'success') return '成功'
  if (status === 'running') return '运行中'
  if (status === 'degraded') return '需观察'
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

function clusterOptionLabel(item: ClusterItem) {
  const prefix = item.code || item.name || `#${item.id}`
  const suffix = item.name && item.name !== item.code ? ` · ${item.name}` : ''
  return `${prefix}${suffix}`
}

onMounted(loadData)
</script>

<style scoped>
.hidden-input {
  display: none;
}

.task-config {
  display: grid;
  gap: 14px;
}

.config-header {
  display: flex;
  justify-content: space-between;
  gap: 16px;
  align-items: center;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px 16px;
}

.task-config :deep(.el-form-item) {
  min-width: 0;
  margin-bottom: 10px;
}

.task-config :deep(.el-form-item__label) {
  white-space: nowrap;
  line-height: 1.2;
}

.task-config :deep(.el-form-item__content) {
  min-width: 0;
}

.full-width {
  width: 100%;
}

.label-with-tip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  white-space: nowrap;
}

.label-tip-icon {
  color: var(--el-text-color-secondary);
  cursor: help;
  font-size: 14px;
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
