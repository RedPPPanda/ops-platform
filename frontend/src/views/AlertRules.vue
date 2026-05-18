<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">告警规则</h1>
        <p class="page-subtitle">按全局、集群、节点或标签选择器绑定 Prometheus 告警</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建规则</el-button>
      </el-space>
    </div>

    <section class="panel">
      <div class="table-toolbar rule-toolbar">
        <el-input v-model="keyword" placeholder="搜索名称/标识" clearable class="search-input" />
        <el-select v-model="scopeType" placeholder="范围" clearable class="filter-select">
          <el-option label="global" value="global" />
          <el-option label="cluster" value="cluster" />
          <el-option label="node" value="node" />
          <el-option label="label" value="label" />
        </el-select>
      </div>
      <div class="panel-body">
        <el-table :data="items" v-loading="loading" border>
          <el-table-column prop="name" label="名称" min-width="160" />
          <el-table-column prop="key" label="标识" min-width="130" />
          <el-table-column label="数据源" min-width="150">
            <template #default="{ row }">{{ row.data_source?.name || row.data_source_id }}</template>
          </el-table-column>
          <el-table-column prop="scope_type" label="范围" width="100" />
          <el-table-column label="绑定" min-width="160">
            <template #default="{ row }">{{ bindText(row) }}</template>
          </el-table-column>
          <el-table-column label="条件" min-width="130">
            <template #default="{ row }">{{ row.operator }} {{ row.threshold }}{{ row.unit || '' }}</template>
          </el-table-column>
          <el-table-column prop="severity" label="等级" width="100">
            <template #default="{ row }">
              <el-tag :type="row.severity === 'critical' ? 'danger' : 'warning'">{{ row.severity }}</el-tag>
            </template>
          </el-table-column>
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

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑告警规则' : '新建告警规则'" width="min(960px, 94vw)" class="rule-dialog">
      <el-form label-width="100px" class="rule-form">
        <div class="form-grid">
          <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
          <el-form-item label="标识"><el-input v-model="form.key" /></el-form-item>
          <el-form-item label="数据源">
            <el-select v-model="form.data_source_id" class="full-width">
              <el-option v-for="item in dataSources" :key="item.id" :label="item.name" :value="item.id" />
            </el-select>
          </el-form-item>
          <el-form-item label="范围">
            <el-segmented v-model="form.scope_type" :options="scopeOptions" />
          </el-form-item>
          <el-form-item v-if="form.scope_type === 'cluster'" label="集群">
            <el-select v-model="form.cluster_id" class="full-width" clearable>
              <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
            </el-select>
          </el-form-item>
          <el-form-item v-if="form.scope_type === 'node'" label="节点">
            <el-select v-model="form.node_id" class="full-width" filterable remote clearable :remote-method="searchNodes" :loading="nodesLoading">
              <el-option v-for="node in nodes" :key="node.id" :label="nodeOptionLabel(node)" :value="node.id" />
            </el-select>
          </el-form-item>
          <el-form-item label="等级">
            <el-select v-model="form.severity" class="full-width">
              <el-option label="warning" value="warning" />
              <el-option label="critical" value="critical" />
            </el-select>
          </el-form-item>
          <el-form-item label="启用"><el-switch v-model="form.enabled" /></el-form-item>
          <el-form-item label="比较符">
            <el-select v-model="form.operator" class="full-width">
              <el-option label=">" value=">" />
              <el-option label=">=" value=">=" />
              <el-option label="<" value="<" />
              <el-option label="<=" value="<=" />
              <el-option label="==" value="==" />
              <el-option label="!=" value="!=" />
            </el-select>
          </el-form-item>
          <el-form-item label="阈值"><el-input-number v-model="form.threshold" controls-position="right" class="full-width" /></el-form-item>
          <el-form-item label="单位"><el-input v-model="form.unit" /></el-form-item>
          <el-form-item label="展示数量"><el-input-number v-model="form.limit" :min="1" :max="100" controls-position="right" class="full-width" /></el-form-item>
          <el-form-item label="优先级"><el-input-number v-model="form.priority" :min="1" :max="10000" controls-position="right" class="full-width" /></el-form-item>
        </div>
        <el-form-item v-if="form.scope_type === 'label'" label="标签选择">
          <el-input v-model="selectorText" type="textarea" :rows="4" placeholder='{"role":"gpu"}' />
        </el-form-item>
        <el-form-item label="PromQL">
          <el-input v-model="form.query" type="textarea" :rows="4" />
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
  createAlertRule,
  deleteAlertRule,
  getAlertRules,
  updateAlertRule,
  type AlertRuleItem,
  type AlertRulePayload,
} from '../api/alertRules'

const pageSize = 50
const loading = ref(false)
const saving = ref(false)
const nodesLoading = ref(false)
const dialogVisible = ref(false)
const editing = ref<AlertRuleItem | null>(null)
const keyword = ref('')
const scopeType = ref('')
const items = ref<AlertRuleItem[]>([])
const dataSources = ref<DataSourceItem[]>([])
const clusters = ref<ClusterItem[]>([])
const nodes = ref<NodeItem[]>([])
const selectorText = ref('{}')
const scopeOptions = [
  { label: '全局', value: 'global' },
  { label: '集群', value: 'cluster' },
  { label: '节点', value: 'node' },
  { label: '标签', value: 'label' },
]

