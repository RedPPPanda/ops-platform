import { ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { getClusters, getNodes, type ClusterItem, type ConfigStatus, type NodeItem } from '../../api/assets'
import { getDataSources, type DataSourceItem } from '../../api/datasources'
import { getPlatformVariables, type PlatformVariableItem } from '../../api/platformVariables'
import { getAlertRuleImpact, getAlertRules, type AlertRuleImpactResponse, type AlertRuleItem } from '../../api/alertRules'
import { useDebouncedCallback } from '../../composables/useDebouncedCallback'

export function useAlertRuleData() {
  const pageSize = 50
  const loading = ref(false)
  const nodesLoading = ref(false)
  const keyword = ref('')
  const scopeType = ref('')
  const severity = ref('')
  const items = ref<AlertRuleItem[]>([])
  const ruleConfigStatus = ref<ConfigStatus | null>(null)
  const impact = ref<AlertRuleImpactResponse | null>(null)
  const impactError = ref(false)
  const impactLoading = ref(true)
  const dataSources = ref<DataSourceItem[]>([])
  const clusters = ref<ClusterItem[]>([])
  const nodes = ref<NodeItem[]>([])
  const variables = ref<PlatformVariableItem[]>([])

  async function loadData() {
    loading.value = true
    impactLoading.value = true
    impactError.value = false
    void getAlertRuleImpact()
      .then((result) => {
        impact.value = result
      })
      .catch(() => {
        impact.value = null
        impactError.value = true
      })
      .finally(() => {
        impactLoading.value = false
      })
    try {
      const [rulesRes, sourcesRes, clustersRes, nodesRes, variablesRes] = await Promise.all([
        getAlertRules({ page: 1, page_size: pageSize, keyword: keyword.value, scope_type: scopeType.value, severity: severity.value }),
        getDataSources({ page: 1, page_size: 100 }),
        getClusters({ page: 1, page_size: 100 }),
        getNodes({ page: 1, page_size: 200, sort_by: 'hostname', sort_order: 'asc' }),
        getPlatformVariables({ page: 1, page_size: 500, enabled: true }),
      ])
      items.value = rulesRes.items
      ruleConfigStatus.value = rulesRes.config_status || null
      dataSources.value = sourcesRes.items
      clusters.value = clustersRes.items
      nodes.value = nodesRes.items
      variables.value = variablesRes.items
    } catch {
      ElMessage.error('加载告警规则失败')
    } finally {
      loading.value = false
    }
  }

  async function searchNodesNow(query: string) {
    nodesLoading.value = true
    try {
      const res = await getNodes({ page: 1, page_size: 200, keyword: query, sort_by: 'hostname', sort_order: 'asc' })
      nodes.value = res.items
    } catch {
      ElMessage.error('搜索节点失败')
    } finally {
      nodesLoading.value = false
    }
  }

  const searchNodes = useDebouncedCallback((query: string) => {
    void searchNodesNow(query)
  })

  const reloadForKeyword = useDebouncedCallback(() => {
    loadData()
  })

  watch(keyword, reloadForKeyword)
  watch(scopeType, () => {
    loadData()
  })

  watch(severity, () => {
    loadData()
  })

  return {
    clusters,
    dataSources,
    items,
    impact,
    impactError,
    impactLoading,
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
  }
}
