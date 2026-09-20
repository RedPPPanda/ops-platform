<template>
  <section class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">兼容参数（高级）</h1>
        <p class="page-subtitle">维护旧运行链路使用的平台变量；日常指标配置请返回“指标与字段”。</p>
      </div>
      <div class="header-actions">
        <el-button @click="$router.push('/monitor-definitions')">返回指标与字段</el-button>
        <el-button type="primary" @click="openCreate">新增兼容参数</el-button>
      </div>
    </div>

    <el-alert
      title="高级兼容入口"
      description="这里的参数仍被旧模板、告警和调度任务引用。修改前应先查看引用关系；新接入的 Prometheus 指标应在“指标与字段”中配置。"
      type="warning"
      :closable="false"
      show-icon
      class="compatibility-alert"
    />

    <PlatformVariableList
      v-model:category="category"
      v-model:keyword="keyword"
      v-model:managed-by="managedBy"
      v-model:parameter-view="parameterView"
      v-model:value-type="valueType"
      v-model:variable-kind="variableKind"
      :category-options="categoryOptions"
      :items="items"
      :loading="loading"
      :parameter-view-options="parameterViewOptions"
      @edit="openEdit"
      @preview="openPreview"
      @refresh="loadItems"
      @remove="remove"
    />

    <PlatformVariableEditorDialog
      v-model:active-lifecycle-tab="activeLifecycleTab"
      v-model:advanced-panels="advancedPanels"
      v-model:config-text="configText"
      v-model:dimensions-text="dimensionsText"
      v-model:lock-fields-text="lockFieldsText"
      v-model:visible="dialogVisible"
      :active-kind-required-fields="activeKindRequiredFields"
      :active-kind-schema="activeKindSchema"
      :add-lifecycle-dimension="addLifecycleDimension"
      :apply-cluster-extract-rule="applyClusterExtractRule"
      :apply-job-extract-rule="applyJobExtractRule"
      :apply-node-extract-rule="applyNodeExtractRule"
      :apply-source-defaults="applySourceDefaults"
      :availability-context-options="availabilityContextOptions"
      :availability-scope-options="availabilityScopeOptions"
      :availability-visibility-options="availabilityVisibilityOptions"
      :category-options="categoryOptions"
      :data-sources="dataSources"
      :editing="Boolean(editing)"
      :form="form"
      :formatter-options="formatterOptions"
      :lifecycle="lifecycle"
      :mapping-error="mappingError"
      :mapping-label-rows="mappingLabelRows"
      :mapping-message="mappingMessage"
      :mapping-previewing="mappingPreviewing"
      :mapping-samples="mappingSamples"
      :on-error-options="onErrorOptions"
      :parameter-kind-options="parameterKindOptions"
      :parameter-role-options="parameterRoleOptions"
      :preview-draft="previewDraft"
      :previewing="previewing"
      :run-mapping-preview="runMappingPreview"
      :runtime-type-options="runtimeTypeOptions"
      :save="save"
      :saving="saving"
      :schema-field-filled="schemaFieldFilled"
      :schema-validation-level="schemaValidationLevel"
      :set-lifecycle-node-key="setLifecycleNodeKey"
      :set-lifecycle-subject-key="setLifecycleSubjectKey"
      :set-lifecycle-value-path="setLifecycleValuePath"
      :source-type-options="sourceTypeOptions"
      :sync-lifecycle-from-advanced="syncLifecycleFromAdvanced"
      :sync-lifecycle-to-form="syncLifecycleToForm"
      :templates="templates"
      :value-type-options="valueTypeOptions"
    />

    <PlatformVariablePreviewDialog
      v-model:preview-cluster-id="previewClusterID"
      v-model:preview-detail-tab="previewDetailTab"
      v-model:preview-limit="previewLimit"
      v-model:visible="previewVisible"
      :clusters="clusters"
      :preview-error="previewError"
      :preview-lineage="previewLineage"
      :preview-message="previewMessage"
      :preview-references="previewReferences"
      :preview-samples="previewSamples"
      :preview-target="previewTarget"
      :previewing="previewing"
      :references-loading="referencesLoading"
      @refresh="runPreview"
    />
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import PlatformVariableEditorDialog from '../components/platformVariables/PlatformVariableEditorDialog.vue'
import PlatformVariableList from '../components/platformVariables/PlatformVariableList.vue'
import PlatformVariablePreviewDialog from '../components/platformVariables/PlatformVariablePreviewDialog.vue'
import {
  deletePlatformVariable,
  type PlatformVariableItem,
} from '../api/platformVariables'
import {
  apiErrorMessage,
} from '../modules/platformVariables/display'
import {
  parameterViewOptions,
} from '../modules/platformVariables/options'
import { usePlatformVariableEditor } from '../modules/platformVariables/usePlatformVariableEditor'
import { usePlatformVariableList } from '../modules/platformVariables/usePlatformVariableList'
import { usePlatformVariableOptions } from '../modules/platformVariables/usePlatformVariableOptions'
import { usePlatformVariablePreview } from '../modules/platformVariables/usePlatformVariablePreview'

