<template>
  <div>
    <div class="section-header">
      <span>执行计划与身份规则</span>
    </div>
    <el-alert
      title="这里是作业对象生成的真实入口。execution_plan 决定执行哪些查询变量；identity_rules 决定如何从查询样本 labels 中提取 job.id。"
      type="warning"
      show-icon
      :closable="false"
      class="section-alert"
    />
    <div class="config-json-grid">
      <el-form-item label="label_aliases">
        <el-input v-model="config.label_aliases_text" type="textarea" :rows="6" @change="$emit('sync')" />
      </el-form-item>
      <div class="form-grid">
        <el-form-item label="对象域">
          <el-input v-model="config.execution_subject_type" placeholder="job" @input="$emit('sync-execution-plan')" />
        </el-form-item>
        <el-form-item label="身份变量">
          <el-select v-model="config.execution_identity_variable" filterable allow-create class="full-width" @change="$emit('sync-execution-plan')">
            <el-option v-for="item in jobVariableOptions" :key="item.key" :label="`${item.key} / ${item.name}`" :value="item.key" />
          </el-select>
        </el-form-item>
        <el-form-item label="合并策略">
          <el-select v-model="config.execution_merge_strategy" filterable allow-create class="full-width" @change="$emit('sync-execution-plan')">
            <el-option label="按身份合并" value="merge_by_identity" />
          </el-select>
        </el-form-item>
      </div>
      <div class="section-header compact">
        <span>执行查询</span>
        <el-button size="small" type="primary" @click="$emit('add-execution-query')">新增查询</el-button>
      </div>
      <el-table :data="config.execution_queries" border size="small">
        <el-table-column prop="variable_key" label="查询变量" min-width="260">
          <template #default="{ row }">
            <el-select v-model="row.variable_key" filterable allow-create class="full-width" @change="$emit('sync-execution-plan')">
              <el-option v-for="item in queryVariableOptions" :key="item.key" :label="`${item.key} / ${item.name}`" :value="item.key" />
            </el-select>
          </template>
        </el-table-column>
        <el-table-column prop="order" label="顺序" width="120">
          <template #default="{ row }"><el-input-number v-model="row.order" :min="0" controls-position="right" @change="$emit('sync-execution-plan')" /></template>
        </el-table-column>
        <el-table-column prop="required" label="必需" width="86">
          <template #default="{ row }"><el-switch v-model="row.required" @change="$emit('sync-execution-plan')" /></template>
        </el-table-column>
        <el-table-column prop="enabled" label="启用" width="86">
          <template #default="{ row }"><el-switch v-model="row.enabled" @change="$emit('sync-execution-plan')" /></template>
        </el-table-column>
        <el-table-column label="操作" width="76" fixed="right">
          <template #default="{ $index }"><el-button size="small" type="danger" @click="$emit('remove-execution-query', $index)">删除</el-button></template>
        </el-table-column>
      </el-table>
      <div class="section-header compact">
        <span>身份规则</span>
        <el-button size="small" type="primary" @click="$emit('add-identity-rule')">新增规则</el-button>
      </div>
      <div class="identity-rule-list">
        <div v-for="(rule, ruleIndex) in config.identity_rules" :key="ruleIndex" class="rule-block">
          <div class="rule-block-header">
            <el-select v-model="rule.target_variable" filterable allow-create placeholder="target_variable" @change="$emit('sync-identity-rules')">
              <el-option v-for="item in jobVariableOptions" :key="item.key" :label="`${item.key} / ${item.name}`" :value="item.key" />
            </el-select>
            <el-input v-model="rule.target_field" placeholder="target_field，例如 job_id" @input="$emit('sync-identity-rules')" />
            <el-button size="small" @click="$emit('add-identity-input', rule)">新增输入</el-button>
            <el-button size="small" type="danger" @click="$emit('remove-identity-rule', ruleIndex)">删除规则</el-button>
          </div>
          <el-table :data="rule.inputs" border size="small">
            <el-table-column prop="variable_key" label="输入查询变量" min-width="260">
              <template #default="{ row }">
                <el-select v-model="row.variable_key" filterable allow-create class="full-width" @change="$emit('sync-identity-rules')">
                  <el-option v-for="item in queryVariableOptions" :key="item.key" :label="`${item.key} / ${item.name}`" :value="item.key" />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column prop="value_from" label="取值来源" width="150">
              <template #default="{ row }">
                <el-select v-model="row.value_from" filterable allow-create class="full-width" @change="$emit('sync-identity-rules')">
                  <el-option label="labels" value="labels" />
                  <el-option label="value" value="value" />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column prop="label_candidates_text" label="Label 候选" min-width="260">
              <template #default="{ row }">
                <el-input v-model="row.label_candidates_text" placeholder="$job_id_label, job_id, jobid" @input="$emit('sync-identity-rules')" />
              </template>
            </el-table-column>
            <el-table-column label="操作" width="76" fixed="right">
              <template #default="{ $index }"><el-button size="small" type="danger" @click="$emit('remove-identity-input', rule, $index)">删除</el-button></template>
            </el-table-column>
          </el-table>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { JobConfig, JobIdentityRuleConfig } from '../../modules/jobMonitoring/types'
import type { PlatformVariableItem } from '../../api/platformVariables'

defineProps<{
  config: JobConfig
  jobVariableOptions: PlatformVariableItem[]
  queryVariableOptions: PlatformVariableItem[]
}>()

defineEmits<{
  sync: []
  'sync-execution-plan': []
  'add-execution-query': []
  'remove-execution-query': [index: number]
  'sync-identity-rules': []
  'add-identity-rule': []
  'remove-identity-rule': [index: number]
  'add-identity-input': [rule: JobIdentityRuleConfig]
  'remove-identity-input': [rule: JobIdentityRuleConfig, index: number]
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

.config-json-grid,
.identity-rule-list {
  display: grid;
  gap: 12px;
}

.rule-block {
  display: grid;
  gap: 8px;
  padding: 10px;
  border: 1px solid #e4e7ed;
  border-radius: 6px;
  background: #fff;
}

.rule-block-header {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) minmax(160px, 0.7fr) auto auto;
  gap: 8px;
  align-items: center;
}

.full-width {
  width: 100%;
}

@media (max-width: 900px) {
  .section-header {
    align-items: flex-start;
    flex-direction: column;
  }

  .form-grid,
  .rule-block-header {
    grid-template-columns: 1fr;
  }
}
</style>
