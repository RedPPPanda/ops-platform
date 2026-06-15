<template>
  <el-card shadow="never">
    <div class="table-toolbar variable-toolbar">
      <el-input :model-value="keyword" placeholder="搜索参数" clearable class="keyword-input" @update:model-value="emit('update:keyword', String($event))" @keyup.enter="emit('refresh')" />
      <el-select :model-value="variableKind" placeholder="参数来源" clearable class="filter-select" @update:model-value="emit('update:variableKind', String($event || ''))">
        <el-option label="Prometheus 查询" value="prometheus" />
        <el-option label="基于参数生成" value="derived" />
      </el-select>
      <el-select :model-value="valueType" placeholder="值类型" clearable class="filter-select" @update:model-value="emit('update:valueType', String($event || ''))">
        <el-option label="数值" value="number" />
        <el-option label="文本" value="string" />
        <el-option label="布尔" value="bool" />
        <el-option label="枚举" value="enum" />
        <el-option label="表格" value="table" />
        <el-option label="查询" value="query" />
      </el-select>
      <el-select :model-value="category" placeholder="分类" clearable class="filter-select" @update:model-value="emit('update:category', String($event || ''))">
        <el-option v-for="item in categoryOptions" :key="item.value" :label="item.label" :value="item.value" />
      </el-select>
      <el-select :model-value="managedBy" placeholder="维护方式" clearable class="filter-select" @update:model-value="emit('update:managedBy', String($event || ''))">
        <el-option label="配置提供" value="config" />
        <el-option label="用户自定义" value="user" />
        <el-option label="系统保留" value="system" />
      </el-select>
      <el-button @click="emit('refresh')">刷新</el-button>
    </div>

    <div class="parameter-overview">
      <button
        v-for="item in parameterViewOptions"
        :key="item.value"
        class="parameter-view"
        :class="{ active: parameterView === item.value }"
        type="button"
        @click="emit('update:parameterView', item.value)"
      >
        <span>{{ item.label }}</span>
        <strong>{{ parameterViewCount(item.value) }}</strong>
      </button>
    </div>

    <el-table :data="filteredItems" v-loading="loading" border>
      <el-table-column prop="key" label="Key" min-width="190" sortable />
      <el-table-column prop="name" label="名称" min-width="150" sortable />
      <el-table-column prop="category" label="分类" width="100" sortable>
        <template #default="{ row }">{{ categoryText(row.category) }}</template>
      </el-table-column>
      <el-table-column prop="managed_by" label="维护" width="105" sortable>
        <template #default="{ row }">
          <el-tag :type="row.managed_by === 'config' ? 'info' : 'success'" size="small">
            {{ managedByText(row.managed_by) }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="来源" width="140" sortable :sort-method="variableKindSortMethod">
        <template #default="{ row }">{{ variableKindText(row) }}</template>
      </el-table-column>
      <el-table-column label="参数类型" width="130" sortable :sort-method="parameterKindSortMethod">
        <template #default="{ row }">{{ parameterKindText(row) }}</template>
      </el-table-column>
      <el-table-column label="对象域" width="100" sortable :sort-method="subjectSortMethod">
        <template #default="{ row }">{{ row.scope_type || '-' }}</template>
      </el-table-column>
      <el-table-column label="参数角色" min-width="140" show-overflow-tooltip>
        <template #default="{ row }">{{ parameterRoleSummary(row) }}</template>
      </el-table-column>
      <el-table-column label="可调用范围" min-width="180" show-overflow-tooltip>
        <template #default="{ row }">{{ parameterAvailabilitySummary(row) }}</template>
      </el-table-column>
      <el-table-column prop="value_type" label="类型" width="100" sortable>
        <template #default="{ row }">{{ valueTypeText(row.value_type) }}</template>
      </el-table-column>
      <el-table-column prop="scope_type" label="范围" width="100" sortable />
      <el-table-column prop="refresh_seconds" label="刷新" width="100" sortable>
        <template #default="{ row }">{{ row.refresh_seconds }}s</template>
      </el-table-column>
      <el-table-column prop="retention_seconds" label="保留" width="110" sortable>
        <template #default="{ row }">{{ formatRetention(row.retention_seconds) }}</template>
      </el-table-column>
      <el-table-column label="状态" width="90">
        <template #default="{ row }">
          <el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '启用' : '停用' }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="description" label="说明" min-width="220" show-overflow-tooltip />
      <el-table-column label="操作" width="220" fixed="right">
        <template #default="{ row }">
          <el-button size="small" @click="emit('preview', row)">预览</el-button>
          <el-button size="small" @click="emit('edit', row)">编辑</el-button>
          <el-button size="small" type="danger" @click="emit('remove', row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>
  </el-card>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { PlatformVariableItem } from '../../api/platformVariables'
import {
  categoryText,
  formatRetention,
  managedByText,
  parameterAvailabilitySummary,
  parameterKindSortMethod,
  parameterKindText,
  parameterRoleSummary,
  parameterViewMatches,
  subjectSortMethod,
  valueTypeText,
  variableKindSortMethod,
  variableKindText,
  variableKindValue,
} from '../../modules/platformVariables/display'

interface OptionItem {
  label: string
  value: string
}

const props = defineProps<{
  category: string
  categoryOptions: OptionItem[]
  items: PlatformVariableItem[]
  keyword: string
  loading: boolean
  managedBy: string
  parameterView: string
  parameterViewOptions: OptionItem[]
  valueType: string
  variableKind: string
}>()

const emit = defineEmits<{
  edit: [item: PlatformVariableItem]
  preview: [item: PlatformVariableItem]
  refresh: []
  remove: [item: PlatformVariableItem]
  'update:category': [value: string]
  'update:keyword': [value: string]
  'update:managedBy': [value: string]
  'update:parameterView': [value: string]
  'update:valueType': [value: string]
  'update:variableKind': [value: string]
}>()

const filteredItems = computed(() => {
  return props.items.filter((item) => {
    if (props.variableKind && variableKindValue(item) !== props.variableKind) return false
    return parameterViewMatches(item, props.parameterView)
  })
})

function parameterViewCount(view: string) {
  return props.items.filter((item) => parameterViewMatches(item, view)).length
}
</script>

<style scoped>
.variable-toolbar {
  gap: 10px;
}

.keyword-input {
  width: 240px;
}

.filter-select {
  width: 160px;
}

.parameter-overview {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 8px;
  margin: 12px 0;
}

.parameter-view {
  min-width: 0;
  height: 58px;
  padding: 8px 10px;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  background: #fff;
  color: #303133;
  text-align: left;
  cursor: pointer;
}

.parameter-view span {
  display: block;
  overflow: hidden;
  color: #606266;
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.parameter-view strong {
  display: block;
  margin-top: 4px;
  font-size: 20px;
  line-height: 1;
}

.parameter-view.active {
  border-color: #409eff;
  background: #ecf5ff;
}

.parameter-view.active span,
.parameter-view.active strong {
  color: #1d4f91;
}

@media (max-width: 760px) {
  .parameter-overview {
    grid-template-columns: 1fr;
  }
}
</style>
