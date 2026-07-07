<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">消息中心</h1>
        <p class="page-subtitle">查看平台站内消息、告警投递消息和后续作业状态消息</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadMessages">刷新</el-button>
        <el-button v-if="canSend" type="primary" @click="openSendDialog">发送消息</el-button>
        <el-button type="primary" :disabled="scope !== 'my'" @click="markAllRead">全部已读</el-button>
      </el-space>
    </div>

    <section class="panel">
      <div class="table-toolbar">
        <el-segmented v-model="scope" :options="scopeOptions" />
        <el-select v-model="filters.status" placeholder="状态" clearable class="filter">
          <el-option label="未读" value="unread" />
          <el-option label="已读" value="read" />
        </el-select>
        <el-select v-model="filters.category" placeholder="类型" clearable class="filter">
          <el-option label="告警" value="alert" />
          <el-option label="作业" value="job" />
          <el-option label="系统" value="system" />
        </el-select>
        <el-select v-model="filters.severity" placeholder="级别" clearable class="filter">
          <el-option label="普通" value="info" />
          <el-option label="警告" value="warning" />
          <el-option label="严重" value="critical" />
        </el-select>
        <el-input v-if="scope === 'all'" v-model="filters.recipient" placeholder="接收用户" clearable class="filter" />
      </div>

      <el-table :data="messages" v-loading="loading" border>
        <el-table-column label="状态" width="82">
          <template #default="{ row }">
            <el-tag :type="row.status === 'unread' ? 'warning' : 'info'">{{ row.status === 'unread' ? '未读' : '已读' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="级别" width="88">
          <template #default="{ row }">
            <el-tag :type="severityTag(row.severity)">{{ severityText(row.severity) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="category" label="类型" width="90">
          <template #default="{ row }">{{ categoryText(row.category) }}</template>
        </el-table-column>
        <el-table-column prop="title" label="标题" min-width="240" show-overflow-tooltip />
        <el-table-column v-if="scope === 'all'" prop="recipient_name" label="接收用户" width="130" />
        <el-table-column prop="source_type" label="来源" width="100" />
        <el-table-column label="时间" min-width="170">
          <template #default="{ row }">{{ timeText(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="180" fixed="right">
          <template #default="{ row }">
            <el-button size="small" @click="openDetail(row)">详情</el-button>
            <el-button v-if="row.status === 'unread'" size="small" type="primary" @click="markRead(row)">已读</el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pagination-row">
        <el-pagination
          v-model:current-page="page"
          :page-size="pageSize"
          :total="total"
          layout="prev, pager, next, total"
          @current-change="loadMessages"
        />
      </div>
    </section>

    <el-drawer v-model="detailVisible" title="消息详情" size="min(560px, 92vw)">
      <div v-if="selected" class="detail">
        <h2>{{ selected.title }}</h2>
        <div class="meta-grid">
          <span>接收用户</span><strong>{{ selected.recipient_name }}</strong>
          <span>级别</span><strong>{{ severityText(selected.severity) }}</strong>
          <span>类型</span><strong>{{ categoryText(selected.category) }}</strong>
          <span>时间</span><strong>{{ timeText(selected.created_at) }}</strong>
        </div>
        <pre class="content">{{ selected.content || '-' }}</pre>
        <el-button v-if="messageActionTarget(selected)" type="primary" @click="goAction(selected)">跳转关联对象</el-button>
      </div>
    </el-drawer>

    <el-dialog v-model="sendDialogVisible" title="发送站内消息" width="min(720px, 94vw)">
      <el-form label-width="92px" class="send-form">
        <el-form-item label="接收用户">
          <el-input v-model="sendForm.recipients" placeholder="多个用户名用英文逗号分隔" />
        </el-form-item>
        <el-form-item label="接收角色">
          <el-input v-model="sendForm.roles" placeholder="例如 user, operator；多个角色用英文逗号分隔" />
        </el-form-item>
        <div class="send-grid">
          <el-form-item label="类型">
            <el-select v-model="sendForm.category" class="full-width">
              <el-option label="系统" value="system" />
              <el-option label="作业" value="job" />
              <el-option label="告警" value="alert" />
            </el-select>
          </el-form-item>
          <el-form-item label="级别">
            <el-select v-model="sendForm.severity" class="full-width">
              <el-option label="普通" value="info" />
              <el-option label="警告" value="warning" />
              <el-option label="严重" value="critical" />
            </el-select>
          </el-form-item>
        </div>
        <el-form-item label="标题">
          <el-input v-model="sendForm.title" />
        </el-form-item>
        <el-form-item label="内容">
          <el-input v-model="sendForm.content" type="textarea" :rows="5" />
        </el-form-item>
        <el-form-item label="跳转路径">
          <el-input v-model="sendForm.action_url" placeholder="可选，例如 /jobs/history" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="sendDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="sending" @click="sendMessage">发送</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { createManualMessage, getAllMessages, getMyMessages, markAllMyMessagesRead, markMyMessageRead, markUserMessageRead, type UserMessageItem } from '../api/messages'
import { useAuthStore } from '../stores/auth'

const router = useRouter()
const authStore = useAuthStore()
const scope = ref('my')
const loading = ref(false)
const messages = ref<UserMessageItem[]>([])
const selected = ref<UserMessageItem | null>(null)
const detailVisible = ref(false)
const sendDialogVisible = ref(false)
const sending = ref(false)
const page = ref(1)
const pageSize = 20
const total = ref(0)
const filters = reactive({ status: '', category: '', severity: '', recipient: '' })
const sendForm = reactive({
  recipients: '',
  roles: '',
  category: 'system',
  severity: 'info',
  title: '',
  content: '',
  action_url: '',
})

const canSend = computed(() => authStore.hasPermission('message_write_all'))

const scopeOptions = computed(() => {
  const options = [{ label: '我的消息', value: 'my' }]
  if (authStore.hasPermission('message_read_all')) {
    options.push({ label: '全局消息', value: 'all' })
  }
  return options
})

watch([scope, () => filters.status, () => filters.category, () => filters.severity, () => filters.recipient], () => {
  page.value = 1
  loadMessages()
})

onMounted(async () => {
  if (!authStore.user) {
    await authStore.fetchMe()
  }
  if (!authStore.permissions.length) {
    await authStore.fetchPermissions()
  }
  loadMessages()
})

async function loadMessages() {
  loading.value = true
  try {
    const params = {
      page: page.value,
      page_size: pageSize,
      status: filters.status || undefined,
      category: filters.category || undefined,
      severity: filters.severity || undefined,
      recipient: filters.recipient || undefined,
    }
    const res = scope.value === 'all' ? await getAllMessages(params) : await getMyMessages(params)
    messages.value = res.items || []
    total.value = res.total || 0
  } finally {
    loading.value = false
  }
}

function openDetail(row: UserMessageItem) {
  selected.value = row
  detailVisible.value = true
}

function openSendDialog() {
  Object.assign(sendForm, {
    recipients: '',
    roles: '',
    category: 'system',
    severity: 'info',
    title: '',
    content: '',
    action_url: '',
  })
  sendDialogVisible.value = true
}

async function sendMessage() {
  if (!sendForm.title.trim() || !sendForm.content.trim()) {
    ElMessage.warning('请填写标题和内容')
    return
  }
  const recipientNames = csvList(sendForm.recipients)
  const roles = csvList(sendForm.roles)
  if (!recipientNames.length && !roles.length) {
    ElMessage.warning('请填写接收用户或接收角色')
    return
  }
  sending.value = true
  try {
    const result = await createManualMessage({
      recipient_names: recipientNames,
      roles,
      category: sendForm.category,
      severity: sendForm.severity,
      title: sendForm.title.trim(),
      content: sendForm.content.trim(),
      action_url: sendForm.action_url.trim() || undefined,
    })
    ElMessage.success(`消息已发送给 ${result.total || 0} 个用户`)
    sendDialogVisible.value = false
    scope.value = 'all'
    await loadMessages()
  } finally {
    sending.value = false
  }
}

async function markRead(row: UserMessageItem) {
  if (scope.value === 'all') {
    await markUserMessageRead(row.id)
  } else {
    await markMyMessageRead(row.id)
  }
  ElMessage.success('消息已标记为已读')
  await loadMessages()
}

async function markAllRead() {
  await markAllMyMessagesRead(filters.category || undefined)
  ElMessage.success('消息已全部标记为已读')
  await loadMessages()
}

function goAction(message: UserMessageItem) {
  const target = messageActionTarget(message)
  if (!target) return
  router.push(target)
}

function messageActionTarget(message: UserMessageItem) {
  if (message.source_type === 'alert' && message.alert_event_id) {
    return {
      path: '/alert-events',
      query: {
        view: 'history',
        alert_event_id: String(message.alert_event_id),
      },
    }
  }
  return message.action_url || ''
}

function severityTag(value: string) {
  if (value === 'critical') return 'danger'
  if (value === 'warning') return 'warning'
  return 'info'
}

function severityText(value: string) {
  const map: Record<string, string> = { critical: '严重', warning: '警告', info: '普通' }
  return map[value] || value || '-'
}

function categoryText(value: string) {
  const map: Record<string, string> = { alert: '告警', job: '作业', system: '系统' }
  return map[value] || value || '-'
}

function timeText(value?: string) {
  if (!value) return '-'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '-' : date.toLocaleString()
}

function csvList(value: string) {
  return value.split(',').map((item) => item.trim()).filter(Boolean)
}
</script>

<style scoped>
.table-toolbar {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  padding: 0 0 14px;
}

.filter {
  width: 160px;
}

.send-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 12px;
}

.full-width {
  width: 100%;
}

.pagination-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
  padding-top: 14px;
}

.detail {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}

.detail h2 {
  margin: 0;
  color: var(--ops-text);
  font-size: 18px;
  overflow-wrap: anywhere;
}

.meta-grid {
  display: grid;
  grid-template-columns: 80px 1fr;
  gap: 10px 14px;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.meta-grid strong {
  min-width: 0;
  color: var(--ops-text);
  font-weight: 500;
  overflow-wrap: anywhere;
}

.content {
  min-width: 0;
  margin: 0;
  padding: 12px;
  border: 1px solid var(--ops-border);
  border-radius: 6px;
  background: #f8fafc;
  color: var(--ops-text);
  white-space: pre-wrap;
  word-break: break-word;
  font-family: inherit;
  line-height: 1.6;
}
</style>
