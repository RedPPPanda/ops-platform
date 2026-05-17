<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">数据源</h1>
        <p class="page-subtitle">外部只读数据接入配置</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建数据源</el-button>
      </el-space>
    </div>

    <section class="panel">
      <div class="table-toolbar source-toolbar">
        <el-input v-model="keyword" placeholder="搜索名称/地址" clearable class="search-input" />
        <el-select v-model="status" placeholder="状态" clearable class="filter-select">
          <el-option label="healthy" value="healthy" />
          <el-option label="unhealthy" value="unhealthy" />
          <el-option label="unknown" value="unknown" />
          <el-option label="disabled" value="disabled" />
        </el-select>
      </div>
      <div class="panel-body">
        <el-table :data="items" v-loading="loading" border>
          <el-table-column prop="name" label="名称" min-width="160" />
          <el-table-column prop="type" label="类型" width="120" />
          <el-table-column prop="url" label="地址" min-width="240" />
          <el-table-column label="集群" min-width="180">
            <template #default="{ row }">
              <el-space wrap>
                <el-tag v-for="cluster in row.clusters" :key="cluster.id" size="small">
                  {{ cluster.name }}
                </el-tag>
                <span v-if="!row.clusters?.length" class="muted">未绑定</span>
              </el-space>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="120">
            <template #default="{ row }">
              <el-tag :type="statusType(row.status)">{{ row.status }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="最近检查" min-width="170">
            <template #default="{ row }">{{ formatTime(row.last_checked_at) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="420" fixed="right">
            <template #default="{ row }">
              <el-button size="small" :loading="checkingID === row.id" @click="check(row)">检查</el-button>
              <el-button size="small" :loading="syncingID === row.id" @click="syncStatus(row)">同步状态</el-button>
              <el-button size="small" :loading="discoveringID === row.id" @click="discoverNodes(row)">发现节点</el-button>
              <el-button size="small" @click="openEdit(row)">编辑</el-button>
              <el-button size="small" type="danger" @click="remove(row)">删除</el-button>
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
            @current-change="loadData"
          />
        </div>
      </div>
    </section>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑数据源' : '新建数据源'" width="680px">
      <el-form label-width="110px">
        <el-form-item label="名称">
          <el-input v-model="form.name" placeholder="例如：汇总 Prometheus" />
        </el-form-item>
        <el-form-item label="类型">
          <el-select v-model="form.type" class="full-width">
            <el-option label="prometheus" value="prometheus" />
          </el-select>
        </el-form-item>
        <el-form-item label="地址">
          <el-input v-model="form.url" placeholder="例如：http://127.0.0.1:9090" />
        </el-form-item>
        <el-form-item label="绑定集群">
          <el-select v-model="form.cluster_ids" class="full-width" multiple clearable>
            <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="认证方式">
          <el-select v-model="form.auth_type" class="full-width">
            <el-option label="none" value="none" />
            <el-option label="basic" value="basic" />
            <el-option label="bearer" value="bearer" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.auth_type === 'basic'" label="用户名">
          <el-input v-model="form.username" />
        </el-form-item>
        <el-form-item v-if="form.auth_type === 'basic'" label="密码">
          <el-input v-model="form.password" type="password" show-password placeholder="留空表示不修改" />
        </el-form-item>
        <el-form-item v-if="form.auth_type === 'bearer'" label="Token">
          <el-input v-model="form.token" type="password" show-password placeholder="留空表示不修改" />
        </el-form-item>
        <el-form-item label="超时">
          <el-input-number v-model="form.timeout_seconds" :min="1" :max="60" controls-position="right" />
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="form.status" class="full-width">
            <el-option label="unknown" value="unknown" />
            <el-option label="healthy" value="healthy" />
            <el-option label="unhealthy" value="unhealthy" />
            <el-option label="disabled" value="disabled" />
          </el-select>
        </el-form-item>
        <div class="form-section">解析配置</div>
        <el-form-item label="集群标签">
          <el-input v-model="parserForm.cluster_label" placeholder="cluster" />
        </el-form-item>
        <el-form-item label="实例标签">
          <el-input v-model="parserForm.instance_label" placeholder="instance" />
        </el-form-item>
        <el-form-item label="角色标签">
          <el-input v-model="parserForm.role_label" placeholder="role" />
        </el-form-item>
        <el-form-item label="Job 标签">
          <el-input v-model="parserForm.job_label" placeholder="job" />
        </el-form-item>
        <el-form-item label="状态查询">
          <el-input v-model="parserForm.status_query" placeholder="up" />
        </el-form-item>
        <el-form-item label="缓存 TTL">
          <el-input-number v-model="parserForm.cache_ttl_seconds" :min="10" :max="3600" controls-position="right" />
        </el-form-item>
        <el-form-item label="参数">
          <el-input v-model="configText" type="textarea" :rows="7" placeholder='{"instance_label":"instance"}' />
          <div class="field-help">JSON 扩展参数会与上方解析配置合并保存。</div>
        </el-form-item>
        <el-form-item label="说明">
          <el-input v-model="form.description" />
        </el-form-item>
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
import { getClusters, type ClusterItem } from '../api/assets'
import {
  checkDataSource,
  createDataSource,
  deleteDataSource,
  discoverDataSourceNodes,
  getDataSources,
  syncDataSourceStatus,
  updateDataSource,
  type DataSourceItem,
  type DataSourcePayload,
} from '../api/datasources'

const pageSize = 20
const loading = ref(false)
const saving = ref(false)
const checkingID = ref<number | null>(null)
const syncingID = ref<number | null>(null)
const discoveringID = ref<number | null>(null)
const items = ref<DataSourceItem[]>([])
const clusters = ref<ClusterItem[]>([])
const total = ref(0)
const page = ref(1)
const keyword = ref('')
const status = ref('')
const dialogVisible = ref(false)
const editing = ref<DataSourceItem | null>(null)
const configText = ref('{}')

const form = reactive<DataSourcePayload>({
  name: '',
  type: 'prometheus',
  url: '',
  auth_type: 'none',
  username: '',
  password: '',
  token: '',
  timeout_seconds: 5,
  status: 'unknown',
  description: '',
  config: {},
  cluster_ids: [],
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
    const [sourceRes, clusterRes] = await Promise.all([
      getDataSources({ page: page.value, page_size: pageSize, keyword: keyword.value, status: status.value }),
      getClusters({ page: 1, page_size: 100 }),
    ])
    items.value = sourceRes.items
    total.value = sourceRes.total
    clusters.value = clusterRes.items
  } catch (error) {
    ElMessage.error('加载数据源失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  Object.assign(form, {
    name: '',
    type: 'prometheus',
    url: '',
    auth_type: 'none',
    username: '',
    password: '',
    token: '',
    timeout_seconds: 5,
    status: 'unknown',
    description: '',
    config: {},
    cluster_ids: [],
  })
  resetParserForm({})
  configText.value = '{}'
  dialogVisible.value = true
}

function openEdit(item: DataSourceItem) {
  const config = item.config || {}
  editing.value = item
  Object.assign(form, {
    name: item.name,
    type: item.type,
    url: item.url,
    auth_type: item.auth_type,
    username: item.username || '',
    password: '',
    token: '',
    timeout_seconds: item.timeout_seconds,
    status: item.status,
    description: item.description,
    config,
    cluster_ids: item.cluster_ids || [],
  })
  resetParserForm(config)
  configText.value = JSON.stringify(advancedConfig(config), null, 2)
  dialogVisible.value = true
}

async function save() {
  let config: Record<string, unknown>
  try {
    config = JSON.parse(configText.value || '{}')
  } catch (error) {
    ElMessage.error('参数必须是合法 JSON')
    return
  }

  const payload = { ...form, config: buildConfig(config) }
  saving.value = true
  try {
    if (editing.value) {
      await updateDataSource(editing.value.id, payload)
    } else {
      await createDataSource(payload)
    }
    ElMessage.success('数据源已保存')
    dialogVisible.value = false
    await loadData()
  } catch (error) {
    ElMessage.error('保存数据源失败')
  } finally {
    saving.value = false
  }
}

async function check(item: DataSourceItem) {
  checkingID.value = item.id
  try {
    const res = await checkDataSource(item.id)
    ElMessage[res.status === 'healthy' ? 'success' : 'warning'](res.last_check_message || res.status)
    await loadData()
  } catch (error) {
    ElMessage.error('检查数据源失败')
  } finally {
    checkingID.value = null
  }
}

async function syncStatus(item: DataSourceItem) {
  syncingID.value = item.id
  try {
    const res = await syncDataSourceStatus(item.id)
    const total = res.clusters.reduce((sum, cluster) => sum + cluster.total, 0)
    ElMessage.success(`已同步 ${res.clusters.length} 个集群，${total} 个目标`)
  } catch (error) {
    ElMessage.error('同步状态失败')
  } finally {
    syncingID.value = null
  }
}

async function discoverNodes(item: DataSourceItem) {
  discoveringID.value = item.id
  try {
    const res = await discoverDataSourceNodes(item.id)
    const created = res.clusters.reduce((sum, cluster) => sum + cluster.created, 0)
    const updated = res.clusters.reduce((sum, cluster) => sum + cluster.updated, 0)
    ElMessage.success(`已新增 ${created} 个节点，更新 ${updated} 个节点`)
  } catch (error) {
    ElMessage.error('发现节点失败')
  } finally {
    discoveringID.value = null
  }
}

async function remove(item: DataSourceItem) {
  try {
    await ElMessageBox.confirm(`确认删除数据源 ${item.name}？`, '删除数据源', { type: 'warning' })
    await deleteDataSource(item.id)
    ElMessage.success('数据源已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除数据源失败')
  }
}

function statusType(value: string) {
  if (value === 'healthy') return 'success'
  if (value === 'unhealthy') return 'danger'
  if (value === 'disabled') return 'info'
  return 'warning'
}

function formatTime(value?: string) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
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

watch([keyword, status], () => {
  page.value = 1
  loadData()
})

onMounted(loadData)
</script>

<style scoped>
.source-toolbar {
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

.full-width {
  width: 100%;
}

.field-help {
  color: var(--ops-text-muted);
  font-size: 13px;
  line-height: 1.5;
}

.form-section {
  margin: 4px 0 14px 110px;
  color: var(--ops-text);
  font-size: 14px;
  font-weight: 650;
}
</style>
