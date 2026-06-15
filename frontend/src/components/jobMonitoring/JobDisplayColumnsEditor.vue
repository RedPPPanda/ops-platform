<template>
  <div>
    <div class="section-header">
      <span>字段变量与显示设置</span>
      <div class="section-actions">
        <el-button size="small" type="primary" @click="$emit('add-column')">添加变量列</el-button>
        <el-button size="small" @click="$emit('restore-default-columns')">恢复默认字段</el-button>
      </div>
    </div>
    <el-alert
      title="此处只配置作业监控页面展示哪些平台变量。查询、聚合、派生和健康规则请在平台变量中维护。"
      type="info"
      show-icon
      :closable="false"
      class="section-alert"
    />
    <div class="table-scroll">
      <el-table :data="config.columns" border size="small" class="config-table column-table">
        <el-table-column prop="enabled" label="显示" width="82" fixed="left">
          <template #default="{ row }"><el-switch v-model="row.enabled" @change="$emit('sync')" /></template>
        </el-table-column>
        <el-table-column prop="variable_key" label="平台变量" width="260" sortable>
          <template #default="{ row }">
            <el-select v-model="row.variable_key" filterable class="full-width" @change="$emit('apply-column-variable', row)">
              <el-option v-for="item in knownColumnOptions" :key="item.variable.key" :label="`${item.variable.key} / ${item.title}`" :value="item.variable.key" />
            </el-select>
          </template>
        </el-table-column>
        <el-table-column prop="title" label="显示名称" width="180">
          <template #default="{ row }"><el-input v-model="row.title" @input="$emit('sync')" /></template>
        </el-table-column>
        <el-table-column prop="tooltip_template" label="悬浮提示模板" width="280">
          <template #default="{ row }"><el-input v-model="row.tooltip_template" placeholder="例如 {{items}}" @input="$emit('sync')" /></template>
        </el-table-column>
        <el-table-column label="悬浮变量" min-width="520">
          <template #default="{ row }">
            <div class="tooltip-variable-editor">
              <div v-for="(variable, variableIndex) in row.tooltip_variables" :key="variableIndex" class="tooltip-variable-row">
                <el-input v-model="variable.name" size="small" placeholder="占位名" @input="$emit('sync-tooltip-variables', row)" />
                <el-select v-model="variable.source" size="small" filterable placeholder="字段" @change="$emit('sync-tooltip-variables', row)">
                  <el-option v-for="item in knownColumnOptions" :key="item.key" :label="`${item.title} / ${item.key}`" :value="item.key" />
                </el-select>
                <el-select v-model="variable.format" size="small" clearable placeholder="格式" @change="$emit('sync-tooltip-variables', row)">
                  <el-option v-for="item in formatterOptions" :key="item.key" :label="item.title" :value="item.key" />
                </el-select>
                <el-input v-model="variable.join" size="small" placeholder="分隔符" @input="$emit('sync-tooltip-variables', row)" />
                <el-button size="small" type="danger" @click="$emit('remove-tooltip-variable', row, variableIndex)">删除</el-button>
              </div>
              <el-button size="small" @click="$emit('add-tooltip-variable', row)">新增悬浮变量</el-button>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="88" fixed="right">
          <template #default="{ $index }"><el-button size="small" type="danger" @click="$emit('remove-column', $index)">删除</el-button></template>
        </el-table-column>
      </el-table>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { JobColumnConfig, JobConfig, JobVariableOption } from '../../modules/jobMonitoring/types'

defineProps<{
  config: JobConfig
  knownColumnOptions: JobVariableOption[]
  formatterOptions: Array<{ key: string; title: string }>
}>()

defineEmits<{
  'add-column': []
  'restore-default-columns': []
  'remove-column': [index: number]
  'apply-column-variable': [row: JobColumnConfig]
  'add-tooltip-variable': [row: JobColumnConfig]
  'remove-tooltip-variable': [row: JobColumnConfig, index: number]
  'sync-tooltip-variables': [row: JobColumnConfig]
  sync: []
}>()
</script>

<style scoped>
.section-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-weight: 600;
  margin-bottom: 10px;
  min-width: 0;
}

.section-alert {
  margin-bottom: 12px;
}

.section-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  justify-content: flex-end;
}

.table-scroll {
  width: 100%;
  max-width: 100%;
  overflow: hidden;
}

.config-table {
  width: 100%;
  max-width: 100%;
}

.tooltip-variable-editor {
  display: grid;
  gap: 8px;
  min-width: 0;
}

.tooltip-variable-row {
  display: grid;
  grid-template-columns: 100px minmax(160px, 1fr) 130px 90px 64px;
  gap: 6px;
  align-items: center;
  min-width: 0;
}

.full-width {
  width: 100%;
}

@media (max-width: 900px) {
  .section-header {
    align-items: flex-start;
    flex-direction: column;
  }

  .section-actions {
    justify-content: flex-start;
  }

  .tooltip-variable-row {
    grid-template-columns: 1fr;
  }
}
</style>
