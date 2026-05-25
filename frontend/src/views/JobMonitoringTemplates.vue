<template>
  <section class="panel">
    <div class="table-toolbar">
      <el-select v-model="selectedTemplateID" placeholder="选择作业监控模板" filterable class="template-select" @change="loadTemplateConfig">
        <el-option v-for="template in templates" :key="template.id" :label="template.name" :value="template.id" />
      </el-select>
      <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
      <el-button type="primary" :loading="saving" :disabled="!currentTemplate" @click="saveConfig">保存配置</el-button>
    </div>

    <div class="panel-body">
      <el-empty v-if="!currentTemplate" description="暂无作业监控模板" />
      <el-tabs v-else v-model="editorMode" class="config-tabs" @tab-change="handleEditorTabChange">
        <el-tab-pane label="可视化配置" name="visual">
          <div class="job-config">
            <div class="form-grid">
              <el-form-item label="疑似闲置阈值">
                <el-input-number v-model="config.idle_cpu_usage_percent" :min="0" :max="100" :step="1" controls-position="right" @change="syncVisualToJSON" />
                <span class="unit-text">% CPU 申请量</span>
              </el-form-item>
              <el-form-item label="疑似超额阈值">
                <el-input-number v-model="config.overloaded_cpu_usage_percent" :min="100" :max="1000" :step="10" controls-position="right" @change="syncVisualToJSON" />
                <span class="unit-text">% CPU 申请量</span>
              </el-form-item>
              <el-form-item label="内存未限制">
                <el-switch v-model="config.show_unbounded_memory" active-text="显示" inactive-text="隐藏" @change="syncVisualToJSON" />
              </el-form-item>
            </div>

            <div class="column-toolbar">
              <el-button size="small" type="primary" @click="addColumn">新增字段</el-button>
              <el-button size="small" @click="restoreDefaultColumns">恢复默认字段</el-button>
            </div>
            <el-table :data="config.columns" border size="small">
              <el-table-column prop="enabled" label="显示" width="90">
                <template #default="{ row }"><el-switch v-model="row.enabled" @change="syncVisualToJSON" /></template>
              </el-table-column>
              <el-table-column prop="key" label="字段" min-width="180" sortable>
                <template #default="{ row }">
                  <el-select v-model="row.key" filterable allow-create default-first-option class="full-width" @change="handleColumnKeyChange(row)">
                    <el-option v-for="item in knownColumnOptions" :key="item.key" :label="`${item.key} / ${item.title}`" :value="item.key" />
                  </el-select>
                </template>
              </el-table-column>
              <el-table-column prop="title" label="显示名称" min-width="180">
                <template #default="{ row }"><el-input v-model="row.title" @input="syncVisualToJSON" /></template>
              </el-table-column>
              <el-table-column label="操作" width="90">
                <template #default="{ $index }"><el-button size="small" type="danger" @click="removeColumn($index)">删除</el-button></template>
              </el-table-column>
            </el-table>
          </div>
        </el-tab-pane>
        <el-tab-pane label="JSON" name="json">
          <el-input v-model="configText" type="textarea" :rows="22" @change="syncJSONToVisual" />
        </el-tab-pane>
      </el-tabs>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getMetricTemplates, updateMetricTemplate, type MetricTemplateItem } from '../api/metricTemplates'

interface JobColumnConfig {
  key: string
  title: string
  enabled: boolean
}

interface JobConfig {
  idle_cpu_usage_percent: number
  overloaded_cpu_usage_percent: number
  show_unbounded_memory: boolean
  columns: JobColumnConfig[]
}

const loading = ref(false)
const saving = ref(false)
const templates = ref<MetricTemplateItem[]>([])
const selectedTemplateID = ref<number>()
const knownColumnOptions = [
  'job_id',
  'user',
  'job_name',
  'state',
  'health',
  'nodes',
  'programs',
  'partition',
  'roles',
  'cpu',
  'allocated_cpu',
  'cpu_usage_percent',
  'memory',
  'read_bps',
  'write_bps',
  'processes',
  'allocated_gpu',
  'gpu_usage_percent',
  'gpu_memory',
  'gpu_processes',
  'gpu_identity',
  'observed_at',
].map((key) => ({ key, title: defaultColumnTitle(key) }))
const config = reactive<JobConfig>(defaultConfig())
const configText = ref('')
const editorMode = ref<'visual' | 'json'>('visual')

const currentTemplate = computed(() => templates.value.find((item) => item.id === selectedTemplateID.value))

async function loadData() {
  loading.value = true
  try {
    const response = await getMetricTemplates({ page: 1, page_size: 100, type: 'job_panel' })
    templates.value = response.items
    if (!selectedTemplateID.value || !templates.value.some((item) => item.id === selectedTemplateID.value)) {
      selectedTemplateID.value = templates.value[0]?.id
    }
    loadTemplateConfig()
  } catch {
    ElMessage.error('加载作业监控配置失败')
  } finally {
    loading.value = false
  }
}

function loadTemplateConfig() {
  const template = currentTemplate.value
  Object.assign(config, normalizeConfig(template?.config?.job_monitoring))
  syncVisualToJSON()
}

