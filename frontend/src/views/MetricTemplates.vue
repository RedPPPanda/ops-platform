<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">监控模板</h1>
        <p class="page-subtitle">按用途创建模板，再绑定到全局、集群、角色或节点</p>
      </div>
      <el-space v-if="activeTab !== 'node-health' && activeTab !== 'job-monitoring'">
        <el-select v-model="importClusterID" placeholder="选择集群" filterable class="header-cluster-select">
          <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
        </el-select>
        <el-button :loading="importing" @click="importUnifiedExporterTemplates">迁移新 Exporter 模板</el-button>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" @click="openTemplateCreate">新建模板</el-button>
        <el-button @click="openBindingCreate">新建绑定</el-button>
      </el-space>
    </div>

    <el-tabs v-model="activeTab">
      <el-tab-pane label="节点健康配置" name="node-health">
        <NodeHealthTemplates />
      </el-tab-pane>

      <el-tab-pane label="作业监控配置" name="job-monitoring">
        <JobMonitoringTemplates />
      </el-tab-pane>

      <el-tab-pane label="模板" name="templates">
        <section class="panel">
          <div class="table-toolbar">
            <el-input v-model="keyword" placeholder="搜索模板" clearable class="search-input" @change="loadData" />
            <el-select v-model="templateType" placeholder="类型" clearable class="filter-select" @change="loadData">
              <el-option v-for="item in templateTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </div>
          <div class="panel-body">
            <el-table :data="templates" v-loading="loading" border>
              <el-table-column type="expand" width="42">
                <template #default="{ row }">
                  <div class="template-config-preview">
                    <div class="preview-heading">{{ configItemSource(row.config) }}</div>
                    <el-table :data="templateConfigItems(row.config)" size="small" border>
                      <el-table-column prop="key" label="Key" width="150" sortable />
                      <el-table-column prop="title" label="名称" width="150" sortable />
                      <el-table-column prop="type" label="类型" width="100" sortable />
                      <el-table-column prop="unit" label="单位" width="90" sortable />
                      <el-table-column prop="query" label="PromQL" min-width="360" show-overflow-tooltip />
                      <el-table-column prop="node_query" label="节点 PromQL" min-width="360" show-overflow-tooltip />
                      <el-table-column label="诊断" width="90" fixed="right">
                        <template #default="{ row: item }">
                          <el-button v-if="item.query && item.type !== 'table'" size="small" @click="openDiagnose(row, item)">测试</el-button>
                          <span v-else>-</span>
                        </template>
                      </el-table-column>
                    </el-table>
                  </div>
                </template>
              </el-table-column>
              <el-table-column prop="name" label="名称" min-width="170" sortable />
              <el-table-column prop="type" label="类型" width="140" sortable>
                <template #default="{ row }">{{ templateTypeLabel(row.type) }}</template>
              </el-table-column>
              <el-table-column label="配置项" width="100" sortable :sort-method="templateColumnCountSortMethod">
                <template #default="{ row }">{{ templateColumnCount(row.config) }}</template>
              </el-table-column>
              <el-table-column prop="description" label="说明" min-width="180" sortable />
              <el-table-column prop="enabled" label="状态" width="90" sortable>
                <template #default="{ row }">
                  <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="操作" width="170" fixed="right">
                <template #default="{ row }">
                  <el-button size="small" @click="openTemplateEdit(row)">编辑</el-button>
                  <el-button size="small" type="danger" @click="removeTemplate(row)">删除</el-button>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </section>
      </el-tab-pane>

      <el-tab-pane label="绑定" name="bindings">
        <section class="panel">
          <div class="panel-body">
            <el-table :data="bindings" v-loading="loading" border>
              <el-table-column label="模板" min-width="170" sortable :sort-method="bindingTemplateSortMethod">
                <template #default="{ row }">{{ row.template?.name || row.template_id }}</template>
              </el-table-column>
              <el-table-column label="类型" width="140" sortable :sort-method="bindingTypeSortMethod">
                <template #default="{ row }">{{ templateTypeLabel(row.template?.type) }}</template>
              </el-table-column>
              <el-table-column prop="target_type" label="绑定范围" width="110" sortable />
              <el-table-column label="目标" min-width="170" sortable :sort-method="bindingTargetSortMethod">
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
          </div>
        </section>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="templateDialogVisible" :title="editingTemplate ? '编辑模板' : '新建模板'" width="1080px">
      <el-form label-width="100px" class="template-form">
        <div class="form-grid">
          <el-form-item label="名称"><el-input v-model="templateForm.name" /></el-form-item>
          <el-form-item label="类型">
            <el-select v-model="templateForm.type" class="full-width" @change="handleTemplateTypeChange">
              <el-option v-for="item in templateTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="启用"><el-switch v-model="templateForm.enabled" /></el-form-item>
        </div>
        <el-form-item label="说明"><el-input v-model="templateForm.description" /></el-form-item>
        <el-form-item v-if="usesBlockEditor" label="面板标题"><el-input v-model="templateConfigTitle" @input="syncVisualConfigToText" /></el-form-item>
        <el-tabs v-if="usesBlockEditor" v-model="templateEditorMode" class="config-editor-tabs">
          <el-tab-pane label="展示块" name="visual">
            <div class="blocks-editor">
              <div class="blocks-toolbar">
                <el-button size="small" type="primary" @click="addTemplateBlock('line_chart')">新增折线图</el-button>
                <el-button size="small" @click="addTemplateBlock('table')">新增表格</el-button>
              </div>
              <el-table :data="templateBlocks" size="small" border>
                <el-table-column type="index" width="48" />
                <el-table-column prop="key" label="Key" width="150">
                  <template #default="{ row }"><el-input v-model="row.key" size="small" @input="syncVisualConfigToText" /></template>
                </el-table-column>
                <el-table-column label="平台变量" width="260">
                  <template #default="{ row }">
                    <el-select v-model="row.variable_key" size="small" filterable clearable class="full-width" @change="applyBlockVariable(row)">
                      <el-option v-for="item in blockVariableOptions" :key="item.key" :label="`${item.name}（${item.key}）`" :value="item.key" />
                    </el-select>
                  </template>
                </el-table-column>
                <el-table-column prop="title" label="名称" width="160">
                  <template #default="{ row }"><el-input v-model="row.title" size="small" @input="syncVisualConfigToText" /></template>
                </el-table-column>
                <el-table-column label="模式" width="120">
                  <template #default="{ row }">
                    <el-select v-model="row.display_type" size="small" @change="handleBlockDisplayTypeChange(row)">
                      <el-option label="折线图" value="line_chart" />
                      <el-option label="表格" value="table" />
                      <el-option label="状态值" value="stat" />
                      <el-option label="状态" value="status" />
                    </el-select>
                  </template>
                </el-table-column>
                <el-table-column prop="unit" label="单位" width="90">
                  <template #default="{ row }"><el-input v-model="row.unit" size="small" @input="syncVisualConfigToText" /></template>
                </el-table-column>
                <el-table-column label="缓存" width="220">
                  <template #default="{ row }">
                    <div class="cache-editor">
                      <el-switch v-model="row.cache_enabled" size="small" @change="syncVisualConfigToText" />
                      <el-select v-model="row.cache_mode" size="small" clearable placeholder="默认" @change="syncVisualConfigToText">
                        <el-option label="优先缓存" value="prefer_cache" />
                        <el-option label="缓存优先" value="cache_first" />
                      </el-select>
                      <el-input-number v-model="row.cache_ttl_seconds" size="small" :min="0" :controls="false" placeholder="新鲜期" @change="syncVisualConfigToText" />
                      <el-input-number v-model="row.stale_ttl_seconds" size="small" :min="0" :controls="false" placeholder="保留期" @change="syncVisualConfigToText" />
                    </div>
                  </template>
                </el-table-column>
                <el-table-column label="PromQL / 查询配置" min-width="320">
                  <template #default="{ row }">
                    <el-input
                      v-if="row.display_type !== 'table'"
                      v-model="row.query"
                      size="small"
                      type="textarea"
                      :rows="2"
                      :disabled="Boolean(row.variable_key)"
                      @input="syncVisualConfigToText"
                    />
                    <el-input
                      v-else
                      v-model="row.queries_text"
                      size="small"
                      type="textarea"
                      :rows="3"
                      placeholder='{"value":"metric{site=\"$cluster\"}"}'
                      @input="syncVisualConfigToText"
                    />
                  </template>
                </el-table-column>
                <el-table-column label="节点 PromQL / 表格列" min-width="280">
                  <template #default="{ row }">
                    <el-input
                      v-if="row.display_type !== 'table'"
                      v-model="row.node_query"
                      size="small"
                      type="textarea"
                      :rows="2"
                      :disabled="Boolean(row.variable_key)"
                      @input="syncVisualConfigToText"
                    />
                    <el-input
                      v-else
                      v-model="row.columns_text"
                      size="small"
                      type="textarea"
                      :rows="3"
                      placeholder='[{"key":"name","title":"名称","source":"label","label":"name"}]'
                      @input="syncVisualConfigToText"
                    />
                  </template>
                </el-table-column>
                <el-table-column label="操作" width="76" fixed="right">
                  <template #default="{ $index }">
                    <el-button size="small" type="danger" @click="removeTemplateBlock($index)">删除</el-button>
                  </template>
                </el-table-column>
              </el-table>
            </div>
          </el-tab-pane>
          <el-tab-pane label="JSON" name="json">
            <el-input v-model="templateConfigText" type="textarea" :rows="16" :placeholder="templatePlaceholder" @change="syncTextToVisualConfig" />
          </el-tab-pane>
        </el-tabs>
        <el-form-item v-else label="模板配置">
          <el-input v-model="templateConfigText" type="textarea" :rows="14" :placeholder="templatePlaceholder" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="templateDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveTemplate">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="bindingDialogVisible" :title="editingBinding ? '编辑绑定' : '新建绑定'" width="760px">
      <el-form label-width="100px" class="template-form">
        <div class="form-grid">
          <el-form-item label="模板">
            <el-select v-model="bindingForm.template_id" class="full-width" filterable>
              <el-option v-for="item in templates" :key="item.id" :label="`${item.name} / ${templateTypeLabel(item.type)}`" :value="item.id" />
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
            <el-select v-model="bindingForm.cluster_id" class="full-width" clearable>
              <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
            </el-select>
          </el-form-item>
          <el-form-item v-if="bindingForm.target_type === 'role'" label="角色">
            <el-input v-model="bindingForm.role" placeholder="例如 gnode / cnode / io" />
          </el-form-item>
          <el-form-item v-if="bindingForm.target_type === 'node'" label="节点">
            <el-select v-model="bindingForm.node_id" class="full-width" filterable remote clearable :remote-method="searchNodes" :loading="nodesLoading">
              <el-option v-for="node in nodes" :key="node.id" :label="`${node.cluster?.name || node.cluster_id} / ${node.hostname}`" :value="node.id" />
            </el-select>
          </el-form-item>
          <el-form-item label="优先级">
            <el-input-number v-model="bindingForm.priority" :min="1" :max="10000" controls-position="right" />
          </el-form-item>
          <el-form-item label="启用"><el-switch v-model="bindingForm.enabled" /></el-form-item>
        </div>
        <el-form-item v-if="bindingForm.target_type === 'label'" label="选择器">
          <el-input v-model="selectorText" type="textarea" :rows="5" placeholder='{"role":"gnode","gpu_vendor":"nvidia"}' />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="bindingDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveBinding">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="diagnoseDialogVisible" title="模板查询诊断" width="880px">
      <el-form label-width="90px" class="template-form">
        <div class="form-grid">
          <el-form-item label="范围">
            <el-segmented v-model="diagnoseForm.scope" :options="diagnoseScopeOptions" @change="diagnoseResult = null" />
          </el-form-item>
          <el-form-item label="集群">
            <el-select v-model="diagnoseForm.cluster_id" class="full-width" filterable @change="handleDiagnoseClusterChange">
              <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
            </el-select>
          </el-form-item>
          <el-form-item v-if="diagnoseForm.scope === 'node'" label="节点">
            <el-select v-model="diagnoseForm.node_id" class="full-width" filterable remote :remote-method="searchNodes" :loading="nodesLoading" @change="diagnoseResult = null">
              <el-option v-for="node in diagnoseNodes" :key="node.id" :label="`${node.cluster?.name || node.cluster_id} / ${node.hostname}`" :value="node.id" />
            </el-select>
          </el-form-item>
        </div>
        <el-form-item label="配置项">
          <div class="diagnose-target">
            <strong>{{ diagnosingItem?.title || diagnosingItem?.key || '-' }}</strong>
            <span>{{ diagnosingTemplate?.name || '-' }}</span>
          </div>
        </el-form-item>
      </el-form>
      <div v-if="diagnoseResult" class="diagnose-result">
        <div class="diagnose-summary">
          <el-tag :type="diagnoseStatusType(diagnoseResult.status)">{{ diagnoseStatusText(diagnoseResult.status) }}</el-tag>
          <span>样本数：{{ diagnoseResult.sample_count }}</span>
          <span>数据源：{{ diagnoseResult.data_source || '-' }}</span>
          <span>最近样本：{{ formatTime(diagnoseResult.latest_at) }}</span>
        </div>
        <el-alert v-if="diagnoseResult.message" :title="diagnoseResult.message" :type="diagnoseResult.status === 'error' ? 'error' : 'warning'" show-icon :closable="false" />
        <div class="preview-heading">渲染后的 PromQL</div>
        <el-input :model-value="diagnoseResult.rendered_query" type="textarea" :rows="3" readonly />
        <div class="preview-heading">样本预览</div>
        <el-table :data="diagnoseResult.samples || []" size="small" border>
          <el-table-column label="指标标签" min-width="360">
            <template #default="{ row }">{{ JSON.stringify(row.metric || {}) }}</template>
          </el-table-column>
          <el-table-column label="值" width="140">
            <template #default="{ row }">{{ formatMetricValue(row.value) }}</template>
          </el-table-column>
          <el-table-column label="时间" width="190">
            <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
          </el-table-column>
        </el-table>
      </div>
      <template #footer>
        <el-button @click="diagnoseDialogVisible = false">关闭</el-button>
        <el-button type="primary" :loading="diagnosing" @click="runDiagnose">执行测试</el-button>
      </template>
    </el-dialog>

  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getClusters, getNodes, type ClusterItem, type NodeItem } from '../api/assets'
