import { ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import {
  getPlatformVariables,
  type PlatformVariableItem,
} from '../../api/platformVariables'
import { useDebouncedCallback } from '../../composables/useDebouncedCallback'

export function usePlatformVariableList() {
  const loading = ref(false)
  const keyword = ref('')
  const variableKind = ref('')
  const valueType = ref('')
  const category = ref('')
  const managedBy = ref('')
  const parameterView = ref('all')
  const items = ref<PlatformVariableItem[]>([])

  async function loadItems() {
    loading.value = true
    try {
      const result = await getPlatformVariables({
        page: 1,
        page_size: 200,
        keyword: keyword.value,
        source_kind: variableKind.value === 'derived' ? 'variable' : variableKind.value || undefined,
        value_type: valueType.value,
        category: category.value,
        managed_by: managedBy.value,
      })
      items.value = result.items
    } catch {
      ElMessage.error('加载平台变量失败')
    } finally {
      loading.value = false
    }
  }

  const reloadForKeyword = useDebouncedCallback(() => {
    void loadItems()
  })
  watch(keyword, reloadForKeyword)
  watch([variableKind, valueType, category, managedBy, parameterView], () => {
    void loadItems()
  })

  return {
    category,
    items,
    keyword,
    loadItems,
    loading,
    managedBy,
    parameterView,
    valueType,
    variableKind,
  }
}
