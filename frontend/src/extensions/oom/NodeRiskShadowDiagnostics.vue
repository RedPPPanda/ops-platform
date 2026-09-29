<template>
  <div class="node-risk-diagnostics">
    <div class="subsection-heading">
      <div>
        <h3>Node Risk Shadow 运行观测</h3>
        <p>只读诊断视图；规则、D2 Incident、通知和 Sender 均不在此页面修改。比较阶段：<code>pre_send</code>。</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="load">刷新</el-button>
    </div>

    <el-alert v-if="error" :title="error" type="warning" :closable="false" show-icon />

    <div v-if="data" class="diagnostic-meta">
      <el-tag type="info">观测窗口：{{ formatTime(data.from) }} - {{ formatTime(data.to) }}</el-tag>
      <el-tag type="info">历史保留：{{ data.retention_days }} 天</el-tag>
      <el-tag type="success">不调用 Sender</el-tag>
      <span class="coverage-note">{{ String(data.coverage?.note || '') }}</span>
    </div>

    <div v-if="data" class="summary-grid">
      <section v-for="window in summaryWindows" :key="window.key" class="summary-card">
        <div class="summary-card-title">{{ window.label }}</div>
        <div class="summary-metrics">
          <div><span>Critical Incident</span><strong>{{ summary(window.key).critical_incident_count }}</strong></div>
          <div><span>理论消息批次</span><strong>{{ summary(window.key).theoretical_notification_batches }}</strong></div>
          <div><span>独立 affected users</span><strong>{{ summary(window.key).unique_affected_users }}</strong></div>
          <div><span>活跃 Incident</span><strong>{{ summary(window.key).active_incident_count }}</strong></div>
          <div><span>D2 关闭 / 重开</span><strong>{{ summary(window.key).d2_closed_count }} / {{ summary(window.key).d2_reopened_count }}</strong></div>
          <div><span>Partial / Query</span><strong :class="{ danger: summary(window.key).partial_data_count + summary(window.key).query_failure_count > 0 }">{{ summary(window.key).partial_data_count }} / {{ summary(window.key).query_failure_count }}</strong></div>
          <div><span>用户平均 / 最大通知</span><strong>{{ summary(window.key).average_notifications_per_user.toFixed(2) }} / {{ summary(window.key).max_notifications_per_user }}</strong></div>
          <div><span>OOM 验证事件</span><strong>{{ summary(window.key).slurm_oom_validation_count }} / {{ summary(window.key).probable_node_oom_validation_count }}</strong></div>
        </div>
      </section>
    </div>

    <el-tabs v-if="data" v-model="activeTab" class="diagnostic-tabs">
      <el-tab-pane label="最近 Incident" name="incidents">
        <el-table :data="data.incidents" border size="small" max-height="520">
          <el-table-column prop="incident_id" label="Incident ID" min-width="230" show-overflow-tooltip />
          <el-table-column label="Cluster / Node" min-width="150"><template #default="{ row }">{{ row.cluster || row.cluster_id }} / {{ row.node || '-' }}</template></el-table-column>
          <el-table-column label="当前内存" width="105"><template #default="{ row }">{{ percent(row.current_memory_usage) }}</template></el-table-column>
          <el-table-column label="10m 增长" width="105"><template #default="{ row }">{{ percentagePoints(row.memory_increase_10m) }}</template></el-table-column>
          <el-table-column prop="incident_state" label="状态" width="90"><template #default="{ row }"><el-tag :type="row.incident_state === 'active' ? 'danger' : 'info'">{{ row.incident_state }}</el-tag></template></el-table-column>
          <el-table-column label="开始 / 最近风险" min-width="175"><template #default="{ row }">{{ formatTime(row.incident_started_at) }}<br>{{ formatTime(row.last_risk_at) }}</template></el-table-column>
          <el-table-column label="无风险周期 / 已恢复<80%" width="145"><template #default="{ row }">{{ row.no_risk_cycles ?? '-' }} / {{ row.recovered_below_80 ? '是' : '否' }}</template></el-table-column>
          <el-table-column label="Affected Jobs" min-width="180" show-overflow-tooltip><template #default="{ row }">{{ jobListText(row.affected_jobs) }}</template></el-table-column>
          <el-table-column label="Affected Users" min-width="145" show-overflow-tooltip><template #default="{ row }">{{ listText(row.affected_users) }}</template></el-table-column>
          <el-table-column label="Contributor Jobs" min-width="210" show-overflow-tooltip><template #default="{ row }">{{ jobListText(row.contributor_jobs, true) }}</template></el-table-column>
          <el-table-column label="理论通知用户" min-width="145"><template #default="{ row }">{{ listText(row.theoretical_notified_users) }}</template></el-table-column>
          <el-table-column label="迁移 / 抑制" min-width="190"><template #default="{ row }">{{ row.transition || '-' }}<br>{{ suppressionText(row) }}</template></el-table-column>
          <el-table-column label="数据质量" width="110"><template #default="{ row }"><el-tag v-if="row.partial_data || row.query_failure" type="warning">{{ row.partial_data ? 'partial' : '' }}{{ row.query_failure ? ' query' : '' }}</el-tag><span v-else>正常</span></template></el-table-column>
        </el-table>
        <el-empty v-if="!data.incidents.length" description="暂无 Critical Incident 快照" />
      </el-tab-pane>

      <el-tab-pane label="关闭 / 重开历史" name="history">
        <el-table :data="data.incident_history" border size="small" max-height="520">
          <el-table-column label="时间" min-width="175"><template #default="{ row }">{{ formatTime(row.observed_at) }}</template></el-table-column>
          <el-table-column prop="incident_id" label="Incident ID" min-width="230" show-overflow-tooltip />
          <el-table-column label="Cluster / Node" min-width="145"><template #default="{ row }">{{ row.cluster || row.cluster_id }} / {{ row.node || '-' }}</template></el-table-column>
          <el-table-column prop="transition" label="迁移" min-width="170"><template #default="{ row }"><el-tag :type="row.transition === 'reopened' ? 'warning' : row.transition === 'closed_d2_recovered' ? 'success' : 'info'">{{ row.transition }}</el-tag></template></el-table-column>
          <el-table-column prop="incident_state" label="状态" width="90" />
          <el-table-column label="无风险周期 / 恢复<80%" width="150"><template #default="{ row }">{{ row.no_risk_cycles ?? '-' }} / {{ row.recovered_below_80 ? '是' : '否' }}</template></el-table-column>
          <el-table-column label="Task" width="100"><template #default="{ row }">{{ row.task_result || '-' }}</template></el-table-column>
        </el-table>
        <el-empty v-if="!data.incident_history.length" description="暂无关闭或重开迁移记录" />
      </el-tab-pane>

      <el-tab-pane label="OOM Shadow 验证" name="validation">
        <el-alert title="Slurm OUT_OF_MEMORY 是 accounting 事实；probable_node_oom 只表示节点 vmstat_oom_kill 计数跨周期增加，不能直接归因到某个 Job。" type="info" :closable="false" />
        <el-table :data="data.validation_records" border size="small" max-height="520" class="validation-table">
          <el-table-column label="事件时间" min-width="175"><template #default="{ row }">{{ formatTime(String(row.event_time || '')) }}</template></el-table-column>
          <el-table-column prop="event_kind" label="事件类型" width="165"><template #default="{ row }"><el-tag :type="row.event_kind === 'probable_node_oom' ? 'warning' : 'danger'">{{ row.event_kind }}</el-tag></template></el-table-column>
          <el-table-column label="Cluster / Node / Job" min-width="220"><template #default="{ row }">{{ row.cluster_id || '-' }} / {{ row.node || listText(row.nodes) || '-' }} / {{ row.job_id || '-' }}</template></el-table-column>
          <el-table-column prop="user" label="用户" width="125" />
          <el-table-column label="Critical 前置" width="110"><template #default="{ row }">{{ row.critical_before_oom ? '是' : '否' }}</template></el-table-column>
          <el-table-column label="首次 Critical / 提前量" min-width="180"><template #default="{ row }">{{ formatTime(String(row.critical_first_at || '')) }}<br>{{ leadTime(row.lead_time_seconds) }}</template></el-table-column>
          <el-table-column label="Affected / 理论通知" width="150"><template #default="{ row }">{{ row.affected_users_contains_oom_job_user === undefined ? '-' : row.affected_users_contains_oom_job_user ? '用户在 audience' : '不在 audience' }}<br>{{ row.theoretical_notification ? '理论已通知' : '未理论通知' }}</template></el-table-column>
          <el-table-column prop="miss_reason" label="Miss reason" min-width="220" show-overflow-tooltip />
        </el-table>
        <el-empty v-if="!data.validation_records.length" description="观测期内暂无新的 OOM 验证事件" />
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import { getExtensionShadowDiagnostics, type ExtensionPlatformItem, type ExtensionShadowDiagnosticsResponse, type NodeRiskShadowSummary } from '../../api/extensions'

