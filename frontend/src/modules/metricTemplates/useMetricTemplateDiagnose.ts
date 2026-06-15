import { computed, reactive, ref, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import {
  diagnoseMetricTemplate,
  type DiagnoseMetricTemplateResponse,
  type MetricTemplateBindingItem,
  type MetricTemplateItem,
} from '../../api/metricTemplates'
import type { ClusterItem, NodeItem } from '../../api/assets'
import type { TemplateConfigItem } from './types'

interface UseMetricTemplateDiagnoseOptions {
  bindings: Ref<MetricTemplateBindingItem[]>
  clusters: Ref<ClusterItem[]>
  nodes: Ref<NodeItem[]>
}

export function useMetricTemplateDiagnose(options: UseMetricTemplateDiagnoseOptions) {
  const diagnoseDialogVisible = ref(false)
  const diagnosing = ref(false)
  const diagnosingTemplate = ref<MetricTemplateItem | null>(null)
  const diagnosingItem = ref<TemplateConfigItem | null>(null)
  const diagnoseResult = ref<DiagnoseMetricTemplateResponse | null>(null)
  const diagnoseForm = reactive({
    scope: 'cluster' as 'cluster' | 'node',
    cluster_id: undefined as number | undefined,
    node_id: undefined as number | undefined,
  })

  const diagnoseNodes = computed(() => {
    if (!diagnoseForm.cluster_id) return options.nodes.value
    return options.nodes.value.filter((node) => node.cluster_id === diagnoseForm.cluster_id)
  })

  function openDiagnose(template: MetricTemplateItem, item: TemplateConfigItem) {
    diagnosingTemplate.value = template
    diagnosingItem.value = item
    diagnoseResult.value = null
    diagnoseForm.scope = item.node_query ? 'node' : 'cluster'
    diagnoseForm.cluster_id = selectedDiagnoseClusterID(template)
    diagnoseForm.node_id = diagnoseForm.scope === 'node' ? firstDiagnoseNodeID(diagnoseForm.cluster_id) : undefined
    diagnoseDialogVisible.value = true
  }

  async function runDiagnose() {
    if (!diagnosingTemplate.value || !diagnosingItem.value) return
    if (!diagnoseForm.cluster_id) {
      ElMessage.warning('请选择集群')
      return
    }
    if (diagnoseForm.scope === 'node' && !diagnoseForm.node_id) {
      ElMessage.warning('请选择节点')
      return
    }

    diagnosing.value = true
    try {
      diagnoseResult.value = await diagnoseMetricTemplate({
        template_id: diagnosingTemplate.value.id,
        panel_key: diagnosingItem.value.key,
        cluster_id: diagnoseForm.cluster_id,
        node_id: diagnoseForm.scope === 'node' ? diagnoseForm.node_id : undefined,
        scope: diagnoseForm.scope,
      })
    } catch (error) {
      ElMessage.error('查询诊断失败')
    } finally {
      diagnosing.value = false
    }
  }

  function handleDiagnoseClusterChange() {
    diagnoseResult.value = null
    if (diagnoseForm.scope === 'node') {
      diagnoseForm.node_id = firstDiagnoseNodeID(diagnoseForm.cluster_id)
    }
  }

  function selectedDiagnoseClusterID(template: MetricTemplateItem) {
    const binding = options.bindings.value.find((item) => item.template_id === template.id && item.cluster_id)
    return binding?.cluster_id || options.clusters.value[0]?.id
  }

  function firstDiagnoseNodeID(clusterID?: number) {
    const node = options.nodes.value.find((item) => !clusterID || item.cluster_id === clusterID)
    return node?.id
  }

  return {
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
  }
}
