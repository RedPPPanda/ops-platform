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
    <el-table-column prop="created_at" label="时间" min-width="170">
      <template #default="{ row }">{{ timeText(row.created_at) }}</template>
    </el-table-column>
    <el-table-column prop="policy_key" label="策略" min-width="150" />
    <el-table-column prop="channel_key" label="通道" min-width="140" />
    <el-table-column label="告警" min-width="220">
      <template #default="{ row }">{{ row.alert_event?.title || row.fingerprint }}</template>
    </el-table-column>
    <el-table-column prop="event_status" label="告警状态" width="100" />
    <el-table-column label="投递状态" width="100">
      <template #default="{ row }">
        <el-tag :type="deliveryStatusType(row.status)">{{ deliveryStatusText(row.status) }}</el-tag>
      </template>
    </el-table-column>
    <el-table-column label="响应" width="100">
      <template #default="{ row }">{{ row.response_status || '-' }}</template>
    </el-table-column>
    <el-table-column label="错误" min-width="240">
      <template #default="{ row }">{{ row.error || row.response_body || '-' }}</template>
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
</template>

<script setup lang="ts">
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
