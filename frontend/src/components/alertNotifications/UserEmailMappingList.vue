<template>
  <div class="sync-panel">
    <div class="sync-header">
      <div>
        <h3>外部用户接口</h3>
        <p>同步结果会写入下方用户邮箱映射表，告警发送时只读取本地映射。</p>
      </div>
      <el-space>
        <el-select v-model="selectedSyncConfigID" placeholder="选择接口配置" style="width: 260px" @change="selectSyncConfig">
          <el-option
            v-for="config in syncConfigs"
            :key="config.id"
            :label="`${config.name}（${config.enabled ? '启用' : '停用'}）`"
            :value="config.id"
          />
        </el-select>
        <el-button :loading="syncConfigLoading" @click="loadSyncConfigs">刷新配置</el-button>
        <el-button type="primary" :loading="syncSaving" @click="saveSyncConfig">保存配置</el-button>
        <el-button type="success" :loading="syncRunning" @click="runSyncNow">立即同步</el-button>
      </el-space>
    </div>
    <el-form label-width="96px" class="sync-form">
      <div class="form-grid">
        <el-form-item label="配置标识"><el-input v-model="syncForm.key" disabled /></el-form-item>
        <el-form-item label="配置名称"><el-input v-model="syncForm.name" /></el-form-item>
        <el-form-item label="启用同步"><el-switch v-model="syncForm.enabled" /></el-form-item>
        <el-form-item label="超时秒数"><el-input-number v-model="syncForm.timeout_seconds" :min="1" :max="120" class="full-width" /></el-form-item>
        <el-form-item label="接口 URL" class="wide"><el-input v-model="syncForm.url" placeholder="https://example/api/users" /></el-form-item>
        <el-form-item label="Headers" class="wide">
          <el-input v-model="syncHeadersText" type="textarea" :rows="3" placeholder='{"Authorization":"Bearer xxx"}' />
        </el-form-item>
        <el-form-item label="请求方法">
          <el-select v-model="syncForm.method" class="full-width">
            <el-option label="GET" value="GET" />
            <el-option label="POST" value="POST" />
          </el-select>
        </el-form-item>
        <el-form-item label="用户参数"><el-input v-model="syncForm.user_query_param" placeholder="username" /></el-form-item>
        <el-form-item v-if="syncForm.method === 'POST'" label="请求体" class="wide">
          <el-input v-model="syncForm.request_body" type="textarea" :rows="3" placeholder='{"username":"{{username}}"}' />
        </el-form-item>
        <el-form-item label="列表路径"><el-input v-model="syncForm.items_path" placeholder="data.items" /></el-form-item>
        <el-form-item label="用户名路径"><el-input v-model="syncForm.username_path" placeholder="username" /></el-form-item>
        <el-form-item label="邮箱路径"><el-input v-model="syncForm.email_path" placeholder="email" /></el-form-item>
        <el-form-item label="缺失禁用"><el-switch v-model="syncForm.disable_missing" /></el-form-item>
      </div>
    </el-form>
    <el-table :data="syncRuns" size="small" border class="sync-runs">
      <el-table-column prop="config_key" label="接口配置" min-width="170" />
      <el-table-column label="状态" width="90">
        <template #default="{ row }">
          <el-tag :type="row.status === 'success' ? 'success' : row.status === 'failed' ? 'danger' : 'info'">{{ row.status }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="数量" min-width="220">
        <template #default="{ row }">
          总 {{ row.total_count }} / 新增 {{ row.created_count }} / 更新 {{ row.updated_count }} / 禁用 {{ row.disabled_count }}
        </template>
      </el-table-column>
      <el-table-column label="开始时间" min-width="170">
        <template #default="{ row }">{{ timeText(row.started_at) }}</template>
      </el-table-column>
      <el-table-column prop="error_message" label="错误" min-width="220" show-overflow-tooltip />
    </el-table>
  </div>

  <div class="table-toolbar">
    <el-input v-model="keyword" placeholder="搜索用户名/邮箱" clearable class="search-input" />
    <el-select v-model="enabledFilter" placeholder="状态" clearable class="status-select" @change="reload">
      <el-option label="启用" value="true" />
      <el-option label="停用" value="false" />
    </el-select>
    <el-button :icon="Refresh" :loading="loading" @click="reload">刷新</el-button>
    <el-button type="primary" @click="openCreate">新增映射</el-button>
  </div>

  <el-table :data="items" v-loading="loading" border>
    <el-table-column prop="username" label="用户" min-width="150" />
    <el-table-column prop="email" label="邮箱" min-width="240" />
    <el-table-column prop="source" label="来源" width="120">
      <template #default="{ row }">
        <el-tag>{{ row.source || 'manual' }}</el-tag>
      </template>
    </el-table-column>
    <el-table-column label="状态" width="90">
      <template #default="{ row }">
        <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
      </template>
    </el-table-column>
    <el-table-column label="最近同步" min-width="170">
      <template #default="{ row }">{{ timeText(row.last_synced_at) }}</template>
    </el-table-column>
    <el-table-column label="更新" min-width="170">
      <template #default="{ row }">{{ timeText(row.updated_at) }}</template>
    </el-table-column>
    <el-table-column label="操作" width="250" fixed="right">
      <template #default="{ row }">
        <el-button size="small" @click="openEdit(row)">编辑</el-button>
        <el-button size="small" @click="toggleEnabled(row)">{{ row.enabled ? '停用' : '启用' }}</el-button>
        <el-button size="small" type="danger" @click="remove(row)">删除</el-button>
      </template>
    </el-table-column>
  </el-table>

  <div class="table-footer">
    <el-pagination
      v-model:current-page="page"
      :page-size="pageSize"
      layout="prev, pager, next, total"
      :total="total"
      @current-change="load"
    />
  </div>

  <el-dialog v-model="dialogVisible" :title="editing ? '编辑用户邮箱' : '新增用户邮箱'" width="min(560px, 94vw)">
    <el-form label-width="88px">
      <el-form-item label="用户"><el-input v-model="form.username" placeholder="Slurm 或平台用户名" /></el-form-item>
      <el-form-item label="邮箱"><el-input v-model="form.email" placeholder="user@example.com" /></el-form-item>
      <el-form-item label="来源">
        <el-select v-model="form.source" class="full-width">
          <el-option label="manual" value="manual" />
          <el-option label="external_api" value="external_api" />
          <el-option label="ldap" value="ldap" />
        </el-select>
      </el-form-item>
      <el-form-item label="启用"><el-switch v-model="form.enabled" /></el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="dialogVisible = false">取消</el-button>
      <el-button type="primary" :loading="saving" @click="save">保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  createUserEmailMapping,
  deleteUserEmailMapping,
  disableUserEmailMapping,
  enableUserEmailMapping,
  getUserEmailMappings,
  getUserEmailSyncConfigs,
  getUserEmailSyncRuns,
  runUserEmailSync,
  updateUserEmailMapping,
  updateUserEmailSyncConfigByID,
  type UserEmailMappingItem,
  type UserEmailMappingPayload,
  type UserEmailSyncConfigPayload,
  type UserEmailSyncConfigItem,
  type UserEmailSyncRunItem,
} from '../../api/alertNotifications'
import { errorMessage, prettyJSON, timeText } from '../../modules/alertNotifications/display'
import { useDebouncedCallback } from '../../composables/useDebouncedCallback'