import NodeHealthTemplates from './NodeHealthTemplates.vue'
import JobMonitoringTemplates from './JobMonitoringTemplates.vue'
import { formatNumber } from '../utils/format'
import { getPlatformVariables, type PlatformVariableItem } from '../api/platformVariables'
import {
  createMetricTemplate,
  createMetricTemplateBinding,
  deleteMetricTemplate,
  deleteMetricTemplateBinding,
  diagnoseMetricTemplate,
  getMetricTemplateBindings,
  getMetricTemplates,
  importMonitoringPanelTemplates,
  updateMetricTemplate,
  updateMetricTemplateBinding,
  type DiagnoseMetricTemplateResponse,
  type MetricTemplateBindingItem,
  type MetricTemplateBindingPayload,
  type MetricTemplateItem,
  type MetricTemplatePayload,
} from '../api/metricTemplates'

const loading = ref(false)
const saving = ref(false)
const importing = ref(false)
const activeTab = ref('node-health')
const keyword = ref('')
const templateType = ref('')
const importClusterID = ref<number>()
const templates = ref<MetricTemplateItem[]>([])
const bindings = ref<MetricTemplateBindingItem[]>([])
const clusters = ref<ClusterItem[]>([])
const nodes = ref<NodeItem[]>([])
const platformVariables = ref<PlatformVariableItem[]>([])
const nodesLoading = ref(false)
const templateDialogVisible = ref(false)
const bindingDialogVisible = ref(false)
const diagnoseDialogVisible = ref(false)
const diagnosing = ref(false)
const editingTemplate = ref<MetricTemplateItem | null>(null)
const editingBinding = ref<MetricTemplateBindingItem | null>(null)
const diagnosingTemplate = ref<MetricTemplateItem | null>(null)
const diagnosingItem = ref<TemplateConfigItem | null>(null)
const diagnoseResult = ref<DiagnoseMetricTemplateResponse | null>(null)
const templateConfigText = ref('{}')
const templateEditorMode = ref<'visual' | 'json'>('visual')
const templateConfigTitle = ref('')
const templateBlocks = ref<TemplateBlockDraft[]>([])
const selectorText = ref('{}')

