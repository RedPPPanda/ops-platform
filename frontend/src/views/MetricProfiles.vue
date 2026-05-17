<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">指标配置</h1>
        <p class="page-subtitle">Prometheus 解析规则与绑定范围</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建配置</el-button>
      </el-space>
    </div>

    <section class="panel">
      <div class="table-toolbar profile-toolbar">
        <el-input v-model="keyword" placeholder="搜索名称" clearable class="search-input" />
        <el-select v-model="scopeType" placeholder="范围" clearable class="filter-select">
          <el-option label="global" value="global" />
          <el-option label="cluster" value="cluster" />
          <el-option label="node" value="node" />
        </el-select>
      </div>
      <div class="panel-body">
        <el-table :data="items" v-loading="loading" border>
          <el-table-column prop="name" label="名称" min-width="160" />
          <el-table-column label="数据源" min-width="160">
            <template #default="{ row }">{{ row.data_source?.name || row.data_source_id }}</template>
          </el-table-column>
          <el-table-column prop="scope_type" label="范围" width="100" />
          <el-table-column label="绑定对象" min-width="150">
            <template #default="{ row }">
              {{ row.cluster?.name || row.node?.hostname || '-' }}
            </template>
          </el-table-column>
          <el-table-column prop="priority" label="优先级" width="90" />
          <el-table-column label="状态" width="90">
            <template #default="{ row }">
              <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="170" fixed="right">
            <template #default="{ row }">
              <el-button size="small" @click="openEdit(row)">编辑</el-button>
              <el-button size="small" type="danger" @click="remove(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </section>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑指标配置' : '新建指标配置'" width="720px">
      <el-form label-width="110px">
        <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
        <el-form-item label="数据源">
          <el-select v-model="form.data_source_id" class="full-width">
            <el-option v-for="item in dataSources" :key="item.id" :label="item.name" :value="item.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="范围">
          <el-select v-model="form.scope_type" class="full-width">
            <el-option label="global" value="global" />
            <el-option label="cluster" value="cluster" />
            <el-option label="node" value="node" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.scope_type === 'cluster'" label="集群">
          <el-select v-model="form.cluster_id" class="full-width" clearable>
            <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.scope_type === 'node'" label="节点">
          <el-select v-model="form.node_id" class="full-width" filterable clearable>
            <el-option v-for="node in nodes" :key="node.id" :label="`${node.cluster?.name || node.cluster_id} / ${node.hostname}`" :value="node.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="优先级">
          <el-input-number v-model="form.priority" :min="1" :max="10000" controls-position="right" />
        </el-form-item>
        <el-form-item label="启用"><el-switch v-model="form.enabled" /></el-form-item>

        <div class="form-section">标签映射</div>
        <el-form-item label="映射规则">
          <div class="mapping-list">
            <div v-for="(item, index) in labelMappings" :key="index" class="mapping-row">
              <el-input v-model="item.key" placeholder="标准字段" />
              <el-input v-model="item.value" placeholder="Prometheus 标签名" />
              <el-button @click="removeLabelMapping(index)">删除</el-button>
            </div>
            <el-button @click="addLabelMapping">新增映射</el-button>
          </div>
        </el-form-item>
        <div class="form-section">状态规则</div>
        <el-form-item label="状态查询"><el-input v-model="statusForm.query" /></el-form-item>
        <el-form-item label="状态时效">
          <el-space wrap>
            <el-input-number v-model="statusForm.stale_after_seconds" :min="30" :max="86400" controls-position="right" />
            <span class="inline-label">疑似异常</span>
            <el-input-number v-model="statusForm.offline_after_seconds" :min="60" :max="86400" controls-position="right" />
            <span class="inline-label">离线</span>
          </el-space>
        </el-form-item>
        <el-form-item label="缓存 TTL">
          <el-input-number v-model="statusForm.cache_ttl_seconds" :min="10" :max="3600" controls-position="right" />
        </el-form-item>
        <el-form-item label="节点面板">
          <el-input v-model="nodePanelsText" type="textarea" :rows="7" placeholder="[]" />
        </el-form-item>
        <el-form-item label="节点列表列">
          <el-input v-model="nodeTableColumnsText" type="textarea" :rows="7" placeholder="[]" />
        </el-form-item>
        <el-form-item label="集群面板">
          <el-input v-model="clusterPanelsText" type="textarea" :rows="7" placeholder="[]" />
        </el-form-item>
        <el-form-item label="扩展参数">
          <el-input v-model="configText" type="textarea" :rows="6" placeholder="{}" />
        </el-form-item>
        <el-form-item label="说明"><el-input v-model="form.description" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getClusters, getNodes, type ClusterItem, type NodeItem } from '../api/assets'
