import { ref, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import type { ClusterItem } from '../../api/assets'
import {
  getPlatformVariableReferences,
  previewPlatformVariable,
  previewPlatformVariableDraft,
  type PlatformVariableItem,
  type PlatformVariableLineageItem,
  type PlatformVariablePayload,
  type PlatformVariablePreviewSample,
  type PlatformVariableReferenceItem,
} from '../../api/platformVariables'
import {
  apiErrorMessage,
  emptyPreviewMessage,
  isHTTPStatus,
} from './display'

interface UsePlatformVariablePreviewOptions {
  clusters: Ref<ClusterItem[]>
  form: PlatformVariablePayload
  previewClusterID: Ref<number | undefined>
  previewLimit: Ref<number>
  syncFormFromText: () => void
}

export function usePlatformVariablePreview(options: UsePlatformVariablePreviewOptions) {
  const previewing = ref(false)
  const previewVisible = ref(false)
  const previewTarget = ref<PlatformVariableItem | null>(null)
  const previewLimit = options.previewLimit
  const previewSamples = ref<PlatformVariablePreviewSample[]>([])
  const previewLineage = ref<PlatformVariableLineageItem[]>([])
  const previewReferences = ref<PlatformVariableReferenceItem[]>([])
  const previewMessage = ref('')
  const previewError = ref(false)
  const previewDetailTab = ref('config')
  const referencesLoading = ref(false)

  function openPreview(item: PlatformVariableItem) {
    previewTarget.value = item
    previewVisible.value = true
    previewDetailTab.value = 'config'
    previewSamples.value = []
    previewLineage.value = []
    previewReferences.value = []
    previewMessage.value = ''
    previewError.value = false
    if (!options.previewClusterID.value && options.clusters.value.length > 0) {
      options.previewClusterID.value = options.clusters.value[0].id
    }
    loadPreviewReferences(item)
    runPreview()
  }

  async function previewDraft() {
    previewing.value = true
    try {
      options.syncFormFromText()
      previewDetailTab.value = 'config'
      const response = await previewPlatformVariableDraft({
        variable: options.form,
        cluster_id: options.previewClusterID.value,
        limit: previewLimit.value,
      })
      previewTarget.value = response.variable
      previewSamples.value = response.samples
      previewLineage.value = response.lineage || []
      previewReferences.value = []
      previewMessage.value = response.message || emptyPreviewMessage(response.samples.length)
      previewError.value = false
      previewVisible.value = true
    } catch (error) {
      previewMessage.value = apiErrorMessage(error, '预览变量失败')
      previewError.value = true
      previewVisible.value = true
      ElMessage.error(previewMessage.value)
    } finally {
      previewing.value = false
    }
  }

  async function runPreview() {
    if (!previewTarget.value) return
    previewing.value = true
    try {
      const response = await previewPlatformVariable(previewTarget.value.id, {
        cluster_id: options.previewClusterID.value,
        limit: previewLimit.value,
      })
      previewSamples.value = response.samples
      previewLineage.value = response.lineage || []
      previewMessage.value = response.message || emptyPreviewMessage(response.samples.length)
      previewError.value = false
    } catch (error) {
      previewSamples.value = []
      previewLineage.value = []
      previewMessage.value = apiErrorMessage(error, '预览变量失败')
      previewError.value = true
      ElMessage.error(previewMessage.value)
    } finally {
      previewing.value = false
    }
  }

  async function loadPreviewReferences(item: PlatformVariableItem) {
    referencesLoading.value = true
    try {
      previewReferences.value = await loadVariableReferences(item)
    } catch (error) {
      previewReferences.value = []
      if (!isHTTPStatus(error, 404)) {
        ElMessage.error(apiErrorMessage(error, '加载变量引用失败'))
      }
    } finally {
      referencesLoading.value = false
    }
  }

  async function loadVariableReferences(item: PlatformVariableItem) {
    const response = await getPlatformVariableReferences(item.id)
    return response.items || []
  }

  return {
    loadVariableReferences,
    openPreview,
    previewDetailTab,
    previewDraft,
    previewError,
    previewing,
    previewLimit,
    previewLineage,
    previewMessage,
    previewReferences,
    previewSamples,
    previewTarget,
    previewVisible,
    referencesLoading,
    runPreview,
  }
}
