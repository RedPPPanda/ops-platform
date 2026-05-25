<template>
  <div class="node-health-manager">
    <div class="table-toolbar node-health-toolbar">
      <el-input v-model="keyword" placeholder="搜索配置" clearable class="search-input" @change="loadData" />
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" @click="openTemplateCreate">新建配置</el-button>
        <el-button @click="openBindingCreate">新建应用</el-button>
      </el-space>
    </div>

    <el-tabs v-model="activeTab">
      <el-tab-pane label="列表配置" name="templates">
        <section class="panel">
          <div class="panel-body">
            <el-table :data="templates" v-loading="loading" border>
              <el-table-column type="expand" width="42">
                <template #default="{ row }">
                  <div class="template-config-preview">
                    <el-table :data="columnsFromConfig(row.config)" size="small" border>
                      <el-table-column prop="key" label="Key" width="170" sortable />
                      <el-table-column prop="title" label="名称" width="140" sortable />
                      <el-table-column prop="type" label="类型" width="90" sortable />
                      <el-table-column prop="unit" label="单位" width="90" sortable />
                      <el-table-column prop="ttl_seconds" label="缓存(秒)" width="100" sortable />
                      <el-table-column prop="query" label="PromQL" min-width="420" show-overflow-tooltip />
                    </el-table>
                  </div>
                </template>
              </el-table-column>
              <el-table-column prop="name" label="名称" min-width="180" sortable />
              <el-table-column label="列数" width="90" sortable :sort-method="templateColumnCountSortMethod">
                <template #default="{ row }">{{ columnsFromConfig(row.config).length }}</template>
              </el-table-column>
              <el-table-column prop="description" label="说明" min-width="220" sortable />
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

      <el-tab-pane label="应用绑定" name="bindings">
        <section class="panel">
          <div class="panel-body">
            <el-table :data="bindings" v-loading="loading" border>
              <el-table-column label="配置" min-width="180" sortable :sort-method="bindingTemplateSortMethod">
                <template #default="{ row }">{{ row.template?.name || row.template_id }}</template>
              </el-table-column>
              <el-table-column prop="target_type" label="应用范围" width="110" sortable />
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
          </div>
        </section>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="templateDialogVisible" :title="editingTemplate ? '编辑节点健康配置' : '新建节点健康配置'" width="1080px">
      <el-form label-width="92px" class="template-form">
        <div class="form-grid">
          <el-form-item label="名称"><el-input v-model="templateForm.name" /></el-form-item>
          <el-form-item label="启用"><el-switch v-model="templateForm.enabled" /></el-form-item>
        </div>
        <el-form-item label="说明"><el-input v-model="templateForm.description" /></el-form-item>
        <el-form-item label="节点列">
          <div class="column-editor">
            <el-table :data="columnEditor" size="small" border>
              <el-table-column label="Key" width="170">
                <template #default="{ row }"><el-input v-model="row.key" /></template>
              </el-table-column>
              <el-table-column label="名称" width="140">
                <template #default="{ row }"><el-input v-model="row.title" /></template>
              </el-table-column>
              <el-table-column label="类型" width="105">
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
              <el-table-column label="缓存(秒)" width="130">
                <template #default="{ row }">
                  <el-input-number v-model="row.ttl_seconds" :min="0" :max="86400" controls-position="right" />
                </template>
              </el-table-column>
              <el-table-column label="PromQL" min-width="420">
                <template #default="{ row }"><el-input v-model="row.query" type="textarea" :rows="2" /></template>
              </el-table-column>
              <el-table-column label="操作" width="86" fixed="right">
                <template #default="{ $index }">
                  <el-button size="small" type="danger" :icon="Delete" @click="removeColumn($index)" />
                </template>
              </el-table-column>
            </el-table>
            <div class="column-editor-actions">
              <el-button size="small" :icon="Plus" @click="addColumn">添加列</el-button>
            </div>
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="templateDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveTemplate">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="bindingDialogVisible" :title="editingBinding ? '编辑应用绑定' : '新建应用绑定'" width="760px">
      <el-form label-width="100px" class="template-form">
        <div class="form-grid">
          <el-form-item label="配置">
            <el-select v-model="bindingForm.template_id" class="full-width" filterable>
              <el-option v-for="item in templates" :key="item.id" :label="item.name" :value="item.id" />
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
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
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
  updateMetricTemplate,
  updateMetricTemplateBinding,
  type MetricTemplateBindingItem,
  type MetricTemplateBindingPayload,
  type MetricTemplateItem,
  type MetricTemplatePayload,
} from '../api/metricTemplates'

interface NodeHealthColumn {
  key: string
  title: string
  type: string
  unit: string
  query: string
  ttl_seconds: number
}

