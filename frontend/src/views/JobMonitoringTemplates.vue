<template>
  <section class="panel">
    <div class="table-toolbar job-template-toolbar">
      <div class="toolbar-left">
        <el-select v-model="selectedTemplateID" placeholder="选择作业监控模板" filterable class="template-select" @change="loadTemplateConfig">
          <el-option v-for="template in templates" :key="template.id" :label="template.name" :value="template.id" />
        </el-select>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
      </div>
      <div class="toolbar-right">
        <el-button @click="openTemplateCreate">新建模板</el-button>
        <el-button :disabled="!currentTemplate" @click="openTemplateEdit">编辑模板</el-button>
        <el-button :disabled="!currentTemplate" @click="openBindingCreate">新建绑定</el-button>
        <el-button type="danger" :disabled="!currentTemplate" @click="removeCurrentTemplate">删除模板</el-button>
        <el-button type="primary" :loading="saving" :disabled="!currentTemplate" @click="saveConfig">保存配置</el-button>
      </div>
    </div>

    <div class="panel-body">
      <el-empty v-if="!currentTemplate" description="暂无作业监控模板" />
      <el-tabs v-else v-model="pageTab" class="config-tabs">
        <el-tab-pane label="视图配置" name="config">
          <el-tabs v-model="editorMode" class="config-tabs" @tab-change="handleEditorTabChange">
            <el-tab-pane label="可视化配置" name="visual">
          <div class="job-config">
            <el-tabs v-model="activeConfigTab" class="config-subtabs" stretch @tab-click="rememberConfigScroll" @tab-change="restoreConfigScroll">
              <el-tab-pane label="展示字段" name="columns">
                <div class="section-header">
                  <span>字段变量与显示设置</span>
                  <div class="section-actions">
                    <el-button size="small" type="primary" @click="addColumn">添加变量列</el-button>
                    <el-button size="small" @click="restoreDefaultColumns">恢复默认字段</el-button>
                  </div>
                </div>
                <el-alert
                  title="此处只配置作业监控页面展示哪些平台变量。查询、聚合、派生和健康规则请在平台变量中维护。"
                  type="info"
                  show-icon
                  :closable="false"
                  class="section-alert"
                />
                <div class="table-scroll">
                  <el-table ref="columnTableRef" :data="config.columns" border size="small" class="config-table column-table">
                  <el-table-column prop="enabled" label="显示" width="82" fixed="left">
                    <template #default="{ row }"><el-switch v-model="row.enabled" @change="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="variable_key" label="平台变量" width="260" sortable>
                    <template #default="{ row }">
                      <el-select v-model="row.variable_key" filterable class="full-width" @change="applyColumnVariable(row)">
                        <el-option v-for="item in knownColumnOptions" :key="item.variable.key" :label="`${item.variable.key} / ${item.title}`" :value="item.variable.key" />
                      </el-select>
                    </template>
                  </el-table-column>
                  <el-table-column prop="title" label="显示名称" width="180">
                    <template #default="{ row }"><el-input v-model="row.title" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="tooltip_template" label="悬浮提示模板" width="280">
                    <template #default="{ row }"><el-input v-model="row.tooltip_template" placeholder="例如 {{items}}" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column label="悬浮变量" min-width="520">
                    <template #default="{ row }">
                      <div class="tooltip-variable-editor">
                        <div v-for="(variable, variableIndex) in row.tooltip_variables" :key="variableIndex" class="tooltip-variable-row">
                          <el-input v-model="variable.name" size="small" placeholder="占位名" @input="syncTooltipVariables(row)" />
                          <el-select v-model="variable.source" size="small" filterable placeholder="字段" @change="syncTooltipVariables(row)">
                            <el-option v-for="item in knownColumnOptions" :key="item.key" :label="`${item.title} / ${item.key}`" :value="item.key" />
                          </el-select>
                          <el-select v-model="variable.format" size="small" clearable placeholder="格式" @change="syncTooltipVariables(row)">
                            <el-option v-for="item in formatterOptions" :key="item.key" :label="item.title" :value="item.key" />
                          </el-select>
                          <el-input v-model="variable.join" size="small" placeholder="分隔符" @input="syncTooltipVariables(row)" />
                          <el-button size="small" type="danger" @click="removeTooltipVariable(row, variableIndex)">删除</el-button>
                        </div>
                        <el-button size="small" @click="addTooltipVariable(row)">新增悬浮变量</el-button>
                      </div>
                    </template>
                  </el-table-column>
                  <el-table-column label="操作" width="88" fixed="right">
                    <template #default="{ $index }"><el-button size="small" type="danger" @click="removeColumn($index)">删除</el-button></template>
                  </el-table-column>
                  </el-table>
                </div>
              </el-tab-pane>
            </el-tabs>
          </div>
            </el-tab-pane>
            <el-tab-pane label="JSON" name="json">
              <el-input v-model="configText" type="textarea" :rows="22" @change="syncJSONToVisual" />
            </el-tab-pane>
          </el-tabs>
        </el-tab-pane>
        <el-tab-pane label="绑定" name="bindings">
          <div class="section-header">
            <span>作业监控模板绑定</span>
            <div class="section-actions">
              <el-button size="small" type="primary" @click="openBindingCreate">新建绑定</el-button>
            </div>
          </div>
          <el-table :data="bindings" v-loading="loading" border>
            <el-table-column label="模板" min-width="190" sortable :sort-method="bindingTemplateSortMethod">
              <template #default="{ row }">{{ row.template?.name || row.template_id }}</template>
            </el-table-column>
            <el-table-column prop="target_type" label="范围" width="110" sortable />
            <el-table-column label="目标" min-width="180" sortable :sort-method="bindingTargetSortMethod">
              <template #default="{ row }">{{ bindingTarget(row) }}</template>
            </el-table-column>
            <el-table-column prop="priority" label="优先级" width="90" sortable />
            <el-table-column prop="enabled" label="状态" width="90" sortable>
              <template #default="{ row }">
                <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="170" fixed="right">
              <template #default="{ row }">
                <el-button size="small" @click="openBindingEdit(row)">编辑</el-button>
                <el-button size="small" type="danger" @click="removeBinding(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>
      </el-tabs>
    </div>

    <el-dialog v-model="templateDialogVisible" :title="editingTemplate ? '编辑作业监控模板' : '新建作业监控模板'" width="640px">
      <el-form label-width="90px">
        <el-form-item label="名称"><el-input v-model="templateForm.name" /></el-form-item>
        <el-form-item label="说明"><el-input v-model="templateForm.description" /></el-form-item>
        <el-form-item label="启用"><el-switch v-model="templateForm.enabled" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="templateDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveTemplateMeta">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="bindingDialogVisible" :title="editingBinding ? '编辑绑定' : '新建绑定'" width="760px">
      <el-form label-width="100px" class="template-form">
        <div class="form-grid binding-form-grid">
          <el-form-item label="模板">
            <el-select v-model="bindingForm.template_key" class="full-width" filterable>
              <el-option v-for="item in templates" :key="item.id" :label="item.name" :value="item.definition_key || item.name" />
            </el-select>
          </el-form-item>
          <el-form-item label="范围">
            <el-select v-model="bindingForm.target_type" class="full-width">
              <el-option label="全局" value="global" />
              <el-option label="集群" value="cluster" />
              <el-option label="角色" value="role" />
              <el-option label="节点" value="node" />
              <el-option label="标签选择器" value="label" />
            </el-select>
          </el-form-item>
          <el-form-item v-if="bindingForm.target_type === 'cluster' || bindingForm.target_type === 'label'" label="集群">
            <el-select v-model="bindingForm.cluster_code" class="full-width" clearable>
              <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.code" />
            </el-select>
          </el-form-item>
          <el-form-item v-if="bindingForm.target_type === 'role'" label="角色">
            <el-input v-model="bindingForm.role" placeholder="例如 gnode / cnode / io" />
          </el-form-item>
          <el-form-item v-if="bindingForm.target_type === 'node'" label="节点">
            <el-select v-model="bindingForm.node_hostname" class="full-width" filterable remote clearable :remote-method="searchNodes" :loading="nodesLoading">
              <el-option v-for="node in nodes" :key="node.id" :label="`${node.cluster?.name || node.cluster_id} / ${node.hostname}`" :value="node.hostname" />
            </el-select>
          </el-form-item>
          <el-form-item label="优先级">
            <el-input-number v-model="bindingForm.priority" :min="1" :max="10000" controls-position="right" />
          </el-form-item>
          <el-form-item label="启用"><el-switch v-model="bindingForm.enabled" /></el-form-item>
        </div>
        <el-form-item v-if="bindingForm.target_type === 'label'" label="选择器">
          <el-input v-model="selectorText" type="textarea" :rows="5" placeholder='{"role":"gnode"}' />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="bindingDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveBinding">保存</el-button>
      </template>
    </el-dialog>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox, type TableInstance } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getClusters, getNodes, type ClusterItem, type NodeItem } from '../api/assets'
