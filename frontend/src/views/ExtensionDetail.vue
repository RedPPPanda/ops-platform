<template>
  <div class="page extension-detail-page" v-loading="loading">
    <div class="page-header">
      <div>
        <div class="breadcrumb-link" @click="router.push('/extensions')">扩展平台 / 列表</div>
        <h1 class="page-title">{{ detail?.name || extensionKey }}</h1>
        <p class="page-subtitle">{{ detail?.provider || 'Extension Platform' }} · 当前活动模式：{{ detail?.current_mode || 'legacy' }}</p>
      </div>
      <el-space>
        <el-button @click="router.push('/extensions')">返回列表</el-button>
        <el-button :icon="Refresh" :loading="loading" @click="loadAll">刷新</el-button>
      </el-space>
    </div>

    <el-alert v-if="loadError" :title="loadError" type="error" :closable="false" show-icon />

    <template v-if="detail">
      <section class="summary-strip">
        <div class="summary-item"><span>当前模式</span><strong>{{ detail.current_mode }}</strong><small>{{ modeDescription(detail.current_mode) }}</small></div>
        <div class="summary-item"><span>执行周期</span><strong>{{ formatDuration(detail.interval_seconds) }}</strong><small>{{ detail.cluster || '全部集群' }}</small></div>
        <div v-if="supportsShadow" class="summary-item"><span>Shadow Gate</span><strong :class="gateClass(overallGateStatus)">{{ overallGateStatus }}</strong><small>比较阶段：pre_send</small></div>
        <div v-if="supportsNotificationOutcomes" class="summary-item"><span>通知失败（7天）</span><strong :class="{ 'danger-text': detail.notification_failure_count > 0 }">{{ detail.notification_failure_count }}</strong><small>仅观察，不提供强制重试</small></div>
      </section>

      <el-tabs v-model="activeTab" class="extension-tabs">
        <el-tab-pane v-if="supportsConfiguration" label="配置" name="config">
          <section class="panel"><div class="panel-body">
            <div class="section-heading"><div><h2>扩展配置</h2><p>平台提供统一配置入口；具体字段、校验和说明由当前扩展贡献，PromQL、状态机、去重和收件人逻辑不在页面中编辑。</p></div></div>
            <component :is="contribution.config" :extension="detail" :current="detail.config.current" :defaults="detail.config.default" :schema="detail.config.schema" :can-edit="canEdit" :saving="saving" @save="saveConfig" />
            <RulePreview
              v-if="detail.rule_preview"
              :rule="detail.rule_preview"
              :capabilities="monitoringCapabilities"
              :capabilities-loading="capabilitiesLoading"
              :capabilities-error="capabilitiesError"
            />
          </div></section>
        </el-tab-pane>

        <el-tab-pane v-if="supportsRuntime" label="运行状态" name="runtime">
          <section class="panel"><div class="panel-body">
            <div class="stat-grid runtime-stat-grid">
              <div class="stat-card"><div class="stat-label">状态</div><div class="stat-value small-value">{{ runtimeStatusText(runtime.status) }}</div></div>
              <div class="stat-card"><div class="stat-label">最近执行</div><div class="stat-value small-value">{{ formatTime(runtime.last_finished_at || runtime.last_started_at) }}</div></div>
              <div class="stat-card"><div class="stat-label">下一次预计执行</div><div class="stat-value small-value">{{ formatTime(runtime.next_expected_at) }}</div></div>
              <div class="stat-card"><div class="stat-label">最近耗时</div><div class="stat-value small-value">{{ formatMilliseconds(runtime.last_duration_ms) }}</div></div>
              <div class="stat-card"><div class="stat-label">Observation</div><div class="stat-value">{{ displayNumber(runtime.observation_count) }}</div></div>
              <div class="stat-card"><div class="stat-label">活动 State</div><div class="stat-value">{{ runtime.active_state_count }}</div></div>
              <div class="stat-card"><div class="stat-label">Firing State</div><div class="stat-value">{{ runtime.firing_state_count }}</div></div>
              <div class="stat-card"><div class="stat-label">Partial / Query failure</div><div class="stat-value small-value">{{ runtime.partial_data_count }} / {{ runtime.query_failure_count }}</div></div>
            </div>
            <el-descriptions :column="2" border class="runtime-descriptions">
              <el-descriptions-item label="Registered">是</el-descriptions-item>
              <el-descriptions-item label="Enabled">{{ runtime.enabled ? '是' : '否' }}</el-descriptions-item>
              <el-descriptions-item label="Execution binding">{{ detail.execution_binding?.kind || '未配置' }}</el-descriptions-item>
              <el-descriptions-item label="Cluster">{{ runtime.cluster || '全部集群' }}</el-descriptions-item>
              <el-descriptions-item label="执行次数">{{ runtime.run_count }}</el-descriptions-item>
              <el-descriptions-item label="失败次数">{{ runtime.fail_count }}</el-descriptions-item>
              <el-descriptions-item label="最近消息">{{ runtime.last_message || '-' }}</el-descriptions-item>
              <el-descriptions-item label="最近错误"><span :class="{ 'danger-text': runtime.last_error }">{{ runtime.last_error || '-' }}</span></el-descriptions-item>
            </el-descriptions>
            <component v-if="contribution.runtime" :is="contribution.runtime" :extension="detail" :config="detail.config.current" :runtime="runtime" />
          </div></section>
        </el-tab-pane>

        <el-tab-pane v-if="supportsShadow" label="Shadow Validation" name="shadow">
          <section class="panel"><div class="panel-body">
            <div class="section-heading"><div><h2>Shadow Validation</h2><p>当前 Gate 使用 <code>comparison_phase = pre_send</code> 最近连续 3 个执行周期；历史数据仍完整展示，但不因历史 partial/query failure 永久阻塞当前 Gate。</p></div><el-tag type="warning">不参与活动链路切换</el-tag></div>
            <el-alert v-if="shadowError" :title="shadowError" type="warning" :closable="false" show-icon />
            <div class="gate-grid"><div v-for="item in gateRows" :key="item.label" class="gate-card"><span>{{ item.label }}</span><el-tag :type="gateTypeForStatus(item.status)">{{ item.status }}</el-tag><small>{{ item.detail }}</small></div></div>
            <div class="gate-overall" :class="gateClass(overallGateStatus)"><span>Overall</span><strong>{{ overallGateStatus }}</strong><small>{{ gate?.comparable_phase || 'pre_send' }} · {{ healthWindowText }} · {{ gate?.eligible ? '满足当前 Gate' : '当前仍不可切换' }}</small></div>

            <div class="subsection">
              <div class="section-heading compact-heading"><div><h3>按 Cluster / comparison phase 汇总</h3><p>历史 legacy_mixed 行保留，但不进入当前 pre_send Gate。</p></div></div>
              <el-table :data="shadowItems" border size="small">
                <el-table-column prop="cluster_id" label="Cluster" width="95" />
                <el-table-column prop="comparison_phase" label="阶段" width="145"><template #default="{ row }"><el-tag :type="row.comparison_phase === 'pre_send' ? 'success' : 'info'">{{ row.comparison_phase }}</el-tag></template></el-table-column>
                <el-table-column prop="evaluation_count" label="Evaluation" width="105" /><el-table-column prop="object_count" label="Object" width="90" /><el-table-column prop="rule_match_count" label="Rule match" width="105" />
                <el-table-column label="关键 mismatch" min-width="330"><template #default="{ row }">{{ mismatchSummary(row.mismatch_counts) }}</template></el-table-column><el-table-column label="Partial / Query" width="130"><template #default="{ row }">{{ row.partial_data_count }} / {{ row.query_failure_count }}</template></el-table-column>
              </el-table>
              <el-empty v-if="!shadowItems.length" description="暂无 Shadow 数据" />
            </div>

            <div class="subsection">
              <div class="section-heading compact-heading"><div><h3>Projected post-send state</h3><p>预测状态，仅用于诊断，不参与当前 Gate 比较。</p></div></div>
              <el-table :data="shadowStateItems" border size="small">
                <el-table-column prop="cluster_id" label="Cluster" width="95" /><el-table-column prop="object_key" label="Object" min-width="190" show-overflow-tooltip /><el-table-column prop="comparison_phase" label="阶段" width="120" />
                <el-table-column label="pre_send_state" min-width="150"><template #default="{ row }">{{ jsonText(row.pre_send_state) }}</template></el-table-column><el-table-column label="projected_post_send_state" min-width="210"><template #default="{ row }">{{ jsonText(row.projected_post_send_state) }}</template></el-table-column>
                <el-table-column prop="transition_reason" label="原因" min-width="180" show-overflow-tooltip /><el-table-column prop="compared_at" label="时间" min-width="175"><template #default="{ row }">{{ formatTime(row.compared_at) }}</template></el-table-column>
              </el-table>
            </div>
            <component v-if="supportsDiagnostics && contribution.shadow" :is="contribution.shadow" :extension="detail" />
          </div></section>
        </el-tab-pane>

        <el-tab-pane v-if="supportsNotificationOutcomes" label="Notification Outcome" name="outcome">
          <section class="panel">
            <div class="table-toolbar outcome-toolbar">
              <el-select v-model="outcomeFilters.status" placeholder="结果状态" clearable @change="loadOutcomes"><el-option label="成功" value="success" /><el-option label="失败" value="failed" /><el-option label="待重试" value="pending" /><el-option label="HTTP 429" value="429" /><el-option label="HTTP 400" value="400" /></el-select>
              <el-input-number v-model="outcomeFilters.cluster_id" :min="0" controls-position="right" placeholder="Cluster" @change="loadOutcomes" /><el-input v-model="outcomeFilters.user" placeholder="用户 / 对象" clearable @keyup.enter="loadOutcomes" /><el-button :icon="Refresh" :loading="outcomesLoading" @click="loadOutcomes">刷新</el-button>
            </div>
            <div class="panel-body table-wrap">
              <el-alert v-if="outcomesError" :title="outcomesError" type="warning" :closable="false" show-icon />
              <el-table :data="outcomes" v-loading="outcomesLoading" border>
                <el-table-column label="时间" min-width="175"><template #default="{ row }">{{ formatTime(row.time) }}</template></el-table-column><el-table-column prop="cluster_id" label="Cluster" width="95" /><el-table-column label="用户 / 对象" min-width="180" show-overflow-tooltip><template #default="{ row }">{{ row.user_or_object || row.object_keys?.join(', ') || '-' }}</template></el-table-column>
                <el-table-column label="Preparation" width="125"><template #default="{ row }"><el-tag :type="preparationType(row.preparation_status)">{{ row.preparation_status || '-' }}</el-tag></template></el-table-column><el-table-column label="Sender" width="95"><template #default="{ row }">{{ row.sender_called ? '已调用' : '未调用' }}</template></el-table-column><el-table-column label="HTTP" width="90"><template #default="{ row }"><el-tag v-if="row.http_status === 429 || row.http_status === 400" type="danger">{{ row.http_status }}</el-tag><span v-else>{{ row.http_status || '-' }}</span></template></el-table-column>
                <el-table-column label="Delivery" width="115"><template #default="{ row }"><el-tag :type="deliveryType(row.delivery_status)">{{ row.delivery_status || '-' }}</el-tag></template></el-table-column><el-table-column label="Retry" width="110"><template #default="{ row }"><el-tag :type="retryType(row.retry_status)">{{ retryText(row.retry_status) }}</el-tag></template></el-table-column><el-table-column label="next_retry_at" min-width="175"><template #default="{ row }">{{ formatTime(row.next_retry_at) }}</template></el-table-column><el-table-column label="last_notification_at" min-width="175"><template #default="{ row }">{{ formatTime(row.last_notification_at) }}</template></el-table-column><el-table-column prop="fingerprint" label="Fingerprint" min-width="220" show-overflow-tooltip /><el-table-column label="错误" min-width="240" show-overflow-tooltip><template #default="{ row }">{{ row.last_error || row.provider_error || '-' }}</template></el-table-column>
              </el-table>
              <el-empty v-if="!outcomesLoading && !outcomes.length" description="暂无通知结果" />
            </div>
          </section>
        </el-tab-pane>
      </el-tabs>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '../stores/auth'