const loading = ref(false)
const saving = ref(false)
const activeTab = ref('templates')
const keyword = ref('')
const templates = ref<MetricTemplateItem[]>([])
const bindings = ref<MetricTemplateBindingItem[]>([])
const clusters = ref<ClusterItem[]>([])
const nodes = ref<NodeItem[]>([])
const nodesLoading = ref(false)
const templateDialogVisible = ref(false)
const bindingDialogVisible = ref(false)
const editingTemplate = ref<MetricTemplateItem | null>(null)
const editingBinding = ref<MetricTemplateBindingItem | null>(null)
const columnEditor = ref<NodeHealthColumn[]>([])
const selectorText = ref('{}')

const templateForm = reactive<MetricTemplatePayload>({
  name: '',
  type: 'node_health_table',
  enabled: true,
  config: {},
  description: '',
})

const bindingForm = reactive<MetricTemplateBindingPayload>({
  template_id: 0,
  target_type: 'cluster',
  cluster_id: undefined,
  node_id: undefined,
  role: '',
  selector: {},
  priority: 100,
  enabled: true,
})

async function loadData() {
  loading.value = true
  try {
    const [templateRes, bindingRes, clusterRes, nodeRes] = await Promise.all([
      getMetricTemplates({ page: 1, page_size: 100, keyword: keyword.value, type: 'node_health_table' }),
      getMetricTemplateBindings({ page: 1, page_size: 100, type: 'node_health_table' }),
      getClusters({ page: 1, page_size: 100 }),
      getNodes({ page: 1, page_size: 100, sort_by: 'hostname', sort_order: 'asc' }),
    ])
    templates.value = templateRes.items
    bindings.value = bindingRes.items
    clusters.value = clusterRes.items
    nodes.value = nodeRes.items
  } catch {
    ElMessage.error('加载节点健康配置失败')
  } finally {
    loading.value = false
  }
}

function openTemplateCreate() {
  editingTemplate.value = null
  Object.assign(templateForm, {
    name: '',
    type: 'node_health_table',
    enabled: true,
    config: {},
    description: '',
  })
  columnEditor.value = defaultColumns()
  templateDialogVisible.value = true
}

function openTemplateEdit(item: MetricTemplateItem) {
  editingTemplate.value = item
  Object.assign(templateForm, {
    name: item.name,
    type: 'node_health_table',
    enabled: item.enabled,
    config: item.config || {},
    description: item.description,
  })
  columnEditor.value = columnsFromConfig(item.config || {})
  templateDialogVisible.value = true
}

async function saveTemplate() {
  const columns = columnEditor.value
    .map((item) => ({
      key: item.key.trim(),
      title: item.title.trim(),
      type: item.type.trim() || 'stat',
      unit: item.unit.trim(),
      query: item.query.trim(),
      ttl_seconds: Number(item.ttl_seconds || 0),
    }))
    .filter((item) => item.key && item.query)
  if (!templateForm.name.trim()) {
    ElMessage.warning('请填写配置名称')
    return
  }
  if (!columns.length) {
    ElMessage.warning('至少保留一个节点列')
    return
  }
  saving.value = true
  try {
    const payload = { ...templateForm, type: 'node_health_table', config: { columns } }
    if (editingTemplate.value) await updateMetricTemplate(editingTemplate.value.id, payload)
    else await createMetricTemplate(payload)
    ElMessage.success('节点健康配置已保存')
    templateDialogVisible.value = false
    await loadData()
  } catch {
    ElMessage.error('保存节点健康配置失败')
  } finally {
    saving.value = false
  }
}

async function removeTemplate(item: MetricTemplateItem) {
  try {
    await ElMessageBox.confirm(`确认删除节点健康配置 ${item.name}？`, '删除配置', { type: 'warning' })
    await deleteMetricTemplate(item.id)
    ElMessage.success('节点健康配置已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除节点健康配置失败')
  }
}