import {
  createMetricTemplate,
  createMetricTemplateBinding,
  deleteMetricTemplate,
  deleteMetricTemplateBinding,
  getMetricTemplateBindings,
  getMetricTemplates,
  updateMetricTemplate,
  updateMetricTemplateBinding,
  type MetricTemplateBindingItem,
  type MetricTemplateBindingPayload,
  type MetricTemplateItem,
  type MetricTemplatePayload,
} from '../api/metricTemplates'
import { getPlatformVariables, type PlatformVariableItem } from '../api/platformVariables'

interface JobColumnConfig {
  key: string
  variable_key: string
  title: string
  enabled: boolean
  tooltip_template?: string
  tooltip_variables: TooltipVariableConfig[]
  tooltip_variables_text: string
}

interface TooltipVariableConfig {
  name: string
  title?: string
  source: string
  format?: string
  join?: string
}

interface JobConfig {
  show_unbounded_memory: boolean
  columns: JobColumnConfig[]
}

const loading = ref(false)
const saving = ref(false)
const templates = ref<MetricTemplateItem[]>([])
const bindings = ref<MetricTemplateBindingItem[]>([])
const clusters = ref<ClusterItem[]>([])
const nodes = ref<NodeItem[]>([])
const nodesLoading = ref(false)
const selectedTemplateID = ref<number>()
const platformVariables = ref<PlatformVariableItem[]>([])
const formatterOptions = [
  { key: 'bytes', title: '字节自适应单位' },
  { key: 'cores', title: 'CPU 核数' },
  { key: 'percent', title: '百分比' },
  { key: 'rate', title: '速率自适应单位' },
  { key: 'integer', title: '整数' },
  { key: 'list', title: '列表拼接' },
  { key: 'time', title: 'Unix 秒时间戳' },
  { key: 'duration', title: '秒数时长' },
]
const configText = ref('')
const pageTab = ref<'config' | 'bindings'>('config')
const editorMode = ref<'visual' | 'json'>('visual')
const activeConfigTab = ref<'columns'>('columns')
const configTabScrollTop = ref(0)
const columnTableRef = ref<TableInstance>()
const templateDialogVisible = ref(false)
const bindingDialogVisible = ref(false)
const editingTemplate = ref<MetricTemplateItem | null>(null)
const editingBinding = ref<MetricTemplateBindingItem | null>(null)
const selectorText = ref('{}')

