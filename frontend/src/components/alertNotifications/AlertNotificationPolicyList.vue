<template>
  <div class="table-toolbar">
    <el-input v-model="policyKeyword" placeholder="搜索策略名称/标识" clearable class="search-input" />
    <el-button type="primary" @click="openCreatePolicy">新建策略</el-button>
  </div>
  <el-table :data="filteredPolicies" v-loading="loading" border>
    <el-table-column prop="name" label="名称" min-width="170" />
    <el-table-column prop="key" label="标识" min-width="170" />
    <el-table-column label="状态" width="90">
      <template #default="{ row }">
        <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
      </template>
    </el-table-column>
    <el-table-column label="匹配" min-width="230">
      <template #default="{ row }">{{ policyMatchSummary(row.match) }}</template>
    </el-table-column>
    <el-table-column label="路由" min-width="260">
      <template #default="{ row }">{{ routeSummary(row.routes) }}</template>
    </el-table-column>
    <el-table-column label="重复间隔" width="110">
      <template #default="{ row }">{{ row.repeat_interval_seconds }}s</template>
    </el-table-column>
    <el-table-column prop="priority" label="优先级" width="90" />
    <el-table-column label="操作" width="170" fixed="right">
      <template #default="{ row }">
        <el-button size="small" @click="openEditPolicy(row)">编辑</el-button>
        <el-button size="small" type="danger" @click="removePolicy(row)">删除</el-button>
      </template>
    </el-table-column>
  </el-table>
</template>

<script setup lang="ts">
import type { AlertNotificationPolicyItem } from '../../api/alertNotifications'

const policyKeyword = defineModel<string>('policyKeyword', { required: true })

defineProps<{
  filteredPolicies: AlertNotificationPolicyItem[]
  loading: boolean
  openCreatePolicy: () => void
  openEditPolicy: (item: AlertNotificationPolicyItem) => void
  policyMatchSummary: (value: Record<string, unknown>) => string
  removePolicy: (item: AlertNotificationPolicyItem) => void
  routeSummary: (value: Record<string, unknown>) => string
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
