<template>
  <section class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">平台变量</h1>
        <p class="page-subtitle">统一管理原始查询、转换规则和平台内部数据变量</p>
      </div>
      <el-button type="primary" @click="openCreate">新增变量</el-button>
    </div>

    <el-card shadow="never">
      <div class="table-toolbar variable-toolbar">
        <el-input v-model="keyword" placeholder="搜索变量" clearable class="keyword-input" @keyup.enter="loadItems" />
        <el-select v-model="sourceType" placeholder="来源" clearable class="filter-select">
          <el-option label="原始 PromQL" value="promql" />
          <el-option label="转换变量" value="transform" />
          <el-option label="作业监控" value="job_monitoring" />
          <el-option label="节点健康" value="node_health" />
          <el-option label="监控表格" value="monitoring_table" />
          <el-option label="数据源规则" value="datasource" />
          <el-option label="调度器规则" value="scheduler" />
        </el-select>
        <el-select v-model="valueType" placeholder="值类型" clearable class="filter-select">
          <el-option label="数值" value="number" />
          <el-option label="文本" value="string" />
          <el-option label="布尔" value="bool" />
          <el-option label="枚举" value="enum" />
          <el-option label="表格" value="table" />
          <el-option label="查询" value="query" />
        </el-select>
        <el-select v-model="category" placeholder="分类" clearable class="filter-select">
          <el-option v-for="item in categoryOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-select v-model="managedBy" placeholder="维护方式" clearable class="filter-select">
          <el-option label="配置提供" value="config" />
          <el-option label="用户自定义" value="user" />
          <el-option label="系统保留" value="system" />
        </el-select>
        <el-select v-model="editableFilter" placeholder="编辑性" clearable class="filter-select">
          <el-option label="可编辑" value="true" />
          <el-option label="只读" value="false" />
        </el-select>
        <el-button @click="loadItems">刷新</el-button>
      </div>

      <el-table :data="items" v-loading="loading" border>
        <el-table-column prop="key" label="Key" min-width="190" sortable />
        <el-table-column prop="name" label="名称" min-width="150" sortable />
        <el-table-column prop="category" label="分类" width="100" sortable>
          <template #default="{ row }">{{ categoryText(row.category) }}</template>
        </el-table-column>
        <el-table-column prop="managed_by" label="维护" width="105" sortable>
          <template #default="{ row }">
            <el-tag :type="row.managed_by === 'config' ? 'info' : 'success'" size="small">
              {{ managedByText(row.managed_by) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="source_type" label="来源" width="130" sortable>
          <template #default="{ row }">{{ sourceTypeText(row.source_type) }}</template>
        </el-table-column>
        <el-table-column prop="value_type" label="类型" width="100" sortable>
          <template #default="{ row }">{{ valueTypeText(row.value_type) }}</template>
        </el-table-column>
        <el-table-column prop="scope_type" label="范围" width="100" sortable />
        <el-table-column prop="refresh_seconds" label="刷新" width="100" sortable>
          <template #default="{ row }">{{ row.refresh_seconds }}s</template>
        </el-table-column>
        <el-table-column prop="retention_seconds" label="保留" width="110" sortable>
          <template #default="{ row }">{{ formatRetention(row.retention_seconds) }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="编辑性" width="90">
          <template #default="{ row }">
            <el-tag :type="row.editable ? 'success' : 'warning'" size="small">{{ row.editable ? '可编辑' : '只读' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="description" label="说明" min-width="220" show-overflow-tooltip />
        <el-table-column label="操作" width="220" fixed="right">
          <template #default="{ row }">
            <el-button size="small" @click="openPreview(row)">预览</el-button>
            <el-button size="small" :disabled="!row.editable" @click="openEdit(row)">编辑</el-button>
            <el-button size="small" type="danger" :disabled="!row.editable" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑变量' : '新增变量'" width="min(980px, 96vw)">
      <el-form label-width="112px">
        <div class="lifecycle-panel">
          <div class="lifecycle-title">变量生命周期</div>
          <div class="lifecycle-steps">
            <div class="lifecycle-step">
              <span class="step-index">1</span>
              <div>
                <strong>定义语义</strong>
                <p>变量 key、名称、值类型和作用对象。</p>
              </div>
            </div>
            <div class="lifecycle-step">
              <span class="step-index">2</span>
              <div>
                <strong>声明来源</strong>
                <p>PromQL、其他变量、作业聚合、节点健康或调度规则。</p>
              </div>
            </div>
            <div class="lifecycle-step">
              <span class="step-index">3</span>
              <div>
                <strong>提取与转换</strong>
                <p>从示例样本映射对象主键、值、维度和转换规则。</p>
              </div>
            </div>
            <div class="lifecycle-step">
              <span class="step-index">4</span>
              <div>
                <strong>引用与缓存</strong>
                <p>被监控模板、作业、节点、告警引用，并按策略采样缓存。</p>
              </div>
            </div>
          </div>
        </div>
        <div class="form-grid">
          <el-form-item label="Key">
            <el-input v-model="form.key" placeholder="job.health" />
          </el-form-item>
          <el-form-item label="名称">
            <el-input v-model="form.name" />
          </el-form-item>
          <el-form-item label="来源">
            <el-select v-model="form.source_type" @change="applySourceDefaults">
              <el-option label="原始 PromQL" value="promql" />
              <el-option label="转换变量" value="transform" />
              <el-option label="作业监控" value="job_monitoring" />
              <el-option label="节点健康" value="node_health" />
              <el-option label="监控表格" value="monitoring_table" />
              <el-option label="数据源规则" value="datasource" />
              <el-option label="调度器规则" value="scheduler" />
            </el-select>
          </el-form-item>
          <el-form-item label="值类型">
            <el-select v-model="form.value_type">
              <el-option label="数值" value="number" />
              <el-option label="文本" value="string" />
              <el-option label="布尔" value="bool" />
              <el-option label="枚举" value="enum" />
              <el-option label="表格" value="table" />
              <el-option label="查询" value="query" />
            </el-select>
          </el-form-item>
          <el-form-item label="范围">
            <el-input v-model="form.scope_type" placeholder="job/node/cluster/global" />
          </el-form-item>
          <el-form-item label="单位">
            <el-input v-model="form.unit" />
          </el-form-item>
          <el-form-item label="维护方式">
            <el-select v-model="form.managed_by">
              <el-option label="配置提供" value="config" />
              <el-option label="用户自定义" value="user" />
              <el-option label="系统保留" value="system" />
            </el-select>
          </el-form-item>
          <el-form-item label="分类">
            <el-select v-model="form.category" filterable allow-create>
              <el-option v-for="item in categoryOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="可见性">
            <el-select v-model="form.visibility">
              <el-option label="普通" value="normal" />
              <el-option label="高级" value="advanced" />
              <el-option label="隐藏" value="hidden" />
            </el-select>
          </el-form-item>
          <el-form-item label="可编辑">
            <el-switch v-model="form.editable" />
          </el-form-item>
          <el-form-item label="数据源">
            <el-select v-model="form.data_source_id" clearable filterable>
              <el-option v-for="item in dataSources" :key="item.id" :label="item.name" :value="item.id" />
            </el-select>
          </el-form-item>
          <el-form-item label="模板">
            <el-select v-model="form.metric_template_id" clearable filterable>
              <el-option v-for="item in templates" :key="item.id" :label="item.name" :value="item.id" />
            </el-select>
          </el-form-item>
          <el-form-item label="刷新秒数">
            <el-input-number v-model="form.refresh_seconds" :min="10" :max="86400" controls-position="right" />
          </el-form-item>
          <el-form-item label="保留秒数">
            <el-input-number v-model="form.retention_seconds" :min="60" :max="2592000" controls-position="right" />
          </el-form-item>
          <el-form-item label="优先级">
            <el-input-number v-model="form.priority" :min="1" controls-position="right" />
          </el-form-item>
          <el-form-item label="启用">
            <el-switch v-model="form.enabled" />
          </el-form-item>
        </div>
        <el-form-item label="高级配置">
          <div class="advanced-config-note">
            JSON 是生命周期配置的高级落盘形式，用于导入、导出、调试和迁移；普通创建流程应逐步通过来源预览、字段映射和引用配置生成它。
          </div>
          <el-input v-model="configText" type="textarea" :rows="8" spellcheck="false" />
        </el-form-item>
        <el-form-item v-if="form.source_type === 'promql'" label="提取辅助">
          <div class="rule-helper">
            <div class="rule-helper-text">
              原始 PromQL 返回 metric labels、value、timestamp。extract_rule 用模板把这些样本转换成平台变量样本，例如 <code v-pre>{{ labels.instance|hostname }}</code>、<code v-pre>{{ value }}</code>。
            </div>
            <div class="rule-helper-actions">
              <el-button size="small" @click="applyClusterExtractRule">集群变量规则</el-button>
              <el-button size="small" @click="applyNodeExtractRule">节点变量规则</el-button>
              <el-button size="small" @click="applyJobExtractRule">作业变量规则</el-button>
            </div>
          </div>
        </el-form-item>
        <el-form-item label="维度 JSON">
          <el-input v-model="dimensionsText" type="textarea" :rows="4" spellcheck="false" />
        </el-form-item>
        <el-form-item label="锁定字段">
          <el-input v-model="lockFieldsText" type="textarea" :rows="3" spellcheck="false" />
        </el-form-item>
        <el-form-item label="说明">
          <el-input v-model="form.description" type="textarea" :rows="2" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button :loading="previewing" @click="previewDraft">预览</el-button>
        <el-button type="primary" :loading="saving" :disabled="editing ? !editing.editable : false" @click="save">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="previewVisible" title="变量预览" width="min(980px, 96vw)">
      <div v-if="previewTarget" class="variable-explain">
        <div class="explain-title">{{ previewTarget.key }} 生命周期</div>
        <div class="explain-text">{{ variableSourceDescription(previewTarget) }}</div>
        <div class="lifecycle-summary">
          <div v-for="item in variableLifecycleItems(previewTarget)" :key="item.label" class="lifecycle-summary-item">
            <span>{{ item.label }}</span>
            <strong>{{ item.value }}</strong>
          </div>
        </div>
        <div class="config-list">
          <div v-for="item in configExplainItems(previewTarget)" :key="item.key" class="config-item">
            <span class="config-key">{{ item.key }}</span>
            <span class="config-value">{{ item.value }}</span>
            <span class="config-help">{{ item.help }}</span>
          </div>
        </div>
      </div>
      <el-alert
        v-if="previewMessage"
        class="preview-message"
        :title="previewMessage"
        :type="previewError ? 'warning' : 'info'"
        show-icon
        :closable="false"
      />
      <div v-if="previewLineage.length" class="lineage-panel">
        <div class="explain-title">数据来源链路</div>
        <el-table :data="previewLineage" border size="small" max-height="260">
          <el-table-column prop="stage" label="阶段" width="130" />
          <el-table-column prop="title" label="名称" min-width="150" show-overflow-tooltip />
          <el-table-column prop="variable_key" label="变量" min-width="190" show-overflow-tooltip />
          <el-table-column prop="kind" label="Kind" width="130" show-overflow-tooltip />
          <el-table-column prop="field" label="字段" width="130" show-overflow-tooltip />
          <el-table-column prop="query" label="查询/规则" min-width="320" show-overflow-tooltip />
          <el-table-column prop="description" label="说明" min-width="260" show-overflow-tooltip />
        </el-table>
      </div>
      <div class="preview-toolbar">
        <el-select v-model="previewClusterID" placeholder="选择集群" clearable filterable>
          <el-option v-for="item in clusters" :key="item.id" :label="item.name" :value="item.id" />
        </el-select>
        <el-input-number v-model="previewLimit" :min="1" :max="200" controls-position="right" />
        <el-button :loading="previewing" @click="runPreview">刷新预览</el-button>
      </div>
      <el-table :data="previewSamples" v-loading="previewing" border>
        <el-table-column prop="subject_type" label="对象类型" width="110" />
        <el-table-column prop="subject_key" label="对象" min-width="180" show-overflow-tooltip />
        <el-table-column label="值" min-width="140">
          <template #default="{ row }">{{ previewValue(row) }}</template>
        </el-table-column>
        <el-table-column label="标签" min-width="260" show-overflow-tooltip>
          <template #default="{ row }">{{ JSON.stringify(row.labels || {}) }}</template>
        </el-table-column>
        <el-table-column label="观测时间" min-width="170">
          <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
        </el-table-column>
      </el-table>
    </el-dialog>
  </section>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { getClusters, type ClusterItem } from '../api/assets'
import { getDataSources, type DataSourceItem } from '../api/datasources'
import { getMetricTemplates, type MetricTemplateItem } from '../api/metricTemplates'
import {
  createPlatformVariable,
  deletePlatformVariable,
  getPlatformVariables,
  previewPlatformVariable,
  previewPlatformVariableDraft,
  updatePlatformVariable,
  type PlatformVariableItem,
  type PlatformVariableLineageItem,
  type PlatformVariablePayload,
  type PlatformVariablePreviewSample,
} from '../api/platformVariables'

const loading = ref(false)
const saving = ref(false)
const previewing = ref(false)
const dialogVisible = ref(false)
const previewVisible = ref(false)
const keyword = ref('')
const sourceType = ref('')
const valueType = ref('')
const category = ref('')
const managedBy = ref('')
const editableFilter = ref('')
const items = ref<PlatformVariableItem[]>([])
const dataSources = ref<DataSourceItem[]>([])
const templates = ref<MetricTemplateItem[]>([])
const clusters = ref<ClusterItem[]>([])
const editing = ref<PlatformVariableItem | null>(null)
const previewTarget = ref<PlatformVariableItem | null>(null)
const previewClusterID = ref<number>()
const previewLimit = ref(20)
const previewSamples = ref<PlatformVariablePreviewSample[]>([])
const previewLineage = ref<PlatformVariableLineageItem[]>([])
const previewMessage = ref('')
const previewError = ref(false)
const configText = ref('{}')
const dimensionsText = ref('{}')
const lockFieldsText = ref('{}')

const categoryOptions = [
  { label: '作业', value: 'job' },
  { label: '节点', value: 'node' },
  { label: '集群', value: 'cluster' },
  { label: '存储', value: 'storage' },
  { label: 'GPU', value: 'gpu' },
  { label: '硬件', value: 'hardware' },
  { label: '用户', value: 'user' },
  { label: '监控', value: 'monitoring' },
  { label: '数据源', value: 'datasource' },
  { label: '调度器', value: 'scheduler' },
  { label: '派生', value: 'derived' },
  { label: '自定义', value: 'custom' },
]

const form = reactive<PlatformVariablePayload>(defaultForm())

onMounted(() => {
  loadOptions()
  loadItems()
})

function defaultForm(): PlatformVariablePayload {
  return {
    key: '',
    name: '',
    source_type: 'job_monitoring',
    value_type: 'enum',
    scope_type: 'job',
    data_source_id: undefined,
    metric_template_id: undefined,
    unit: '',
    managed_by: 'user',
    category: 'custom',
    visibility: 'normal',
    editable: true,
    lock_fields: {},
    dimensions: {},
    config: { field: 'health' },
    refresh_seconds: 60,
    retention_seconds: 604800,
    priority: 100,
    enabled: true,
    description: '',
  }
}

async function loadOptions() {
  const [clusterRes, sourceRes, templateRes] = await Promise.all([
    getClusters({ page: 1, page_size: 200 }),
    getDataSources({ page: 1, page_size: 200 }),
    getMetricTemplates({ page: 1, page_size: 500 }),
  ])
  clusters.value = clusterRes.items
  if (!previewClusterID.value && clusters.value.length > 0) {
    previewClusterID.value = clusters.value[0].id
  }
  dataSources.value = sourceRes.items
  templates.value = templateRes.items
}

async function loadItems() {
  loading.value = true
  try {
    const result = await getPlatformVariables({
      page: 1,
      page_size: 200,
      keyword: keyword.value,
      source_type: sourceType.value,
      value_type: valueType.value,
      category: category.value,
      managed_by: managedBy.value,
      editable: editableFilter.value ? editableFilter.value === 'true' : undefined,
    })
    items.value = result.items
  } catch {
    ElMessage.error('加载平台变量失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  Object.assign(form, defaultForm())
  syncTextFromForm()
  dialogVisible.value = true
}

function openEdit(item: PlatformVariableItem) {
  if (!item.editable) {
    openPreview(item)
    return
  }
  editing.value = item
  Object.assign(form, {
    ...item,
    data_source_id: item.data_source_id || undefined,
    metric_template_id: item.metric_template_id || undefined,
  })
  syncTextFromForm()
  dialogVisible.value = true
}

function applySourceDefaults() {
  if (form.source_type === 'promql') {
    form.value_type = 'number'
    form.scope_type = 'cluster'
    form.config = {
      query: '',
      extract_rule: {
        subject_type: 'cluster',
        subject_key: '{{labels.site}}',
        value: '{{value}}',
        include_raw_labels: true,
        labels: { site: '{{labels.site}}' },
      },
    }
  } else if (form.source_type === 'transform') {
    form.value_type = 'number'
    form.scope_type = 'job'
    form.config = {
      inputs: [
        { key: 'job.cpu_usage_cores', alias: 'cpu', required: true },
        { key: 'job.allocated_cpu_cores', alias: 'allocated_cpu', required: true },
      ],
      transform_rule: {
        group_by: ['cluster_id', 'subject_type', 'subject_key'],
        value: 'cpu / allocated_cpu * 100',
        filters: [{ condition: 'allocated_cpu > 0' }],
        labels: { source: 'transform_rule' },
      },
    }
  } else if (form.source_type === 'job_monitoring') {
    form.value_type = 'enum'
    form.scope_type = 'job'
    form.config = { field: 'health', sort: 'cpu', sort_order: 'desc' }
  } else if (form.source_type === 'datasource') {
    form.value_type = 'query'
    form.scope_type = 'cluster'
    form.config = { display_section: 'datasource_discovery', query: 'up{$selector}' }
  } else if (form.source_type === 'scheduler') {
    form.value_type = 'enum'
    form.scope_type = 'global'
    form.config = { display_section: 'scheduler_rules', values: ['RUNNING', 'PENDING'] }
  } else {
    form.value_type = 'number'
    form.scope_type = 'node'
    form.config = { field: 'cpu_usage' }
  }
  syncTextFromForm()
}

function applyClusterExtractRule() {
  const config = currentConfigObject()
  form.scope_type = 'cluster'
  form.config = {
    ...config,
    extract_rule: {
      subject_type: 'cluster',
      subject_key: '{{labels.site}}',
      value: '{{value}}',
      include_raw_labels: true,
      labels: { site: '{{labels.site}}' },
    },
  }
  syncTextFromForm()
}

function applyNodeExtractRule() {
  const config = currentConfigObject()
  form.scope_type = 'node'
  form.config = {
    ...config,
    extract_rule: {
      subject_type: 'node',
      subject_key: '{{labels.instance|hostname}}',
      node_key: '{{labels.instance|hostname}}',
      value: '{{value}}',
      include_raw_labels: true,
      labels: {
        instance: '{{labels.instance}}',
        hostname: '{{labels.instance|hostname}}',
        site: '{{labels.site}}',
      },
    },
  }
  syncTextFromForm()
}

function applyJobExtractRule() {
  const config = currentConfigObject()
  form.scope_type = 'job'
  form.config = {
    ...config,
    extract_rule: {
      subject_type: 'job',
      subject_key: '{{labels.job_id|or:jobid}}',
      value: '{{value}}',
      include_raw_labels: true,
      labels: {
        job_id: '{{labels.job_id|or:jobid}}',
        user: '{{labels.user}}',
        node: '{{labels.instance|hostname}}',
        state: '{{labels.state}}',
      },
    },
  }
  syncTextFromForm()
}

function currentConfigObject() {
  try {
    const parsed = JSON.parse(configText.value || '{}')
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : {}
  } catch {
    return form.config || {}
  }
}

function syncTextFromForm() {
  configText.value = JSON.stringify(form.config || {}, null, 2)
  dimensionsText.value = JSON.stringify(form.dimensions || {}, null, 2)
  lockFieldsText.value = JSON.stringify(form.lock_fields || {}, null, 2)
}

function syncFormFromText() {
  form.config = parseJSON(configText.value, '配置 JSON')
  form.dimensions = parseJSON(dimensionsText.value, '维度 JSON')
  form.lock_fields = parseJSON(lockFieldsText.value, '锁定字段')
}

function parseJSON(text: string, label: string) {
  try {
    return JSON.parse(text || '{}')
  } catch {
    throw new Error(`${label} 格式错误`)
  }
}

async function save() {
  saving.value = true
  try {
    syncFormFromText()
    if (editing.value) {
      await updatePlatformVariable(editing.value.id, form)
    } else {
      await createPlatformVariable(form)
    }
    ElMessage.success('平台变量已保存')
    dialogVisible.value = false
    loadItems()
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '保存平台变量失败')
  } finally {
    saving.value = false
  }
}

async function remove(item: PlatformVariableItem) {
  try {
    await ElMessageBox.confirm(`确认删除变量 ${item.name}？`, '删除平台变量', { type: 'warning' })
    await deletePlatformVariable(item.id)
    ElMessage.success('平台变量已删除')
    loadItems()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除平台变量失败')
  }
}

function openPreview(item: PlatformVariableItem) {
  previewTarget.value = item
  previewVisible.value = true
  previewSamples.value = []
  previewLineage.value = []
  previewMessage.value = ''
  previewError.value = false
  if (!previewClusterID.value && clusters.value.length > 0) {
    previewClusterID.value = clusters.value[0].id
  }
  runPreview()
}

async function previewDraft() {
  previewing.value = true
  try {
    syncFormFromText()
    const response = await previewPlatformVariableDraft({
      variable: form,
      cluster_id: previewClusterID.value,
      limit: previewLimit.value,
    })
    previewTarget.value = response.variable
    previewSamples.value = response.samples
    previewLineage.value = response.lineage || []
    previewMessage.value = response.message || emptyPreviewMessage(response.samples.length)
    previewError.value = false
    previewVisible.value = true
  } catch (error) {
    previewMessage.value = apiErrorMessage(error, '预览变量失败')
    previewError.value = true
    previewVisible.value = true
    ElMessage.error(previewMessage.value)
  } finally {
    previewing.value = false
  }
}

async function runPreview() {
  if (!previewTarget.value) return
  previewing.value = true
  try {
    const response = await previewPlatformVariable(previewTarget.value.id, {
      cluster_id: previewClusterID.value,
      limit: previewLimit.value,
    })
    previewSamples.value = response.samples
    previewLineage.value = response.lineage || []
    previewMessage.value = response.message || emptyPreviewMessage(response.samples.length)
    previewError.value = false
  } catch (error) {
    previewSamples.value = []
    previewLineage.value = []
    previewMessage.value = apiErrorMessage(error, '预览变量失败')
    previewError.value = true
    ElMessage.error(previewMessage.value)
  } finally {
    previewing.value = false
  }
}

function emptyPreviewMessage(count: number) {
  return count === 0 ? '预览成功，但当前筛选条件下没有返回样本。可以换集群、放大限制数量，或检查变量的数据来源。' : ''
}

function apiErrorMessage(error: unknown, fallback: string) {
  const value = error as { response?: { data?: { error?: string } }; message?: string }
  return value?.response?.data?.error || value?.message || fallback
}

function variableSourceDescription(item: PlatformVariableItem) {
  const section = String(item.config?.display_section || '')
  if (item.source_type === 'job_monitoring' && section === 'job_table') {
    return '这是作业对象字段变量。当前实现从作业聚合对象读取字段；后续应能追溯到产生该字段的查询变量和聚合规则。'
  }
  if (item.source_type === 'job_monitoring' && section === 'job_query') {
    return '这是作业监控的数据源查询变量，原始查询结果会按 config.kind 匹配聚合规则，再合并到作业明细中。'
  }
  if (item.source_type === 'job_monitoring' && section === 'job_aggregation') {
    return '这是作业监控聚合规则变量，config.actions 决定同 kind 查询样本写入 Job 对象的字段、集合或时间。'
  }
  if (item.source_type === 'node_health') {
    return '按节点健康模板的列配置查询节点级指标，再从每个节点行读取 config.field 指定的列值。'
  }
  if (item.source_type === 'promql') {
    return '执行 config.query 中的原始 PromQL，再按 extract_rule 把返回样本转换成平台变量样本；页面、告警和后台采样都复用同一套规则。'
  }
  if (item.source_type === 'transform') {
    return '读取 config.inputs 指定的平台变量样本，再按 transform_rule 分组、过滤、计算，生成新的平台变量样本。'
  }
  if (item.source_type === 'datasource') {
    return '这是数据源发现或同步规则变量，平台会读取 config.query 等配置生成实际发现查询。'
  }
  if (item.source_type === 'scheduler') {
    return '这是调度器规则变量，例如 Slurm 状态枚举、资源判断规则等，供作业监控和告警复用。'
  }
  return '按变量来源类型解析 config，并生成可缓存、可告警、可复用的样本。'
}

function variableLifecycleItems(item: PlatformVariableItem) {
  const config = item.config || {}
  const extractRule = config.extract_rule && typeof config.extract_rule === 'object' ? config.extract_rule as Record<string, unknown> : {}
  return [
    { label: '语义', value: `${item.name || item.key} / ${valueTypeText(item.value_type)} / ${item.scope_type || '-'}` },
    { label: '来源', value: variableSourceSummary(item) },
    { label: '对象', value: String(extractRule.subject_type || item.scope_type || '-') },
    { label: '主键', value: String(extractRule.subject_key || config.field || config.key || '-') },
    { label: '取值', value: String(extractRule.value || config.field || config.query || '-') },
    { label: '用途', value: variableUsageSummary(item) },
    { label: '缓存', value: `${item.refresh_seconds || 0}s / ${formatRetention(item.retention_seconds || 0)}` },
  ]
}

function variableSourceSummary(item: PlatformVariableItem) {
  const config = item.config || {}
  if (item.source_type === 'promql') return config.query ? 'PromQL 查询' : 'PromQL 查询未配置'
  if (item.source_type === 'transform') return '其他平台变量转换'
  if (item.source_type === 'job_monitoring') {
    const section = String(config.display_section || '')
    if (section === 'job_table') return '作业聚合对象字段'
    if (section === 'job_query') return '作业查询变量'
    if (section === 'job_aggregation') return '作业聚合规则'
    if (section === 'job_support_query') return '作业辅助查询'
    if (section === 'job_top') return '作业 Top 配置'
    if (section === 'job_summary') return '作业汇总配置'
    return '作业监控变量'
  }
  return sourceTypeText(item.source_type)
}

function variableUsageSummary(item: PlatformVariableItem) {
  const config = item.config || {}
  const section = String(config.display_section || '')
  if (section) return section
  if (item.source_type === 'promql') return '可被监控模板、告警、后台采样引用'
  if (item.source_type === 'transform') return '可被告警、报表、页面和其他变量引用'
  return '按引用方配置使用'
}

function configExplainItems(item: PlatformVariableItem) {
  const config = item.config || {}
  const labels: Record<string, string> = {
    display_section: '这个变量在平台里的使用区域，例如 job_table 表示作业明细字段，job_query 表示作业查询源，job_aggregation 表示作业聚合规则，monitoring_block 表示监控图表块。',
    display_order: '默认展示排序，数字越小越靠前。',
    display_enabled: '是否默认在对应页面展示；关闭后变量仍可存在，但默认配置不会显示。',
    field: '从聚合后的对象里读取哪个字段，例如 job_id 表示读取作业明细的 job_id 字段。',
    preview_field: '变量预览时优先展示哪个聚合字段。作业查询变量和聚合规则变量通常用它说明预览值来自哪里。',
    formatter: '前端显示格式，例如 bytes、percent、duration、time、integer、list。',
    query: '查询语句。原始 PromQL 变量会直接执行；作业、数据源和监控模板变量会按各自规则引用它。',
    extract_rule: 'Prometheus 样本提取规则，声明 subject_type、subject_key、node_key、labels、value 和 filters，把标准 Prometheus 样本转换成平台变量样本。',
    inputs: '转换变量的输入变量列表。每项包含 key、alias、required，规则表达式用 alias 引用输入值。',
    transform_rule: '平台变量转换规则，支持 group_by、filters、value、rules、status_rules、labels、lookup；输入支持 aggregate，表达式支持 sum/avg/min/max/count/fallback。',
    node_query: '节点详情场景使用的查询语句。',
    kind: '作业监控处理类型。job_query 和 job_aggregation 使用同一个 kind 关联查询来源和聚合规则。',
    actions: '作业聚合动作列表，例如 set_field 写入字段，collect_from_label 收集标签，touch 标记作业被观测到。',
    block_key: '监控模板 block 的稳定 key，用于把旧模板或展示块匹配到该变量。',
    column_type: '节点健康列或监控块的展示类型，例如 stat、status、line_chart。',
    ttl_seconds: '该字段单独的缓存保鲜时间，适合 IPMI 这类低频采集指标。',
  }
  return Object.keys(config)
    .sort()
    .map((key) => ({
      key,
      value: stringifyConfigValue(config[key]),
      help: labels[key] || '自定义配置项，具体含义由变量来源类型和调用页面决定。',
    }))
}

function stringifyConfigValue(value: unknown) {
  if (typeof value === 'string') return value || '""'
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  return JSON.stringify(value)
}

function previewValue(row: PlatformVariablePreviewSample) {
  if (typeof row.value_number === 'number') return row.value_number
  if (typeof row.value_bool === 'boolean') return row.value_bool ? 'true' : 'false'
  return row.value_string || '-'
}

function sourceTypeText(value: string) {
  return ({
    promql: '原始 PromQL',
    transform: '转换变量',
    job_monitoring: '作业监控',
    node_health: '节点健康',
    monitoring_table: '监控表格',
    datasource: '数据源规则',
    scheduler: '调度器规则',
  } as Record<string, string>)[value] || value
}

function managedByText(value: string) {
  return value === 'config' ? '配置提供' : value === 'user' ? '用户自定义' : value === 'system' ? '系统保留' : value || '-'
}

function categoryText(value: string) {
  return categoryOptions.find((item) => item.value === value)?.label || value || '-'
}

function valueTypeText(value: string) {
  return ({ number: '数值', string: '文本', bool: '布尔', enum: '枚举', table: '表格', query: '查询' } as Record<string, string>)[value] || value
}

function formatRetention(seconds: number) {
  if (seconds >= 86400) return `${Math.round(seconds / 86400)}d`
  if (seconds >= 3600) return `${Math.round(seconds / 3600)}h`
  return `${seconds}s`
}

function formatTime(value?: string) {
  return value ? new Date(value).toLocaleString() : '-'
}
</script>

<style scoped>
.variable-toolbar,
.preview-toolbar {
  gap: 10px;
}

.keyword-input {
  width: 240px;
}

.filter-select,
.preview-toolbar .el-select {
  width: 160px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.lifecycle-panel {
  margin-bottom: 16px;
  padding: 14px;
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  background: #fafafa;
}

.lifecycle-title {
  margin-bottom: 10px;
  font-weight: 600;
  color: #303133;
}

.lifecycle-steps {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}

.lifecycle-step {
  display: flex;
  gap: 8px;
  min-width: 0;
}

.lifecycle-step strong {
  display: block;
  margin-bottom: 2px;
  color: #303133;
  font-size: 13px;
}

.lifecycle-step p {
  margin: 0;
  color: #606266;
  font-size: 12px;
  line-height: 1.45;
}

.step-index {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 22px;
  width: 22px;
  height: 22px;
  border-radius: 50%;
  background: #409eff;
  color: #fff;
  font-size: 12px;
  font-weight: 600;
}

.advanced-config-note {
  width: 100%;
  margin-bottom: 8px;
  color: #606266;
  font-size: 13px;
  line-height: 1.6;
}

.rule-helper {
  width: 100%;
  padding: 10px 12px;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  background: #fafafa;
}

.rule-helper-text {
  color: #606266;
  font-size: 13px;
  line-height: 1.6;
}

.rule-helper-text code {
  padding: 1px 5px;
  border-radius: 4px;
  background: #eef2f7;
  color: #303133;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace;
}

.rule-helper-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 8px;
}

.preview-toolbar {
  display: flex;
  align-items: center;
  margin-bottom: 12px;
}

.variable-explain {
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  padding: 12px;
  margin-bottom: 12px;
  background: #fafafa;
}

.explain-title {
  font-weight: 600;
  margin-bottom: 6px;
}

.explain-text {
  color: #606266;
  line-height: 1.6;
  margin-bottom: 10px;
}

.lifecycle-summary {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  margin-bottom: 12px;
}

.lifecycle-summary-item {
  display: grid;
  grid-template-columns: 74px minmax(0, 1fr);
  gap: 8px;
  align-items: start;
  padding: 8px 10px;
  border: 1px solid #e4e7ed;
  border-radius: 6px;
  background: #fff;
  font-size: 13px;
}

.lifecycle-summary-item span {
  color: #909399;
}

.lifecycle-summary-item strong {
  color: #303133;
  font-weight: 500;
  overflow-wrap: anywhere;
}

.config-list {
  display: grid;
  gap: 6px;
}

.config-item {
  display: grid;
  grid-template-columns: 150px minmax(160px, 1fr) minmax(220px, 1.6fr);
  gap: 10px;
  align-items: start;
  font-size: 13px;
}

.config-key {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  color: #303133;
}

.config-value {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  color: #409eff;
  overflow-wrap: anywhere;
}

.config-help {
  color: #606266;
  line-height: 1.5;
}

.preview-message {
  margin-bottom: 12px;
}

.lineage-panel {
  margin-bottom: 12px;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }

  .lifecycle-steps,
  .lifecycle-summary {
    grid-template-columns: 1fr;
  }

  .config-item {
    grid-template-columns: 1fr;
  }
}
</style>