const props = defineProps<{ extension: ExtensionPlatformItem }>()
const data = ref<ExtensionShadowDiagnosticsResponse | null>(null)
const loading = ref(false)
const error = ref('')
const activeTab = ref('incidents')
const summaryWindows = [{ key: '24h', label: '最近 24 小时' }, { key: '7d', label: '最近 7 天' }, { key: '14d', label: '最近 14 天' }]

const emptySummary = (key: string): NodeRiskShadowSummary => ({ from: '', to: '', critical_incident_count: 0, theoretical_notification_batches: 0, unique_affected_users: 0, average_notifications_per_user: 0, max_notifications_per_user: 0, partial_data_count: 0, query_failure_count: 0, d2_closed_count: 0, d2_reopened_count: 0, active_incident_count: 0, slurm_oom_validation_count: 0, probable_node_oom_validation_count: 0, ...(data.value?.summaries?.[key] || {}) })
const summary = (key: string) => emptySummary(key)

async function load() {
  loading.value = true
  error.value = ''
  try { data.value = await getExtensionShadowDiagnostics(props.extension.key) } catch (cause) { data.value = null; error.value = errorMessage(cause, 'Node Risk Shadow 诊断加载失败') } finally { loading.value = false }
}
function percent(value?: number) { return typeof value === 'number' && Number.isFinite(value) ? `${(value * 100).toFixed(2)}%` : '-' }
function percentagePoints(value?: number) { return typeof value === 'number' && Number.isFinite(value) ? `${value.toFixed(2)} pp` : '-' }
function formatTime(value?: string) { if (!value) return '-'; const date = new Date(value); return Number.isNaN(date.getTime()) ? value : date.toLocaleString('zh-CN', { hour12: false }) }
function listText(value: unknown) { if (!Array.isArray(value)) return value ? String(value) : '-'; return value.map((item) => typeof item === 'string' ? item : String((item as Record<string, unknown>)?.job_id || (item as Record<string, unknown>)?.user || item)).join(', ') || '-' }
function jobListText(value: unknown, includeContributorDetails = false) {
  if (!Array.isArray(value)) return value ? String(value) : '-'
  return value.map((item) => {
    if (typeof item === 'string') return item
    const job = item as Record<string, unknown>
    const jobID = String(job.job_id || '-')
    if (!includeContributorDetails) return jobID
    const user = job.user ? `/${String(job.user)}` : ''
    const rank = job.rank ? `#${String(job.rank)} ` : ''
    return `${rank}${jobID}${user}`
  }).join(', ') || '-'
}
function suppressionText(row: Record<string, any>) { const suppression = row.suppression_reason as Record<string, unknown> | undefined; return String(suppression?.predictive || row.dedup_reason || '-') }
function leadTime(value: unknown) { const number = Number(value); if (!Number.isFinite(number)) return '-'; if (number < 3600) return `${(number / 60).toFixed(1)} min`; return `${(number / 3600).toFixed(1)} h` }
function errorMessage(cause: unknown, fallback: string) { const response = (cause as { response?: { data?: { error?: string } } })?.response; return response?.data?.error || fallback }
watch(() => props.extension.key, load, { immediate: true })
</script>