interface TemplateConfigItem {
  key: string
  variable_key?: string
  title: string
  type: string
  unit: string
  query: string
  node_query?: string
  ttl_seconds?: number
  description?: string
}

interface TemplateBlockDraft {
  key: string
  variable_key: string
  title: string
  type: string
  display_type: string
  unit: string
  query: string
  node_query: string
  ttl_seconds?: number
  cache_enabled?: boolean
  cache_mode?: 'prefer_cache' | 'cache_first'
  cache_ttl_seconds?: number
  stale_ttl_seconds?: number
  row_key_text: string
  queries_text: string
  columns_text: string
  description: string
}

const templateTypeOptions = [
  { label: '集群面板', value: 'cluster_panel' },
  { label: '节点面板', value: 'node_panel' },
  { label: 'GPU/加速卡', value: 'gpu_panel' },
  { label: '硬件/IPMI', value: 'hardware_panel' },
  { label: '存储/文件系统', value: 'storage_panel' },
  { label: '作业调度', value: 'job_panel' },
  { label: '用户监控', value: 'user_panel' },
  { label: '自定义', value: 'custom' },
]

const templateForm = reactive<MetricTemplatePayload>({
  name: '',
  type: 'cluster_panel',
  enabled: true,
  config: {},
  description: '',
})