const items = ref<UserEmailMappingItem[]>([])
const loading = ref(false)
const saving = ref(false)
const keyword = ref('')
const enabledFilter = ref('')
const page = ref(1)
const pageSize = 20
const total = ref(0)
const dialogVisible = ref(false)
const editing = ref<UserEmailMappingItem | null>(null)
const form = reactive<UserEmailMappingPayload>({
  username: '',
  email: '',
  source: 'manual',
  enabled: true,
})

const syncConfigLoading = ref(false)
const syncSaving = ref(false)
const syncRunning = ref(false)
const syncConfigs = ref<UserEmailSyncConfigItem[]>([])
const selectedSyncConfigID = ref<number>()
const syncHeadersText = ref('{}')
const syncRuns = ref<UserEmailSyncRunItem[]>([])
const syncForm = reactive<UserEmailSyncConfigPayload>({
  key: 'default',
  name: '默认用户邮箱同步',
  enabled: false,
  url: '',
  method: 'GET',
  headers: {},
  request_body: '',
  user_query_param: 'username',
  timeout_seconds: 10,
  items_path: 'data.items',
  username_path: 'username',
  email_path: 'email',
  disable_missing: false,
})

async function load() {
  loading.value = true
  try {
    const res = await getUserEmailMappings({
      page: page.value,
      page_size: pageSize,
      q: keyword.value.trim() || undefined,
      enabled: enabledFilter.value || undefined,
    })
    items.value = res.items || []
    total.value = res.total || 0
  } finally {
    loading.value = false
  }
}

function applySyncConfig(config: UserEmailSyncConfigItem) {
  Object.assign(syncForm, {
    key: config.key,
    name: config.name || config.key,
    enabled: config.enabled,
    url: config.url || '',
    method: config.method || 'GET',
    headers: config.headers || {},
    request_body: config.request_body || '',
    user_query_param: config.user_query_param || 'username',
    timeout_seconds: config.timeout_seconds || 10,
    items_path: config.items_path || 'data.items',
    username_path: config.username_path || 'username',
    email_path: config.email_path || 'email',
    disable_missing: config.disable_missing,
  })
  syncHeadersText.value = prettyJSON(config.headers || {})
}

