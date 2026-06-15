<template>
  <div>
    <div class="section-header">
      <span>查询样本到作业字段的写入规则</span>
    </div>
    <el-alert
      title="aggregation_rules 按 input_variable 绑定查询变量，并用 actions 明确写入哪个作业字段或 job.* 平台变量。"
      type="info"
      show-icon
      :closable="false"
      class="section-alert"
    />
    <div class="section-header compact">
      <span>聚合规则</span>
      <el-button size="small" type="primary" @click="$emit('add-aggregation-rule')">新增规则</el-button>
    </div>
    <el-table :data="config.aggregation_rules" border size="small">
      <el-table-column prop="input_variable" label="输入查询变量" width="280">
        <template #default="{ row }">
          <el-select v-model="row.input_variable" filterable allow-create class="full-width" @change="$emit('sync-aggregation-rules')">
            <el-option v-for="item in queryVariableOptions" :key="item.key" :label="`${item.key} / ${item.name}`" :value="item.key" />
          </el-select>
        </template>
      </el-table-column>
      <el-table-column prop="target_kind" label="target_kind" width="180">
        <template #default="{ row }"><el-input v-model="row.target_kind" @input="$emit('sync-aggregation-rules')" /></template>
      </el-table-column>
      <el-table-column label="actions" min-width="760">
        <template #default="{ row }">
          <div class="action-editor">
            <div v-for="(action, actionIndex) in row.actions" :key="actionIndex" class="action-row">
              <el-select v-model="action.op" size="small" filterable allow-create placeholder="op" @change="$emit('sync-aggregation-rules')">
                <el-option v-for="op in aggregationActionOps" :key="op" :label="op" :value="op" />
              </el-select>
              <el-select v-model="action.target_variable" size="small" filterable allow-create clearable placeholder="target_variable" @change="$emit('sync-aggregation-rules')">
                <el-option v-for="item in jobVariableOptions" :key="item.key" :label="`${item.key} / ${item.name}`" :value="item.key" />
              </el-select>
              <el-input v-model="action.target" size="small" placeholder="target" @input="$emit('sync-aggregation-rules')" />
              <el-input v-model="action.label" size="small" placeholder="label" @input="$emit('sync-aggregation-rules')" />
              <el-input v-model="action.value" size="small" placeholder="value" @input="$emit('sync-aggregation-rules')" />
              <el-switch v-model="action.require_valid_state" size="small" @change="$emit('sync-aggregation-rules')" />
              <el-button size="small" type="danger" @click="$emit('remove-aggregation-action', row, actionIndex)">删除</el-button>
            </div>
            <el-button size="small" @click="$emit('add-aggregation-action', row)">新增动作</el-button>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="76" fixed="right">
        <template #default="{ $index }"><el-button size="small" type="danger" @click="$emit('remove-aggregation-rule', $index)">删除</el-button></template>
      </el-table-column>
    </el-table>
  </div>
</template>

<script setup lang="ts">
import type { JobAggregationRuleConfig, JobConfig } from '../../modules/jobMonitoring/types'
import type { PlatformVariableItem } from '../../api/platformVariables'

defineProps<{
  config: JobConfig
  queryVariableOptions: PlatformVariableItem[]
  jobVariableOptions: PlatformVariableItem[]
  aggregationActionOps: string[]
}>()

defineEmits<{
  'add-aggregation-rule': []
  'remove-aggregation-rule': [index: number]
  'sync-aggregation-rules': []
  'add-aggregation-action': [rule: JobAggregationRuleConfig]
  'remove-aggregation-action': [rule: JobAggregationRuleConfig, index: number]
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

.section-header.compact {
  margin-top: 4px;
  margin-bottom: 6px;
}

.section-alert {
  margin-bottom: 12px;
}

.action-editor {
  display: grid;
  gap: 10px;
}

.action-row {
  display: grid;
  grid-template-columns: 180px 220px 130px 130px 130px 52px 64px;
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

  .action-row {
    grid-template-columns: 1fr;
  }
}
</style>