const form = reactive<AlertRulePayload>({
  name: '',
  key: '',
  data_source_id: 0,
  scope_type: 'cluster',
  cluster_id: undefined,
  node_id: undefined,
  selector: {},
  query: '',
  operator: '>',
  threshold: 0,
  severity: 'warning',
  unit: '',
  limit: 10,
  priority: 100,
  enabled: true,
  description: '',
})

async function loadData() {
  loading.value = true
  try {
    const [rulesRes, sourcesRes, clustersRes, nodesRes] = await Promise.all([
      getAlertRules({ page: 1, page_size: pageSize, keyword: keyword.value, scope_type: scopeType.value }),
      getDataSources({ page: 1, page_size: 100 }),
      getClusters({ page: 1, page_size: 100 }),
      getNodes({ page: 1, page_size: 200, sort_by: 'hostname', sort_order: 'asc' }),
    ])
    items.value = rulesRes.items
    dataSources.value = sourcesRes.items
    clusters.value = clustersRes.items
    nodes.value = nodesRes.items
  } catch (error) {
    ElMessage.error('加载告警规则失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  Object.assign(form, {
    name: '',
    key: '',
    data_source_id: dataSources.value[0]?.id || 0,
    scope_type: 'cluster',
    cluster_id: clusters.value[0]?.id,
    node_id: undefined,
    selector: {},
    query: '',
    operator: '>',
    threshold: 0,
    severity: 'warning',
    unit: '',
    limit: 10,
    priority: 100,
    enabled: true,
    description: '',
  })
  selectorText.value = '{}'
  dialogVisible.value = true
}

function openEdit(item: AlertRuleItem) {
  editing.value = item
  Object.assign(form, {
    name: item.name,
    key: item.key,
    data_source_id: item.data_source_id,
    scope_type: item.scope_type,
    cluster_id: item.cluster_id,
    node_id: item.node_id,
    selector: item.selector || {},
    query: item.query,
    operator: item.operator || '>',
    threshold: item.threshold,
    severity: item.severity || 'warning',
    unit: item.unit || '',
    limit: item.limit || 10,
    priority: item.priority || 100,
    enabled: item.enabled,
    description: item.description || '',
  })
  selectorText.value = JSON.stringify(item.selector || {}, null, 2)
  dialogVisible.value = true
}

async function save() {
  let selector: Record<string, unknown> = {}
  try {
    selector = JSON.parse(selectorText.value || '{}')
  } catch (error) {
    ElMessage.error('标签选择必须是合法 JSON')
    return
  }
  if (!selector || typeof selector !== 'object' || Array.isArray(selector)) {
    ElMessage.error('标签选择必须是 JSON 对象')
    return
  }

  const payload = { ...form, selector }
  if (payload.scope_type !== 'cluster') payload.cluster_id = undefined
  if (payload.scope_type !== 'node') payload.node_id = undefined
  if (payload.scope_type !== 'label') payload.selector = {}

  saving.value = true
  try {
    if (editing.value) {
      await updateAlertRule(editing.value.id, payload)
    } else {
      await createAlertRule(payload)
    }
    ElMessage.success('告警规则已保存')
    dialogVisible.value = false
    await loadData()
  } catch (error) {
    ElMessage.error('保存告警规则失败')
  } finally {
    saving.value = false
  }
}

async function remove(item: AlertRuleItem) {
  try {
    await ElMessageBox.confirm(`确认删除告警规则 ${item.name}？`, '删除告警规则', { type: 'warning' })
    await deleteAlertRule(item.id)
    ElMessage.success('告警规则已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除告警规则失败')
  }
}

async function searchNodes(query: string) {
  nodesLoading.value = true
  try {
    const res = await getNodes({ page: 1, page_size: 200, keyword: query, sort_by: 'hostname', sort_order: 'asc' })
    nodes.value = res.items
  } catch (error) {
    ElMessage.error('搜索节点失败')
  } finally {
    nodesLoading.value = false
  }
}

function nodeOptionLabel(node: NodeItem) {
  return `${node.cluster?.name || node.cluster_id} / ${node.hostname}`
}

function bindText(item: AlertRuleItem) {
  if (item.scope_type === 'cluster') return item.cluster?.name || item.cluster_id || '-'
  if (item.scope_type === 'node') return item.node?.hostname || item.node_id || '-'
  if (item.scope_type === 'label') return JSON.stringify(item.selector || {})
  return '-'
}

watch([keyword, scopeType], () => {
  loadData()
})

onMounted(loadData)
</script>

<style scoped>
.rule-toolbar {
  flex-wrap: wrap;
  justify-content: flex-start;
}

.search-input {
  max-width: 260px;
}

.filter-select {
  width: 160px;
}

.rule-form {
  padding-top: 4px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 18px;
}

.full-width {
  width: 100%;
}

:deep(.el-dialog__body) {
  max-height: min(68vh, 720px);
  overflow: auto;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