function selectSyncConfig() {
  const config = syncConfigs.value.find((item) => item.id === selectedSyncConfigID.value)
  if (config) applySyncConfig(config)
}

async function loadSyncConfigs() {
  syncConfigLoading.value = true
  try {
    const [configs, runs] = await Promise.all([
      getUserEmailSyncConfigs(),
      getUserEmailSyncRuns({ page: 1, page_size: 5 }),
    ])
    syncConfigs.value = configs.items || []
    if (!syncConfigs.value.some((item) => item.id === selectedSyncConfigID.value)) {
      selectedSyncConfigID.value = syncConfigs.value.find((item) => item.key !== 'default')?.id || syncConfigs.value[0]?.id
    }
    selectSyncConfig()
    syncRuns.value = runs.items || []
  } finally {
    syncConfigLoading.value = false
  }
}

async function saveSyncConfig() {
  let headers: Record<string, unknown>
  try {
    headers = JSON.parse(syncHeadersText.value || '{}')
  } catch (error) {
    ElMessage.error(`Headers JSON 无效：${errorMessage(error)}`)
    return
  }
  if (!selectedSyncConfigID.value) {
    ElMessage.error('请选择邮箱接口配置')
    return
  }
  syncSaving.value = true
  try {
    await updateUserEmailSyncConfigByID(selectedSyncConfigID.value, { ...syncForm, headers })
    ElMessage.success('同步配置已保存')
    await loadSyncConfigs()
  } finally {
    syncSaving.value = false
  }
}

async function runSyncNow() {
  syncRunning.value = true
  try {
    const result = await runUserEmailSync()
    ElMessage.success(`同步完成：总 ${result.total_count}，新增 ${result.created_count}，更新 ${result.updated_count}`)
    await Promise.all([load(), loadSyncConfigs()])
  } finally {
    syncRunning.value = false
  }
}

function reload() {
  page.value = 1
  load()
}

function openCreate() {
  editing.value = null
  Object.assign(form, { username: '', email: '', source: 'manual', enabled: true })
  dialogVisible.value = true
}

function openEdit(item: UserEmailMappingItem) {
  editing.value = item
  Object.assign(form, {
    username: item.username,
    email: item.email,
    source: item.source || 'manual',
    enabled: item.enabled,
  })
  dialogVisible.value = true
}

async function save() {
  saving.value = true
  try {
    const payload = {
      ...form,
      username: form.username.trim(),
      email: form.email.trim(),
      source: form.source.trim() || 'manual',
    }
    if (editing.value) {
      await updateUserEmailMapping(editing.value.id, payload)
    } else {
      await createUserEmailMapping(payload)
    }
    ElMessage.success('用户邮箱映射已保存')
    dialogVisible.value = false
    await load()
  } finally {
    saving.value = false
  }
}

async function toggleEnabled(item: UserEmailMappingItem) {
  if (item.enabled) {
    await disableUserEmailMapping(item.id)
  } else {
    await enableUserEmailMapping(item.id)
  }
  await load()
}

async function remove(item: UserEmailMappingItem) {
  await ElMessageBox.confirm(`确认删除 ${item.username} 的邮箱映射？`, '删除确认', { type: 'warning' })
  await deleteUserEmailMapping(item.id)
  ElMessage.success('用户邮箱映射已删除')
  await load()
}

const reloadForKeyword = useDebouncedCallback(() => {
  page.value = 1
  load()
})
watch(keyword, reloadForKeyword)

onMounted(() => {
  load()
  loadSyncConfigs()
})
</script>

<style scoped>
.sync-panel {
  border: 1px solid var(--el-border-color);
  border-radius: 8px;
  margin-bottom: 18px;
  padding: 14px;
}

.sync-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 12px;
}

.sync-header h3 {
  font-size: 16px;
  font-weight: 600;
  line-height: 1.4;
  margin: 0;
}

.sync-header p {
  color: var(--ops-text-muted);
  font-size: 13px;
  margin: 4px 0 0;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.wide {
  grid-column: 1 / -1;
}

.sync-runs {
  margin-top: 8px;
}

.table-toolbar {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  flex-wrap: wrap;
  gap: 12px;
  padding: 2px 0 14px;
}

.search-input {
  width: 260px;
}

.status-select {
  width: 120px;
}

.table-footer {
  display: flex;
  justify-content: flex-end;
  padding-top: 12px;
}

.full-width {
  width: 100%;
}

@media (max-width: 760px) {
  .sync-header,
  .table-toolbar {
    align-items: stretch;
    flex-direction: column;
  }

  .form-grid {
    grid-template-columns: 1fr;
  }

  .search-input,
  .status-select {
    width: 100%;
  }
}
</style>
