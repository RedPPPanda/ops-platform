<template>
  <div class="table-toolbar delivery-toolbar">
    <el-select v-model="deliveryStatus" placeholder="投递状态" clearable class="filter-select">
      <el-option label="成功" value="success" />
      <el-option label="失败" value="failed" />
      <el-option label="待发送" value="pending" />
    </el-select>
    <el-select v-model="deliveryEventStatus" placeholder="告警状态" clearable class="filter-select">
      <el-option label="触发中" value="firing" />
      <el-option label="已确认" value="acknowledged" />
      <el-option label="已恢复" value="resolved" />
      <el-option label="测试" value="test" />
    </el-select>
    <el-select v-model="deliveryPolicyKey" placeholder="策略" clearable class="filter-select">
      <el-option v-for="item in policies" :key="item.id" :label="item.name" :value="item.key" />
    </el-select>
    <el-select v-model="deliveryChannelKey" placeholder="通道" clearable class="filter-select">
      <el-option v-for="item in channels" :key="item.id" :label="item.name" :value="item.key" />
    </el-select>
  </div>
  <el-table :data="deliveries" v-loading="deliveriesLoading" border>
    <el-table-column prop="created_at" label="时间" width="165">
      <template #default="{ row }">{{ timeText(row.created_at) }}</template>
    </el-table-column>
    <el-table-column label="通道" min-width="150">
      <template #default="{ row }">
        <div class="strong-cell">{{ row.channel?.name || row.channel_key }}</div>
        <div class="muted-cell">{{ channelTypeText(row.channel_type || row.channel?.type) }}</div>
      </template>
    </el-table-column>
    <el-table-column label="接收对象" min-width="170">
      <template #default="{ row }">
        <div>{{ recipientText(row) }}</div>
        <div v-if="row.recipient_address" class="muted-cell">{{ row.recipient_address }}</div>
      </template>
    </el-table-column>
    <el-table-column label="告警数" width="80" align="right">
      <template #default="{ row }">{{ row.alert_count || 1 }}</template>
    </el-table-column>
    <el-table-column label="动作" width="100">
      <template #default="{ row }">{{ notifyActionText(row.notify_action || row.event_status) }}</template>
    </el-table-column>
    <el-table-column label="投递状态" width="100">
      <template #default="{ row }">
        <el-tag :type="deliveryStatusType(row.status)">{{ deliveryStatusText(row.status) }}</el-tag>
      </template>
    </el-table-column>
    <el-table-column label="响应" width="80">
      <template #default="{ row }">{{ row.response_status || '-' }}</template>
    </el-table-column>
    <el-table-column label="操作" width="90" fixed="right">
      <template #default="{ row }">
        <el-button link type="primary" @click="openDetail(row)">详情</el-button>
      </template>
    </el-table-column>
  </el-table>
  <div class="pagination-row">
    <el-pagination
      v-model:current-page="deliveryPage"
      :page-size="deliveryPageSize"
      :total="deliveryTotal"
      layout="prev, pager, next, total"
      @current-change="loadDeliveries"
    />
  </div>
  <el-drawer v-model="detailVisible" title="通知记录详情" size="720px">
    <template v-if="selected">
      <el-descriptions :column="2" border size="small">
        <el-descriptions-item label="时间">{{ timeText(selected.created_at) }}</el-descriptions-item>
        <el-descriptions-item label="状态">
          <el-tag :type="deliveryStatusType(selected.status)">{{ deliveryStatusText(selected.status) }}</el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="策略">{{ selected.policy?.name || selected.policy_key || '-' }}</el-descriptions-item>
        <el-descriptions-item label="通道">{{ selected.channel?.name || selected.channel_key || '-' }}</el-descriptions-item>
        <el-descriptions-item label="通道类型">{{ channelTypeText(selected.channel_type || selected.channel?.type) }}</el-descriptions-item>
        <el-descriptions-item label="通知动作">{{ notifyActionText(selected.notify_action) }}</el-descriptions-item>
        <el-descriptions-item label="告警状态">{{ selected.event_status || '-' }}</el-descriptions-item>
        <el-descriptions-item label="指纹">{{ selected.fingerprint || '-' }}</el-descriptions-item>
        <el-descriptions-item label="接收对象">{{ recipientText(selected) }}</el-descriptions-item>
        <el-descriptions-item label="接收地址">{{ selected.recipient_address || '-' }}</el-descriptions-item>
        <el-descriptions-item label="告警条数">{{ selected.alert_count || 1 }}</el-descriptions-item>
        <el-descriptions-item label="响应状态">{{ selected.response_status || '-' }}</el-descriptions-item>
        <el-descriptions-item label="发送时间">{{ timeText(selected.sent_at) }}</el-descriptions-item>
        <el-descriptions-item label="尝试次数">{{ selected.attempt || 1 }}</el-descriptions-item>
      </el-descriptions>

      <div class="detail-section">
        <div class="detail-title">通知内容</div>
        <div class="payload-box">{{ selected.content_preview || payloadText(selected.request_payload) || '-' }}</div>
      </div>

      <div v-if="digestEvents(selected).length" class="detail-section">
        <div class="detail-title">汇总明细</div>
        <el-table :data="digestEvents(selected)" size="small" border>
          <el-table-column prop="job_id" label="作业/对象" min-width="120" />
          <el-table-column prop="user" label="用户" min-width="110" />
          <el-table-column prop="cluster" label="集群" width="100" />
          <el-table-column prop="rule_name" label="告警类型" min-width="160" show-overflow-tooltip />
          <el-table-column prop="message" label="说明" min-width="220" show-overflow-tooltip />
          <el-table-column label="首次触发" width="165">
            <template #default="{ row }">{{ timeText(row.first_fired_at) }}</template>
          </el-table-column>
        </el-table>
      </div>

      <div class="detail-section">
        <div class="detail-title">请求 Payload</div>
        <pre class="payload-box">{{ prettyPayload(selected.request_payload) }}</pre>
      </div>
      <div class="detail-section">
        <div class="detail-title">响应 / 错误</div>
        <pre class="payload-box">{{ selected.error || selected.response_body || '-' }}</pre>
      </div>
    </template>
  </el-drawer>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import type {
  AlertNotificationChannelItem,
  AlertNotificationDeliveryItem,
  AlertNotificationPolicyItem,
} from '../../api/alertNotifications'

