<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">资产管理</h1>
        <p class="page-subtitle">维护平台侧资产主数据，Prometheus、Slurm、GPFS 等数据源后续只负责同步状态和指标</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
    </div>

    <div class="panel">
      <div class="panel-body asset-guide">
        <div>
          <strong>平台集群</strong>
          <p>用于定义一个运维管理边界，例如一套 HPC 集群、Kubernetes 集群或私有云资源池。这里保存稳定信息：名称、编码、环境、类型、数据源类型和人工标签。</p>
        </div>
        <div>
          <strong>平台节点</strong>
          <p>用于保存节点主数据和人工补充信息。状态、资源使用率、Exporter 状态等动态数据后续由 Prometheus 同步，不建议人工维护。</p>
        </div>
        <div>
          <strong>后续接入</strong>
          <p>Prometheus 会作为只读数据源接入，通过集群编码和节点主机名/IP 关联资产，再写入状态快照、异常摘要和分析结果。</p>
        </div>
      </div>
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
              <el-table-column label="操作" width="150" fixed="right">
                <template #default="{ row }">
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
            <el-button type="primary" @click="openNodeCreate">新建节点</el-button>
          </div>
          <div class="panel-body">
            <el-table :data="nodes" v-loading="loading" border>
              <el-table-column prop="hostname" label="主机名" min-width="170" />
              <el-table-column label="集群" min-width="140">
                <template #default="{ row }">{{ row.cluster?.name || row.cluster_id }}</template>
              </el-table-column>
              <el-table-column prop="management_ip" label="管理 IP" min-width="140" />
              <el-table-column prop="role" label="角色" width="110" />
              <el-table-column label="状态" width="110">
                <template #default="{ row }">
                  <el-tag :type="nodeStatusType(row.status)">{{ row.status }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column prop="cpu_core_count" label="CPU" width="90" />
              <el-table-column prop="memory_gb" label="内存GB" width="100" />
              <el-table-column prop="gpu_count" label="GPU" width="90" />
              <el-table-column prop="os" label="系统" min-width="150" />
              <el-table-column label="操作" width="150" fixed="right">
                <template #default="{ row }">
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
      <el-alert
        title="集群是平台侧的资产分组，不代表立即连接真实集群。数据源类型用于标记后续通过 Prometheus、手工导入或其他系统同步数据。"
        type="info"
        show-icon
        :closable="false"
        class="dialog-tip"
      />
      <el-form label-width="100px">
        <el-form-item label="名称">
          <el-input v-model="clusterForm.name" placeholder="例如：GPU 训练集群" />
          <div class="field-help">给管理员看的名称，可以使用中文。</div>
        </el-form-item>
        <el-form-item label="编码">
          <el-input v-model="clusterForm.code" :disabled="Boolean(editingCluster)" placeholder="例如：hpc-gpu-a" />
          <div class="field-help">稳定唯一标识，后续 Prometheus 数据源、同步任务、规则配置都会使用它做关联。</div>
        </el-form-item>
        <el-form-item label="类型">
          <el-input v-model="clusterForm.type" placeholder="hpc / k8s / private_cloud" />
          <div class="field-help">用于区分集群形态，后续决定展示哪些业务视图和分析规则。</div>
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
          <div class="field-help">当前可填 manual；后续接入 Prometheus 后填 prometheus，并配置对应数据源地址。</div>
        </el-form-item>
        <el-form-item label="说明"><el-input v-model="clusterForm.description" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="clusterDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveCluster">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="nodeDialogVisible" :title="editingNode ? '编辑节点' : '新建节点'" width="620px">
      <el-alert
        title="节点记录用于保存平台主数据。在线状态和资源压力未来优先从 Prometheus 同步，人工录入只作为初始资产或修正信息。"
        type="info"
        show-icon
        :closable="false"
        class="dialog-tip"
      />
      <el-form label-width="100px">
        <el-form-item label="集群">
          <el-select v-model="nodeForm.cluster_id" class="full-width">
            <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="主机名">
          <el-input v-model="nodeForm.hostname" placeholder="例如：cn001" />
          <div class="field-help">建议与 Prometheus instance、node_uname_info 或主机 CMDB 中的名称保持可关联。</div>
        </el-form-item>
        <el-form-item label="管理 IP">
          <el-input v-model="nodeForm.management_ip" placeholder="例如：10.0.0.1" />
          <div class="field-help">用于识别资产，不代表平台会通过该地址执行命令。</div>
        </el-form-item>
        <el-form-item label="业务 IP"><el-input v-model="nodeForm.service_ip" /></el-form-item>
        <el-form-item label="角色">
          <el-input v-model="nodeForm.role" placeholder="login / compute / storage / gpu" />
          <div class="field-help">用于筛选和聚合分析，例如计算节点、登录节点、存储节点。</div>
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
          <div class="field-help">静态规格可人工维护；后续也可以由采集数据源定期补全。</div>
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
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import {
  createCluster,
  createNode,
  deleteCluster,
  deleteNode,
  getClusters,
  getNodes,
  updateCluster,
  updateNode,
  type ClusterItem,
  type ClusterPayload,
  type NodeItem,
  type NodePayload,
} from '../api/assets'

const pageSize = 20
const activeTab = ref('clusters')
const loading = ref(false)
const saving = ref(false)
const clusters = ref<ClusterItem[]>([])
const nodes = ref<NodeItem[]>([])
const clusterTotal = ref(0)
const nodeTotal = ref(0)
const clusterPage = ref(1)
const nodePage = ref(1)
const clusterKeyword = ref('')
const nodeKeyword = ref('')
const nodeClusterID = ref<number | undefined>()
const nodeStatus = ref('')
const clusterDialogVisible = ref(false)
const nodeDialogVisible = ref(false)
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
  })
  nodes.value = res.items
  nodeTotal.value = res.total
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

function nodeStatusType(status: string) {
  if (status === 'online') return 'success'
  if (status === 'offline') return 'danger'
  if (status === 'maintenance') return 'warning'
  return 'info'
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

.asset-guide {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
}

.asset-guide strong {
  display: block;
  margin-bottom: 6px;
}

.asset-guide p,
.field-help {
  color: var(--ops-text-muted);
  font-size: 13px;
  line-height: 1.5;
}

.dialog-tip {
  margin-bottom: 16px;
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

@media (max-width: 900px) {
  .asset-guide {
    grid-template-columns: 1fr;
  }
}
</style>