const templateForm = reactive<MetricTemplatePayload>({
  name: '',
  type: 'job_panel',
  enabled: true,
  config: {},
  description: '',
})

const bindingForm = reactive<MetricTemplateBindingPayload>({
  template_key: '',
  target_type: 'cluster',
  cluster_code: undefined,
  node_hostname: undefined,
  role: '',
  selector: {},
  priority: 100,
  enabled: true,
})

const currentTemplate = computed(() => templates.value.find((item) => item.id === selectedTemplateID.value))
const knownColumnOptions = computed(() =>
  platformVariables.value
    .filter((item) => item.scope_type === 'job' && item.source_type === 'job_monitoring' && typeof item.config?.field === 'string' && !item.config?.query && !Array.isArray(item.config?.actions) && item.config?.derived_field !== true && item.config?.derived_field !== 'true')
    .sort((left, right) => variableDisplayOrder(left) - variableDisplayOrder(right))
    .map((item) => ({ key: String(item.config?.field || item.key), title: item.name, variable: item })),
)
const config = reactive<JobConfig>(emptyConfig())

function variableDisplayOrder(variable: PlatformVariableItem) {
  const order = Number(variable.config?.display_order)
  return Number.isFinite(order) ? order : variable.priority || 1000
}

async function loadData() {
  loading.value = true
  try {
    const [templateRes, bindingRes, clusterRes, nodeRes, variableRes] = await Promise.all([
      getMetricTemplates({ page: 1, page_size: 100, type: 'job_panel' }),
      getMetricTemplateBindings({ page: 1, page_size: 100, type: 'job_panel' }),
      getClusters({ page: 1, page_size: 100 }),
      getNodes({ page: 1, page_size: 100, sort_by: 'hostname', sort_order: 'asc' }),
      getPlatformVariables({ page: 1, page_size: 500, source_type: 'job_monitoring', enabled: true }),
    ])
    const response = templateRes
    platformVariables.value = variableRes.items
    templates.value = response.items
    bindings.value = bindingRes.items
    clusters.value = clusterRes.items
    nodes.value = nodeRes.items
    if (!selectedTemplateID.value || !templates.value.some((item) => item.id === selectedTemplateID.value)) {
      selectedTemplateID.value = templates.value.find((item) => item.config?.job_monitoring)?.id || templates.value[0]?.id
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
  relayoutConfigTables()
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

function openTemplateCreate() {
  editingTemplate.value = null
  const nextConfig = serializedConfig()
  Object.assign(templateForm, {
    name: `作业监控模板 ${templates.value.length + 1}`,
    type: 'job_panel',
    enabled: true,
    description: '',
    config: { job_monitoring: nextConfig },
  })
  templateDialogVisible.value = true
}

function openTemplateEdit() {
  const template = currentTemplate.value
  if (!template) return
  editingTemplate.value = template
  Object.assign(templateForm, {
    name: template.name,
    type: 'job_panel',
    enabled: template.enabled,
    description: template.description,
    config: template.config || { job_monitoring: serializedConfig() },
  })
  templateDialogVisible.value = true
}

async function saveTemplateMeta() {
  const payload: MetricTemplatePayload = {
    name: templateForm.name.trim(),
    type: 'job_panel',
    enabled: templateForm.enabled,
    description: templateForm.description,
    config: editingTemplate.value?.config || templateForm.config || { job_monitoring: serializedConfig() },
  }
  if (!payload.name) {
    ElMessage.warning('请填写模板名称')
    return
  }
  saving.value = true
  try {
    const saved = editingTemplate.value
      ? await updateMetricTemplate(editingTemplate.value.id, payload)
      : await createMetricTemplate(payload)
    selectedTemplateID.value = saved.id
    ElMessage.success('模板已保存')
    templateDialogVisible.value = false
    await loadData()
  } catch {
    ElMessage.error('保存模板失败')
  } finally {
    saving.value = false
  }
}

async function removeCurrentTemplate() {
  const template = currentTemplate.value
  if (!template) return
  try {
    await ElMessageBox.confirm(`确认删除模板 ${template.name}？关联绑定也会被删除。`, '删除模板', { type: 'warning' })
    await deleteMetricTemplate(template.id)
    selectedTemplateID.value = undefined
    ElMessage.success('模板已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除模板失败')
  }
}

function openBindingCreate() {
  editingBinding.value = null
  Object.assign(bindingForm, {
    template_key: currentTemplate.value?.definition_key || templates.value[0]?.definition_key || '',
    target_type: 'cluster',
    cluster_code: clusters.value[0]?.code,
    node_hostname: undefined,
    role: '',
    selector: {},
    priority: 100,
    enabled: true,
  })
  selectorText.value = '{}'
  bindingDialogVisible.value = true
}

function openBindingEdit(item: MetricTemplateBindingItem) {
  editingBinding.value = item
  Object.assign(bindingForm, {
    template_key: item.template?.definition_key || item.template_key || '',
    target_type: item.target_type,
    cluster_code: item.cluster?.code || item.cluster_code,
    node_hostname: item.node?.hostname || item.node_hostname,
    role: item.role,
    selector: item.selector || {},
    priority: item.priority,
    enabled: item.enabled,
  })
  selectorText.value = JSON.stringify(item.selector || {}, null, 2)
  bindingDialogVisible.value = true
}

async function saveBinding() {
  if (!bindingForm.template_key) {
    ElMessage.warning('请选择模板')
    return
  }
  let selector: Record<string, unknown> = {}
  if (bindingForm.target_type === 'label') {
    try {
      selector = JSON.parse(selectorText.value || '{}')
    } catch {
      ElMessage.error('选择器必须是合法 JSON')
      return
    }
  }
  const payload = { ...bindingForm, selector }
  if (payload.target_type !== 'cluster' && payload.target_type !== 'label') payload.cluster_code = undefined
  if (payload.target_type !== 'node') payload.node_hostname = undefined
  if (payload.target_type !== 'role') payload.role = ''
  saving.value = true
  try {
    if (editingBinding.value) await updateMetricTemplateBinding(editingBinding.value.id, payload)
    else await createMetricTemplateBinding(payload)
    ElMessage.success('绑定已保存')
    bindingDialogVisible.value = false
    await loadData()
  } catch {
    ElMessage.error('保存绑定失败')
  } finally {
    saving.value = false
  }
}

async function removeBinding(item: MetricTemplateBindingItem) {
  try {
    await ElMessageBox.confirm('确认删除该模板绑定？', '删除绑定', { type: 'warning' })
    await deleteMetricTemplateBinding(item.id)
    ElMessage.success('绑定已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除绑定失败')
  }
}

async function searchNodes(keyword: string) {
  nodesLoading.value = true
  try {
    const res = await getNodes({ page: 1, page_size: 100, keyword, sort_by: 'hostname', sort_order: 'asc' })
    nodes.value = res.items
  } catch {
    ElMessage.error('搜索节点失败')
  } finally {
    nodesLoading.value = false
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
    show_unbounded_memory: config.show_unbounded_memory,
    columns: config.columns.map((item) => ({
      variable_key: item.variable_key,
      title: item.title,
      enabled: item.enabled,
      tooltip_template: item.tooltip_template || '',
      tooltip_variables: parseTooltipVariablesText(item.tooltip_variables_text, item.tooltip_variables),
    })),
  }
}

function normalizeConfig(raw: unknown): JobConfig {
  const source = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const columns = normalizeColumns(Array.isArray(source.columns) ? source.columns : [])
  return {
    show_unbounded_memory: typeof source.show_unbounded_memory === 'boolean' ? source.show_unbounded_memory : false,
    columns: columns.length ? columns : defaultColumns(),
  }
}

function normalizeColumns(rawColumns: unknown[]) {
  const columns: JobColumnConfig[] = []
  for (const raw of rawColumns) {
    if (!raw || typeof raw !== 'object') continue
    const item = raw as Record<string, unknown>
    const variableKey = String(item.variable_key || '')
    const legacyKey = String(item.key || '')
    const variable = knownColumnOptions.value.find((entry) => entry.variable.key === variableKey)?.variable
      || knownColumnOptions.value.find((entry) => entry.key === legacyKey)?.variable
    if (!variable) continue
    const key = String(variable.config?.field || variable.key)
    const tooltipVariables = normalizeTooltipVariables(Array.isArray(item.tooltip_variables) ? item.tooltip_variables : Array.isArray(variable?.config?.tooltip_variables) ? variable.config.tooltip_variables : [])
    columns.push({
      key,
      variable_key: variable.key,
      title: String(item.title || variable?.name || key),
      enabled: item.enabled !== false,
      tooltip_template: String(item.tooltip_template || variable?.config?.tooltip_template || ''),
      tooltip_variables: tooltipVariables,
      tooltip_variables_text: JSON.stringify(tooltipVariables, null, 2),
    })
  }
  return columns
}

function emptyConfig(): JobConfig {
  return {
    show_unbounded_memory: false,
    columns: [],
  }
}

function defaultColumns(): JobColumnConfig[] {
  return knownColumnOptions.value.map((item) => {
    const variable = item.variable
    const tooltipVariables = tooltipVariablesFromVariable(variable) || []
    return {
      key: item.key,
      variable_key: variable.key,
      title: item.title,
      enabled: true,
      tooltip_template: String(variable.config?.tooltip_template || ''),
      tooltip_variables: tooltipVariables,
      tooltip_variables_text: JSON.stringify(tooltipVariables, null, 2),
    }
  })
}

function addColumn() {
  config.columns.push({ key: '', variable_key: '', title: '自定义字段', enabled: true, tooltip_template: '', tooltip_variables: [], tooltip_variables_text: '[]' })
  syncVisualToJSON()
  relayoutConfigTables()
}

function removeColumn(index: number) {
  config.columns.splice(index, 1)
  syncVisualToJSON()
  relayoutConfigTables()
}

function restoreDefaultColumns() {
  config.columns = defaultColumns()
  syncVisualToJSON()
  relayoutConfigTables()
}

function applyColumnVariable(row: JobColumnConfig) {
  const option = knownColumnOptions.value.find((item) => item.variable.key === row.variable_key)
  const variable = option?.variable
  if (!variable || !option) return
  row.key = option.key
  row.title = variable.name || option.title
  row.tooltip_template = String(variable.config?.tooltip_template || '')
  const tooltipVariables = tooltipVariablesFromVariable(variable) || []
  row.tooltip_variables = tooltipVariables
  row.tooltip_variables_text = JSON.stringify(tooltipVariables, null, 2)
  syncVisualToJSON()
}

function addTooltipVariable(row: JobColumnConfig) {
  row.tooltip_variables.push({ name: 'items', source: row.key || knownColumnOptions.value[0]?.key || '', format: '', join: ', ' })
  syncTooltipVariables(row)
}

function removeTooltipVariable(row: JobColumnConfig, index: number) {
  row.tooltip_variables.splice(index, 1)
  syncTooltipVariables(row)
}

function syncTooltipVariables(row: JobColumnConfig) {
  row.tooltip_variables = normalizeTooltipVariables(row.tooltip_variables)
  row.tooltip_variables_text = JSON.stringify(row.tooltip_variables, null, 2)
  syncVisualToJSON()
}

function handleEditorTabChange(name: string | number) {
  if (name === 'json') {
    syncVisualToJSON()
    return
  }
  syncJSONToVisual()
}

function rememberConfigScroll() {
  configTabScrollTop.value = window.scrollY
}

function restoreConfigScroll() {
  const top = configTabScrollTop.value
  nextTick(() => {
    window.requestAnimationFrame(() => {
      window.scrollTo({ top, left: window.scrollX, behavior: 'auto' })
      relayoutConfigTables()
    })
  })
}

function relayoutConfigTables() {
  nextTick(() => {
    window.requestAnimationFrame(() => {
      columnTableRef.value?.doLayout()
    })
  })
}

function tooltipVariablesFromVariable(variable: PlatformVariableItem): TooltipVariableConfig[] | undefined {
  const raw = variable.config?.tooltip_variables
  if (!Array.isArray(raw)) return undefined
  const items = normalizeTooltipVariables(raw)
  return items.length ? items : undefined
}

function normalizeTooltipVariables(rawVariables: unknown[]) {
  const variables: TooltipVariableConfig[] = []
  for (const raw of rawVariables) {
    if (!raw || typeof raw !== 'object') continue
    const item = raw as Record<string, unknown>
    const name = String(item.name || '')
    const source = String(item.source || '')
    if (!name || !source) continue
    variables.push({
      name,
      title: String(item.title || ''),
      source,
      format: String(item.format || ''),
      join: String(item.join || ', '),
    })
  }
  return variables
}

function parseTooltipVariablesText(text: string, fallback: TooltipVariableConfig[]) {
  try {
    const parsed = JSON.parse(text || '[]')
    if (!Array.isArray(parsed)) return fallback
    return normalizeTooltipVariables(parsed)
  } catch {
    return fallback
  }
}

function bindingTarget(item: MetricTemplateBindingItem) {
  if (item.target_type === 'global') return '全局'
  if (item.target_type === 'cluster') return item.cluster?.name || item.cluster_id || '-'
  if (item.target_type === 'node') return item.node?.hostname || item.node_id || '-'
  if (item.target_type === 'role') return item.role || '-'
  if (item.target_type === 'label') return JSON.stringify(item.selector || {})
  return '-'
}

function bindingTemplateSortMethod(left: MetricTemplateBindingItem, right: MetricTemplateBindingItem) {
  return String(left.template?.name || left.template_id || '').localeCompare(String(right.template?.name || right.template_id || ''))
}

function bindingTargetSortMethod(left: MetricTemplateBindingItem, right: MetricTemplateBindingItem) {
  return String(bindingTarget(left)).localeCompare(String(bindingTarget(right)))
}

onMounted(loadData)
</script>

<style scoped>
.job-template-toolbar {
  align-items: center;
}

.toolbar-left,
.toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.toolbar-left {
  min-width: 0;
  flex: 1 1 420px;
}

.toolbar-right {
  flex: 0 0 auto;
  margin-left: auto;
}

.template-select {
  width: min(360px, 100%);
  flex: 0 1 360px;
}

.panel-body,
.config-tabs,
.job-config,
.config-subtabs {
  min-width: 0;
  max-width: 100%;
}

.config-tabs :deep(.el-tabs__content),
.config-subtabs :deep(.el-tabs__content) {
  overflow: hidden;
}

.job-config {
  display: grid;
  gap: 14px;
}

.section-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-weight: 600;
  margin-bottom: 10px;
  min-width: 0;
}

.section-alert {
  margin-bottom: 12px;
}

.section-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  justify-content: flex-end;
}

.table-scroll {
  width: 100%;
  max-width: 100%;
  overflow: hidden;
}

.config-table {
  width: 100%;
  max-width: 100%;
}

.table-scroll :deep(.el-textarea__inner) {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace;
  font-size: 12px;
  line-height: 1.45;
}

.tooltip-variable-editor {
  display: grid;
  gap: 8px;
  min-width: 0;
}

.tooltip-variable-row {
  display: grid;
  grid-template-columns: 100px minmax(160px, 1fr) 130px 90px 64px;
  gap: 6px;
  align-items: center;
  min-width: 0;
}

.full-width {
  width: 100%;
}

@media (max-width: 900px) {
  .job-template-toolbar {
    align-items: stretch;
  }

  .toolbar-left,
  .toolbar-right {
    width: 100%;
    flex-basis: 100%;
  }

  .toolbar-right {
    margin-left: 0;
    justify-content: flex-end;
  }

  .template-select {
    flex: 1 1 auto;
  }

  .section-header {
    align-items: flex-start;
    flex-direction: column;
  }

  .section-actions {
    justify-content: flex-start;
  }

  .template-help {
    grid-template-columns: 1fr;
  }

  .form-grid {
    grid-template-columns: 1fr;
  }

  .tooltip-variable-row {
    grid-template-columns: 1fr;
  }
}
</style>
