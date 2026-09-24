<template>
  <el-dialog v-model="visible" :title="editing ? '编辑告警规则' : '新建告警规则'" width="min(960px, 94vw)" class="rule-dialog">
    <el-form label-width="100px" class="rule-form">
      <div class="form-grid">
        <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
        <el-form-item label="标识"><el-input v-model="form.key" /></el-form-item>
        <el-form-item label="规则类型">
          <el-segmented v-model="form.rule_type" :options="ruleTypeOptions" />
        </el-form-item>
        <el-form-item v-if="form.rule_type === 'promql'" label="数据源">
          <el-select v-model="form.data_source_key" class="full-width">
            <el-option v-for="item in dataSources" :key="item.id" :label="item.name" :value="item.definition_key" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.rule_type === 'variable'" label="平台变量">
          <el-select v-model="form.variable_key" class="full-width" filterable>
            <el-option v-for="item in variables" :key="item.id" :label="`${item.name}（${item.key}）`" :value="item.key" />
          </el-select>
        </el-form-item>
        <el-form-item label="范围">
          <el-segmented v-model="form.scope_type" :options="scopeOptions" />
        </el-form-item>
        <el-form-item v-if="form.scope_type === 'cluster'" label="集群">
          <el-select v-model="form.cluster_code" class="full-width" clearable>
            <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.code" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.scope_type === 'node'" label="节点">
          <el-select v-model="form.node_hostname" class="full-width" filterable remote clearable :remote-method="searchNodes" :loading="nodesLoading">
            <el-option v-for="node in nodes" :key="node.id" :label="nodeOptionLabel(node)" :value="node.hostname" />
          </el-select>
        </el-form-item>
        <el-form-item label="等级">
          <el-select v-model="form.severity" class="full-width">
            <el-option v-for="item in alertSeverityOptions" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="启用"><el-switch v-model="form.enabled" /></el-form-item>
        <el-form-item label="比较符">
          <el-select v-model="form.operator" class="full-width">
            <el-option label=">" value=">" />
            <el-option label=">=" value=">=" />
            <el-option label="<" value="<" />
            <el-option label="<=" value="<=" />
            <el-option label="==" value="==" />
            <el-option label="!=" value="!=" />
            <el-option v-if="form.rule_type === 'variable'" label="包含" value="contains" />
            <el-option v-if="form.rule_type === 'variable'" label="不包含" value="!contains" />
            <el-option v-if="form.rule_type === 'variable'" label="正则匹配" value="regex" />
            <el-option v-if="form.rule_type === 'variable'" label="正则不匹配" value="!regex" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="selectedVariableValueType === 'number' || form.rule_type === 'promql' || form.rule_type === 'job_idle_window'" label="阈值">
          <el-input-number v-model="form.threshold" controls-position="right" class="full-width" />
        </el-form-item>
        <el-form-item v-else label="匹配值">
          <el-select
            v-if="variableValueOptions.length"
            v-model="form.value_string"
            class="full-width"
            filterable
            allow-create
            default-first-option
            :loading="metadataLoading"
          >
            <el-option v-for="item in variableValueOptions" :key="item.value" :label="valueOptionLabel(item)" :value="item.value" />
          </el-select>
          <el-input v-else v-model="form.value_string" />
        </el-form-item>
        <el-form-item label="持续时间"><el-input-number v-model="form.for_seconds" :min="0" :max="86400" controls-position="right" class="full-width" /></el-form-item>
        <el-form-item label="单位"><el-input v-model="form.unit" /></el-form-item>
        <el-form-item label="展示数量"><el-input-number v-model="form.limit" :min="1" :max="100" controls-position="right" class="full-width" /></el-form-item>
        <el-form-item label="优先级"><el-input-number v-model="form.priority" :min="1" :max="10000" controls-position="right" class="full-width" /></el-form-item>
      </div>
      <el-form-item v-if="form.scope_type === 'label'" label="标签选择">
        <el-input v-model="selectorText" type="textarea" :rows="4" placeholder='{"role":"gpu"}' />
      </el-form-item>
      <el-form-item v-if="form.rule_type === 'promql'" label="原始 PromQL">
        <el-input v-model="form.query" type="textarea" :rows="4" />
      </el-form-item>
      <el-form-item v-if="form.rule_type === 'variable'" label="分组配置">
        <el-input v-model="groupByText" type="textarea" :rows="3" placeholder='{"fields":["user","state"]}' />
      </el-form-item>
      <el-form-item v-if="form.rule_type === 'job_idle_window'" label="窗口配置">
        <el-input v-model="selectorText" type="textarea" :rows="4" placeholder="窗口、比例和最小采样数由当前规则配置决定" />
      </el-form-item>
      <el-form-item v-if="form.rule_type === 'variable' && selectedVariable" label="变量说明">
        <div class="variable-meta">
          <div class="variable-meta-line">{{ selectedVariable.name }}（{{ selectedVariable.key }}） · {{ selectedVariable.value_type }} · {{ selectedVariable.scope_type }}</div>
          <div v-if="variableValueOptions.length" class="value-option-list">
            <el-tag v-for="item in variableValueOptions" :key="item.value" size="small" effect="plain">
              {{ item.value }}<span v-if="item.count"> · {{ item.count }}</span>
            </el-tag>
          </div>
          <div v-if="derivedRules.length" class="derived-rule-list">
            <div v-for="(rule, index) in derivedRules" :key="`${rule.field}-${index}`" class="derived-rule">
              <span v-if="rule.result">{{ rule.result }}</span>
              <span v-else>规则 {{ index + 1 }}</span>
              <span class="muted">：{{ derivedRuleText(rule) }}</span>
            </div>
          </div>
        </div>
      </el-form-item>
      <el-form-item label="说明"><el-input v-model="form.description" /></el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="saving" @click="save">保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import type { ClusterItem, NodeItem } from '../../api/assets'
