import { computed, reactive, ref, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import type { PlatformVariableItem } from '../../api/platformVariables'
import {
  createMetricTemplate,
  updateMetricTemplate,
  type MetricTemplateItem,
  type MetricTemplatePayload,
} from '../../api/metricTemplates'
import {
  applyTableDefaults,
  blockConfigFromDraft,
  blockDraftFromConfig,
  newTemplateBlock,
  numberOrUndefined,
  variableDisplayOrder,
} from './editor'
import {
  defaultTemplateConfig,
  templateTypeLabel,
} from './options'
import type { TemplateBlockDraft } from './types'

interface UseMetricTemplateEditorOptions {
  loadData: () => void | Promise<void>
  platformVariables: Ref<PlatformVariableItem[]>
  saving: Ref<boolean>
}

export function useMetricTemplateEditor(options: UseMetricTemplateEditorOptions) {
  const templateDialogVisible = ref(false)
  const editingTemplate = ref<MetricTemplateItem | null>(null)
  const templateConfigText = ref('{}')
  const templateEditorMode = ref<'visual' | 'json'>('visual')
  const templateConfigTitle = ref('')
  const templateBlocks = ref<TemplateBlockDraft[]>([])
  const templateForm = reactive<MetricTemplatePayload>({
    name: '',
    type: 'cluster_panel',
    enabled: true,
    config: {},
    description: '',
  })

  const templatePlaceholder = computed(() => {
    return JSON.stringify(defaultTemplateConfig(templateForm.type), null, 2)
  })
  const usesBlockEditor = computed(() => templateForm.type !== 'node_health_table')
  const blockVariableOptions = computed(() =>
    options.platformVariables.value
      .filter((item) => typeof item.config?.query === 'string' && item.config.query.trim())
      .sort((left, right) => variableDisplayOrder(left) - variableDisplayOrder(right)),
  )

  function openTemplateCreate() {
    editingTemplate.value = null
    Object.assign(templateForm, { name: '', type: 'cluster_panel', enabled: true, config: {}, description: '' })
    const config = defaultTemplateConfig('cluster_panel')
    templateConfigText.value = JSON.stringify(config, null, 2)
    hydrateTemplateEditor(config)
    templateDialogVisible.value = true
  }

  function openTemplateEdit(item: MetricTemplateItem) {
    editingTemplate.value = item
    Object.assign(templateForm, {
      name: item.name,
      type: item.type,
      enabled: item.enabled,
      config: item.config || {},
      description: item.description,
    })
    templateConfigText.value = JSON.stringify(item.config || {}, null, 2)
    hydrateTemplateEditor(item.config || {})
    templateDialogVisible.value = true
  }

  function handleTemplateTypeChange(type: string) {
    if (!editingTemplate.value) {
      const config = defaultTemplateConfig(type)
      templateConfigText.value = JSON.stringify(config, null, 2)
      hydrateTemplateEditor(config)
    }
  }

  function hydrateTemplateEditor(config: Record<string, unknown>) {
    templateEditorMode.value = 'visual'
    templateConfigTitle.value = String(config.title || '')
    const blocks = Array.isArray(config.blocks) ? config.blocks : []
    templateBlocks.value = blocks.map((block) => blockDraftFromConfig(block, options.platformVariables.value))
  }

  function syncVisualConfigToText() {
    const config: Record<string, unknown> = {
      title: templateConfigTitle.value || templateTypeLabel(templateForm.type),
      blocks: templateBlocks.value.map(blockConfigFromDraft).filter((block) => block.key),
    }
    templateConfigText.value = JSON.stringify(config, null, 2)
  }

  function syncTextToVisualConfig() {
    if (!usesBlockEditor.value) return true
    try {
      const config = JSON.parse(templateConfigText.value || '{}')
      hydrateTemplateEditor(config)
      return true
    } catch (error) {
      ElMessage.error('模板配置必须是合法 JSON')
      return false
    }
  }

  function addTemplateBlock(type: 'line_chart' | 'table') {
    templateBlocks.value.push(newTemplateBlock(type, templateBlocks.value.length))
    syncVisualConfigToText()
  }

  function applyBlockVariable(row: TemplateBlockDraft) {
    const variable = options.platformVariables.value.find((item) => item.key === row.variable_key)
    if (!variable) {
      syncVisualConfigToText()
      return
    }
    row.key = String(variable.config?.block_key || variable.config?.field || variable.key)
    row.title = variable.name
    row.unit = variable.unit || ''
    row.query = String(variable.config?.query || '')
    row.node_query = String(variable.config?.node_query || '')
    const displayType = String(variable.config?.display_type || variable.config?.block_display_type || row.display_type || 'line_chart')
    row.display_type = displayType
    row.type = displayType
    row.ttl_seconds = numberOrUndefined(variable.config?.ttl_seconds)
    row.cache_ttl_seconds = numberOrUndefined(variable.config?.cache_ttl_seconds)
    row.stale_ttl_seconds = numberOrUndefined(variable.config?.stale_ttl_seconds)
    syncVisualConfigToText()
  }

  function removeTemplateBlock(index: number) {
    templateBlocks.value.splice(index, 1)
    syncVisualConfigToText()
  }

  function handleBlockDisplayTypeChange(row: TemplateBlockDraft) {
    row.type = row.display_type
    if (row.display_type === 'table' && row.queries_text === '{}') {
      applyTableDefaults(row)
    }
    syncVisualConfigToText()
  }

  async function saveTemplate() {
    if (usesBlockEditor.value && templateEditorMode.value === 'visual') {
      syncVisualConfigToText()
    } else if (usesBlockEditor.value) {
      syncTextToVisualConfig()
    }
    let config: Record<string, unknown>
    try {
      config = JSON.parse(templateConfigText.value || '{}')
    } catch (error) {
      ElMessage.error('模板配置必须是合法 JSON')
      return
    }
    options.saving.value = true
    try {
      const payload = { ...templateForm, config }
      if (editingTemplate.value) await updateMetricTemplate(editingTemplate.value.id, payload)
      else await createMetricTemplate(payload)
      ElMessage.success('模板已保存')
      templateDialogVisible.value = false
      await options.loadData()
    } catch (error) {
      ElMessage.error('保存模板失败')
    } finally {
      options.saving.value = false
    }
  }

  return {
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
  }
}