<style scoped>
.node-risk-diagnostics { margin-top: 24px; padding-top: 20px; border-top: 1px solid var(--ops-border); }
.subsection-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 18px; margin-bottom: 16px; }.subsection-heading h3 { margin: 0; color: var(--ops-text); }.subsection-heading p { margin: 6px 0 0; color: var(--ops-text-muted); line-height: 1.6; }
.diagnostic-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-bottom: 14px; }.coverage-note { color: var(--ops-text-muted); font-size: 12px; }
.summary-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }.summary-card { padding: 14px; border: 1px solid var(--ops-border); border-radius: var(--ops-radius); background: var(--ops-surface-muted); }.summary-card-title { margin-bottom: 12px; color: var(--ops-text); font-weight: 700; }.summary-metrics { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }.summary-metrics div { display: grid; gap: 4px; min-width: 0; }.summary-metrics span { color: var(--ops-text-muted); font-size: 12px; }.summary-metrics strong { color: var(--ops-text); font-size: 17px; }.summary-metrics .danger { color: var(--ops-danger); }
.diagnostic-tabs { margin-top: 18px; }.validation-table { margin-top: 14px; } code { padding: 2px 5px; border-radius: 4px; background: #eef2f7; color: #334155; font-size: 12px; }
@media (max-width: 1100px) { .summary-grid { grid-template-columns: 1fr; } }
</style>