import { getExtension, getExtensionNotificationOutcomes, getExtensionShadowState, getExtensionShadowValidation, updateExtensionConfig, type ExtensionConfig, type ExtensionNotificationOutcome, type ExtensionPlatformItem, type ExtensionRuntimeStatus, type ExtensionShadowGate, type ExtensionShadowStateItem, type ExtensionShadowValidationResponse } from '../api/extensions'
import { getMonitoringCapabilities, type MonitoringCapabilityCatalog } from '../api/monitoringCapabilities'
import { formatDurationSeconds } from '../utils/format'
import { extensionContribution } from '../extensions/registry'
import RulePreview from '../extensions/RulePreview.vue'

type OutcomeStatus = 'success' | 'failed' | 'pending' | '429' | '400'
interface GateRow { label: string; status: 'PASS' | 'BLOCKED' | 'NO DATA'; detail: string }
const route = useRoute(); const router = useRouter(); const authStore = useAuthStore()
const extensionKey = computed(() => String(route.params.extensionKey || '')); const canEdit = computed(() => authStore.hasPermission('system_task_write_update'))
const loading = ref(false); const saving = ref(false); const outcomesLoading = ref(false); const detail = ref<ExtensionPlatformItem | null>(null); const shadow = ref<ExtensionShadowValidationResponse | null>(null); const shadowStateItems = ref<ExtensionShadowStateItem[]>([]); const outcomes = ref<ExtensionNotificationOutcome[]>([]); const monitoringCapabilities = ref<MonitoringCapabilityCatalog[]>([]); const capabilitiesLoading = ref(false); const capabilitiesError = ref(''); const loadError = ref(''); const shadowError = ref(''); const outcomesError = ref(''); const activeTab = ref('config')
const outcomeFilters = reactive<{ status?: OutcomeStatus; cluster_id?: number; user: string }>({ user: '' })
const uiCapabilities = computed(() => detail.value?.ui)
const supportsConfiguration = computed(() => ['generic', 'custom', 'readonly'].includes(uiCapabilities.value?.configuration || ''))
const supportsRuntime = computed(() => Boolean(uiCapabilities.value?.runtime))
const supportsShadow = computed(() => Boolean(uiCapabilities.value?.shadow))
const supportsDiagnostics = computed(() => Boolean(uiCapabilities.value?.diagnostics))
const supportsNotificationOutcomes = computed(() => Boolean(uiCapabilities.value?.notification_outcomes))
const contribution = computed(() => extensionContribution(detail.value)); const runtime = computed<ExtensionRuntimeStatus>(() => detail.value?.runtime || emptyRuntime()); const gate = computed<ExtensionShadowGate | undefined>(() => shadow.value?.gate); const shadowItems = computed(() => shadow.value?.items || []); const preSendItems = computed(() => shadowItems.value.filter((item) => item.comparison_phase === 'pre_send'))

