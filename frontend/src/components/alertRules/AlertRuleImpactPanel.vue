<template>
  <section class="panel impact-panel">
    <div class="panel-header impact-header">
      <div>
        <h2 class="panel-title">作业字段影响</h2>
        <p class="panel-subtitle">只读展示告警规则到派生变量、稳定字段和指标定义的关系，不执行规则或发送通知。</p>
      </div>
      <el-tag v-if="impact" :type="isSafe ? 'success' : 'warning'">{{ isSafe ? '无需切换' : '需要处理' }}</el-tag>
    </div>
    <div class="panel-body">
      <el-skeleton v-if="loading" :rows="2" animated />
      <el-empty v-else-if="error || !impact" description="影响审计暂不可用，规则列表仍可正常使用" :image-size="72" />
      <template v-else>
        <el-descriptions :column="4" border size="small" class="impact-summary">
          <el-descriptions-item label="全部规则">{{ impact.total }}</el-descriptions-item>
          <el-descriptions-item label="作业相关">{{ impact.job_related_rules }}</el-descriptions-item>
          <el-descriptions-item label="旧 writer 依赖">{{ impact.legacy_dependency_rules }}</el-descriptions-item>
          <el-descriptions-item label="需要切换">{{ impact.rules_requiring_consumer_switch }}</el-descriptions-item>
        </el-descriptions>

        <el-table :data="jobItems" border size="small" empty-text="没有与作业字段相关的告警规则">
          <el-table-column type="expand">
            <template #default="{ row }">
              <div class="impact-detail">
                <div class="impact-detail-row">
                  <span class="impact-label">稳定字段</span>
                  <el-space wrap>
                    <el-tag v-for="field in row.stable_fields || []" :key="field" size="small" type="info">{{ field }}</el-tag>
                  </el-space>
                </div>
                <div class="impact-detail-row">
                  <span class="impact-label">指标定义</span>
                  <el-space wrap>
                    <el-tag v-for="definition in row.monitor_definitions || []" :key="definition" size="small">{{ definition }}</el-tag>
                    <span v-if="!(row.monitor_definitions || []).length">—</span>
                  </el-space>
                </div>
                <div class="impact-detail-row">
                  <span class="impact-label">运行阶段</span>
                  <span>{{ (row.runtime_stages || []).join(' → ') || '—' }}</span>
                </div>
              </div>
            </template>
          </el-table-column>
          <el-table-column prop="rule_name" label="规则" min-width="190" />
          <el-table-column label="状态" width="80">
            <template #default="{ row }"><el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '启用' : '停用' }}</el-tag></template>
          </el-table-column>
          <el-table-column label="直接变量" min-width="180">
            <template #default="{ row }"><code>{{ row.direct_variable || '归档窗口' }}</code></template>
          </el-table-column>
          <el-table-column label="派生层" min-width="180">
            <template #default="{ row }">{{ (row.derived_variables || []).join(', ') || '—' }}</template>
          </el-table-column>
          <el-table-column label="最新样本" min-width="160">
            <template #default="{ row }">
              {{ row.sample_status?.latest_observed_at ? timeText(row.sample_status.latest_observed_at) : row.rule_type === 'job_idle_window' ? '读取归档窗口' : '—' }}
            </template>
          </el-table-column>
          <el-table-column label="迁移判断" width="110">
            <template #default="{ row }"><el-tag :type="row.requires_consumer_switch ? 'warning' : 'success'" size="small">{{ row.requires_consumer_switch ? '需要切换' : '无需切换' }}</el-tag></template>
          </el-table-column>
        </el-table>
      </template>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { AlertRuleImpactResponse } from '../../api/alertRules'

const props = defineProps<{
  error: boolean
  impact: AlertRuleImpactResponse | null
  loading: boolean
}>()

const isSafe = computed(() => !!props.impact && props.impact.rules_requiring_consumer_switch === 0)
const jobItems = computed(() => props.impact?.items.filter((item) => (item.stable_fields || []).length > 0 || item.rule_type === 'job_idle_window') || [])

function timeText(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString()
}
</script>

<style scoped>
.impact-panel {
  margin-bottom: 16px;
}

.impact-header {
  align-items: flex-start;
  display: flex;
  justify-content: space-between;
}

.impact-summary {
  margin-bottom: 14px;
}

.impact-detail {
  display: grid;
  gap: 10px;
  padding: 8px 28px;
}

.impact-detail-row {
  align-items: flex-start;
  display: grid;
  gap: 12px;
  grid-template-columns: 72px minmax(0, 1fr);
}

.impact-label {
  color: var(--el-text-color-secondary);
}

code {
  font-family: var(--ops-font-mono, monospace);
}
</style>