const bindingForm = reactive<MetricTemplateBindingPayload>({
  template_id: 0,
  target_type: 'global',
  cluster_id: undefined,
  node_id: undefined,
  role: '',
  selector: {},
  priority: 100,
  enabled: true,
})

const diagnoseForm = reactive({
  scope: 'cluster' as 'cluster' | 'node',
  cluster_id: undefined as number | undefined,
  node_id: undefined as number | undefined,
})

const diagnoseScopeOptions = [
  { label: '集群', value: 'cluster' },
  { label: '节点', value: 'node' },
]

const diagnoseNodes = computed(() => {
  if (!diagnoseForm.cluster_id) return nodes.value
  return nodes.value.filter((node) => node.cluster_id === diagnoseForm.cluster_id)
})

const templatePlaceholder = computed(() => {
  return JSON.stringify(defaultTemplateConfig(templateForm.type), null, 2)
})

const usesBlockEditor = computed(() => templateForm.type !== 'node_health_table')
const blockVariableOptions = computed(() =>
  platformVariables.value
    .filter((item) => typeof item.config?.query === 'string' && item.config.query.trim())
    .sort((left, right) => variableDisplayOrder(left) - variableDisplayOrder(right)),
)

async function loadData() {
  loading.value = true
  try {
    const [templateRes, bindingRes, clusterRes, nodeRes, variableRes] = await Promise.all([
      getMetricTemplates({ page: 1, page_size: 100, keyword: keyword.value, type: templateType.value }),
      getMetricTemplateBindings({ page: 1, page_size: 100, type: templateType.value }),
      getClusters({ page: 1, page_size: 100 }),
      getNodes({ page: 1, page_size: 100, sort_by: 'hostname', sort_order: 'asc' }),
      getPlatformVariables({ page: 1, page_size: 1000, enabled: true }),
    ])
    templates.value = templateRes.items.filter((item) => item.type !== 'node_health_table')
    bindings.value = bindingRes.items.filter((item) => item.template?.type !== 'node_health_table')
    clusters.value = clusterRes.items
    nodes.value = nodeRes.items
    platformVariables.value = variableRes.items
    if (!importClusterID.value && clusters.value.length > 0) {
      importClusterID.value = clusters.value[0].id
    }
  } catch (error) {
    ElMessage.error('加载监控模板失败')
  } finally {
    loading.value = false
  }
}

async function importUnifiedExporterTemplates() {
  if (!importClusterID.value) {
    ElMessage.warning('请先选择集群')
    return
  }
  const cluster = clusters.value.find((item) => item.id === importClusterID.value)
  try {
    await ElMessageBox.confirm(
      `将停用 ${cluster?.name || importClusterID.value} 当前已有监控模板绑定，并绑定新 Exporter 模板。是否继续？`,
      '迁移新 Exporter 模板',
      { type: 'warning' },
    )
  } catch (error) {
    return
  }
  importing.value = true
  try {
    const result = await importMonitoringPanelTemplates(importClusterID.value, {
      source: 'unified_exporter',
      replace_bindings: true,
    })
    ElMessage.success(`迁移完成：模板 ${result.created_templates}/${result.skipped_templates}，新绑定 ${result.created_bindings}，停用旧绑定 ${result.disabled_bindings}`)
    await loadData()
  } catch (error) {
    ElMessage.error('迁移新 Exporter 模板失败')
  } finally {
    importing.value = false
  }
}

function openTemplateCreate() {
  editingTemplate.value = null
  Object.assign(templateForm, { name: '', type: 'cluster_panel', enabled: true, config: {}, description: '' })
  const config = defaultTemplateConfig('cluster_panel')
  templateConfigText.value = JSON.stringify(config, null, 2)
  hydrateTemplateEditor(config)
  templateDialogVisible.value = true
}

function openTemplateEdit(item: MetricTemplateItem) {
  editingTemplate.value = item
  Object.assign(templateForm, {
    name: item.name,
    type: item.type,
    enabled: item.enabled,
    config: item.config || {},
    description: item.description,
  })
  templateConfigText.value = JSON.stringify(item.config || {}, null, 2)
  hydrateTemplateEditor(item.config || {})
  templateDialogVisible.value = true
}

function handleTemplateTypeChange(type: string) {
  if (!editingTemplate.value) {
    const config = defaultTemplateConfig(type)
    templateConfigText.value = JSON.stringify(config, null, 2)
    hydrateTemplateEditor(config)
  }
}

function hydrateTemplateEditor(config: Record<string, unknown>) {
  templateEditorMode.value = 'visual'
  templateConfigTitle.value = String(config.title || '')
  const blocks = Array.isArray(config.blocks) ? config.blocks : []
  templateBlocks.value = blocks.map(blockDraftFromConfig)
}

