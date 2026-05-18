<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">资产管理</h1>
        <p class="page-subtitle">集群与节点资产台账</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
    </div>

    <el-tabs v-model="activeTab" class="asset-tabs">
      <el-tab-pane label="集群" name="clusters">
        <div class="panel">
          <div class="table-toolbar">
            <el-input v-model="clusterKeyword" placeholder="搜索集群名称/编码" clearable class="search-input" />
            <el-button type="primary" @click="openClusterCreate">新建集群</el-button>
          </div>
          <div class="panel-body">
            <el-table :data="clusters" v-loading="loading" border>
              <el-table-column prop="name" label="名称" min-width="160" />
              <el-table-column prop="code" label="编码" min-width="130" />
              <el-table-column prop="type" label="类型" width="100" />
              <el-table-column prop="environment" label="环境" width="100" />
              <el-table-column label="状态" width="110">
                <template #default="{ row }">
                  <el-tag :type="row.status === 'active' ? 'success' : 'info'">{{ row.status }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column prop="data_source_type" label="数据源" width="120" />
              <el-table-column prop="description" label="说明" min-width="180" />
              <el-table-column label="操作" width="210" fixed="right">
                <template #default="{ row }">
                  <el-button size="small" @click="goClusterDetail(row)">详情</el-button>
                  <el-button size="small" @click="openClusterEdit(row)">编辑</el-button>
                  <el-button size="small" type="danger" @click="removeCluster(row)">删除</el-button>
                </template>
              </el-table-column>
            </el-table>
            <div class="pagination">
              <el-pagination
                background
                layout="prev, pager, next"
                :total="clusterTotal"
                :page-size="pageSize"
                v-model:current-page="clusterPage"
                @current-change="loadClusters"
              />
            </div>
          </div>
        </div>
      </el-tab-pane>

      <el-tab-pane label="节点" name="nodes">
        <div class="panel">
          <div class="table-toolbar node-toolbar">
            <el-input v-model="nodeKeyword" placeholder="搜索主机名/IP" clearable class="search-input" />
            <el-select v-model="nodeClusterID" placeholder="集群" clearable class="filter-select">
              <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
            </el-select>
            <el-select v-model="nodeStatus" placeholder="状态" clearable class="filter-select">
              <el-option label="online" value="online" />
              <el-option label="offline" value="offline" />
              <el-option label="unknown" value="unknown" />
              <el-option label="maintenance" value="maintenance" />
            </el-select>
            <input ref="nodeImportInput" type="file" accept=".csv,text/csv" class="hidden-file" @change="handleNodeImport" />
            <el-button :icon="Download" @click="downloadNodes">导出节点</el-button>
            <el-button :icon="Upload" @click="nodeImportInput?.click()">导入节点</el-button>
            <el-button type="primary" @click="openNodeCreate">新建节点</el-button>
          </div>
          <div class="panel-body">
            <el-table :data="nodes" v-loading="loading" border @sort-change="handleNodeSortChange">
              <el-table-column prop="hostname" label="主机名" min-width="170" sortable="custom" />
              <el-table-column prop="cluster" label="集群" min-width="140" sortable="custom">
                <template #default="{ row }">{{ row.cluster?.name || row.cluster_id }}</template>
              </el-table-column>
              <el-table-column prop="management_ip" label="管理 IP" min-width="140" />
              <el-table-column prop="role" label="角色" width="110" sortable="custom" />
              <el-table-column prop="status" label="状态" width="110" sortable="custom">
                <template #default="{ row }">
                  <el-tag :type="nodeStatusType(row.status)">{{ row.status }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="最近观测" min-width="170">
                <template #default="{ row }">{{ formatTime(row.last_observed_at) }}</template>
              </el-table-column>
              <el-table-column v-for="column in nodeMetricColumns" :key="column.id" :label="column.title" min-width="120">
                <template #default="{ row }">{{ formatNodeMetric(row, column) }}</template>
              </el-table-column>
              <el-table-column label="操作" width="210" fixed="right">
                <template #default="{ row }">
                  <el-button size="small" @click="goNodeDetail(row)">详情</el-button>
                  <el-button size="small" @click="openNodeEdit(row)">编辑</el-button>
                  <el-button size="small" type="danger" @click="removeNode(row)">删除</el-button>
                </template>
              </el-table-column>
            </el-table>
            <div class="pagination">
              <el-pagination
                background
                layout="prev, pager, next"
                :total="nodeTotal"
                :page-size="pageSize"
                v-model:current-page="nodePage"
                @current-change="loadNodes"
              />
            </div>
          </div>
        </div>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="clusterDialogVisible" :title="editingCluster ? '编辑集群' : '新建集群'" width="560px">
      <el-form label-width="100px">
        <el-form-item label="名称">
          <el-input v-model="clusterForm.name" placeholder="例如：GPU 训练集群" />
        </el-form-item>
        <el-form-item label="编码">
          <el-input v-model="clusterForm.code" :disabled="Boolean(editingCluster)" placeholder="例如：hpc-gpu-a" />
          <div class="field-help">稳定唯一标识，创建后不建议修改。</div>
        </el-form-item>
        <el-form-item label="类型">
          <el-input v-model="clusterForm.type" placeholder="hpc / k8s / private_cloud" />
        </el-form-item>
        <el-form-item label="环境">
          <el-input v-model="clusterForm.environment" placeholder="prod / test / dev" />
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="clusterForm.status" class="full-width">
            <el-option label="active" value="active" />
            <el-option label="disabled" value="disabled" />
          </el-select>
        </el-form-item>
        <el-form-item label="数据源">
          <el-input v-model="clusterForm.data_source_type" placeholder="manual / prometheus" />
        </el-form-item>
        <el-form-item label="说明"><el-input v-model="clusterForm.description" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="clusterDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveCluster">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="nodeDialogVisible" :title="editingNode ? '编辑节点' : '新建节点'" width="620px">
      <el-form label-width="100px">
        <el-form-item label="集群">
          <el-select v-model="nodeForm.cluster_id" class="full-width">
            <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="主机名">
          <el-input v-model="nodeForm.hostname" placeholder="例如：cn001" />
        </el-form-item>
        <el-form-item label="管理 IP">
          <el-input v-model="nodeForm.management_ip" placeholder="例如：10.0.0.1" />
        </el-form-item>
        <el-form-item label="业务 IP"><el-input v-model="nodeForm.service_ip" /></el-form-item>
        <el-form-item label="角色">
          <el-input v-model="nodeForm.role" placeholder="login / compute / storage / gpu" />
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="nodeForm.status" class="full-width">
            <el-option label="online" value="online" />
            <el-option label="offline" value="offline" />
            <el-option label="unknown" value="unknown" />
            <el-option label="maintenance" value="maintenance" />
          </el-select>
        </el-form-item>
        <el-form-item label="规格">
          <el-space>
            <el-input-number v-model="nodeForm.cpu_core_count" :min="0" controls-position="right" />
            <el-input-number v-model="nodeForm.memory_gb" :min="0" controls-position="right" />
            <el-input-number v-model="nodeForm.gpu_count" :min="0" controls-position="right" />
          </el-space>
        </el-form-item>
        <el-form-item label="系统"><el-input v-model="nodeForm.os" /></el-form-item>
        <el-form-item label="说明"><el-input v-model="nodeForm.description" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="nodeDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveNode">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Download, Refresh, Upload } from '@element-plus/icons-vue'
import {
  createCluster,
  createNode,
  deleteCluster,
  deleteNode,
  exportNodes,
  getClusters,
  getClusterNodeTableMetrics,
  getNodes,
  importNodes,
  updateCluster,
  updateNode,
  type ClusterItem,
  type ClusterPayload,
  type NodeItem,
  type NodeTableMetricColumn,
  type NodeTableMetricRow,
  type NodePayload,
} from '../api/assets'

interface AssetNodeMetricColumn extends NodeTableMetricColumn {
  id: string
}

const router = useRouter()
const pageSize = 20
const activeTab = ref('clusters')
const loading = ref(false)
const saving = ref(false)
const clusters = ref<ClusterItem[]>([])
const nodes = ref<NodeItem[]>([])
const nodeMetricColumns = ref<AssetNodeMetricColumn[]>([])
const nodeMetricRows = ref<Record<number, NodeTableMetricRow>>({})
const clusterTotal = ref(0)
const nodeTotal = ref(0)
const clusterPage = ref(1)
const nodePage = ref(1)
const clusterKeyword = ref('')
const nodeKeyword = ref('')
const nodeClusterID = ref<number | undefined>()
const nodeStatus = ref('')
const nodeSortBy = ref('hostname')
const nodeSortOrder = ref<'asc' | 'desc'>('asc')
const clusterDialogVisible = ref(false)
const nodeDialogVisible = ref(false)
const nodeImportInput = ref<HTMLInputElement | null>(null)
const editingCluster = ref<ClusterItem | null>(null)
const editingNode = ref<NodeItem | null>(null)

const clusterForm = reactive<ClusterPayload>({
  name: '',
  code: '',
  type: 'hpc',
  environment: 'prod',
  status: 'active',
  endpoint: '',
  data_source_type: 'manual',
  description: '',
  labels: {},
  metadata: {},
})

const nodeForm = reactive<NodePayload>({
  cluster_id: 0,
  hostname: '',
  management_ip: '',
  service_ip: '',
  role: 'compute',
  status: 'unknown',
  cpu_core_count: 0,
  memory_gb: 0,
  gpu_count: 0,
  os: '',
  kernel: '',
  arch: '',
  description: '',
  labels: {},
  metadata: {},
})

async function loadData() {
  loading.value = true
  try {
    await Promise.all([loadClusters(), loadNodes()])
  } finally {
    loading.value = false
  }
}

async function loadClusters() {
  const res = await getClusters({ page: clusterPage.value, page_size: pageSize, keyword: clusterKeyword.value })
  clusters.value = res.items
  clusterTotal.value = res.total
}

async function loadNodes() {
  const res = await getNodes({
    page: nodePage.value,
    page_size: pageSize,
    keyword: nodeKeyword.value,
    cluster_id: nodeClusterID.value,
    status: nodeStatus.value,
    sort_by: nodeSortBy.value,
    sort_order: nodeSortOrder.value,
  })
  nodes.value = res.items
  nodeTotal.value = res.total
  await loadNodeMetricColumns()
}

async function loadNodeMetricColumns() {
  const groups = nodes.value.reduce<Record<number, number[]>>((result, node) => {
    if (!result[node.cluster_id]) result[node.cluster_id] = []
    result[node.cluster_id].push(node.id)
    return result
  }, {})
  const entries = Object.entries(groups)
  if (!entries.length) {
    nodeMetricColumns.value = []
    nodeMetricRows.value = {}
    return
  }

  try {
    const responses = await Promise.all(entries.map(([clusterID, nodeIds]) => getClusterNodeTableMetrics(Number(clusterID), nodeIds)))
    const columns: AssetNodeMetricColumn[] = []
    const rows: Record<number, NodeTableMetricRow> = {}
    for (const response of responses) {
      for (const column of response.columns || []) {
        const id = column.key
        if (!columns.some((item) => item.id === id)) {
          columns.push({ ...column, id })
        }
      }
      for (const row of response.rows || []) {
        rows[row.node_id] = row
      }
    }
    nodeMetricColumns.value = columns
    nodeMetricRows.value = rows
  } catch (error) {
    nodeMetricColumns.value = []
    nodeMetricRows.value = {}
  }
}

function openClusterCreate() {
  editingCluster.value = null
  Object.assign(clusterForm, {
    name: '',
    code: '',
    type: 'hpc',
    environment: 'prod',
    status: 'active',
    endpoint: '',
    data_source_type: 'manual',
    description: '',
    labels: {},
    metadata: {},
  })
  clusterDialogVisible.value = true
}

function openClusterEdit(cluster: ClusterItem) {
  editingCluster.value = cluster
  Object.assign(clusterForm, { ...cluster })
  clusterDialogVisible.value = true
}

function goClusterDetail(cluster: ClusterItem) {
  router.push(`/assets/clusters/${cluster.id}`)
}

async function saveCluster() {
  saving.value = true
  try {
    if (editingCluster.value) {
      await updateCluster(editingCluster.value.id, clusterForm)
    } else {
      await createCluster(clusterForm)
    }
    ElMessage.success('集群已保存')
    clusterDialogVisible.value = false
    await loadClusters()
  } catch (error) {
    ElMessage.error('保存集群失败')
  } finally {
    saving.value = false
  }
}

async function removeCluster(cluster: ClusterItem) {
  try {
    await ElMessageBox.confirm(`确认删除集群 ${cluster.name}？`, '删除集群', { type: 'warning' })
    await deleteCluster(cluster.id)
    ElMessage.success('集群已删除')
    await loadClusters()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除集群失败')
  }
}

function openNodeCreate() {
  editingNode.value = null
  Object.assign(nodeForm, {
    cluster_id: clusters.value[0]?.id || 0,
    hostname: '',
    management_ip: '',
    service_ip: '',
    role: 'compute',
    status: 'unknown',
    cpu_core_count: 0,
    memory_gb: 0,
    gpu_count: 0,
    os: '',
    kernel: '',
    arch: '',
    description: '',
    labels: {},
    metadata: {},
  })
  nodeDialogVisible.value = true
}

function openNodeEdit(node: NodeItem) {
  editingNode.value = node
  Object.assign(nodeForm, { ...node })
  nodeDialogVisible.value = true
}

function goNodeDetail(node: NodeItem) {
  router.push(`/assets/nodes/${node.id}`)
}

async function saveNode() {
  saving.value = true
  try {
    if (editingNode.value) {
      await updateNode(editingNode.value.id, nodeForm)
    } else {
      await createNode(nodeForm)
    }
    ElMessage.success('节点已保存')
    nodeDialogVisible.value = false
    await loadNodes()
  } catch (error) {
    ElMessage.error('保存节点失败')
  } finally {
    saving.value = false
  }
}

async function removeNode(node: NodeItem) {
  try {
    await ElMessageBox.confirm(`确认删除节点 ${node.hostname}？`, '删除节点', { type: 'warning' })
    await deleteNode(node.id)
    ElMessage.success('节点已删除')
    await loadNodes()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除节点失败')
  }
}

async function downloadNodes() {
  try {
    const blob = await exportNodes({
      keyword: nodeKeyword.value,
      cluster_id: nodeClusterID.value,
      status: nodeStatus.value,
      sort_by: nodeSortBy.value,
      sort_order: nodeSortOrder.value,
    })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = 'nodes.csv'
    link.click()
    URL.revokeObjectURL(url)
  } catch (error) {
    ElMessage.error('导出节点失败')
  }
}

async function handleNodeImport(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  try {
    const report = await importNodes(file)
    ElMessage.success(`导入完成：新增 ${report.created}，更新 ${report.updated}，跳过 ${report.skipped}`)
    if (report.errors?.length) {
      ElMessage.warning(report.errors.slice(0, 3).join('；'))
    }
    await loadNodes()
  } catch (error) {
    ElMessage.error('导入节点失败')
  } finally {
    input.value = ''
  }
}

function nodeStatusType(status: string) {
  if (status === 'online') return 'success'
  if (status === 'offline') return 'danger'
  if (status === 'maintenance') return 'warning'
  return 'info'
}

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function formatNodeMetric(node: NodeItem, column: AssetNodeMetricColumn) {
  const item = nodeMetricRows.value[node.id]?.values[column.key]
  if (!item || item.status === 'no_data') return '-'
  if (item.message) return item.message
  const value = item.value
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  if (isStatusColumn(column)) return value > 0 ? '在线' : '离线'
  const formatted = Math.abs(value) >= 100 ? value.toFixed(0) : Math.abs(value) >= 10 ? value.toFixed(1) : value.toFixed(2)
  return `${formatted}${column.unit || ''}`
}

function isStatusColumn(column: NodeTableMetricColumn) {
  return column.type === 'status' || (!column.unit && (column.key === 'node_up' || column.key === 'up' || column.title === '在线' || column.title === '状态'))
}

function handleNodeSortChange(event: { prop?: string; order?: string | null }) {
  const propMap: Record<string, string> = {
    hostname: 'hostname',
    cluster: 'cluster',
    role: 'role',
    status: 'status',
  }
  nodeSortBy.value = propMap[event.prop || ''] || 'hostname'
  nodeSortOrder.value = event.order === 'descending' ? 'desc' : 'asc'
  nodePage.value = 1
  loadNodes().catch(() => ElMessage.error('加载节点失败'))
}

watch([clusterKeyword], () => {
  clusterPage.value = 1
  loadClusters().catch(() => ElMessage.error('加载集群失败'))
})

watch([nodeKeyword, nodeClusterID, nodeStatus], () => {
  nodePage.value = 1
  loadNodes().catch(() => ElMessage.error('加载节点失败'))
})

onMounted(loadData)
</script>

<style scoped>
.asset-tabs {
  min-width: 0;
}

.field-help {
  color: var(--ops-text-muted);
  font-size: 13px;
  line-height: 1.5;
}

.search-input {
  max-width: 260px;
}

.filter-select {
  width: 160px;
}

.node-toolbar {
  flex-wrap: wrap;
  justify-content: flex-start;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}

.full-width {
  width: 100%;
}

.hidden-file {
  display: none;
}
</style>