const gateRows = computed<GateRow[]>(() => {
  const noData = !shadow.value || !preSendItems.value.length || Boolean(gate.value?.no_data); const windowBlocked = Boolean(gate.value?.health_window && !gate.value.health_window.complete); const rule = currentMismatch('RULE_RESULT_MISMATCH'); const state = currentMismatch('STATE_TRANSITION_MISMATCH'); const cooldown = currentMismatch('COOLDOWN_MISMATCH'); const plan = ['OBJECT_SET_MISMATCH', 'GROUPING_MISMATCH', 'RECIPIENT_MISMATCH', 'TEMPLATE_MISMATCH', 'SUPPRESSION_MISMATCH', 'DEDUP_MISMATCH'].reduce((total, key) => total + currentMismatch(key), 0); const quotaScope = currentMismatch('QUOTA_SCOPE_MISMATCH'); const partial = currentField('current_partial_data_count'); const queryFailure = currentField('current_query_failure_count'); const deliveryFailures = (gate.value?.notification_preparation_failures || 0) + (gate.value?.notification_sender_failures || 0) + (gate.value?.duplicate_notification_count || 0) + (gate.value?.retry_pending_count || 0) + (gate.value?.retry_unresolved_count || 0)
  return [
    { label: 'Rule equivalence', status: checkStatus(noData, windowBlocked, rule), detail: countDetail(rule, 'RULE_RESULT_MISMATCH') }, { label: 'Pre-send State', status: checkStatus(noData, windowBlocked, state), detail: countDetail(state, 'STATE_TRANSITION_MISMATCH') }, { label: 'Cooldown', status: checkStatus(noData, windowBlocked, cooldown), detail: countDetail(cooldown, 'COOLDOWN_MISMATCH') }, { label: 'Notification Plan', status: checkStatus(noData, windowBlocked, plan + quotaScope), detail: `${plan + quotaScope} 个计划/范围差异` }, { label: 'Partial Data', status: checkStatus(noData, windowBlocked, partial), detail: `${partial} 条当前窗口 partial` }, { label: 'Query Failure', status: checkStatus(noData, windowBlocked, queryFailure), detail: `${queryFailure} 条当前窗口查询失败` }, { label: 'Delivery Outcome', status: noData ? 'NO DATA' : windowBlocked || deliveryFailures > 0 ? 'BLOCKED' : 'PASS', detail: deliveryFailures ? `${deliveryFailures} 个当前窗口发送/重试问题` : windowBlocked ? '健康窗口尚未完整' : '未发现当前窗口阻断项' },
  ]
})
const overallGateStatus = computed<'PASS' | 'BLOCKED' | 'NO DATA'>(() => { if (!shadow.value || !preSendItems.value.length || gate.value?.no_data) return 'NO DATA'; return gate.value?.eligible ? 'PASS' : 'BLOCKED' })
const healthWindowText = computed(() => { const window = gate.value?.health_window; if (!window) return '健康窗口信息不可用'; const observed = window.groups.reduce((total, group) => total + group.observed_cycles, 0); const required = window.groups.reduce((total, group) => total + group.required_cycles, 0); if (window.complete) return `健康窗口 ${observed}/${required} 周期`; if (window.insufficient_cycles) return `健康窗口不足（${observed}/${required} 周期）`; if (window.stale_data) return '最近执行周期过旧'; return '健康窗口未通过' })

