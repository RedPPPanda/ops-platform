<template>
    <el-dialog v-model="visible" :title="editing ? '编辑参数' : '新增参数'" width="min(980px, 96vw)">
      <el-form label-width="112px">
        <div class="form-grid">
          <el-form-item label="Key">
            <el-input v-model="form.key" placeholder="job.health" />
          </el-form-item>
          <el-form-item label="名称">
            <el-input v-model="form.name" />
          </el-form-item>
          <el-form-item label="参数来源">
            <el-select v-model="lifecycle.sourceType" @change="applySourceDefaults">
              <el-option v-for="item in sourceTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="参数类型">
            <el-select v-model="lifecycle.parameterKind" filterable @change="syncLifecycleToForm">
              <el-option v-for="item in parameterKindOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="运行类型">
            <el-select v-model="lifecycle.runtimeType" filterable @change="syncLifecycleToForm">
              <el-option v-for="item in runtimeTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="参数角色">
            <el-select v-model="lifecycle.parameterRole" filterable @change="syncLifecycleToForm">
              <el-option v-for="item in parameterRoleOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="值类型">
            <el-select v-model="form.value_type">
              <el-option v-for="item in valueTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="范围">
            <el-input v-model="form.scope_type" placeholder="job/node/cluster/global" />
          </el-form-item>
          <el-form-item label="单位">
            <el-input v-model="form.unit" />
          </el-form-item>
          <el-form-item label="分类">
            <el-select v-model="form.category" filterable allow-create>
              <el-option v-for="item in categoryOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="启用">
            <el-switch v-model="form.enabled" />
          </el-form-item>
        </div>
        <PlatformVariableSchemaHint
          :active-kind-required-fields="activeKindRequiredFields"
          :active-kind-schema="activeKindSchema"
          :schema-field-filled="schemaFieldFilled"
          :schema-validation-level="schemaValidationLevel"
        />
        <el-tabs v-model="activeLifecycleTab" class="lifecycle-editor">
          <el-tab-pane label="来源" name="source">
            <PlatformVariableSourceTab
              :add-lifecycle-dimension="addLifecycleDimension"
              :lifecycle="lifecycle"
              :mapping-error="mappingError"
              :mapping-label-rows="mappingLabelRows"
              :mapping-message="mappingMessage"
              :mapping-previewing="mappingPreviewing"
              :mapping-samples="mappingSamples"
              :run-mapping-preview="runMappingPreview"
              :runtime-type-options="runtimeTypeOptions"
              :set-lifecycle-node-key="setLifecycleNodeKey"
              :set-lifecycle-subject-key="setLifecycleSubjectKey"
              :set-lifecycle-value-path="setLifecycleValuePath"
              :source-type-options="sourceTypeOptions"
              :sync-lifecycle-to-form="syncLifecycleToForm"
            />
          </el-tab-pane>
          <el-tab-pane label="提取" name="extract">
            <PlatformVariableExtractTab
              :lifecycle="lifecycle"
              :sync-lifecycle-to-form="syncLifecycleToForm"
            />
          </el-tab-pane>
        </el-tabs>
        <el-collapse v-model="advancedPanels" class="advanced-collapse">
          <el-collapse-item title="高级配置" name="advanced">
            <PlatformVariableAdvancedTabs
              v-model:active-lifecycle-tab="activeLifecycleTab"
              v-model:config-text="configText"
              v-model:dimensions-text="dimensionsText"
              v-model:lock-fields-text="lockFieldsText"
              :availability-context-options="availabilityContextOptions"
              :availability-scope-options="availabilityScopeOptions"
              :availability-visibility-options="availabilityVisibilityOptions"
              :data-sources="dataSources"
              :form="form"
              :formatter-options="formatterOptions"
              :lifecycle="lifecycle"
              :on-error-options="onErrorOptions"
              :sync-lifecycle-from-advanced="syncLifecycleFromAdvanced"
              :sync-lifecycle-to-form="syncLifecycleToForm"
              :templates="templates"
            />
          </el-collapse-item>
        </el-collapse>
        <el-form-item v-if="lifecycle.sourceType === 'promql'" label="提取辅助">
          <div class="rule-helper">
            <div class="rule-helper-text">
              原始 PromQL 返回 metric labels、value、timestamp。extract_rule 用模板把这些样本转换成平台变量样本，例如 <code v-pre>{{ labels.instance|hostname }}</code>、<code v-pre>{{ value }}</code>。
            </div>
            <div class="rule-helper-actions">
              <el-button size="small" @click="applyClusterExtractRule">集群变量规则</el-button>
              <el-button size="small" @click="applyNodeExtractRule">节点变量规则</el-button>
              <el-button size="small" @click="applyJobExtractRule">作业变量规则</el-button>
            </div>
          </div>
        </el-form-item>
        <el-form-item label="说明">
          <el-input v-model="form.description" type="textarea" :rows="2" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="visible = false">取消</el-button>
        <el-button :loading="previewing" @click="previewDraft">预览</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
