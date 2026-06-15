import { computed, reactive, ref, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import {
  createPlatformVariable,
  updatePlatformVariable,
  type PlatformVariableItem,
  type PlatformVariablePayload,
  type PlatformVariableSchema,
} from '../../api/platformVariables'
import {
  defaultForm,
  defaultLifecycle,
  lifecycleFromVariable,
} from './lifecycle'
import { buildLifecycleFormConfig } from './editorLifecycleConfig'
import {
  schemaFieldApplies as schemaFieldAppliesWithContext,
  schemaFieldFilled as schemaFieldFilledWithContext,
  schemaValidationLevel,
} from './editorSchema'
import {
  lifecycleLabelsWithDimension,
  nodeKeyFromLabel,
  subjectKeyFromLabel,
  subjectTypeFromLabel,
} from './editorMapping'
import { extractRulePreset, type ExtractPresetType } from './editorExtractPresets'
import { formTextSnapshot, parseJSONText } from './editorJsonText'
import { validatePlatformVariableForSave } from './editorValidation'
import {
  assignEditorFormState,
  createEditorFormState,
  editEditorFormState,
} from './editorSession'
import { usePlatformVariableMappingPreview } from './usePlatformVariableMappingPreview'
import type { VariableLifecycleForm } from './types'

interface UsePlatformVariableEditorOptions {
  loadItems: () => void | Promise<void>
  previewClusterID: Ref<number | undefined>
  previewLimit: Ref<number>
  variableSchema: Ref<PlatformVariableSchema | null>
}

export function usePlatformVariableEditor(options: UsePlatformVariableEditorOptions) {
  const saving = ref(false)
  const dialogVisible = ref(false)
  const editing = ref<PlatformVariableItem | null>(null)
  const configText = ref('{}')
  const dimensionsText = ref('{}')
  const lockFieldsText = ref('{}')
  const activeLifecycleTab = ref<'source' | 'extract' | 'call' | 'policy' | 'advanced'>('source')
  const advancedPanels = ref<string[]>([])
  const lifecycle = reactive<VariableLifecycleForm>(defaultLifecycle())
  const form = reactive<PlatformVariablePayload>(defaultForm())
  const {
    mappingError,
    mappingLabelRows,
    mappingMessage,
    mappingPreviewing,
    mappingSamples,
    resetMappingPreview,
    runMappingPreview,
  } = usePlatformVariableMappingPreview({
    form,
    lifecycle,
    previewClusterID: options.previewClusterID,
    previewLimit: options.previewLimit,
    syncLifecycleToForm,
  })

  const activeKindSchema = computed(() => {
    const kind = lifecycle.parameterKind
    return options.variableSchema.value?.parameter_kind_schemas?.find((item) => item.kind === kind) || null
  })
  const activeKindRequiredFields = computed(() => {
    const schema = activeKindSchema.value
    if (!schema) return []
    return schema.fields.filter((field) => field.required && schemaFieldAppliesWithContext(schemaContext(), field))
  })
  const activeKindBlockingFields = computed(() => activeKindRequiredFields.value.filter((field) => schemaValidationLevel(field) === 'blocking'))
  function openCreate() {
    editing.value = null
    resetMappingPreview()
    assignEditorFormState(form, lifecycle, createEditorFormState())
    syncLifecycleToForm()
    syncTextFromForm()
    activeLifecycleTab.value = 'source'
    advancedPanels.value = []
    dialogVisible.value = true
  }

  function openEdit(item: PlatformVariableItem) {
    editing.value = item
    resetMappingPreview()
    assignEditorFormState(form, lifecycle, editEditorFormState(item))
    syncLifecycleToForm()
    syncTextFromForm()
    activeLifecycleTab.value = 'source'
    advancedPanels.value = []
    dialogVisible.value = true
  }

  function syncLifecycleToForm() {
    const next = buildLifecycleFormConfig({
      currentConfig: currentConfigObject(),
      form,
      lifecycle,
    })
    form.source_type = next.sourceType
    form.scope_type = next.scopeType
    form.category = next.category
    form.config = next.config
    configText.value = JSON.stringify(form.config || {}, null, 2)
  }

  function syncLifecycleFromAdvanced() {
    try {
      form.config = parseJSONText(configText.value, '高级配置')
      Object.assign(lifecycle, lifecycleFromVariable(form))
      syncLifecycleToForm()
    } catch (error) {
      ElMessage.error(error instanceof Error ? error.message : '高级配置格式错误')
    }
  }

  function applySourceDefaults() {
    const source = lifecycle.sourceType
    Object.assign(lifecycle, defaultLifecycle(), {
      sourceType: source,
      parameterKind: source === 'promql' ? 'metric_query' : '',
      runtimeType: source === 'promql' ? 'promql' : '',
      parameterRole: source === 'promql' ? 'source' : '',
      subjectType: '',
      availabilityScope: '',
      availabilityContexts: [],
      field: '',
    })
    syncLifecycleToForm()
  }

  function applyClusterExtractRule() {
    applyExtractPreset('cluster')
  }

  function applyNodeExtractRule() {
    applyExtractPreset('node')
  }

  function applyJobExtractRule() {
    applyExtractPreset('job')
  }

  function applyExtractPreset(type: ExtractPresetType) {
    const config = currentConfigObject()
    const preset = extractRulePreset(type)
    form.scope_type = preset.scopeType
    form.config = {
      ...config,
      extract_rule: preset.rule,
    }
    Object.assign(lifecycle, lifecycleFromVariable(form))
    syncTextFromForm()
  }

  function currentConfigObject() {
    try {
      const parsed = JSON.parse(configText.value || '{}')
      return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : {}
    } catch {
      return form.config || {}
    }
  }

  function schemaContext() {
    return {
      currentConfig: currentConfigObject(),
      form,
      lifecycle,
    }
  }

  function schemaFieldFilled(path: string) {
    return schemaFieldFilledWithContext(schemaContext(), path)
  }

  function syncTextFromForm() {
    const snapshot = formTextSnapshot(form)
    configText.value = snapshot.configText
    dimensionsText.value = snapshot.dimensionsText
    lockFieldsText.value = snapshot.lockFieldsText
  }

  function syncFormFromText() {
    if (activeLifecycleTab.value !== 'advanced') {
      syncLifecycleToForm()
    }
    form.config = parseJSONText(configText.value, '配置 JSON')
    form.dimensions = parseJSONText(dimensionsText.value, '维度 JSON')
    form.lock_fields = parseJSONText(lockFieldsText.value, '锁定字段')
    form.editable = true
  }

  async function save() {
      saving.value = true
    try {
      syncFormFromText()
      validatePlatformVariableForSave({
        blockingFields: activeKindBlockingFields.value,
        form,
        lifecycle,
        schema: activeKindSchema.value,
        schemaFieldFilled,
      })
      if (editing.value) {
        await updatePlatformVariable(editing.value.id, form)
      } else {
        await createPlatformVariable(form)
      }
      ElMessage.success('平台变量已保存')
      dialogVisible.value = false
      options.loadItems()
    } catch (error) {
      ElMessage.error(error instanceof Error ? error.message : '保存平台变量失败')
    } finally {
      saving.value = false
    }
  }

  function setLifecycleSubjectKey(label: string) {
    lifecycle.subjectKey = subjectKeyFromLabel(label)
    if (!lifecycle.subjectType) lifecycle.subjectType = subjectTypeFromLabel(label, lifecycle, form)
    syncLifecycleToForm()
  }

  function setLifecycleValuePath(path: string) {
    lifecycle.valuePath = path
    syncLifecycleToForm()
  }

  function setLifecycleNodeKey(label: string) {
    lifecycle.nodeKey = nodeKeyFromLabel(label)
    syncLifecycleToForm()
  }

  function addLifecycleDimension(label: string) {
    lifecycle.labelsText = lifecycleLabelsWithDimension(lifecycle.labelsText, label)
    syncLifecycleToForm()
  }

  return {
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
  }
}
