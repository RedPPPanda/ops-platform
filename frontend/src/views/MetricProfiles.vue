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

        <div class="form-section">解析规则</div>
        <el-form-item label="集群标签"><el-input v-model="parserForm.cluster_label" /></el-form-item>
        <el-form-item label="实例标签"><el-input v-model="parserForm.instance_label" /></el-form-item>
        <el-form-item label="角色标签"><el-input v-model="parserForm.role_label" /></el-form-item>
        <el-form-item label="Job 标签"><el-input v-model="parserForm.job_label" /></el-form-item>
        <el-form-item label="状态查询"><el-input v-model="parserForm.status_query" /></el-form-item>
        <el-form-item label="缓存 TTL">
          <el-input-number v-model="parserForm.cache_ttl_seconds" :min="10" :max="3600" controls-position="right" />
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

const parserForm = reactive({
  cluster_label: 'cluster',
  instance_label: 'instance',
  role_label: 'role',
  job_label: 'job',
  status_query: 'up',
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
  dialogVisible.value = true
}

async function save() {
  let extra: Record<string, unknown>
  try {
    extra = JSON.parse(configText.value || '{}')
  } catch (error) {
    ElMessage.error('扩展参数必须是合法 JSON')
    return
  }

  const payload = { ...form, config: buildConfig(extra) }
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
  Object.assign(parserForm, {
    cluster_label: stringConfig(config, 'cluster_label', 'cluster'),
    instance_label: stringConfig(config, 'instance_label', 'instance'),
    role_label: stringConfig(config, 'role_label', 'role'),
    job_label: stringConfig(config, 'job_label', 'job'),
    status_query: stringConfig(config, 'status_query', 'up'),
    cache_ttl_seconds: numberConfig(config, 'cache_ttl_seconds', 120),
  })
}

function buildConfig(extra: Record<string, unknown>) {
  return {
    ...extra,
    cluster_label: parserForm.cluster_label || 'cluster',
    instance_label: parserForm.instance_label || 'instance',
    role_label: parserForm.role_label || 'role',
    job_label: parserForm.job_label || 'job',
    status_query: parserForm.status_query || 'up',
    cache_ttl_seconds: parserForm.cache_ttl_seconds || 120,
  }
}

function advancedConfig(config: Record<string, unknown>) {
  const result = { ...config }
  delete result.cluster_label
  delete result.instance_label
  delete result.role_label
  delete result.job_label
  delete result.status_query
  delete result.cache_ttl_seconds
  return result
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
</style>
