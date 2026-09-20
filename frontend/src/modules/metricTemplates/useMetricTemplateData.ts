import { ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { getClusters, getNodes, type ConfigStatus } from '../../api/assets'
import { getPlatformVariables } from '../../api/platformVariables'
import {
  getMetricTemplateBindings,
  getMetricTemplates,
  type MetricTemplateBindingItem,
  type MetricTemplateItem,
} from '../../api/metricTemplates'
import { useDebouncedCallback } from '../../composables/useDebouncedCallback'

export function useMetricTemplateData() {
  const loading = ref(false)
  const keyword = ref('')
  const templateType = ref('')
  const importClusterID = ref<number>()
  const templates = ref<MetricTemplateItem[]>([])
  const templateConfigStatus = ref<ConfigStatus | null>(null)
  const bindings = ref<MetricTemplateBindingItem[]>([])
  const bindingConfigStatus = ref<ConfigStatus | null>(null)
  const clusters = ref<Awaited<ReturnType<typeof getClusters>>['items']>([])
  const nodes = ref<Awaited<ReturnType<typeof getNodes>>['items']>([])
  const platformVariables = ref<Awaited<ReturnType<typeof getPlatformVariables>>['items']>([])
  const nodesLoading = ref(false)

  async function loadData() {
    loading.value = true
    try {
      const [templateRes, bindingRes, clusterRes, nodeRes, variableRes] = await Promise.all([
        getMetricTemplates({ page: 1, page_size: 100, keyword: keyword.value, type: templateType.value }),
        getMetricTemplateBindings({ page: 1, page_size: 100, type: templateType.value }),
        getClusters({ page: 1, page_size: 100 }),
        getNodes({ page: 1, page_size: 100, sort_by: 'hostname', sort_order: 'asc' }),
        getPlatformVariables({ page: 1, page_size: 1000, enabled: true }),
      ])
      templates.value = templateRes.items.filter((item) => item.type !== 'node_health_table')
      templateConfigStatus.value = templateRes.config_status || null
      bindings.value = bindingRes.items.filter((item) => item.template?.type !== 'node_health_table')
      bindingConfigStatus.value = bindingRes.config_status || null
      clusters.value = clusterRes.items
      nodes.value = nodeRes.items
      platformVariables.value = variableRes.items
      if (!importClusterID.value && clusters.value.length > 0) {
        importClusterID.value = clusters.value[0].id
      }
    } catch (error) {
      ElMessage.error('加载监控模板失败')
    } finally {
      loading.value = false
    }
  }

  async function searchNodesNow(keyword: string) {
    nodesLoading.value = true
    try {
      const res = await getNodes({ page: 1, page_size: 100, keyword, sort_by: 'hostname', sort_order: 'asc' })
      nodes.value = res.items
    } catch (error) {
      ElMessage.error('搜索节点失败')
    } finally {
      nodesLoading.value = false
    }
  }

  const searchNodes = useDebouncedCallback((nextKeyword: string) => {
    void searchNodesNow(nextKeyword)
  })

  const reloadForKeyword = useDebouncedCallback(() => {
    void loadData()
  })

  watch(keyword, reloadForKeyword)
  watch(templateType, () => {
    void loadData()
  })

  return {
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
  }
}