import { getDataSources, type DataSourceItem } from '../api/datasources'
import {
  createMetricProfile,
  deleteMetricProfile,
  getMetricProfiles,
  updateMetricProfile,
  type MetricProfileItem,
  type MetricProfilePayload,
} from '../api/metricProfiles'

const pageSize = 20
const loading = ref(false)
const saving = ref(false)
const items = ref<MetricProfileItem[]>([])
const dataSources = ref<DataSourceItem[]>([])
const clusters = ref<ClusterItem[]>([])
const nodes = ref<NodeItem[]>([])
const keyword = ref('')
const scopeType = ref('')
const dialogVisible = ref(false)
const editing = ref<MetricProfileItem | null>(null)
const configText = ref('{}')
const nodePanelsText = ref('[]')
const nodeTableColumnsText = ref('[]')
const clusterPanelsText = ref('[]')

const form = reactive<MetricProfilePayload>({
  name: '',
  data_source_id: 0,
  scope_type: 'cluster',
  cluster_id: undefined,
  node_id: undefined,
  priority: 100,
  enabled: true,
  config: {},
  description: '',
})

const labelMappings = ref<Array<{ key: string; value: string }>>([])

const statusForm = reactive({
  query: 'up',
  stale_after_seconds: 300,
  offline_after_seconds: 900,
  cache_ttl_seconds: 120,
})

async function loadData() {
  loading.value = true
  try {
    const [profilesRes, sourcesRes, clustersRes, nodesRes] = await Promise.all([
      getMetricProfiles({ page: 1, page_size: pageSize, keyword: keyword.value, scope_type: scopeType.value }),
      getDataSources({ page: 1, page_size: 100 }),
      getClusters({ page: 1, page_size: 100 }),
      getNodes({ page: 1, page_size: 100, sort_by: 'hostname', sort_order: 'asc' }),
    ])
    items.value = profilesRes.items
    dataSources.value = sourcesRes.items
    clusters.value = clustersRes.items
    nodes.value = nodesRes.items
  } catch (error) {
    ElMessage.error('加载指标配置失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  Object.assign(form, {
    name: '',
    data_source_id: dataSources.value[0]?.id || 0,
    scope_type: 'cluster',
    cluster_id: clusters.value[0]?.id,
    node_id: undefined,
    priority: 100,
    enabled: true,
    config: {},
    description: '',
  })
  resetParserForm({})
  configText.value = '{}'
  nodePanelsText.value = '[]'
  nodeTableColumnsText.value = '[]'
  clusterPanelsText.value = '[]'
  dialogVisible.value = true
}

function openEdit(item: MetricProfileItem) {
  editing.value = item
  Object.assign(form, {
    name: item.name,
    data_source_id: item.data_source_id,
    scope_type: item.scope_type,
    cluster_id: item.cluster_id,
    node_id: item.node_id,
    priority: item.priority,
    enabled: item.enabled,
    config: item.config || {},
    description: item.description,
  })
  resetParserForm(item.config || {})
  configText.value = JSON.stringify(advancedConfig(item.config || {}), null, 2)
  nodePanelsText.value = JSON.stringify(configPanels(item.config || {}, 'node_panels'), null, 2)
  nodeTableColumnsText.value = JSON.stringify(configPanels(item.config || {}, 'node_table_columns'), null, 2)
  clusterPanelsText.value = JSON.stringify(configPanels(item.config || {}, 'cluster_panels'), null, 2)
  dialogVisible.value = true
}

async function save() {
  let extra: Record<string, unknown>
  let nodePanels: unknown
  let nodeTableColumns: unknown
  let clusterPanels: unknown
  try {
    extra = JSON.parse(configText.value || '{}')
  } catch (error) {
    ElMessage.error('扩展参数必须是合法 JSON')
    return
  }
  try {
    nodePanels = JSON.parse(nodePanelsText.value || '[]')
  } catch (error) {
    ElMessage.error('节点面板必须是合法 JSON')
    return
  }
  try {
    nodeTableColumns = JSON.parse(nodeTableColumnsText.value || '[]')
  } catch (error) {
    ElMessage.error('节点列表列必须是合法 JSON')
    return
  }
  try {
    clusterPanels = JSON.parse(clusterPanelsText.value || '[]')
  } catch (error) {
    ElMessage.error('集群面板必须是合法 JSON')
    return
  }
  if (!Array.isArray(nodePanels) || !Array.isArray(nodeTableColumns) || !Array.isArray(clusterPanels)) {
    ElMessage.error('面板配置必须是 JSON 数组')
    return
  }

  const payload = { ...form, config: buildConfig(extra, nodePanels, nodeTableColumns, clusterPanels) }
  if (payload.scope_type !== 'cluster') payload.cluster_id = undefined
  if (payload.scope_type !== 'node') payload.node_id = undefined

  saving.value = true
  try {
    if (editing.value) {
      await updateMetricProfile(editing.value.id, payload)
    } else {
      await createMetricProfile(payload)
    }
    ElMessage.success('指标配置已保存')
    dialogVisible.value = false
    await loadData()
  } catch (error) {
    ElMessage.error('保存指标配置失败')
  } finally {
    saving.value = false
  }
}

