<template>
  <section class="rule-preview">
    <div class="section-heading compact-heading">
      <div>
        <h3>当前规则预览</h3>
        <p>规则由扩展后端生成，此处仅展示当前生效的对象和条件，不提供编辑或保存。</p>
      </div>
      <el-tag type="info">只读</el-tag>
    </div>

    <el-alert
      v-if="props.capabilitiesLoading"
      title="正在加载能力元数据"
      description="规则本身已经从扩展定义加载；能力元数据到达后将补充业务名称和单位。"
      type="info"
      :closable="false"
      show-icon
    />
    <el-alert
      v-else-if="metadataMissing"
      title="能力元数据缺失"
      :description="props.capabilitiesError || '部分对象或指标未在当前能力目录中找到，已使用安全 fallback 展示。'"
      type="warning"
      :closable="false"
      show-icon
    />

    <el-descriptions :column="2" border class="rule-summary">
      <el-descriptions-item label="规则">{{ props.rule.name || props.rule.key }}</el-descriptions-item>
      <el-descriptions-item label="对象">{{ objectLabel }}</el-descriptions-item>
      <el-descriptions-item label="条件关系">全部满足（AND）</el-descriptions-item>
      <el-descriptions-item label="状态">{{ props.rule.enabled ? '启用' : '停用' }}</el-descriptions-item>
    </el-descriptions>

    <div class="condition-list">
      <div v-for="(condition, index) in resolvedConditions" :key="`${condition.metricKey}-${index}`" class="condition-row">
        <span class="condition-index">条件 {{ index + 1 }}</span>
        <strong>{{ condition.metricLabel }}</strong>
        <el-tag>{{ condition.operator }}</el-tag>
        <span class="condition-value">{{ formatValue(condition.value, condition.metric) }}</span>
        <span v-if="condition.metadataMissing" class="metadata-warning">能力元数据缺失</span>
      </div>
      <el-empty v-if="!resolvedConditions.length" description="当前没有可展示的规则条件" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { ExtensionRulePreview } from '../api/extensions'
import type { MonitoringCapabilityCatalog, MonitoringCapabilityMetric } from '../api/monitoringCapabilities'

interface ResolvedCondition {
  metricKey: string
  metricLabel: string
  operator: string
  value: unknown
  metric?: MonitoringCapabilityMetric
  metadataMissing: boolean
}

const props = defineProps<{
  rule: ExtensionRulePreview
  capabilities: MonitoringCapabilityCatalog[]
  capabilitiesLoading?: boolean
  capabilitiesError?: string
}>()

const providerCatalog = computed(() => props.capabilities.find((item) => item.provider_key === props.rule.extension_key))
const objectDescriptor = computed(() => providerCatalog.value?.objects.find((item) => item.key === props.rule.object_type))
const objectLabel = computed(() => objectDescriptor.value?.display_name || (props.capabilitiesLoading ? '能力元数据加载中' : props.rule.object_type))
const resolvedConditions = computed<ResolvedCondition[]>(() => props.rule.conditions.map((condition) => {
  const metric = providerCatalog.value?.metrics.find((item) => item.object_type === props.rule.object_type && item.key === condition.metric_key)
  return {
    metricKey: condition.metric_key,
    metricLabel: metric?.display_name || (props.capabilitiesLoading ? '能力元数据加载中' : condition.metric_key),
    operator: condition.operator,
    value: condition.value,
    metric,
    metadataMissing: !props.capabilitiesLoading && (!providerCatalog.value || !objectDescriptor.value || !metric || !metric.operators.includes(condition.operator)),
  }
}))
const metadataMissing = computed(() => !props.capabilitiesLoading && (!providerCatalog.value || !objectDescriptor.value || resolvedConditions.value.some((condition) => condition.metadataMissing)))

function formatValue(value: unknown, metric?: MonitoringCapabilityMetric) {
  if (typeof value === 'boolean') return value ? '是' : '否'
  if (typeof value === 'number' && Number.isFinite(value)) {
    const formatted = formatNumber(value)
    if (metric?.unit === 'ratio') return `${formatNumber(value * 100)}%`
    if (metric?.unit === '%') return `${formatted}%`
    if (metric?.unit) return `${formatted} ${metric.unit}`
    return formatted
  }
  if (value == null) return '-'
  if (typeof value === 'string') return value
  try {
    return JSON.stringify(value)
  } catch {
    return String(value)
  }
}

function formatNumber(value: number) {
  return Number.isInteger(value) ? String(value) : value.toFixed(2).replace(/\.?(0+)$/, '')
}
</script>

<style scoped>
.rule-preview { margin-top: 24px; padding-top: 20px; border-top: 1px solid var(--ops-border); }
.section-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 18px; margin-bottom: 14px; }
.section-heading h3 { margin: 0; color: var(--ops-text); }
.section-heading p { margin: 6px 0 0; color: var(--ops-text-muted); line-height: 1.6; }
.compact-heading { margin-bottom: 14px; }
.rule-summary { margin-top: 14px; }
.condition-list { display: grid; gap: 10px; margin-top: 16px; }
.condition-row { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; padding: 12px 14px; border: 1px solid var(--ops-border); border-radius: var(--ops-radius); background: var(--ops-surface-muted); }
.condition-index { color: var(--ops-text-muted); font-size: 12px; }
.condition-value { color: var(--ops-text); font-weight: 700; }
.metadata-warning { color: var(--ops-warning); font-size: 12px; }
@media (max-width: 720px) { .section-heading { flex-direction: column; } }
</style>