function blockDraftFromConfig(raw: unknown): TemplateBlockDraft {
  const block = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const variableKey = String(block.variable_key || '')
  const variable = platformVariables.value.find((item) => item.key === variableKey)
  const displayType = String(block.display_type || block.type || 'line_chart')
  return {
    key: String(block.key || variable?.config?.block_key || variable?.config?.field || variable?.key || ''),
    variable_key: variableKey,
    title: String(block.title || variable?.name || ''),
    type: displayType,
    display_type: displayType,
    unit: String(block.unit || variable?.unit || ''),
    query: String(block.query || variable?.config?.query || ''),
    node_query: String(block.node_query || variable?.config?.node_query || ''),
    ttl_seconds: typeof block.ttl_seconds === 'number' ? block.ttl_seconds : undefined,
    cache_enabled: typeof block.cache_enabled === 'boolean' ? block.cache_enabled : undefined,
    cache_mode: block.cache_mode === 'prefer_cache' || block.cache_mode === 'cache_first' ? block.cache_mode : undefined,
    cache_ttl_seconds: typeof block.cache_ttl_seconds === 'number' ? block.cache_ttl_seconds : undefined,
    stale_ttl_seconds: typeof block.stale_ttl_seconds === 'number' ? block.stale_ttl_seconds : undefined,
    row_key_text: JSON.stringify(Array.isArray(block.row_key) ? block.row_key : [], null, 2),
    queries_text: JSON.stringify(block.queries && typeof block.queries === 'object' ? block.queries : {}, null, 2),
    columns_text: JSON.stringify(Array.isArray(block.columns) ? block.columns : [], null, 2),
    description: String(block.description || ''),
  }
}

function syncVisualConfigToText() {
  const config: Record<string, unknown> = {
    title: templateConfigTitle.value || templateTypeLabel(templateForm.type),
    blocks: templateBlocks.value.map(blockConfigFromDraft).filter((block) => block.key),
  }
  templateConfigText.value = JSON.stringify(config, null, 2)
}

function syncTextToVisualConfig() {
  if (!usesBlockEditor.value) return true
  try {
    const config = JSON.parse(templateConfigText.value || '{}')
    hydrateTemplateEditor(config)
    return true
  } catch (error) {
    ElMessage.error('模板配置必须是合法 JSON')
    return false
  }
}

function blockConfigFromDraft(draft: TemplateBlockDraft) {
  const displayType = draft.display_type || draft.type || 'line_chart'
  const hasVariable = Boolean(draft.variable_key.trim())
  const block: Record<string, unknown> = {
    key: draft.key.trim(),
    type: displayType,
    display_type: displayType,
  }
  if (hasVariable) {
    block.variable_key = draft.variable_key.trim()
  } else {
    block.title = draft.title.trim() || draft.key.trim()
    if (draft.unit.trim()) block.unit = draft.unit.trim()
  }
  if (draft.description.trim()) block.description = draft.description.trim()
  if (draft.ttl_seconds) block.ttl_seconds = draft.ttl_seconds
  if (typeof draft.cache_enabled === 'boolean') block.cache_enabled = draft.cache_enabled
  if (draft.cache_mode) block.cache_mode = draft.cache_mode
  if (draft.cache_ttl_seconds) block.cache_ttl_seconds = draft.cache_ttl_seconds
  if (draft.stale_ttl_seconds) block.stale_ttl_seconds = draft.stale_ttl_seconds

  if (displayType === 'table') {
    block.row_key = parseJSONField(draft.row_key_text, [])
    block.queries = parseJSONField(draft.queries_text, {})
    block.columns = parseJSONField(draft.columns_text, [])
  } else {
    if (!hasVariable) {
      block.query = draft.query.trim()
      if (draft.node_query.trim()) block.node_query = draft.node_query.trim()
    }
  }
  return block
}

function parseJSONField<T>(text: string, fallback: T): T {
  try {
    return JSON.parse(text || JSON.stringify(fallback))
  } catch (error) {
    return fallback
  }
}

function addTemplateBlock(type: 'line_chart' | 'table') {
  if (type === 'table') {
    templateBlocks.value.push({
      key: `table_${templateBlocks.value.length + 1}`,
      variable_key: '',
      title: '新表格',
      type: 'table',
      display_type: 'table',
      unit: '',
      query: '',
      node_query: '',
      cache_enabled: true,
      cache_mode: 'prefer_cache',
      cache_ttl_seconds: 60,
      stale_ttl_seconds: 1800,
      row_key_text: JSON.stringify(['name'], null, 2),
      queries_text: JSON.stringify({ value: 'metric_name{site="$cluster"}' }, null, 2),
      columns_text: JSON.stringify([{ key: 'name', title: '名称', source: 'label', label: 'name' }, { key: 'value', title: '值', source: 'metric', query: 'value', format: 'number' }], null, 2),
      description: '',
    })
  } else {
    templateBlocks.value.push({
      key: `metric_${templateBlocks.value.length + 1}`,
      variable_key: '',
      title: '新折线图',
      type: 'line_chart',
      display_type: 'line_chart',
      unit: '',
      query: 'metric_name{site="$cluster"}',
      node_query: '',
      cache_enabled: true,
      cache_mode: undefined,
      cache_ttl_seconds: undefined,
      stale_ttl_seconds: undefined,
      row_key_text: '[]',
      queries_text: '{}',
      columns_text: '[]',
      description: '',
    })
  }
  syncVisualConfigToText()
}

function applyBlockVariable(row: TemplateBlockDraft) {
  const variable = platformVariables.value.find((item) => item.key === row.variable_key)
  if (!variable) {
    syncVisualConfigToText()
    return
  }
  row.key = String(variable.config?.block_key || variable.config?.field || variable.key)
  row.title = variable.name
  row.unit = variable.unit || ''
  row.query = String(variable.config?.query || '')
  row.node_query = String(variable.config?.node_query || '')
  const displayType = String(variable.config?.display_type || variable.config?.block_display_type || row.display_type || 'line_chart')
  row.display_type = displayType
  row.type = displayType
  row.ttl_seconds = numberOrUndefined(variable.config?.ttl_seconds)
  row.cache_ttl_seconds = numberOrUndefined(variable.config?.cache_ttl_seconds)
  row.stale_ttl_seconds = numberOrUndefined(variable.config?.stale_ttl_seconds)
  syncVisualConfigToText()
}

