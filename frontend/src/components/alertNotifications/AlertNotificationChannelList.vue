<template>
  <div class="table-toolbar">
    <el-input v-model="channelKeyword" placeholder="搜索通道名称/标识" clearable class="search-input" />
    <el-button type="primary" @click="openCreateChannel">新建通道</el-button>
  </div>
  <div class="channel-type-card">
    <div class="channel-type-card-title">短信告警</div>
    <div class="channel-type-card-description">通过短信向指定联系人发送告警通知</div>
  </div>
  <el-table :data="filteredChannels" v-loading="loading" border>
    <el-table-column prop="name" label="名称" min-width="160" />
    <el-table-column prop="key" label="标识" min-width="150" />
    <el-table-column prop="type" label="类型" width="110">
      <template #default="{ row }">
        <el-tag>{{ row.type }}</el-tag>
      </template>
    </el-table-column>
    <el-table-column label="状态" width="90">
      <template #default="{ row }">
        <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
      </template>
    </el-table-column>
    <el-table-column label="目标" min-width="220">
      <template #default="{ row }">{{ channelTargetText(row) }}</template>
    </el-table-column>
    <el-table-column prop="description" label="说明" min-width="220" />
    <el-table-column label="操作" width="230" fixed="right">
      <template #default="{ row }">
        <el-button size="small" :loading="testingChannelId === row.id" @click="testChannel(row)">测试</el-button>
        <el-button size="small" @click="openEditChannel(row)">编辑</el-button>
        <el-button size="small" type="danger" @click="removeChannel(row)">删除</el-button>
      </template>
    </el-table-column>
  </el-table>
</template>

<script setup lang="ts">
import type { AlertNotificationChannelItem } from '../../api/alertNotifications'

const channelKeyword = defineModel<string>('channelKeyword', { required: true })

defineProps<{
  channelTargetText: (item: AlertNotificationChannelItem) => string
  filteredChannels: AlertNotificationChannelItem[]
  loading: boolean
  openCreateChannel: () => void
  openEditChannel: (item: AlertNotificationChannelItem) => void
  removeChannel: (item: AlertNotificationChannelItem) => void
  testChannel: (item: AlertNotificationChannelItem) => void
  testingChannelId: number | null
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

.search-input {
  width: 260px;
}

.channel-type-card {
  display: flex;
  align-items: center;
  gap: 12px;
  margin: 0 0 14px;
  padding: 10px 12px;
  border: 1px solid var(--ops-border);
  border-radius: 6px;
  background: var(--ops-surface);
}

.channel-type-card-title {
  color: var(--ops-text);
  font-size: 13px;
  font-weight: 650;
  white-space: nowrap;
}

.channel-type-card-description {
  color: var(--ops-text-muted);
  font-size: 13px;
}

@media (max-width: 760px) {
  .table-toolbar {
    align-items: stretch;
    flex-direction: column;
  }

  .search-input {
    width: 100%;
  }
}
</style>
