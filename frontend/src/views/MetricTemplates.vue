<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">监控模板</h1>
        <p class="page-subtitle">按用途创建模板，再绑定到全局、集群、角色或节点</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button @click="openImportDialog">导入集群监控</el-button>
        <el-button type="primary" @click="openTemplateCreate">新建模板</el-button>
        <el-button @click="openBindingCreate">新建绑定</el-button>
      </el-space>
    </div>

    <el-tabs v-model="activeTab">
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
                      <el-table-column prop="key" label="Key" width="150" />
                      <el-table-column prop="title" label="名称" width="150" />
                      <el-table-column prop="type" label="类型" width="100" />
                      <el-table-column prop="unit" label="单位" width="90" />
                      <el-table-column prop="query" label="PromQL" min-width="360" show-overflow-tooltip />
                      <el-table-column prop="node_query" label="节点 PromQL" min-width="360" show-overflow-tooltip />
                    </el-table>
                  </div>
                </template>
              </el-table-column>
              <el-table-column prop="name" label="名称" min-width="170" />
              <el-table-column label="类型" width="140">
                <template #default="{ row }">{{ templateTypeLabel(row.type) }}</template>
              </el-table-column>
              <el-table-column label="配置项" width="100">
                <template #default="{ row }">{{ templateColumnCount(row.config) }}</template>
              </el-table-column>
              <el-table-column prop="description" label="说明" min-width="180" />
              <el-table-column label="状态" width="90">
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
              <el-table-column label="模板" min-width="170">
                <template #default="{ row }">{{ row.template?.name || row.template_id }}</template>
              </el-table-column>
              <el-table-column label="类型" width="140">
                <template #default="{ row }">{{ templateTypeLabel(row.template?.type) }}</template>
              </el-table-column>
              <el-table-column prop="target_type" label="绑定范围" width="110" />
              <el-table-column label="目标" min-width="170">
                <template #default="{ row }">{{ bindingTarget(row) }}</template>
              </el-table-column>
              <el-table-column prop="priority" label="优先级" width="90" />
              <el-table-column label="状态" width="90">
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

    <el-dialog v-model="templateDialogVisible" :title="editingTemplate ? '编辑模板' : '新建模板'" width="820px">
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
        <el-form-item v-if="templateForm.type === 'node_health_table'" label="节点列">
          <div class="column-editor">
            <el-table :data="nodeColumnEditor" size="small" border>
              <el-table-column label="Key" width="150">
                <template #default="{ row }"><el-input v-model="row.key" /></template>
              </el-table-column>
              <el-table-column label="名称" width="130">
                <template #default="{ row }"><el-input v-model="row.title" /></template>
              </el-table-column>
              <el-table-column label="类型" width="110">
                <template #default="{ row }">
                  <el-select v-model="row.type">
                    <el-option label="stat" value="stat" />
                    <el-option label="status" value="status" />
                  </el-select>
                </template>
              </el-table-column>
              <el-table-column label="单位" width="100">
                <template #default="{ row }"><el-input v-model="row.unit" placeholder="%, B/s, C" /></template>
              </el-table-column>
              <el-table-column label="缓存(秒)" width="120">
                <template #default="{ row }"><el-input-number v-model="row.ttl_seconds" :min="0" :max="86400" controls-position="right" /></template>
              </el-table-column>
              <el-table-column label="PromQL" min-width="360">
                <template #default="{ row }"><el-input v-model="row.query" type="textarea" :rows="2" /></template>
              </el-table-column>
              <el-table-column label="操作" width="90" fixed="right">
                <template #default="{ $index }">
                  <el-button size="small" type="danger" :icon="Delete" @click="removeNodeColumn($index)" />
                </template>
              </el-table-column>
            </el-table>
            <div class="column-editor-actions">
              <el-button size="small" :icon="Plus" @click="addNodeColumn">添加列</el-button>
            </div>
          </div>
        </el-form-item>
        <el-form-item label="模板配置">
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

    <el-dialog v-model="importDialogVisible" title="导入集群监控模板" width="520px">
      <el-form label-width="90px">
        <el-form-item label="集群">
          <el-select v-model="importClusterID" class="full-width" filterable>
            <el-option v-for="cluster in clusters" :key="cluster.id" :label="`${cluster.name} / ${cluster.code}`" :value="cluster.id" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="importDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="importMonitoringTemplates">导入</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Plus, Refresh } from '@element-plus/icons-vue'