function numberOrUndefined(value: unknown) {
  const number = Number(value)
  return Number.isFinite(number) && number > 0 ? number : undefined
}

function variableDisplayOrder(variable: PlatformVariableItem) {
  const order = Number(variable.config?.display_order)
  return Number.isFinite(order) ? order : variable.priority || 1000
}

function removeTemplateBlock(index: number) {
  templateBlocks.value.splice(index, 1)
  syncVisualConfigToText()
}

function handleBlockDisplayTypeChange(row: TemplateBlockDraft) {
  row.type = row.display_type
  if (row.display_type === 'table' && row.queries_text === '{}') {
    row.cache_enabled = true
    row.cache_mode = 'prefer_cache'
    row.cache_ttl_seconds = row.cache_ttl_seconds || 60
    row.stale_ttl_seconds = row.stale_ttl_seconds || 1800
    row.row_key_text = JSON.stringify(['name'], null, 2)
    row.queries_text = JSON.stringify({ value: 'metric_name{site="$cluster"}' }, null, 2)
    row.columns_text = JSON.stringify([{ key: 'name', title: '名称', source: 'label', label: 'name' }, { key: 'value', title: '值', source: 'metric', query: 'value', format: 'number' }], null, 2)
  }
  syncVisualConfigToText()
}

async function saveTemplate() {
  if (usesBlockEditor.value && templateEditorMode.value === 'visual') {
    syncVisualConfigToText()
  } else if (usesBlockEditor.value) {
    syncTextToVisualConfig()
  }
  let config: Record<string, unknown>
  try {
    config = JSON.parse(templateConfigText.value || '{}')
  } catch (error) {
    ElMessage.error('模板配置必须是合法 JSON')
    return
  }
  saving.value = true
  try {
    const payload = { ...templateForm, config }
    if (editingTemplate.value) await updateMetricTemplate(editingTemplate.value.id, payload)
    else await createMetricTemplate(payload)
    ElMessage.success('模板已保存')
    templateDialogVisible.value = false
    await loadData()
  } catch (error) {
    ElMessage.error('保存模板失败')
  } finally {
    saving.value = false
  }
}

async function removeTemplate(item: MetricTemplateItem) {
  try {
    await ElMessageBox.confirm(`确认删除模板 ${item.name}？`, '删除模板', { type: 'warning' })
    await deleteMetricTemplate(item.id)
    ElMessage.success('模板已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除模板失败')
  }
}

function openBindingCreate() {
  editingBinding.value = null
  Object.assign(bindingForm, {
    template_id: templates.value[0]?.id || 0,
    target_type: 'global',
    cluster_id: undefined,
    node_id: undefined,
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
    template_id: item.template_id,
    target_type: item.target_type,
    cluster_id: item.cluster_id,
    node_id: item.node_id,
    role: item.role,
    selector: item.selector || {},
    priority: item.priority,
    enabled: item.enabled,
  })
  selectorText.value = JSON.stringify(item.selector || {}, null, 2)
  bindingDialogVisible.value = true
}