const deliveryChannelKey = defineModel<string>('deliveryChannelKey', { required: true })
const deliveryEventStatus = defineModel<string>('deliveryEventStatus', { required: true })
const deliveryPage = defineModel<number>('deliveryPage', { required: true })
const deliveryPolicyKey = defineModel<string>('deliveryPolicyKey', { required: true })
const deliveryStatus = defineModel<string>('deliveryStatus', { required: true })

defineProps<{
  channels: AlertNotificationChannelItem[]
  deliveries: AlertNotificationDeliveryItem[]
  deliveriesLoading: boolean
  deliveryPageSize: number
  deliveryStatusText: (status: string) => string
  deliveryStatusType: (status: string) => string
  deliveryTotal: number
  loadDeliveries: () => void | Promise<void>
  policies: AlertNotificationPolicyItem[]
  timeText: (value?: string) => string
}>()

const detailVisible = ref(false)
const selected = ref<AlertNotificationDeliveryItem | null>(null)

function openDetail(row: AlertNotificationDeliveryItem) {
  selected.value = row
  detailVisible.value = true
}

function channelTypeText(value?: string) {
  const key = String(value || '').toLowerCase()
  const map: Record<string, string> = {
    platform: '平台消息',
    email: '邮件',
    user_email: '用户邮件',
    webhook: 'Webhook',
    sms: '短信 / SMS',
  }
  return map[key] || value || '-'
}

function notifyActionText(value?: string) {
  const key = String(value || '').toLowerCase()
  const map: Record<string, string> = {
    firing: '触发通知',
    resolved: '恢复通知',
    digest: '汇总通知',
    digest_member: '汇总成员',
  }
  return map[key] || value || '-'
}

function recipientText(row: AlertNotificationDeliveryItem) {
  return row.recipient_key || row.recipient_type || '-'
}

function payloadText(payload: string) {
  const parsed = parsePayload(payload)
  if (!parsed) return payload
  const content = objectValue(parsed.content)
  if (content?.text) return String(content.text)
  for (const key of ['text', 'message', 'content', 'body']) {
    const value = parsed[key]
    if (typeof value === 'string' && value.trim()) return value
  }
  return ''
}

function prettyPayload(payload: string) {
  const parsed = parsePayload(payload)
  if (!parsed) return payload || '-'
  return JSON.stringify(parsed, null, 2)
}

function digestEvents(row: AlertNotificationDeliveryItem) {
  const parsed = parsePayload(row.request_payload)
  const digest = objectValue(parsed?.digest)
  const events = digest?.events
  return Array.isArray(events) ? events.filter((item) => item && typeof item === 'object') as Record<string, unknown>[] : []
}

function parsePayload(payload?: string): Record<string, unknown> | null {
  if (!payload) return null
  try {
    const parsed = JSON.parse(payload)
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed as Record<string, unknown> : null
  } catch {
    return null
  }
}

function objectValue(value: unknown): Record<string, unknown> | null {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : null
}
</script>

<style scoped>
.table-toolbar {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  flex-wrap: wrap;
  gap: 12px;
  padding: 2px 0 14px;
}

.table-toolbar > * {
  flex: 0 0 auto;
  min-width: 0;
}

.delivery-toolbar {
  justify-content: flex-start;
  flex-wrap: wrap;
}

.filter-select {
  width: 180px;
}

.pagination-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
  padding-top: 14px;
}

.strong-cell {
  color: var(--ops-text);
  font-weight: 600;
}

.muted-cell {
  margin-top: 3px;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.clamp-text {
  display: -webkit-box;
  overflow: hidden;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
}

.detail-section {
  margin-top: 18px;
}

.detail-title {
  margin-bottom: 8px;
  color: var(--ops-text);
  font-size: 13px;
  font-weight: 700;
}

.payload-box {
  max-height: 360px;
  overflow: auto;
  margin: 0;
  padding: 10px 12px;
  border: 1px solid var(--ops-border);
  border-radius: 6px;
  background: #f8fafc;
  color: var(--ops-text);
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
}

@media (max-width: 760px) {
  .table-toolbar {
    align-items: stretch;
    flex-direction: column;
  }

  .filter-select {
    width: 100%;
  }
}
</style>
