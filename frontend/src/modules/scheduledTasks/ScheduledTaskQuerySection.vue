<template>
  <div class="task-section">
    <div class="task-section-title">Query</div>
    <div v-if="taskType === 'alert_rule_evaluation'" class="form-grid">
      <el-form-item>
        <template #label>
          <span class="label-with-tip">
            告警规则 Key
            <el-tooltip content="限制本任务只评估指定告警规则。留空表示评估全部启用规则。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-select v-model="draft.query.rule_keys" multiple filterable allow-create default-first-option class="full-width" placeholder="留空表示全部告警规则" />
      </el-form-item>
    </div>
    <div v-if="taskType === 'platform_variable_sampling' || taskType === 'alert_rule_evaluation'" class="form-grid">
      <el-form-item>
        <template #label>
          <span class="label-with-tip">
            平台参数范围
            <el-tooltip content="采样任务中决定采样哪些平台参数；告警评估任务中决定变量告警只评估哪些平台参数。选全部表示不过滤。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-radio-group v-model="scope.variables">
          <el-radio-button label="all">全部</el-radio-button>
          <el-radio-button label="selected">指定</el-radio-button>
        </el-radio-group>
      </el-form-item>
      <el-form-item v-if="scope.variables === 'selected'">
        <template #label>
          <span class="label-with-tip">
            平台参数
            <el-tooltip content="需要采样或参与变量告警评估的平台参数列表。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-select v-model="draft.query.variable_keys" multiple filterable class="full-width" placeholder="选择平台参数">
          <el-option v-for="item in platformVariables" :key="item.id" :label="platformVariableOptionLabel(item)" :value="item.key" />
        </el-select>
      </el-form-item>
    </div>
    <div v-if="taskType === 'platform_variable_sampling'" class="form-grid">
      <el-form-item>
        <template #label>
          <span class="label-with-tip">
            来源范围
            <el-tooltip content="限制平台参数的来源类别，只对指定来源类型的参数进行采样。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-radio-group v-model="scope.sourceTypes">
          <el-radio-button label="all">全部</el-radio-button>
          <el-radio-button label="selected">指定</el-radio-button>
        </el-radio-group>
      </el-form-item>
      <el-form-item v-if="scope.sourceTypes === 'selected'">
        <template #label>
          <span class="label-with-tip">
            来源类型
            <el-tooltip content="平台参数的来源分类，例如 job_monitoring、node_health、datasource、scheduler、promql。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-select v-model="draft.query.source_types" multiple class="full-width" placeholder="选择来源类型">
          <el-option v-for="item in sourceTypes" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
    </div>
    <div v-if="taskType === 'platform_variable_sampling'" class="form-grid">
      <el-form-item>
        <template #label>
          <span class="label-with-tip">
            用途范围
            <el-tooltip content="限制平台参数被哪些业务场景使用，例如作业查询、作业汇总、Top、节点健康。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-radio-group v-model="scope.usages">
          <el-radio-button label="all">全部</el-radio-button>
          <el-radio-button label="selected">指定</el-radio-button>
        </el-radio-group>
      </el-form-item>
      <el-form-item v-if="scope.usages === 'selected'">
        <template #label>
          <span class="label-with-tip">
            用途
            <el-tooltip content="平台参数会在这些使用场景里出现或被消费。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-select v-model="draft.query.usages" multiple class="full-width" placeholder="选择用途">
          <el-option v-for="item in usages" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
    </div>
    <el-form-item v-if="taskType !== 'alert_rule_evaluation'">
      <template #label>
        <span class="label-with-tip">
          PromQL 模板
          <el-tooltip content="任务执行时使用的查询模板。状态同步任务必须显式配置，支持 $cluster 和 ${cluster_label} 占位。" placement="top">
            <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </span>
      </template>
      <el-input v-model="draft.query.template" type="textarea" :rows="4" placeholder='例如 up{${cluster_label}="$cluster"}' />
    </el-form-item>
  </div>
</template>

<script setup lang="ts">
import { QuestionFilled } from '@element-plus/icons-vue'
import type { PlatformVariableItem } from '../../api/platformVariables'
import type { ScheduledTaskType, TaskDraft, TaskScope } from './taskTypes'

defineProps<{
  taskType: ScheduledTaskType
  draft: TaskDraft
  scope: TaskScope
  platformVariables: PlatformVariableItem[]
  sourceTypes: Array<{ label: string; value: string }>
  usages: Array<{ label: string; value: string }>
}>()

function platformVariableOptionLabel(item: PlatformVariableItem) {
  const prefix = item.key || `#${item.id}`
  const suffix = item.name && item.name !== item.key ? ` · ${item.name}` : ''
  const tail = item.source_type ? ` · ${item.source_type}` : ''
  return `${prefix}${suffix}${tail}`
}
</script>