async function saveBinding() {
  let selector: Record<string, unknown> = {}
  if (bindingForm.target_type === 'label') {
    try {
      selector = JSON.parse(selectorText.value || '{}')
    } catch (error) {
      ElMessage.error('选择器必须是合法 JSON')
      return
    }
  }
  const payload = { ...bindingForm, selector }
  if (payload.target_type !== 'cluster' && payload.target_type !== 'label') payload.cluster_id = undefined
  if (payload.target_type !== 'node') payload.node_id = undefined
  if (payload.target_type !== 'role') payload.role = ''
  saving.value = true
  try {
    if (editingBinding.value) await updateMetricTemplateBinding(editingBinding.value.id, payload)
    else await createMetricTemplateBinding(payload)
    ElMessage.success('绑定已保存')
    bindingDialogVisible.value = false
    await loadData()
  } catch (error) {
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

function openDiagnose(template: MetricTemplateItem, item: TemplateConfigItem) {
  diagnosingTemplate.value = template
  diagnosingItem.value = item
  diagnoseResult.value = null
  diagnoseForm.scope = item.node_query ? 'node' : 'cluster'
  diagnoseForm.cluster_id = selectedDiagnoseClusterID(template)
  diagnoseForm.node_id = diagnoseForm.scope === 'node' ? firstDiagnoseNodeID(diagnoseForm.cluster_id) : undefined
  diagnoseDialogVisible.value = true
}

async function runDiagnose() {
  if (!diagnosingTemplate.value || !diagnosingItem.value) return
  if (!diagnoseForm.cluster_id) {
    ElMessage.warning('请选择集群')
    return
  }
  if (diagnoseForm.scope === 'node' && !diagnoseForm.node_id) {
    ElMessage.warning('请选择节点')
    return
  }

  diagnosing.value = true
  try {
    diagnoseResult.value = await diagnoseMetricTemplate({
      template_id: diagnosingTemplate.value.id,
      panel_key: diagnosingItem.value.key,
      cluster_id: diagnoseForm.cluster_id,
      node_id: diagnoseForm.scope === 'node' ? diagnoseForm.node_id : undefined,
      scope: diagnoseForm.scope,
    })
  } catch (error) {
    ElMessage.error('查询诊断失败')
  } finally {
    diagnosing.value = false
  }
}

function handleDiagnoseClusterChange() {
  diagnoseResult.value = null
  if (diagnoseForm.scope === 'node') {
    diagnoseForm.node_id = firstDiagnoseNodeID(diagnoseForm.cluster_id)
  }
}

function selectedDiagnoseClusterID(template: MetricTemplateItem) {
  const binding = bindings.value.find((item) => item.template_id === template.id && item.cluster_id)
  return binding?.cluster_id || clusters.value[0]?.id
}

function firstDiagnoseNodeID(clusterID?: number) {
  const node = nodes.value.find((item) => !clusterID || item.cluster_id === clusterID)
  return node?.id
}

async function searchNodes(keyword: string) {
  nodesLoading.value = true
  try {
    const res = await getNodes({ page: 1, page_size: 100, keyword, sort_by: 'hostname', sort_order: 'asc' })
    nodes.value = res.items
  } catch (error) {
    ElMessage.error('搜索节点失败')
  } finally {
    nodesLoading.value = false
  }
}

function diagnoseStatusType(status: string) {
  if (status === 'normal') return 'success'
  if (status === 'no_data') return 'warning'
  return 'danger'
}

function diagnoseStatusText(status: string) {
  if (status === 'normal') return '有数据'
  if (status === 'no_data') return '无数据'
  return '错误'
}

function formatMetricValue(value?: number) {
  return formatNumber(value, 1)
}

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function templateTypeLabel(value?: string) {
  const text = value || 'custom'
  if (text === 'node_health_table') return '节点健康列表'
  return templateTypeOptions.find((item) => item.value === text)?.label || text
}

function templateColumnCount(config: Record<string, unknown>) {
  return templateConfigItems(config).length
}

function templateColumnCountSortMethod(left: MetricTemplateItem, right: MetricTemplateItem) {
  return templateColumnCount(left.config || {}) - templateColumnCount(right.config || {})
}

function configItemSource(config: Record<string, unknown>) {
  if (Array.isArray(config?.blocks)) return '监控展示块 blocks'
  if (Array.isArray(config?.columns)) return '节点健康列配置 columns'
  return '暂无配置项'
}

function templateConfigItems(config: Record<string, unknown>) {
  return configItemsFromConfig(config)
}

function configItemsFromConfig(config: Record<string, unknown>) {
  const rawItems = Array.isArray(config?.columns)
    ? config.columns
    : Array.isArray(config?.blocks)
      ? config.blocks
      : []
  return rawItems.map(normalizeConfigItem)
}

function normalizeConfigItem(raw: unknown): TemplateConfigItem {
  const item = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const columnCount = Array.isArray(item.columns) ? item.columns.length : 0
  const queryCount = item.queries && typeof item.queries === 'object' && !Array.isArray(item.queries) ? Object.keys(item.queries).length : 0
  return {
    key: String(item.key || ''),
    variable_key: String(item.variable_key || ''),
    title: String(item.title || ''),
    type: String(item.type || 'stat'),
    unit: String(item.unit || ''),
    query: String(item.query || (queryCount ? `${queryCount} 个查询` : '')),
    node_query: String(item.node_query || ''),
    ttl_seconds: Number(item.ttl_seconds || 0),
    description: columnCount ? `${columnCount} 列` : '',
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

function bindingTypeSortMethod(left: MetricTemplateBindingItem, right: MetricTemplateBindingItem) {
  return templateTypeLabel(left.template?.type).localeCompare(templateTypeLabel(right.template?.type))
}

function bindingTargetSortMethod(left: MetricTemplateBindingItem, right: MetricTemplateBindingItem) {
  return String(bindingTarget(left)).localeCompare(String(bindingTarget(right)))
}

function defaultTemplateConfig(type: string) {
  if (type === 'node_health_table') {
    return {
      columns: [
        { key: 'node_up', title: '在线', type: 'status', query: 'up{cluster="$cluster"}' },
        { key: 'load1', title: 'Load1', type: 'stat', query: 'ce_node_load1{cluster="$cluster"}' },
        {
          key: 'network_rx',
          title: '入站带宽',
          type: 'stat',
          unit: 'B/s',
          query: 'sum by (instance) (rate(node_network_receive_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))',
        },
        {
          key: 'network_tx',
          title: '出站带宽',
          type: 'stat',
          unit: 'B/s',
          query: 'sum by (instance) (rate(node_network_transmit_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))',
        },
        {
          key: 'ipmi_inlet_temperature',
          title: '进风温度',
          type: 'stat',
          unit: 'C',
          ttl_seconds: 1800,
          query: 'avg by (node, instance) (ipmi_inlet_temp_celsius{cluster="$cluster"}) or avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~".*Inlet Temp"})',
        },
        {
          key: 'ipmi_outlet_temperature',
          title: '出风温度',
          type: 'stat',
          unit: 'C',
          ttl_seconds: 1800,
          query: 'avg by (node, instance) (ipmi_outlet_temp_celsius{cluster="$cluster"}) or avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~".*Outlet.*Temp"})',
        },
        {
          key: 'ipmi_cpu_temperature',
          title: 'CPU 温度',
          type: 'stat',
          unit: 'C',
          ttl_seconds: 1800,
          query: 'avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~"CPU.*(DTS|MEM Temp|VRD Temp|VDDQ Temp|Core Rem)"})',
        },
        {
          key: 'ipmi_gpu_temperature',
          title: 'GPU IPMI 温度',
          type: 'stat',
          unit: 'C',
          ttl_seconds: 1800,
          query: 'avg by (node, instance) (ipmi_gpu_temp_celsius{cluster="$cluster"}) or avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~"GPU.*Temp"})',
        },
        {
          key: 'ipmi_power',
          title: '整机功耗',
          type: 'stat',
          unit: 'W',
          ttl_seconds: 1800,
          query: 'avg by (node, instance) (ipmi_power_watts{cluster="$cluster",sensor="Power"})',
        },
        {
          key: 'psu1_power',
          title: 'PSU1 功耗',
          type: 'stat',
          unit: 'W',
          ttl_seconds: 1800,
          query: 'avg by (node, instance) (ipmi_power_watts{cluster="$cluster",sensor="Power1"})',
        },
        {
          key: 'psu2_power',
          title: 'PSU2 功耗',
          type: 'stat',
          unit: 'W',
          ttl_seconds: 1800,
          query: 'avg by (node, instance) (ipmi_power_watts{cluster="$cluster",sensor="Power2"})',
        },
        {
          key: 'local_disk_read_iops',
          title: '本地盘读 IOPS',
          type: 'stat',
          unit: 'IOPS',
          query: 'sum by (instance) (rate(node_disk_reads_completed_total{cluster="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))',
        },
        {
          key: 'local_disk_write_iops',
          title: '本地盘写 IOPS',
          type: 'stat',
          unit: 'IOPS',
          query: 'sum by (instance) (rate(node_disk_writes_completed_total{cluster="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))',
        },
      ],
    }
  }
  if (type === 'cluster_panel') {
    return {
      title: '性能监控',
      blocks: [
        variableLineBlock('cluster.cpu_usage_percent'),
        variableLineBlock('cluster.memory_usage_percent'),
        variableLineBlock('cluster.load1'),
        variableLineBlock('cluster.network_receive_bps'),
        variableLineBlock('cluster.network_transmit_bps'),
      ],
    }
  }
  if (type === 'gpu_panel') {
    return {
      title: '加速卡监控',
      blocks: [
        variableLineBlock('gpu.cluster.usage_percent'),
        variableLineBlock('gpu.cluster.temperature_celsius'),
        variableLineBlock('gpu.cluster.power_watts'),
      ],
    }
  }
  if (type === 'hardware_panel') {
    return {
      title: '硬件监控',
      blocks: [
        variableLineBlock('hardware.fan_speed_rpm'),
        variableLineBlock('hardware.node_power_watts'),
        variableLineBlock('hardware.cpu_temperature_celsius'),
        variableLineBlock('hardware.outlet_temperature_celsius'),
      ],
    }
  }
  if (type === 'storage_panel') {
    return {
      title: '存储和文件系统监控',
      blocks: [
        variableLineBlock('gpfs.cluster.read_bps'),
        variableLineBlock('gpfs.cluster.write_bps'),
        variableLineBlock('gpfs.storage_pool.data_usage_percent'),
        variableLineBlock('gpfs.storage_pool.metadata_usage_percent'),
      ],
    }
  }
  if (type === 'job_panel') {
    return {
      title: '作业调度监控',
      blocks: [
        lineChartBlock('running_jobs', '运行作业数', '', 'count by (cluster) (sum by (cluster,jobid,user) (hpc_job_processes{cluster="$cluster"}))'),
        lineChartBlock('job_cpu_rate', 'Job CPU 速率', 'cores', 'sum by (cluster) (rate(hpc_job_cpu_seconds_total{cluster="$cluster"}[5m]))'),
        lineChartBlock('job_memory_rss', 'Job RSS 内存', 'B', 'sum by (cluster) (hpc_job_memory_rss_bytes{cluster="$cluster"})'),
        lineChartBlock('job_io_read', 'Job 读取', 'B/s', 'sum by (cluster) (rate(hpc_job_io_read_bytes_total{cluster="$cluster"}[5m]))'),
        lineChartBlock('job_io_write', 'Job 写入', 'B/s', 'sum by (cluster) (rate(hpc_job_io_write_bytes_total{cluster="$cluster"}[5m]))'),
        lineChartBlock('job_processes', 'Job 进程数', '', 'sum by (cluster) (hpc_job_processes{cluster="$cluster"})'),
      ],
    }
  }
  if (type === 'user_panel') {
    return {
      title: '用户监控',
      blocks: [
        lineChartBlock('active_users', '活跃用户数', '', 'count by (cluster) (hpc_user_login_session_active{cluster="$cluster"} > 0)'),
        lineChartBlock('zombie_process_users', '僵尸进程用户数', '', 'count by (cluster) (hpc_user_zombie_processes{cluster="$cluster"} > 0)'),
      ],
    }
  }
  return { blocks: [] }
}

function lineChartBlock(key: string, title: string, unit: string, query: string) {
  return { key, title, type: 'line_chart', display_type: 'line_chart', unit, query }
}

function variableLineBlock(variableKey: string) {
  const variable = platformVariables.value.find((item) => item.key === variableKey)
  return {
    key: String(variable?.config?.block_key || variable?.config?.field || variableKey),
    variable_key: variableKey,
    type: 'line_chart',
    display_type: String(variable?.config?.display_type || 'line_chart'),
  }
}

onMounted(loadData)
</script>

<style scoped>
.filter-select {
  width: 180px;
}

.header-cluster-select {
  width: 180px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 14px;
}

.full-width {
  width: 100%;
}

.template-config-preview {
  padding: 10px 12px;
  background: var(--ops-surface-muted);
}

.config-editor-tabs {
  margin-left: 100px;
}

.blocks-editor {
  display: grid;
  gap: 10px;
}

.blocks-toolbar {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
}

.cache-editor {
  display: grid;
  grid-template-columns: 46px minmax(0, 1fr);
  gap: 6px;
  align-items: center;
}

.cache-editor :deep(.el-input-number) {
  width: 100%;
}

.preview-heading {
  margin-top: 12px;
  margin-bottom: 8px;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.diagnose-target,
.diagnose-summary {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.diagnose-target span,
.diagnose-summary {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.diagnose-result {
  display: grid;
  gap: 12px;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }

  .config-editor-tabs {
    margin-left: 0;
  }
}
</style>