async function loadAll() {
  if (!extensionKey.value) return
  loading.value = true
  loadError.value = ''
  try {
    const response = await getExtension(extensionKey.value)
    detail.value = response.item
    shadow.value = null
    shadowStateItems.value = []
    outcomes.value = []
    monitoringCapabilities.value = []
    capabilitiesLoading.value = false
    capabilitiesError.value = ''
    normalizeActiveTab()
    const requests: Promise<unknown>[] = []
    if (supportsShadow.value) requests.push(loadShadow(), loadShadowState())
    if (supportsNotificationOutcomes.value) requests.push(loadOutcomes())
    if (detail.value.rule_preview) requests.push(loadMonitoringCapabilities())
    await Promise.all(requests)
  } catch (error) {
    loadError.value = errorMessage(error, '扩展详情加载失败')
  } finally {
    loading.value = false
  }
}
async function saveConfig(config: ExtensionConfig) { if (!canEdit.value) return; saving.value = true; try { const response = await updateExtensionConfig(extensionKey.value, config); detail.value = response.item; ElMessage.success('扩展配置已保存，将在下一轮任务开始时生效') } catch (error) { ElMessage.error(errorMessage(error, '扩展配置保存失败')) } finally { saving.value = false } }
async function loadShadow() { if (!extensionKey.value || !supportsShadow.value) return; shadowError.value = ''; try { shadow.value = await getExtensionShadowValidation(extensionKey.value) } catch (error) { shadow.value = null; shadowError.value = errorMessage(error, 'Shadow Validation 加载失败') } }
async function loadShadowState() { if (!extensionKey.value || !supportsShadow.value) return; try { const response = await getExtensionShadowState(extensionKey.value); shadowStateItems.value = response.items || [] } catch { shadowStateItems.value = [] } }
async function loadOutcomes() { if (!extensionKey.value || !supportsNotificationOutcomes.value) return; outcomesLoading.value = true; outcomesError.value = ''; try { const response = await getExtensionNotificationOutcomes(extensionKey.value, { status: outcomeFilters.status, cluster_id: outcomeFilters.cluster_id, user: outcomeFilters.user.trim() || undefined, limit: 200 }); outcomes.value = response.items || [] } catch (error) { outcomes.value = []; outcomesError.value = errorMessage(error, 'Notification Outcome 加载失败') } finally { outcomesLoading.value = false } }
async function loadMonitoringCapabilities() {
  capabilitiesLoading.value = true
  capabilitiesError.value = ''
  try {
    const response = await getMonitoringCapabilities()
    monitoringCapabilities.value = response.items || []
  } catch (error) {
    monitoringCapabilities.value = []
    capabilitiesError.value = errorMessage(error, '能力元数据加载失败')
  } finally {
    capabilitiesLoading.value = false
  }
}