async function saveConfig() {
  const template = currentTemplate.value
  if (!template) return
  const nextJobConfig = editorMode.value === 'json' ? parseJSONConfig() : serializedConfig()
  if (!nextJobConfig) return
  saving.value = true
  try {
    await updateMetricTemplate(template.id, {
      name: template.name,
      type: template.type,
      enabled: template.enabled,
      description: template.description,
      config: {
        ...(template.config || {}),
        job_monitoring: nextJobConfig,
      },
    })
    ElMessage.success('作业监控配置已保存')
    await loadData()
  } catch {
    ElMessage.error('保存作业监控配置失败')
  } finally {
    saving.value = false
  }
}

function syncVisualToJSON() {
  configText.value = JSON.stringify(serializedConfig(), null, 2)
}

function syncJSONToVisual() {
  const parsed = parseJSONConfig()
  if (!parsed) return false
  Object.assign(config, normalizeConfig(parsed))
  return true
}

function parseJSONConfig() {
  try {
    const parsed = JSON.parse(configText.value || '{}')
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      ElMessage.error('作业监控配置必须是 JSON 对象')
      return undefined
    }
    return parsed as Record<string, unknown>
  } catch {
    ElMessage.error('作业监控配置必须是合法 JSON')
    return undefined
  }
}

function serializedConfig() {
  return {
    idle_cpu_usage_percent: config.idle_cpu_usage_percent,
    overloaded_cpu_usage_percent: config.overloaded_cpu_usage_percent,
    show_unbounded_memory: config.show_unbounded_memory,
    columns: config.columns.map((item) => ({ key: item.key, title: item.title, enabled: item.enabled })),
  }
}

function normalizeConfig(raw: unknown): JobConfig {
  const source = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const defaults = defaultConfig()
  return {
    idle_cpu_usage_percent: normalizedNumber(source.idle_cpu_usage_percent, defaults.idle_cpu_usage_percent),
    overloaded_cpu_usage_percent: normalizedNumber(source.overloaded_cpu_usage_percent, defaults.overloaded_cpu_usage_percent),
    show_unbounded_memory: typeof source.show_unbounded_memory === 'boolean' ? source.show_unbounded_memory : defaults.show_unbounded_memory,
    columns: normalizeColumns(Array.isArray(source.columns) ? source.columns : defaultColumns()),
  }
}

function normalizeColumns(rawColumns: unknown[]) {
  const columns: JobColumnConfig[] = []
  for (const raw of rawColumns) {
    if (!raw || typeof raw !== 'object') continue
    const item = raw as Record<string, unknown>
    const key = String(item.key || '')
    if (!key) continue
    columns.push({
      key,
      title: String(item.title || defaultColumnTitle(key)),
      enabled: item.enabled !== false,
    })
  }
  return columns.length ? columns : defaultColumns()
}

function normalizedNumber(value: unknown, fallback: number) {
  const next = Number(value)
  return Number.isFinite(next) ? next : fallback
}

function defaultConfig(): JobConfig {
  return {
    idle_cpu_usage_percent: 10,
    overloaded_cpu_usage_percent: 120,
    show_unbounded_memory: false,
    columns: defaultColumns(),
  }
}

function defaultColumns(): JobColumnConfig[] {
  return knownColumnOptions.map((item) => ({ ...item, enabled: true }))
}

function addColumn() {
  config.columns.push({ key: 'custom_field', title: '自定义字段', enabled: true })
  syncVisualToJSON()
}

function removeColumn(index: number) {
  config.columns.splice(index, 1)
  syncVisualToJSON()
}

function restoreDefaultColumns() {
  config.columns = defaultColumns()
  syncVisualToJSON()
}

function handleColumnKeyChange(row: JobColumnConfig) {
  if (!row.title || row.title === '自定义字段') {
    row.title = defaultColumnTitle(row.key)
  }
  syncVisualToJSON()
}

function handleEditorTabChange(name: string | number) {
  if (name === 'json') {
    syncVisualToJSON()
    return
  }
  syncJSONToVisual()
}

function defaultColumnTitle(key: string) {
  const titles: Record<string, string> = {
    job_id: 'Job ID',
    user: '用户',
    job_name: '名称',
    state: '状态',
    health: '健康',
    nodes: '节点',
    programs: '程序',
    partition: '分区',
    roles: '节点类型',
    cpu: 'CPU 使用核数',
    allocated_cpu: '申请核数',
    cpu_usage_percent: 'CPU 利用率',
    memory: '作业内存',
    read_bps: '读取',
    write_bps: '写入',
    processes: '进程',
    allocated_gpu: '申请 GPU',
    gpu_usage_percent: 'GPU 利用率',
    gpu_memory: 'GPU 显存',
    gpu_processes: 'GPU 进程',
    gpu_identity: 'GPU 序号',
    observed_at: '观测时间',
  }
  return titles[key] || key
}

onMounted(loadData)
</script>

<style scoped>
.template-select {
  width: 280px;
}

.job-config {
  display: grid;
  gap: 14px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

.unit-text {
  margin-left: 8px;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.column-toolbar {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.full-width {
  width: 100%;
}

@media (max-width: 900px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