import { getClusters, getNodes, type ClusterItem, type NodeItem } from '../api/assets'
import {
  createMetricTemplate,
  createMetricTemplateBinding,
  deleteMetricTemplate,
  deleteMetricTemplateBinding,
  getMetricTemplateBindings,
  getMetricTemplates,
  importMonitoringPanelTemplates,
  updateMetricTemplate,
  updateMetricTemplateBinding,
  type MetricTemplateBindingItem,
  type MetricTemplateBindingPayload,
  type MetricTemplateItem,
  type MetricTemplatePayload,
} from '../api/metricTemplates'

const loading = ref(false)
const saving = ref(false)
const activeTab = ref('templates')
const keyword = ref('')
const templateType = ref('')
const templates = ref<MetricTemplateItem[]>([])
const bindings = ref<MetricTemplateBindingItem[]>([])
const clusters = ref<ClusterItem[]>([])
const nodes = ref<NodeItem[]>([])
const nodesLoading = ref(false)
const templateDialogVisible = ref(false)
const bindingDialogVisible = ref(false)
const importDialogVisible = ref(false)
const editingTemplate = ref<MetricTemplateItem | null>(null)
const editingBinding = ref<MetricTemplateBindingItem | null>(null)
const templateConfigText = ref('{}')
const selectorText = ref('{}')
const importClusterID = ref<number>()
const nodeColumnEditor = ref<TemplateConfigItem[]>([])

interface TemplateConfigItem {
  key: string
  title: string
  type: string
  unit: string
  query: string
  node_query?: string
  ttl_seconds?: number
}

