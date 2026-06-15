import { computed, ref, type Ref } from 'vue'
import {
  previewPlatformVariableDraft,
  type PlatformVariablePayload,
  type PlatformVariablePreviewSample,
} from '../../api/platformVariables'
import {
  apiErrorMessage,
  emptyPreviewMessage,
  stringifyConfigValue,
} from './display'
import type { VariableLifecycleForm } from './types'

interface UsePlatformVariableMappingPreviewOptions {
  form: PlatformVariablePayload
  lifecycle: VariableLifecycleForm
  previewClusterID: Ref<number | undefined>
  previewLimit: Ref<number>
  syncLifecycleToForm: () => void
}

export function usePlatformVariableMappingPreview(options: UsePlatformVariableMappingPreviewOptions) {
  const mappingPreviewing = ref(false)
  const mappingSamples = ref<PlatformVariablePreviewSample[]>([])
  const mappingMessage = ref('')
  const mappingError = ref(false)
  const mappingLabelRows = computed(() => {
    const sample = mappingSamples.value[0]
    const labels = sample?.labels && typeof sample.labels === 'object' ? sample.labels : {}
    return Object.entries(labels)
      .sort(([left], [right]) => left.localeCompare(right))
      .map(([label, value]) => ({ label, value: stringifyConfigValue(value) }))
  })

  function resetMappingPreview() {
    mappingSamples.value = []
    mappingMessage.value = ''
    mappingError.value = false
  }

  async function runMappingPreview() {
    if (options.lifecycle.sourceType !== 'promql') return
    mappingPreviewing.value = true
    try {
      options.syncLifecycleToForm()
      const response = await previewPlatformVariableDraft({
        variable: options.form,
        cluster_id: options.previewClusterID.value,
        limit: Math.min(options.previewLimit.value || 20, 20),
      })
      mappingSamples.value = response.samples
      mappingMessage.value = response.message || emptyPreviewMessage(response.samples.length)
      mappingError.value = false
    } catch (error) {
      mappingSamples.value = []
      mappingMessage.value = apiErrorMessage(error, '预览样本失败')
      mappingError.value = true
    } finally {
      mappingPreviewing.value = false
    }
  }

  return {
    mappingError,
    mappingLabelRows,
    mappingMessage,
    mappingPreviewing,
    mappingSamples,
    resetMappingPreview,
    runMappingPreview,
  }
}
