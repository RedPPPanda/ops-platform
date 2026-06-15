<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">监控模板</h1>
        <p class="page-subtitle">按用途创建模板，再绑定到全局、集群、角色或节点</p>
      </div>
      <el-space v-if="activeTab !== 'node-health' && activeTab !== 'job-monitoring'">
        <el-select v-model="importClusterID" placeholder="选择集群" filterable class="header-cluster-select">
          <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
        </el-select>
        <el-button :loading="importing" @click="importUnifiedExporterTemplates">迁移新 Exporter 模板</el-button>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" @click="openTemplateCreate">新建模板</el-button>
        <el-button @click="openBindingCreate">新建绑定</el-button>
      </el-space>
    </div>

    <el-tabs v-model="activeTab">
      <el-tab-pane label="节点健康配置" name="node-health">
        <NodeHealthTemplates />
      </el-tab-pane>

      <el-tab-pane label="作业监控配置" name="job-monitoring">
        <JobMonitoringTemplates />
      </el-tab-pane>

      <el-tab-pane label="模板" name="templates">
        <MetricTemplateList
          v-model:keyword="keyword"
          v-model:template-type="templateType"
          :load-data="loadData"
          :loading="loading"
          :open-diagnose="openDiagnose"
          :open-template-edit="openTemplateEdit"
          :remove-template="removeTemplate"
          :template-config-status="templateConfigStatus"
          :template-type-options="templateTypeOptions"
          :templates="templates"
        />
      </el-tab-pane>

      <el-tab-pane label="绑定" name="bindings">
        <MetricTemplateBindingList
          :binding-config-status="bindingConfigStatus"
          :bindings="bindings"
          :loading="loading"
          :open-binding-edit="openBindingEdit"
          :remove-binding="removeBinding"
        />
      </el-tab-pane>
    </el-tabs>

    <MetricTemplateEditorDialog
      v-model:visible="templateDialogVisible"
      v-model:template-blocks="templateBlocks"
      v-model:template-config-text="templateConfigText"
      v-model:template-config-title="templateConfigTitle"
      v-model:template-editor-mode="templateEditorMode"
      :add-template-block="addTemplateBlock"
      :apply-block-variable="applyBlockVariable"
      :block-variable-options="blockVariableOptions"
      :editing-template="editingTemplate"
      :form="templateForm"
      :handle-block-display-type-change="handleBlockDisplayTypeChange"
      :handle-template-type-change="handleTemplateTypeChange"
      :remove-template-block="removeTemplateBlock"
      :save-template="saveTemplate"
      :saving="saving"
      :sync-text-to-visual-config="syncTextToVisualConfig"
      :sync-visual-config-to-text="syncVisualConfigToText"
      :template-placeholder="templatePlaceholder"
      :template-type-options="templateTypeOptions"
      :uses-block-editor="usesBlockEditor"
    />

    <MetricTemplateBindingDialog
      v-model:visible="bindingDialogVisible"
      v-model:selector-text="selectorText"
      :clusters="clusters"
      :editing-binding="editingBinding"
      :form="bindingForm"
      :nodes="nodes"
      :nodes-loading="nodesLoading"
      :save-binding="saveBinding"
      :saving="saving"
      :search-nodes="searchNodes"
      :templates="templates"
    />

    <MetricTemplateDiagnoseDialog
      v-model:visible="diagnoseDialogVisible"
      v-model:diagnose-result="diagnoseResult"
      :clusters="clusters"
      :diagnose-nodes="diagnoseNodes"
      :diagnosing="diagnosing"
      :diagnosing-item="diagnosingItem"
      :diagnosing-template="diagnosingTemplate"
      :form="diagnoseForm"
      :handle-diagnose-cluster-change="handleDiagnoseClusterChange"
      :nodes-loading="nodesLoading"
      :run-diagnose="runDiagnose"
      :search-nodes="searchNodes"
    />

  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import NodeHealthTemplates from './NodeHealthTemplates.vue'
import JobMonitoringTemplates from './JobMonitoringTemplates.vue'
import MetricTemplateBindingDialog from '../components/metricTemplates/MetricTemplateBindingDialog.vue'
import MetricTemplateBindingList from '../components/metricTemplates/MetricTemplateBindingList.vue'
import MetricTemplateDiagnoseDialog from '../components/metricTemplates/MetricTemplateDiagnoseDialog.vue'
import MetricTemplateEditorDialog from '../components/metricTemplates/MetricTemplateEditorDialog.vue'
import MetricTemplateList from '../components/metricTemplates/MetricTemplateList.vue'
import { useMetricTemplateData } from '../modules/metricTemplates/useMetricTemplateData'
import { useMetricTemplateActions } from '../modules/metricTemplates/useMetricTemplateActions'
import { useMetricTemplateEditor } from '../modules/metricTemplates/useMetricTemplateEditor'
import { useMetricTemplateBindingEditor } from '../modules/metricTemplates/useMetricTemplateBindingEditor'
import { useMetricTemplateDiagnose } from '../modules/metricTemplates/useMetricTemplateDiagnose'
import {
  templateTypeOptions,
} from '../modules/metricTemplates/options'

const saving = ref(false)
const activeTab = ref('node-health')
const {
  bindingConfigStatus,
  bindings,
  clusters,
  importClusterID,
  keyword,
  loadData,
  loading,
  nodes,
  nodesLoading,
  platformVariables,
  searchNodes,
  templateConfigStatus,
  templates,
  templateType,
} = useMetricTemplateData()

const {
  addTemplateBlock,
  applyBlockVariable,
  blockVariableOptions,
  editingTemplate,
  handleBlockDisplayTypeChange,
  handleTemplateTypeChange,
  openTemplateCreate,
  openTemplateEdit,
  removeTemplateBlock,
  saveTemplate,
  syncTextToVisualConfig,
  syncVisualConfigToText,
  templateBlocks,
  templateConfigText,
  templateConfigTitle,
  templateDialogVisible,
  templateEditorMode,
  templateForm,
  templatePlaceholder,
  usesBlockEditor,
} = useMetricTemplateEditor({
  loadData,
  platformVariables,
  saving,
})

const {
  bindingDialogVisible,
  bindingForm,
  editingBinding,
  openBindingCreate,
  openBindingEdit,
  saveBinding,
  selectorText,
} = useMetricTemplateBindingEditor({
  loadData,
  saving,
  templates,
})

const {
  diagnoseDialogVisible,
  diagnoseForm,
  diagnoseNodes,
  diagnoseResult,
  diagnosing,
  diagnosingItem,
  diagnosingTemplate,
  handleDiagnoseClusterChange,
  openDiagnose,
  runDiagnose,
} = useMetricTemplateDiagnose({
  bindings,
  clusters,
  nodes,
})

const {
  importing,
  importUnifiedExporterTemplates,
  removeBinding,
  removeTemplate,
} = useMetricTemplateActions({
  clusters,
  importClusterID,
  loadData,
})

onMounted(loadData)
</script>

<style scoped>
.header-cluster-select {
  width: 180px;
}
</style>