const templateTypeOptions = [
  { label: '节点健康列表', value: 'node_health_table' },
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
  type: 'node_health_table',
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

const templatePlaceholder = computed(() => {
  return JSON.stringify(defaultTemplateConfig(templateForm.type), null, 2)
})

async function loadData() {
  loading.value = true
  try {
    const [templateRes, bindingRes, clusterRes, nodeRes] = await Promise.all([
      getMetricTemplates({ page: 1, page_size: 100, keyword: keyword.value, type: templateType.value }),
      getMetricTemplateBindings({ page: 1, page_size: 100, type: templateType.value }),
      getClusters({ page: 1, page_size: 100 }),
      getNodes({ page: 1, page_size: 100, sort_by: 'hostname', sort_order: 'asc' }),
    ])
    templates.value = templateRes.items
    bindings.value = bindingRes.items
    clusters.value = clusterRes.items
    nodes.value = nodeRes.items
  } catch (error) {
    ElMessage.error('加载监控模板失败')
  } finally {
    loading.value = false
  }
}

function openTemplateCreate() {
  editingTemplate.value = null
  Object.assign(templateForm, { name: '', type: 'node_health_table', enabled: true, config: {}, description: '' })
  const config = defaultTemplateConfig('node_health_table')
  templateConfigText.value = JSON.stringify(config, null, 2)
  nodeColumnEditor.value = configItemsFromConfig(config)
  templateDialogVisible.value = true
}

function openImportDialog() {
  importClusterID.value = clusters.value[0]?.id
  importDialogVisible.value = true
}

async function importMonitoringTemplates() {
  if (!importClusterID.value) {
    ElMessage.warning('请选择集群')
    return
  }
  saving.value = true
  try {
    const res = await importMonitoringPanelTemplates(importClusterID.value)
    ElMessage.success(`已导入 ${res.created_templates} 个模板，新增 ${res.created_bindings} 个绑定`)
    importDialogVisible.value = false
    await loadData()
  } catch {
    ElMessage.error('导入集群监控模板失败')
  } finally {
    saving.value = false
  }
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
  nodeColumnEditor.value = configItemsFromConfig(item.config || {})
  templateDialogVisible.value = true
}

function handleTemplateTypeChange(type: string) {
  if (!editingTemplate.value) {
    const config = defaultTemplateConfig(type)
    templateConfigText.value = JSON.stringify(config, null, 2)
    nodeColumnEditor.value = configItemsFromConfig(config)
  }
}

async function saveTemplate() {
  let config: Record<string, unknown>
  try {
    config = JSON.parse(templateConfigText.value || '{}')
  } catch (error) {
    ElMessage.error('模板配置必须是合法 JSON')
    return
  }
  if (templateForm.type === 'node_health_table') {
    config.columns = nodeColumnEditor.value
      .map((item) => ({
        key: item.key.trim(),
        title: item.title.trim(),
        type: item.type.trim() || 'stat',
        unit: item.unit.trim(),
        query: item.query.trim(),
        ttl_seconds: item.ttl_seconds || 0,
      }))
      .filter((item) => item.key && item.query)
    templateConfigText.value = JSON.stringify(config, null, 2)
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

function templateTypeLabel(value?: string) {
  const text = value || 'custom'
  return templateTypeOptions.find((item) => item.value === text)?.label || text
}

function templateColumnCount(config: Record<string, unknown>) {
  return templateConfigItems(config).length
}

function configItemSource(config: Record<string, unknown>) {
  if (Array.isArray(config?.columns)) return '节点健康列配置 columns'
  if (Array.isArray(config?.node_table_columns)) return '节点健康列配置 node_table_columns'
  if (Array.isArray(config?.panels)) return '监控面板 panels'
  if (Array.isArray(config?.trends)) return '趋势配置 trends'
  return '暂无配置项'
}

function templateConfigItems(config: Record<string, unknown>) {
  return configItemsFromConfig(config)
}

function configItemsFromConfig(config: Record<string, unknown>) {
  const rawItems = Array.isArray(config?.columns)
    ? config.columns
    : Array.isArray(config?.node_table_columns)
      ? config.node_table_columns
      : Array.isArray(config?.panels)
        ? config.panels
        : Array.isArray(config?.trends)
          ? config.trends
          : []
  return rawItems.map(normalizeConfigItem)
}

function normalizeConfigItem(raw: unknown): TemplateConfigItem {
  const item = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  return {
    key: String(item.key || ''),
    title: String(item.title || ''),
    type: String(item.type || 'stat'),
    unit: String(item.unit || ''),
    query: String(item.query || ''),
    node_query: String(item.node_query || ''),
    ttl_seconds: Number(item.ttl_seconds || 0),
  }
}

function addNodeColumn() {
  nodeColumnEditor.value.push({ key: '', title: '', type: 'stat', unit: '', query: '', ttl_seconds: 0 })
}

function removeNodeColumn(index: number) {
  nodeColumnEditor.value.splice(index, 1)
}

function bindingTarget(item: MetricTemplateBindingItem) {
  if (item.target_type === 'global') return '全局'
  if (item.target_type === 'cluster') return item.cluster?.name || item.cluster_id || '-'
  if (item.target_type === 'node') return item.node?.hostname || item.node_id || '-'
  if (item.target_type === 'role') return item.role || '-'
  if (item.target_type === 'label') return JSON.stringify(item.selector || {})
  return '-'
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
      panels: [
        { key: 'cpu_usage', title: 'CPU 使用率', type: 'line', unit: '%', query: '(1 - avg by (cluster) (rate(node_cpu_seconds_total{cluster="$cluster",mode="idle"}[5m]))) * 100' },
        { key: 'memory_usage', title: '内存使用率', type: 'line', unit: '%', query: '(1 - sum by (cluster) (node_memory_MemAvailable_bytes{cluster="$cluster"}) / sum by (cluster) (node_memory_MemTotal_bytes{cluster="$cluster"})) * 100' },
        { key: 'load1', title: '平均 Load1', type: 'line', query: 'avg by (cluster) (ce_node_load1{cluster="$cluster"})' },
      ],
    }
  }
  if (type === 'gpu_panel') {
    return {
      title: '加速卡监控',
      panels: [
        { key: 'gpu_utilization', title: 'GPU 利用率', type: 'line', unit: '%', query: 'avg by (cluster) (DCGM_FI_DEV_GPU_UTIL{cluster="$cluster"})' },
        { key: 'gpu_temperature', title: 'GPU 温度', type: 'line', unit: '℃', query: 'avg by (cluster) (DCGM_FI_DEV_GPU_TEMP{cluster="$cluster"})' },
        { key: 'gpu_power', title: 'GPU 功率', type: 'line', unit: 'W', query: 'avg by (cluster) (DCGM_FI_DEV_POWER_USAGE{cluster="$cluster"})' },
      ],
    }
  }
  if (type === 'hardware_panel') {
    return {
      title: '硬件监控',
      panels: [
        { key: 'inlet_temperature', title: '进风温度', type: 'line', unit: '℃', query: 'avg by (cluster) (ipmi_temperature_celsius{cluster="$cluster"})' },
        { key: 'fan_speed', title: '风扇转速', type: 'line', unit: 'RPM', query: 'avg by (cluster) (ipmi_fan_speed_rpm{cluster="$cluster"})' },
        { key: 'voltage', title: '电压', type: 'line', unit: 'V', query: 'avg by (cluster) (ipmi_voltage_volts{cluster="$cluster"})' },
      ],
    }
  }
  if (type === 'storage_panel') {
    return {
      title: '存储和文件系统监控',
      panels: [
        { key: 'filesystem_usage', title: '文件系统使用率', type: 'line', unit: '%', query: '(1 - sum by (cluster) (node_filesystem_avail_bytes{cluster="$cluster",fstype!~"tmpfs|overlay"}) / sum by (cluster) (node_filesystem_size_bytes{cluster="$cluster",fstype!~"tmpfs|overlay"})) * 100' },
        { key: 'inode_usage', title: 'Inode 使用率', type: 'line', unit: '%', query: '(1 - sum by (cluster) (node_filesystem_files_free{cluster="$cluster",fstype!~"tmpfs|overlay"}) / sum by (cluster) (node_filesystem_files{cluster="$cluster",fstype!~"tmpfs|overlay"})) * 100' },
        { key: 'io_wait', title: 'IO Wait', type: 'line', unit: '%', query: 'avg by (cluster) (rate(node_cpu_seconds_total{cluster="$cluster",mode="iowait"}[5m])) * 100' },
      ],
    }
  }
  if (type === 'job_panel') {
    return {
      title: '作业调度监控',
      panels: [
        { key: 'pending_jobs', title: '排队作业数', type: 'line', query: 'sum by (cluster) (slurm_jobs_pending{cluster="$cluster"})' },
        { key: 'running_jobs', title: '运行作业数', type: 'line', query: 'sum by (cluster) (slurm_jobs_running{cluster="$cluster"})' },
        { key: 'allocated_cores', title: '已分配核数', type: 'line', query: 'sum by (cluster) (slurm_cpus_allocated{cluster="$cluster"})' },
      ],
    }
  }
  if (type === 'user_panel') {
    return {
      title: '用户监控',
      panels: [
        { key: 'active_users', title: '活跃用户数', type: 'line', query: 'count by (cluster) (hpc_user_login_session_active{cluster="$cluster"} > 0)' },
        { key: 'zombie_process_users', title: '僵尸进程用户数', type: 'line', query: 'count by (cluster) (hpc_user_zombie_processes{cluster="$cluster"} > 0)' },
      ],
    }
  }
  return { panels: [] }
}

onMounted(loadData)
</script>

<style scoped>
.filter-select {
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

.preview-heading {
  margin-bottom: 8px;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.column-editor {
  width: 100%;
}

.column-editor-actions {
  margin-top: 10px;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