</template>

<script setup lang="ts">
import type { DataSourceItem } from '../../api/datasources'
import type { MetricTemplateItem } from '../../api/metricTemplates'
import PlatformVariableAdvancedTabs from './PlatformVariableAdvancedTabs.vue'
import PlatformVariableExtractTab from './PlatformVariableExtractTab.vue'
import PlatformVariableSchemaHint from './PlatformVariableSchemaHint.vue'
import PlatformVariableSourceTab from './PlatformVariableSourceTab.vue'
import type {
  PlatformVariableFieldSchema,
  PlatformVariableKindSchema,
  PlatformVariablePayload,
  PlatformVariablePreviewSample,
  PlatformVariableSchemaOption,
} from '../../api/platformVariables'
import type { VariableLifecycleForm } from '../../modules/platformVariables/types'

interface MappingLabelRow {
  label: string
  value: string
}

const visible = defineModel<boolean>('visible', { required: true })
const activeLifecycleTab = defineModel<'source' | 'extract' | 'call' | 'policy' | 'advanced'>('activeLifecycleTab', { required: true })
const advancedPanels = defineModel<string[]>('advancedPanels', { required: true })
const configText = defineModel<string>('configText', { required: true })
const dimensionsText = defineModel<string>('dimensionsText', { required: true })
const lockFieldsText = defineModel<string>('lockFieldsText', { required: true })

defineProps<{
  activeKindRequiredFields: PlatformVariableFieldSchema[]
  activeKindSchema: PlatformVariableKindSchema | null
  addLifecycleDimension: (label: string) => void
  applyClusterExtractRule: () => void
  applyJobExtractRule: () => void
  applyNodeExtractRule: () => void
  applySourceDefaults: () => void
  availabilityContextOptions: PlatformVariableSchemaOption[]
  availabilityScopeOptions: PlatformVariableSchemaOption[]
  availabilityVisibilityOptions: PlatformVariableSchemaOption[]
  categoryOptions: PlatformVariableSchemaOption[]
  dataSources: DataSourceItem[]
  editing: boolean
  form: PlatformVariablePayload
  formatterOptions: PlatformVariableSchemaOption[]
  lifecycle: VariableLifecycleForm
  mappingError: boolean
  mappingLabelRows: MappingLabelRow[]
  mappingMessage: string
  mappingPreviewing: boolean
  mappingSamples: PlatformVariablePreviewSample[]
  onErrorOptions: PlatformVariableSchemaOption[]
  parameterKindOptions: PlatformVariableSchemaOption[]
  parameterRoleOptions: PlatformVariableSchemaOption[]
  previewDraft: () => void
  previewing: boolean
  runMappingPreview: () => void
  runtimeTypeOptions: PlatformVariableSchemaOption[]
  save: () => void
  saving: boolean
  schemaFieldFilled: (path: string) => boolean
  schemaValidationLevel: (field: { required?: boolean; validation_level?: string }) => string
  setLifecycleNodeKey: (label: string) => void
  setLifecycleSubjectKey: (label: string) => void
  setLifecycleValuePath: (path: string) => void
  sourceTypeOptions: PlatformVariableSchemaOption[]
  syncLifecycleFromAdvanced: () => void
  syncLifecycleToForm: () => void
  templates: MetricTemplateItem[]
  valueTypeOptions: PlatformVariableSchemaOption[]
}>()
</script>

<style scoped>
.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.rule-helper {
  width: 100%;
  padding: 10px 12px;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  background: #fafafa;
}

.rule-helper-text {
  color: #606266;
  font-size: 13px;
  line-height: 1.6;
}

.rule-helper-text code {
  padding: 1px 5px;
  border-radius: 4px;
  background: #eef2f7;
  color: #303133;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace;
}

.rule-helper-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 8px;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
