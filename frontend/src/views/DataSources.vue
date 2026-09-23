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
        <el-alert
          v-if="configStatus && !configStatus.configured"
          class="config-alert"
          type="warning"
          title="未配置数据源"
          :closable="false"
          show-icon
        >
          <template #default>
            当前数据源定义源为配置文件，但 <code>{{ configStatus.directory }}</code> 下没有 JSON 配置文件。请添加数据源配置后刷新页面。
          </template>
        </el-alert>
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
          <el-select v-model="form.cluster_codes" class="full-width" multiple clearable>
            <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.code" />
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
        <el-form-item label="监控刷新">
          <el-select v-model="autoRefreshSeconds" class="full-width">
            <el-option label="关闭" :value="0" />
            <el-option label="30 秒" :value="30" />
            <el-option label="1 分钟" :value="60" />
            <el-option label="5 分钟" :value="300" />
            <el-option label="15 分钟" :value="900" />
          </el-select>
          <div class="field-help">作为监控页默认自动刷新间隔，可在监控页临时切换。</div>
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="form.status" class="full-width">
            <el-option label="unknown" value="unknown" />
            <el-option label="healthy" value="healthy" />
            <el-option label="unhealthy" value="unhealthy" />
            <el-option label="disabled" value="disabled" />
          </el-select>
        </el-form-item>
        <el-form-item label="参数">
          <el-input v-model="configText" type="textarea" :rows="5" placeholder="{}" />
          <div class="field-help">连接扩展参数。指标解析规则请在“指标配置”中维护。</div>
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
import { getClusters, type ClusterItem, type ConfigStatus } from '../api/assets'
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
import { useDebouncedCallback } from '../composables/useDebouncedCallback'
import { discoverDataSourceErrorMessage, discoverDataSourceResultMessage } from '../utils/apiErrors'

const pageSize = 20
const loading = ref(false)
const saving = ref(false)
const checkingID = ref<number | null>(null)
const syncingID = ref<number | null>(null)
const discoveringID = ref<number | null>(null)
const items = ref<DataSourceItem[]>([])
const configStatus = ref<ConfigStatus | null>(null)
const clusters = ref<ClusterItem[]>([])
const total = ref(0)
const page = ref(1)
const keyword = ref('')
const status = ref('')
const dialogVisible = ref(false)
const editing = ref<DataSourceItem | null>(null)
const configText = ref('{}')
const autoRefreshSeconds = ref(0)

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
  cluster_codes: [],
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
    configStatus.value = sourceRes.config_status || null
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
    cluster_codes: [],
  })
  autoRefreshSeconds.value = 0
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
    cluster_codes: item.cluster_codes || item.clusters?.map((cluster) => cluster.code).filter(Boolean) || [],
  })
  autoRefreshSeconds.value = configAutoRefreshSeconds(config)
  configText.value = JSON.stringify(config, null, 2)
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

  config = configWithAutoRefresh(config, autoRefreshSeconds.value)
  const payload = { ...form, config }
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
    const resultMessage = discoverDataSourceResultMessage(res)
    ElMessage[resultMessage.type](resultMessage.message)
  } catch (error) {
    ElMessage.error(discoverDataSourceErrorMessage(error))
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

function configAutoRefreshSeconds(config: Record<string, unknown>) {
  const monitoring = config.monitoring
  if (monitoring && typeof monitoring === 'object' && !Array.isArray(monitoring)) {
    const value = Number((monitoring as Record<string, unknown>).auto_refresh_seconds)
    if (Number.isFinite(value) && value >= 0) return value
  }
  const fallback = Number(config.auto_refresh_seconds)
  return Number.isFinite(fallback) && fallback >= 0 ? fallback : 0
}

function configWithAutoRefresh(config: Record<string, unknown>, seconds: number) {
  const next = { ...config }
  const monitoring = next.monitoring && typeof next.monitoring === 'object' && !Array.isArray(next.monitoring) ? { ...(next.monitoring as Record<string, unknown>) } : {}
  monitoring.auto_refresh_seconds = seconds
  next.monitoring = monitoring
  return next
}

const reloadForKeyword = useDebouncedCallback(() => {
  page.value = 1
  loadData()
})

watch(keyword, reloadForKeyword)

watch(status, () => {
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

.config-alert {
  margin-bottom: 12px;
}

.config-alert code {
  font-family: var(--ops-font-mono, monospace);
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

</style>