async function remove(item: MetricProfileItem) {
  try {
    await ElMessageBox.confirm(`确认删除指标配置 ${item.name}？`, '删除指标配置', { type: 'warning' })
    await deleteMetricProfile(item.id)
    ElMessage.success('指标配置已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除指标配置失败')
  }
}

function resetParserForm(config: Record<string, unknown>) {
  const mapping = configObject(config.label_mapping)
  const entries = Object.entries({
    cluster: stringConfig(mapping, 'cluster', stringConfig(config, 'cluster_label', 'cluster')),
    instance: stringConfig(mapping, 'instance', stringConfig(config, 'instance_label', 'instance')),
    role: stringConfig(mapping, 'role', stringConfig(config, 'role_label', 'role')),
    job: stringConfig(mapping, 'job', stringConfig(config, 'job_label', 'job')),
    ...mapping,
  }).filter(([, value]) => typeof value === 'string' && value)
  labelMappings.value = entries.map(([key, value]) => ({ key, value: String(value) }))

  const status = configObject(config.status)
  Object.assign(statusForm, {
    query: stringConfig(status, 'query', stringConfig(config, 'status_query', 'up')),
    stale_after_seconds: numberConfig(status, 'stale_after_seconds', numberConfig(config, 'stale_after_seconds', 300)),
    offline_after_seconds: numberConfig(status, 'offline_after_seconds', numberConfig(config, 'offline_after_seconds', 900)),
    cache_ttl_seconds: numberConfig(status, 'cache_ttl_seconds', numberConfig(config, 'cache_ttl_seconds', 120)),
  })
}

function buildConfig(extra: Record<string, unknown>, nodePanels: unknown[], nodeTableColumns: unknown[], clusterPanels: unknown[]) {
  const label_mapping = labelMappings.value.reduce<Record<string, string>>((result, item) => {
    const key = item.key.trim()
    const value = item.value.trim()
    if (key && value) result[key] = value
    return result
  }, {})

  return {
    ...extra,
    label_mapping,
    status: {
      query: statusForm.query || 'up',
      stale_after_seconds: statusForm.stale_after_seconds || 300,
      offline_after_seconds: statusForm.offline_after_seconds || 900,
      cache_ttl_seconds: statusForm.cache_ttl_seconds || 120,
    },
    node_panels: nodePanels,
    node_table_columns: nodeTableColumns,
    cluster_panels: clusterPanels,
  }
}

function advancedConfig(config: Record<string, unknown>) {
  const result = { ...config }
  delete result.label_mapping
  delete result.status
  delete result.panels
  delete result.node_panels
  delete result.node_table_columns
  delete result.cluster_panels
  delete result.cluster_label
  delete result.instance_label
  delete result.role_label
  delete result.job_label
  delete result.status_query
  delete result.stale_after_seconds
  delete result.offline_after_seconds
  delete result.cache_ttl_seconds
  return result
}

function configPanels(config: Record<string, unknown>, key: 'node_panels' | 'node_table_columns' | 'cluster_panels') {
  if (Array.isArray(config[key])) return config[key]
  if (key === 'node_panels' && Array.isArray(config.panels)) return config.panels
  return []
}

function addLabelMapping() {
  labelMappings.value.push({ key: '', value: '' })
}

function removeLabelMapping(index: number) {
  labelMappings.value.splice(index, 1)
}

function configObject(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value) ? (value as Record<string, unknown>) : {}
}

function stringConfig(config: Record<string, unknown>, key: string, fallback: string) {
  const value = config[key]
  return typeof value === 'string' && value ? value : fallback
}

function numberConfig(config: Record<string, unknown>, key: string, fallback: number) {
  const value = config[key]
  if (typeof value === 'number') return value
  if (typeof value === 'string') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return fallback
}

watch([keyword, scopeType], () => {
  loadData()
})

onMounted(loadData)
</script>

<style scoped>
.profile-toolbar {
  flex-wrap: wrap;
  justify-content: flex-start;
}

.search-input {
  max-width: 260px;
}

.filter-select {
  width: 160px;
}

.full-width {
  width: 100%;
}

.form-section {
  margin: 4px 0 14px 110px;
  color: var(--ops-text);
  font-size: 14px;
  font-weight: 650;
}

.mapping-list {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.mapping-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr) auto;
  gap: 10px;
}

.inline-label {
  color: var(--ops-text-muted);
  font-size: 13px;
}
</style>
