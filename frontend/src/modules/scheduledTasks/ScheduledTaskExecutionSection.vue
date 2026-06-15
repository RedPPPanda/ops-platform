<template>
  <div class="task-section">
    <div class="task-section-title">Transform</div>
    <div class="form-grid">
      <el-form-item>
        <template #label>
          <span class="label-with-tip">
            模式
            <el-tooltip content="决定查询结果在写入目标前是否要转换成别的结构。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-select v-model="draft.transform.mode" class="full-width">
          <el-option v-for="item in transformOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
    </div>
  </div>

  <div class="task-section">
    <div class="task-section-title">Sink</div>
    <div class="form-grid">
      <el-form-item>
        <template #label>
          <span class="label-with-tip">
            目标类型
            <el-tooltip content="结果写入的目标类别，例如缓存或样本表。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-select v-model="draft.sink.kind" class="full-width">
          <el-option v-for="item in sinkKindOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
      <el-form-item>
        <template #label>
          <span class="label-with-tip">
            目标
            <el-tooltip content="实际写入位置的名字，例如 cluster_summary、monitoring_cache、platform_variable_samples。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-input v-model="draft.sink.target" />
      </el-form-item>
    </div>
    <div class="form-grid">
      <el-form-item>
        <template #label>
          <span class="label-with-tip">
            TTL 秒
            <el-tooltip content="结果在缓存/结果表里保留多久。数值越大，历史越久，但占用也越高。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-input-number v-model="draft.sink.ttl_seconds" :min="30" :max="604800" :step="30" controls-position="right" class="full-width" />
      </el-form-item>
      <el-form-item v-if="taskType === 'platform_variable_sampling'">
        <template #label>
          <span class="label-with-tip">
            批次大小
            <el-tooltip content="清理过期样本时每次处理多少条，避免一次清理太重。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-input-number v-model="draft.sink.cleanup_batch_size" :min="100" :max="50000" :step="100" controls-position="right" class="full-width" />
      </el-form-item>
    </div>
    <div class="form-grid">
      <el-form-item v-if="taskType === 'platform_variable_sampling'">
        <template #label>
          <span class="label-with-tip">
            清理过期
            <el-tooltip content="是否把已过期的平台参数样本清掉。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-switch v-model="draft.sink.cleanup_expired_samples" />
      </el-form-item>
      <el-form-item v-else>
        <template #label>
          <span class="label-with-tip">
            使用模板 TTL
            <el-tooltip content="是否优先使用任务模板或数据源模板里配置的 TTL。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-switch v-model="draft.policy.use_template_cache_ttl" />
      </el-form-item>
    </div>
  </div>

  <div class="task-section">
    <div class="task-section-title">Policy</div>
    <div class="form-grid">
      <el-form-item v-if="taskType === 'prometheus_status_sync'">
        <template #label>
          <span class="label-with-tip">
            刷新状态
            <el-tooltip content="是否把这次任务执行结果写回集群状态缓存。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-switch v-model="draft.policy.sync_cluster_status" />
      </el-form-item>
      <el-form-item v-if="taskType === 'monitoring_cache_warmup'">
        <template #label>
          <span class="label-with-tip">
            预热监控
            <el-tooltip content="是否提前构建监控页面需要的集群健康缓存。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-switch v-model="draft.policy.warm_cluster_monitoring" />
      </el-form-item>
      <el-form-item v-if="taskType === 'monitoring_cache_warmup'">
        <template #label>
          <span class="label-with-tip">
            预热表格
            <el-tooltip content="是否提前构建节点健康表格使用的数据缓存。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-switch v-model="draft.policy.warm_node_table_metrics" />
      </el-form-item>
      <el-form-item v-if="taskType === 'platform_variable_sampling'">
        <template #label>
          <span class="label-with-tip">
            单变量上限
            <el-tooltip content="单个参数在一个集群里最多写入多少条样本，防止采样量过大。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-input-number v-model="draft.policy.max_samples_per_variable" :min="100" :max="50000" :step="100" controls-position="right" class="full-width" />
      </el-form-item>
      <el-form-item v-if="taskType === 'platform_variable_sampling'">
        <template #label>
          <span class="label-with-tip">
            遵守刷新
            <el-tooltip content="是否遵守平台参数自身的 refresh_seconds，避免采样过快或过慢。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-switch v-model="draft.policy.respect_variable_refresh" />
      </el-form-item>
      <el-form-item v-if="taskType === 'monitoring_cache_warmup'">
        <template #label>
          <span class="label-with-tip">
            兜底 TTL
            <el-tooltip content="模板里没给 TTL 时，后端默认用这个时长。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-input-number v-model="draft.policy.fallback_cache_ttl_seconds" :min="30" :max="604800" :step="30" controls-position="right" class="full-width" />
      </el-form-item>
      <el-form-item v-if="taskType === 'alert_rule_evaluation'">
        <template #label>
          <span class="label-with-tip">
            评估 PromQL
            <el-tooltip content="是否执行原始 PromQL 类型告警规则。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-switch v-model="draft.policy.evaluate_promql_rules" />
      </el-form-item>
      <el-form-item v-if="taskType === 'alert_rule_evaluation'">
        <template #label>
          <span class="label-with-tip">
            评估变量告警
            <el-tooltip content="是否执行平台变量类型告警规则。" placement="top">
              <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
            </el-tooltip>
          </span>
        </template>
        <el-switch v-model="draft.policy.evaluate_variable_rules" />
      </el-form-item>
    </div>
  </div>
</template>

<script setup lang="ts">
import { QuestionFilled } from '@element-plus/icons-vue'
import type { ScheduledTaskType, TaskDraft } from './taskTypes'

defineProps<{
  taskType: ScheduledTaskType
  draft: TaskDraft
  transformOptions: Array<{ label: string; value: string }>
  sinkKindOptions: Array<{ label: string; value: string }>
}>()
</script>