import type { DataSourceItem } from '../../api/datasources'
import type {
  PlatformVariableDerivedRule,
  PlatformVariableItem,
  PlatformVariableValueOption,
} from '../../api/platformVariables'
import type { AlertRuleItem, AlertRulePayload } from '../../api/alertRules'
import { alertSeverityOptions } from '../../modules/alertSeverity/display'

const visible = defineModel<boolean>('visible', { required: true })
const groupByText = defineModel<string>('groupByText', { required: true })
const selectorText = defineModel<string>('selectorText', { required: true })

defineProps<{
  clusters: ClusterItem[]
  dataSources: DataSourceItem[]
  derivedRuleText: (rule: PlatformVariableDerivedRule) => string
  derivedRules: PlatformVariableDerivedRule[]
  editing: AlertRuleItem | null
  form: AlertRulePayload
  metadataLoading: boolean
  nodeOptionLabel: (node: NodeItem) => string
  nodes: NodeItem[]
  nodesLoading: boolean
  ruleTypeOptions: Array<{ label: string; value: string }>
  save: () => void
  saving: boolean
  scopeOptions: Array<{ label: string; value: string }>
  searchNodes: (query: string) => void
  selectedVariable: PlatformVariableItem | undefined
  selectedVariableValueType: string
  valueOptionLabel: (item: PlatformVariableValueOption) => string
  variableValueOptions: PlatformVariableValueOption[]
  variables: PlatformVariableItem[]
}>()
</script>

<style scoped>
.rule-form {
  padding-top: 4px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 18px;
}

.full-width {
  width: 100%;
}

.variable-meta {
  display: grid;
  gap: 8px;
  width: 100%;
}

.variable-meta-line {
  color: var(--el-text-color-primary);
  font-size: 13px;
}

.value-option-list {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.derived-rule-list {
  display: grid;
  gap: 4px;
  color: var(--el-text-color-regular);
  font-size: 12px;
  line-height: 1.5;
}

.muted {
  color: var(--el-text-color-secondary);
}

:deep(.el-dialog__body) {
  max-height: min(68vh, 720px);
  overflow: auto;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