function openBindingCreate() {
  editingBinding.value = null
  Object.assign(bindingForm, {
    template_id: templates.value[0]?.id || 0,
    target_type: 'cluster',
    cluster_id: clusters.value[0]?.id,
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
  if (!bindingForm.template_id) {
    ElMessage.warning('请选择节点健康配置')
    return
  }
  if (bindingForm.target_type === 'label') {
    try {
      selector = JSON.parse(selectorText.value || '{}')
    } catch {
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
    ElMessage.success('应用绑定已保存')
    bindingDialogVisible.value = false
    await loadData()
  } catch {
    ElMessage.error('保存应用绑定失败')
  } finally {
    saving.value = false
  }
}

async function removeBinding(item: MetricTemplateBindingItem) {
  try {
    await ElMessageBox.confirm('确认删除该应用绑定？', '删除绑定', { type: 'warning' })
    await deleteMetricTemplateBinding(item.id)
    ElMessage.success('应用绑定已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除应用绑定失败')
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

function columnsFromConfig(config: Record<string, unknown>) {
  const rawColumns = Array.isArray(config?.columns)
    ? config.columns
    : Array.isArray(config?.node_table_columns)
      ? config.node_table_columns
      : []
  return rawColumns.map(normalizeColumn)
}

function templateColumnCountSortMethod(left: MetricTemplateItem, right: MetricTemplateItem) {
  return columnsFromConfig(left.config || {}).length - columnsFromConfig(right.config || {}).length
}

function normalizeColumn(raw: unknown): NodeHealthColumn {
  const item = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  return {
    key: String(item.key || ''),
    title: String(item.title || ''),
    type: String(item.type || 'stat'),
    unit: String(item.unit || ''),
    query: String(item.query || ''),
    ttl_seconds: Number(item.ttl_seconds || 0),
  }
}

function addColumn() {
  columnEditor.value.push({ key: '', title: '', type: 'stat', unit: '', query: '', ttl_seconds: 0 })
}

function removeColumn(index: number) {
  columnEditor.value.splice(index, 1)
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

function defaultColumns(): NodeHealthColumn[] {
  return [
    { key: 'node_up', title: '在线', type: 'status', unit: '', ttl_seconds: 0, query: 'up{cluster="$cluster"}' },
    { key: 'cpu_usage', title: 'CPU', type: 'stat', unit: '%', ttl_seconds: 0, query: '(1 - avg by (instance) (rate(node_cpu_seconds_total{cluster="$cluster",mode="idle"}[5m]))) * 100' },
    { key: 'memory_usage', title: '内存', type: 'stat', unit: '%', ttl_seconds: 0, query: '(1 - node_memory_MemAvailable_bytes{cluster="$cluster"} / node_memory_MemTotal_bytes{cluster="$cluster"}) * 100' },
    { key: 'load1', title: 'Load1', type: 'stat', unit: '', ttl_seconds: 0, query: 'ce_node_load1{cluster="$cluster"} or node_load1{cluster="$cluster"}' },
    { key: 'network_rx', title: '入站带宽', type: 'stat', unit: 'B/s', ttl_seconds: 0, query: 'sum by (instance) (rate(node_network_receive_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))' },
    { key: 'network_tx', title: '出站带宽', type: 'stat', unit: 'B/s', ttl_seconds: 0, query: 'sum by (instance) (rate(node_network_transmit_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))' },
    { key: 'gpu_utilization', title: 'GPU', type: 'stat', unit: '%', ttl_seconds: 0, query: 'avg by (instance) (nvidia_smi_utilization_gpu_ratio{cluster="$cluster"} * 100)' },
    { key: 'gpu_temperature', title: 'GPU 温度', type: 'stat', unit: 'C', ttl_seconds: 0, query: 'avg by (instance) (nvidia_smi_temperature_gpu{cluster="$cluster"})' },
    { key: 'ipmi_inlet_temperature', title: '进风温度', type: 'stat', unit: 'C', ttl_seconds: 1800, query: 'avg by (node, instance) (ipmi_inlet_temp_celsius{cluster="$cluster"}) or avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~".*Inlet Temp"})' },
    { key: 'ipmi_outlet_temperature', title: '出风温度', type: 'stat', unit: 'C', ttl_seconds: 1800, query: 'avg by (node, instance) (ipmi_outlet_temp_celsius{cluster="$cluster"}) or avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~".*Outlet.*Temp"})' },
    { key: 'ipmi_cpu_temperature', title: 'CPU 温度', type: 'stat', unit: 'C', ttl_seconds: 1800, query: 'avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~"CPU.*(DTS|MEM Temp|VRD Temp|VDDQ Temp|Core Rem)"})' },
    { key: 'ipmi_gpu_temperature', title: 'GPU IPMI 温度', type: 'stat', unit: 'C', ttl_seconds: 1800, query: 'avg by (node, instance) (ipmi_gpu_temp_celsius{cluster="$cluster"}) or avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~"GPU.*Temp"})' },
    { key: 'ipmi_power', title: '整机功耗', type: 'stat', unit: 'W', ttl_seconds: 1800, query: 'avg by (node, instance) (ipmi_power_watts{cluster="$cluster",sensor="Power"}) or avg by (node, instance) (ipmi_total_power_watts{cluster="$cluster"})' },
    { key: 'psu1_power', title: 'PSU1 功耗', type: 'stat', unit: 'W', ttl_seconds: 1800, query: 'avg by (node, instance) (ipmi_power_watts{cluster="$cluster",sensor="Power1"})' },
    { key: 'psu2_power', title: 'PSU2 功耗', type: 'stat', unit: 'W', ttl_seconds: 1800, query: 'avg by (node, instance) (ipmi_power_watts{cluster="$cluster",sensor="Power2"})' },
    { key: 'local_disk_read_iops', title: '本地盘读 IOPS', type: 'stat', unit: 'IOPS', ttl_seconds: 0, query: 'sum by (instance) (rate(node_disk_reads_completed_total{cluster="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))' },
    { key: 'local_disk_write_iops', title: '本地盘写 IOPS', type: 'stat', unit: 'IOPS', ttl_seconds: 0, query: 'sum by (instance) (rate(node_disk_writes_completed_total{cluster="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))' },
  ]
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

.column-editor {
  width: 100%;
}

.column-editor-actions {
  margin-top: 10px;
}

.search-input {
  width: 260px;
}

.node-health-toolbar {
  margin-bottom: 12px;
  justify-content: space-between;
}
</style>