const {
  category,
  items,
  keyword,
  loadItems,
  loading,
  managedBy,
  parameterView,
  valueType,
  variableKind,
} = usePlatformVariableList()

const {
  availabilityContextOptions,
  availabilityScopeOptions,
  availabilityVisibilityOptions,
  categoryOptions,
  clusters,
  dataSources,
  formatterOptions,
  loadOptions,
  onErrorOptions,
  parameterKindOptions,
  parameterRoleOptions,
  previewClusterID,
  runtimeTypeOptions,
  sourceTypeOptions,
  templates,
  valueTypeOptions,
  variableSchema,
} = usePlatformVariableOptions()
const previewLimit = ref(20)

const {
  activeKindRequiredFields,
  activeKindSchema,
  activeLifecycleTab,
  addLifecycleDimension,
  advancedPanels,
  applyClusterExtractRule,
  applyJobExtractRule,
  applyNodeExtractRule,
  applySourceDefaults,
  configText,
  dialogVisible,
  dimensionsText,
  editing,
  form,
  lifecycle,
  lockFieldsText,
  mappingError,
  mappingLabelRows,
  mappingMessage,
  mappingPreviewing,
  mappingSamples,
  openCreate,
  openEdit,
  runMappingPreview,
  save,
  saving,
  schemaFieldFilled,
  schemaValidationLevel,
  setLifecycleNodeKey,
  setLifecycleSubjectKey,
  setLifecycleValuePath,
  syncFormFromText,
  syncLifecycleFromAdvanced,
  syncLifecycleToForm,
} = usePlatformVariableEditor({
  loadItems,
  previewClusterID,
  previewLimit,
  variableSchema,
})
const {
  loadVariableReferences,
  openPreview,
  previewDetailTab,
  previewDraft,
  previewError,
  previewing,
  previewLineage,
  previewMessage,
  previewReferences,
  previewSamples,
  previewTarget,
  previewVisible,
  referencesLoading,
  runPreview,
} = usePlatformVariablePreview({
  clusters,
  form,
  previewClusterID,
  previewLimit,
  syncFormFromText,
})

onMounted(() => {
  loadOptions()
  loadItems()
})

async function remove(item: PlatformVariableItem) {
  try {
    const references = await loadVariableReferences(item)
    const impactText = references.length
      ? `当前变量被 ${references.length} 处配置引用，删除后这些配置需要重新选择变量。确认删除 ${item.name}？`
      : `确认删除变量 ${item.name}？`
    await ElMessageBox.confirm(impactText, '删除平台变量', { type: 'warning' })
    await deletePlatformVariable(item.id)
    ElMessage.success('平台变量已删除')
    loadItems()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error(apiErrorMessage(error, '删除平台变量失败'))
  }
}

</script>

<style scoped>
.header-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-left: auto;
}

.compatibility-alert {
  margin-bottom: 16px;
}
</style>
