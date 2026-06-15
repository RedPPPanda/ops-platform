import { ref, type Ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { ClusterItem } from '../../api/assets'
import {
  deleteMetricTemplate,
  deleteMetricTemplateBinding,
  importMonitoringPanelTemplates,
  type MetricTemplateBindingItem,
  type MetricTemplateItem,
} from '../../api/metricTemplates'

interface UseMetricTemplateActionsOptions {
  clusters: Ref<ClusterItem[]>
  importClusterID: Ref<number | undefined>
  loadData: () => void | Promise<void>
}

export function useMetricTemplateActions(options: UseMetricTemplateActionsOptions) {
  const importing = ref(false)

  async function importUnifiedExporterTemplates() {
    if (!options.importClusterID.value) {
      ElMessage.warning('请先选择集群')
      return
    }
    const cluster = options.clusters.value.find((item) => item.id === options.importClusterID.value)
    try {
      await ElMessageBox.confirm(
        `将停用 ${cluster?.name || options.importClusterID.value} 当前已有监控模板绑定，并绑定新 Exporter 模板。是否继续？`,
        '迁移新 Exporter 模板',
        { type: 'warning' },
      )
    } catch (error) {
      return
    }
    importing.value = true
    try {
      const result = await importMonitoringPanelTemplates(options.importClusterID.value, {
        source: 'unified_exporter',
        replace_bindings: true,
      })
      ElMessage.success(`迁移完成：模板 ${result.created_templates}/${result.skipped_templates}，新绑定 ${result.created_bindings}，停用旧绑定 ${result.disabled_bindings}`)
      await options.loadData()
    } catch (error) {
      ElMessage.error('迁移新 Exporter 模板失败')
    } finally {
      importing.value = false
    }
  }

  async function removeTemplate(item: MetricTemplateItem) {
    try {
      await ElMessageBox.confirm(`确认删除模板 ${item.name}？`, '删除模板', { type: 'warning' })
      await deleteMetricTemplate(item.id)
      ElMessage.success('模板已删除')
      await options.loadData()
    } catch (error) {
      if (error !== 'cancel') ElMessage.error('删除模板失败')
    }
  }

  async function removeBinding(item: MetricTemplateBindingItem) {
    try {
      await ElMessageBox.confirm('确认删除该模板绑定？', '删除绑定', { type: 'warning' })
      await deleteMetricTemplateBinding(item.id)
      ElMessage.success('绑定已删除')
      await options.loadData()
    } catch (error) {
      if (error !== 'cancel') ElMessage.error('删除绑定失败')
    }
  }

  return {
    importing,
    importUnifiedExporterTemplates,
    removeBinding,
    removeTemplate,
  }
}