function normalizeActiveTab() {
  const tabs: Array<[string, boolean]> = [
    ['config', supportsConfiguration.value],
    ['runtime', supportsRuntime.value],
    ['shadow', supportsShadow.value],
    ['outcome', supportsNotificationOutcomes.value],
  ]
  if (!tabs.some(([name, supported]) => name === activeTab.value && supported)) {
    activeTab.value = tabs.find(([, supported]) => supported)?.[0] || ''
  }
}

function sumMismatch(key: string) { return preSendItems.value.reduce((total, item) => total + Number(item.mismatch_counts?.[key] || 0), 0) }
function modeDescription(mode: string) {
  if (mode === 'active') return 'Rule 驱动公共 State / Notification；legacy Provider 只读对比'
  if (mode === 'shadow') return '仅执行比较，不产生真实 State / Notification 副作用'
  return 'legacy State / Notification 保持活动'
}
function currentMismatch(key: string) { const values = gate.value?.current_mismatch_counts; return values ? Number(values[key] || 0) : sumMismatch(key) }
function sumField(key: 'partial_data_count' | 'query_failure_count') { return preSendItems.value.reduce((total, item) => total + Number(item[key] || 0), 0) }
function currentField(key: 'current_partial_data_count' | 'current_query_failure_count') { const value = gate.value?.[key]; return value === undefined ? sumField(key === 'current_partial_data_count' ? 'partial_data_count' : 'query_failure_count') : Number(value || 0) }
function checkStatus(noData: boolean, windowBlocked: boolean, count: number): GateRow['status'] { return noData ? 'NO DATA' : windowBlocked || count > 0 ? 'BLOCKED' : 'PASS' }
function countDetail(count: number, label: string) { return count > 0 ? `${count} 个 ${label}` : '未发现差异' }
function gateClass(status: string) { return status === 'PASS' ? 'success-text' : status === 'NO DATA' ? 'muted' : 'danger-text' }
function gateTypeForStatus(status: GateRow['status']) { return status === 'PASS' ? 'success' as const : status === 'NO DATA' ? 'info' as const : 'danger' as const }
function mismatchSummary(values: Record<string, number>) { const rows = Object.entries(values || {}).filter(([, count]) => Number(count) > 0).map(([key, count]) => `${key}: ${count}`); return rows.length ? rows.join('；') : '无' }
function jsonText(value: unknown) { if (value == null || value === '') return '-'; try { return JSON.stringify(value) } catch { return String(value) } }
function formatDuration(seconds?: number) { return seconds && seconds > 0 ? (formatDurationSeconds(seconds) || '0s') : '-' }
function formatTime(value?: string) { if (!value) return '-'; const date = new Date(value); return Number.isNaN(date.getTime()) ? value : date.toLocaleString('zh-CN', { hour12: false }) }
function formatMilliseconds(value: number) { if (!Number.isFinite(value) || value < 0) return '-'; return value < 1000 ? `${value} ms` : `${(value / 1000).toFixed(1)} s` }
function runtimeStatusText(status: string) { if (status === 'running') return '运行中'; if (status === 'success' || status === 'ok') return '成功'; if (status === 'failed' || status === 'error') return '失败'; return status || '未执行' }
function displayNumber(value?: number) { return typeof value === 'number' && Number.isFinite(value) ? String(value) : '-' }
function preparationType(status: string) { return status === 'success' ? 'success' as const : status ? 'danger' as const : 'info' as const }
function deliveryType(status: string) { return status === 'success' ? 'success' as const : status === 'failed' ? 'danger' as const : 'info' as const }
function retryType(status: string) { return status === 'pending' ? 'warning' as const : status === 'failed' ? 'danger' as const : 'info' as const }
function retryText(status: string) { return status === 'pending' ? '待重试' : status === 'failed' ? '失败' : '无' }
function emptyRuntime(): ExtensionRuntimeStatus { return { enabled: false, cluster: '', status: '', last_duration_ms: 0, last_message: '', last_error: '', run_count: 0, fail_count: 0, active_state_count: 0, firing_state_count: 0, partial_data_count: 0, query_failure_count: 0 } }
function errorMessage(error: unknown, fallback: string) { const response = (error as { response?: { data?: { error?: string } } })?.response; return response?.data?.error || fallback }
watch(extensionKey, loadAll, { immediate: true })
</script>

