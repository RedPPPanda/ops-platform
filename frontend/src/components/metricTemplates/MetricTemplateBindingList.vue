<template>
  <section class="panel">
    <div class="panel-body">
      <el-alert
        v-if="bindingConfigStatus && !bindingConfigStatus.configured"
        class="config-alert"
        type="warning"
        title="未配置模板绑定"
        :closable="false"
        show-icon
      >
        <template #default>
          当前模板绑定定义源为配置文件，但 <code>{{ bindingConfigStatus.directory }}</code> 下没有 JSON 配置文件。请添加绑定配置后刷新页面。
        </template>
      </el-alert>
      <el-table :data="bindings" v-loading="loading" border>
        <el-table-column label="模板" min-width="170" sortable :sort-method="bindingTemplateSortMethod">
          <template #default="{ row }">{{ row.template?.name || row.template_id }}</template>
        </el-table-column>
        <el-table-column label="类型" width="140" sortable :sort-method="bindingTypeSortMethod">
          <template #default="{ row }">{{ templateTypeLabel(row.template?.type) }}</template>
        </el-table-column>
        <el-table-column prop="target_type" label="绑定范围" width="110" sortable />
        <el-table-column label="目标" min-width="170" sortable :sort-method="bindingTargetSortMethod">
          <template #default="{ row }">{{ bindingTarget(row) }}</template>
        </el-table-column>
        <el-table-column prop="priority" label="优先级" width="90" sortable />
        <el-table-column prop="enabled" label="状态" width="90" sortable>
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="170" fixed="right">
          <template #default="{ row }">
            <el-button size="small" @click="openBindingEdit(row)">编辑</el-button>
            <el-button size="small" type="danger" @click="removeBinding(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>
  </section>
</template>

<script setup lang="ts">
import type { ConfigStatus } from '../../api/assets'
import type { MetricTemplateBindingItem } from '../../api/metricTemplates'
import {
  bindingTarget,
  bindingTargetSortMethod,
  bindingTemplateSortMethod,
  bindingTypeSortMethod,
} from '../../modules/metricTemplates/display'
import { templateTypeLabel } from '../../modules/metricTemplates/options'

defineProps<{
  bindingConfigStatus: ConfigStatus | null
  bindings: MetricTemplateBindingItem[]
  loading: boolean
  openBindingEdit: (item: MetricTemplateBindingItem) => void
  removeBinding: (item: MetricTemplateBindingItem) => void
}>()
</script>

<style scoped>
.config-alert {
  margin-bottom: 12px;
}

.config-alert code {
  font-family: var(--ops-font-mono, monospace);
}
</style>
