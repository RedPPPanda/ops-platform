<template>
  <section class="panel">
    <div class="table-toolbar rule-toolbar">
      <el-input v-model="keyword" placeholder="搜索名称/标识" clearable class="search-input" />
      <el-select v-model="scopeType" placeholder="范围" clearable class="filter-select">
        <el-option label="global" value="global" />
        <el-option label="cluster" value="cluster" />
        <el-option label="node" value="node" />
        <el-option label="label" value="label" />
      </el-select>
      <el-select v-model="severity" placeholder="等级" clearable class="filter-select">
        <el-option label="普通" value="info" />
        <el-option label="警告" value="warning" />
        <el-option label="严重" value="critical" />
      </el-select>
    </div>
    <div class="panel-body">
      <el-alert
        v-if="ruleConfigStatus && !ruleConfigStatus.configured"
        class="config-alert"
        type="warning"
        title="未配置告警规则"
        :closable="false"
        show-icon
      >
        <template #default>
          当前告警规则定义源为配置文件，但 <code>{{ ruleConfigStatus.directory }}</code> 下没有 JSON 配置文件。请添加告警规则配置后刷新页面。
        </template>
      </el-alert>
      <el-table :data="items" v-loading="loading" border>
        <el-table-column prop="name" label="名称" min-width="160" />
        <el-table-column prop="key" label="标识" min-width="130" />
        <el-table-column label="类型" width="110">
          <template #default="{ row }">
            <el-tag :type="row.rule_type === 'variable' ? 'success' : 'info'">{{ row.rule_type === 'variable' ? '平台变量' : '原始 PromQL' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="来源" min-width="190">
          <template #default="{ row }">{{ sourceText(row) }}</template>
        </el-table-column>
        <el-table-column prop="scope_type" label="范围" width="100" />
        <el-table-column label="绑定" min-width="160">
          <template #default="{ row }">{{ bindText(row) }}</template>
        </el-table-column>
        <el-table-column label="条件" min-width="130">
          <template #default="{ row }">{{ conditionText(row) }}</template>
        </el-table-column>
        <el-table-column label="持续" width="90">
          <template #default="{ row }">{{ row.for_seconds ? `${row.for_seconds}s` : '立即' }}</template>
        </el-table-column>
        <el-table-column prop="severity" label="等级" width="100">
          <template #default="{ row }">
            <SeverityBadge :severity="row.severity" size="small" />
          </template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="170" fixed="right">
          <template #default="{ row }">
            <el-button size="small" @click="openEdit(row)">编辑</el-button>
            <el-button size="small" type="danger" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>
  </section>
</template>

<script setup lang="ts">
import type { ConfigStatus } from '../../api/assets'
import type { AlertRuleItem } from '../../api/alertRules'
import SeverityBadge from '../common/SeverityBadge.vue'

const keyword = defineModel<string>('keyword', { required: true })
const scopeType = defineModel<string>('scopeType', { required: true })
const severity = defineModel<string>('severity', { required: true })

defineProps<{
  bindText: (item: AlertRuleItem) => string | number
  conditionText: (item: AlertRuleItem) => string
  items: AlertRuleItem[]
  loading: boolean
  openEdit: (item: AlertRuleItem) => void
  remove: (item: AlertRuleItem) => void
  ruleConfigStatus: ConfigStatus | null
  sourceText: (item: AlertRuleItem) => string | number
}>()
</script>

<style scoped>
.rule-toolbar {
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
</style>
