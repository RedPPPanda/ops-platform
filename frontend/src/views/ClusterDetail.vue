<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">{{ detail?.cluster.name || '集群详情' }}</h1>
        <p class="page-subtitle">{{ detail?.cluster.code || '-' }}</p>
      </div>
      <el-space>
        <el-button :icon="ArrowLeft" @click="router.push('/asset-management')">返回</el-button>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
      </el-space>
    </div>

    <div class="stat-grid">
      <div class="stat-card">
        <div class="stat-label">节点数</div>
        <div class="stat-value">{{ detail?.capacity.node_count ?? 0 }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">在线节点</div>
        <div class="stat-value">{{ statusCount('online') }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">异常节点</div>
        <div class="stat-value">{{ abnormalNodeCount }}</div>
      </div>
    </div>

    <div class="detail-grid">
      <section class="panel panel-body">
        <div class="panel-title">基础信息</div>
        <dl class="info-list">
          <div><dt>类型</dt><dd>{{ clusterTypeText(detail?.cluster.type) }}</dd></div>
          <div><dt>环境</dt><dd>{{ detail?.cluster.environment || '-' }}</dd></div>
          <div><dt>状态</dt><dd><el-tag :type="detail?.cluster.status === 'active' ? 'success' : 'info'">{{ detail?.cluster.status || '-' }}</el-tag></dd></div>
          <div><dt>数据源</dt><dd>{{ detail?.cluster.data_source_type || '-' }}</dd></div>
          <div><dt>说明</dt><dd>{{ detail?.cluster.description || '-' }}</dd></div>
        </dl>
      </section>

      <section class="panel panel-body">
        <div class="panel-title">状态分布</div>
        <div class="tag-group">
          <el-tag v-for="item in statusItems" :key="item.status" :type="nodeStatusType(item.status)">
            {{ item.status || 'unknown' }} {{ item.count }}
          </el-tag>
          <span v-if="!statusItems.length" class="muted">无数据</span>
        </div>
        <div class="summary-meta">
          <span>来源：{{ statusSummary?.source || '-' }}</span>
          <span>观测时间：{{ formatTime(statusSummary?.observed_at) }}</span>
        </div>
        <div class="role-list">
          <div v-for="item in detail?.role_counts" :key="item.role || 'empty'">
            <span>{{ nodeRoleText(item.role) }}</span>
            <strong>{{ item.count }}</strong>
          </div>
        </div>
      </section>
    </div>

    <section class="panel panel-body capacity-panel">
      <div class="panel-title">资源分类</div>
      <div class="capacity-grid">
        <div class="capacity-card">
          <strong>计算资源</strong>
          <span>节点 {{ detail?.capacity_breakdown?.compute?.node_count ?? 0 }}</span>
          <span>CPU {{ detail?.capacity_breakdown?.compute?.cpu_core ?? 0 }} 核</span>
          <span>内存 {{ detail?.capacity_breakdown?.compute?.memory_gb ?? 0 }} GB</span>
          <span>GPU {{ detail?.capacity_breakdown?.compute?.gpu_count ?? 0 }}</span>
        </div>
        <div class="capacity-card">
          <strong>基础设施资源</strong>
          <span>节点 {{ detail?.capacity_breakdown?.infrastructure?.node_count ?? 0 }}</span>
          <span>CPU {{ detail?.capacity_breakdown?.infrastructure?.cpu_core ?? 0 }} 核</span>
          <span>内存 {{ detail?.capacity_breakdown?.infrastructure?.memory_gb ?? 0 }} GB</span>
          <span>GPU {{ detail?.capacity_breakdown?.infrastructure?.gpu_count ?? 0 }}</span>
        </div>
        <div v-for="(value, role) in detail?.capacity_breakdown?.roles || {}" :key="role" class="capacity-card">
          <strong>{{ nodeRoleText(role) }}</strong>
          <span>节点 {{ value.node_count }}</span>
          <span>CPU {{ value.cpu_core }} 核</span>
          <span>内存 {{ value.memory_gb }} GB</span>
          <span>GPU {{ value.gpu_count }}</span>
        </div>
      </div>
    </section>

    <section class="panel">
      <div class="table-toolbar node-toolbar">
        <el-input v-model="keyword" placeholder="搜索主机名/IP" clearable class="search-input" />
        <el-select v-model="status" placeholder="状态" clearable class="filter-select">
          <el-option label="online" value="online" />
          <el-option label="offline" value="offline" />
          <el-option label="unknown" value="unknown" />
          <el-option label="maintenance" value="maintenance" />
        </el-select>
      </div>
      <div class="panel-body">
        <el-table :data="nodes" v-loading="loading" border @sort-change="handleNodeSortChange">
          <el-table-column prop="hostname" label="主机名" min-width="170" sortable="custom">
            <template #default="{ row }">{{ nodeDisplayName(row) }}</template>
          </el-table-column>
          <el-table-column label="管理 IP" min-width="140">
            <template #default="{ row }">{{ nodeDisplayAddress(row) }}</template>
          </el-table-column>
          <el-table-column prop="role" label="角色" width="150" sortable="custom">
            <template #default="{ row }">{{ nodeRoleText(row.role) }}</template>
          </el-table-column>
          <el-table-column prop="status" label="状态" width="110" sortable="custom">
            <template #default="{ row }">
              <el-tag :type="nodeStatusType(row.status)">{{ row.status }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="90" fixed="right">
            <template #default="{ row }">
              <el-button size="small" @click="router.push(`/asset-management/nodes/${row.id}`)">详情</el-button>
            </template>
          </el-table-column>
        </el-table>
        <div class="pagination">
          <el-pagination
            background
            layout="prev, pager, next"
            :total="total"
            :page-size="pageSize"
            v-model:current-page="page"
            @current-change="loadNodes"
          />
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Refresh } from '@element-plus/icons-vue'
import {
  getCluster,
  getClusterNodes,
  getClusterStatus,
  type ClusterDetail,
  type ClusterStatusSummary,
  type NodeItem,
} from '../api/assets'
import { useDebouncedCallback } from '../composables/useDebouncedCallback'
import { nodeDisplayAddress, nodeDisplayName } from '../utils/nodeDisplay'

const route = useRoute()
const router = useRouter()
const clusterID = Number(route.params.id)
const pageSize = 20

const loading = ref(false)
const detail = ref<ClusterDetail | null>(null)
const statusSummary = ref<ClusterStatusSummary | null>(null)
const nodes = ref<NodeItem[]>([])
const total = ref(0)
const page = ref(1)
const keyword = ref('')
const status = ref('')
const sortBy = ref('hostname')
const sortOrder = ref<'asc' | 'desc'>('asc')
const statusItems = computed(() => statusSummary.value?.status_counts || detail.value?.status_counts || [])
const abnormalNodeCount = computed(() => {
  return statusItems.value
    .filter((item) => item.status && item.status !== 'online')
    .reduce((sum, item) => sum + item.count, 0)
})

function statusCount(statusName: string) {
  return statusItems.value.find((item) => item.status === statusName)?.count || 0
}

function clusterTypeText(value?: string) {
  const type = String(value || '').trim().toLowerCase()
  if (type === 'ai' || type === 'gpu') return 'AI 集群'
  if (type === 'hpc') return 'HPC 集群'
  if (['service', 'infrastructure', 'management'].includes(type)) return '基础设施'
  return value || '未分类'
}

function nodeRoleText(value?: string) {
  const role = String(value || '').trim().toLowerCase()
  if (['service', 'infrastructure', 'management', 'login'].includes(role)) return '服务节点 / 基础设施'
  if (role === 'gpu') return 'GPU 计算节点'
  if (role === 'compute') return '计算节点'
  return value || '未知'
}
async function loadData() {
  loading.value = true
  try {
    const [clusterRes, statusRes] = await Promise.all([
      getCluster(clusterID),
      getClusterStatus(clusterID),
      loadNodes(),
    ])
    detail.value = clusterRes
    statusSummary.value = statusRes
  } catch (error) {
    ElMessage.error('加载集群详情失败')
  } finally {
    loading.value = false
  }
}

async function loadNodes() {
  const res = await getClusterNodes(clusterID, {
    page: page.value,
    page_size: pageSize,
    keyword: keyword.value,
    status: status.value,
    sort_by: sortBy.value,
    sort_order: sortOrder.value,
  })
  nodes.value = res.items
  total.value = res.total
}

function nodeStatusType(value: string) {
  if (value === 'online') return 'success'
  if (value === 'offline') return 'danger'
  if (value === 'maintenance' || value === 'stale') return 'warning'
  return 'info'
}

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function handleNodeSortChange(event: { prop?: string; order?: string | null }) {
  const propMap: Record<string, string> = {
    hostname: 'hostname',
    role: 'role',
    status: 'status',
  }
  sortBy.value = propMap[event.prop || ''] || 'hostname'
  sortOrder.value = event.order === 'descending' ? 'desc' : 'asc'
  page.value = 1
  loadNodes().catch(() => ElMessage.error('加载节点失败'))
}

const reloadNodesForKeyword = useDebouncedCallback(() => {
  page.value = 1
  loadNodes().catch(() => ElMessage.error('加载节点失败'))
})

watch(keyword, reloadNodesForKeyword)

watch(status, () => {
  page.value = 1
  loadNodes().catch(() => ElMessage.error('加载节点失败'))
})

onMounted(loadData)
</script>

<style scoped>
.detail-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 16px;
}

.panel-title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
  margin-bottom: 14px;
}

.info-list {
  margin: 0;
  display: grid;
  gap: 12px;
}

.info-list div {
  display: grid;
  grid-template-columns: 96px minmax(0, 1fr);
  gap: 12px;
}

.info-list dt {
  color: var(--ops-text-muted);
}

.info-list dd {
  margin: 0;
  color: var(--ops-text);
  min-width: 0;
}

.tag-group {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.role-list {
  margin-top: 16px;
  display: grid;
  gap: 10px;
}

.summary-meta {
  margin-top: 12px;
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.role-list div {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  color: var(--ops-text-muted);
}

.role-list strong {
  color: var(--ops-text);
}

.capacity-panel {
  margin-top: 16px;
}

.capacity-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(190px, 1fr));
  gap: 12px;
}

.capacity-card {
  display: grid;
  gap: 6px;
  border: 1px solid var(--ops-border);
  border-radius: 8px;
  padding: 12px;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.capacity-card strong {
  color: var(--ops-text);
}

.node-toolbar {
  flex-wrap: wrap;
  justify-content: flex-start;
}

.search-input {
  max-width: 260px;
}

.filter-select {
  width: 160px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}

@media (max-width: 900px) {
  .detail-grid {
    grid-template-columns: 1fr;
  }
}
</style>