<style scoped>
.breadcrumb-link { margin-bottom: 8px; color: var(--ops-primary); font-size: 13px; cursor: pointer; }
.summary-strip { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 14px; }
.summary-item { display: grid; gap: 5px; min-width: 0; padding: 16px 18px; border: 1px solid var(--ops-border); border-radius: var(--ops-radius); background: var(--ops-surface); box-shadow: var(--ops-shadow); }
.summary-item span, .summary-item small { color: var(--ops-text-muted); }.summary-item strong { overflow: hidden; color: var(--ops-text); font-size: 22px; text-overflow: ellipsis; white-space: nowrap; }.summary-item small { font-size: 12px; }
.success-text { color: var(--ops-success) !important; }.danger-text { color: var(--ops-danger) !important; }.extension-tabs { min-width: 0; }
.section-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 18px; margin-bottom: 18px; }.section-heading h2, .section-heading h3 { margin: 0; color: var(--ops-text); }.section-heading p { margin: 6px 0 0; color: var(--ops-text-muted); line-height: 1.6; }.compact-heading { margin-bottom: 12px; }
.runtime-stat-grid { grid-template-columns: repeat(4, minmax(0, 1fr)); }.small-value { font-size: 17px; line-height: 1.35; word-break: break-word; }.runtime-descriptions { margin-top: 20px; }
.gate-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; }.gate-card { display: grid; gap: 8px; min-width: 0; padding: 14px; border: 1px solid var(--ops-border); border-radius: var(--ops-radius); background: var(--ops-surface-muted); }.gate-card span { color: var(--ops-text); font-weight: 700; }.gate-card small { min-height: 18px; color: var(--ops-text-muted); line-height: 1.4; }
.gate-overall { display: flex; align-items: center; gap: 16px; margin-top: 16px; padding: 16px; border: 1px solid var(--ops-border); border-radius: var(--ops-radius); background: var(--ops-surface-muted); }.gate-overall span { font-weight: 700; }.gate-overall strong { font-size: 20px; }.gate-overall small { color: var(--ops-text-muted); }.subsection { margin-top: 24px; padding-top: 20px; border-top: 1px solid var(--ops-border); }
.table-wrap { overflow-x: auto; }.outcome-toolbar { align-items: center; }.outcome-toolbar .el-input { width: 220px; }.outcome-toolbar .el-input-number { width: 150px; } code { padding: 2px 5px; border-radius: 4px; background: #eef2f7; color: #334155; font-size: 12px; }
@media (max-width: 1100px) { .summary-strip, .gate-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }.runtime-stat-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
@media (max-width: 720px) { .summary-strip, .gate-grid, .runtime-stat-grid { grid-template-columns: 1fr; }.section-heading { flex-direction: column; }.gate-overall { align-items: flex-start; flex-direction: column; gap: 6px; }.outcome-toolbar .el-input, .outcome-toolbar .el-input-number { width: 100%; } }
</style>
