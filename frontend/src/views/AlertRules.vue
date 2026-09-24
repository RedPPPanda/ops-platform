<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">告警规则</h1>
        <p class="page-subtitle">优先使用平台变量规则；保留原始 PromQL 作为底层数据源查询能力</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建规则</el-button>
      </el-space>
    </div>

    <AlertRuleImpactPanel :error="impactError" :impact="impact" :loading="impactLoading" />

    <AlertRuleList
      v-model:keyword="keyword"
      v-model:scope-type="scopeType"
      v-model:severity="severity"
      :bind-text="bindText"
      :condition-text="conditionText"
      :items="items"
      :loading="loading"
      :open-edit="openEdit"
      :remove="remove"
      :rule-config-status="ruleConfigStatus"
      :source-text="sourceText"
    />

    <AlertRuleEditorDialog
      v-model:visible="dialogVisible"
      v-model:group-by-text="groupByText"
      v-model:selector-text="selectorText"
      :clusters="clusters"
      :data-sources="dataSources"
      :derived-rule-text="derivedRuleText"
      :derived-rules="derivedRules"
      :editing="editing"
      :form="form"
      :metadata-loading="metadataLoading"
      :node-option-label="nodeOptionLabel"
      :nodes="nodes"
      :nodes-loading="nodesLoading"
      :rule-type-options="alertRuleTypeOptions"
      :save="save"
      :saving="saving"
      :scope-options="alertRuleScopeOptions"
      :search-nodes="searchNodes"
      :selected-variable="selectedVariable"
      :selected-variable-value-type="selectedVariableValueType"
      :value-option-label="valueOptionLabel"
      :variable-value-options="variableValueOptions"
      :variables="variables"
    />
  </div>
</template>

<script setup lang="ts">
import { onMounted } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import AlertRuleEditorDialog from '../components/alertRules/AlertRuleEditorDialog.vue'
import AlertRuleImpactPanel from '../components/alertRules/AlertRuleImpactPanel.vue'
import AlertRuleList from '../components/alertRules/AlertRuleList.vue'
import {
  alertRuleScopeOptions,
  alertRuleTypeOptions,
  bindText,
  conditionText,
  derivedRuleText,
  nodeOptionLabel,
  sourceText,
  valueOptionLabel,
} from '../modules/alertRules/display'
import { useAlertRuleData } from '../modules/alertRules/useAlertRuleData'
import { useAlertRuleEditor } from '../modules/alertRules/useAlertRuleEditor'

const {
  clusters,
  dataSources,
  impact,
  impactError,
  impactLoading,
  items,
  keyword,
  loadData,
  loading,
  nodes,
  nodesLoading,
  ruleConfigStatus,
  severity,
  scopeType,
  searchNodes,
  variables,
} = useAlertRuleData()

const {
  derivedRules,
  dialogVisible,
  editing,
  form,
  groupByText,
  metadataLoading,
  openCreate,
  openEdit,
  remove,
  save,
  saving,
  selectedVariable,
  selectedVariableValueType,
  selectorText,
  variableValueOptions,
} = useAlertRuleEditor({ clusters, dataSources, loadData, nodes, variables })

onMounted(loadData)
</script>
