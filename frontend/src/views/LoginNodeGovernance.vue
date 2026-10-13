<template>
  <div class="governance-panel">
    <div class="section-header">
      <div>
        <h3>登录节点治理</h3>
        <p>登录节点审计状态、治理模式、资源阈值及违规记录。</p>
      </div>
      <el-button :loading="loading" @click="reload">刷新</el-button>
    </div>

    <div class="summary-grid">
      <article class="summary-card">
        <span>脚本运行正常</span>
        <strong>{{ summary.healthy_node_count }} / {{ summary.node_count }}</strong>
        <small>5 分钟内为正常；超过 5 分钟数据延迟，超过 15 分钟疑似停跑；{{ summary.unknown_status_nodes }} 个节点状态未知</small>
      </article>
      <article class="summary-card primary">
        <span>Kill 模式节点</span>
        <strong>{{ summary.auto_cleanup_nodes }} / {{ summary.node_count }}</strong>
        <small>配置为 kill 且审计已启用；{{ summary.unknown_mode_nodes }} 个节点模式未知</small>
      </article>
      <article class="summary-card" :class="{ warning: summary.violating_users != null && summary.violating_users > 0 }">
        <span>当前违规用户</span>
        <strong>{{ count(summary.violating_users) }}</strong>
        <small>跨登录节点汇总</small>
      </article>
      <article class="summary-card">
        <span>节点最高 CPU / 内存</span>
        <strong>{{ percent(summary.max_cpu_percent) }} / {{ percent(summary.max_memory_percent) }}</strong>
        <small>当前采样值</small>
      </article>
      <article class="summary-card primary">
        <span>累计成功自动处置</span>
        <strong>{{ count(summary.successful_cleanups) }}</strong>
        <small>采集器更新后的 cleanup success</small>
      </article>
      <article class="summary-card">
        <span>最近一次自动处置</span>
        <strong class="time-value">{{ summary.last_cleanup_at ? formatTime(summary.last_cleanup_at) : '暂无' }}</strong>
        <small>{{ summary.last_cleanup_at ? `${resultText(summary.last_cleanup_result)} · ${reasonText(summary.last_cleanup_reason)}` : '未采到最近动作时间，不能据此确认无处置' }}</small>
      </article>
    </div>

    <section class="panel">
      <div class="panel-head">
        <div><h3>登录节点状态</h3><p>每个节点独立显示审计存活、执行模式、资源使用和判定阈值。</p></div>
        <span>更新于 {{ formatTime(data?.generated_at) }}</span>
      </div>
      <el-table v-loading="loading" :data="nodes" border empty-text="暂未读取到登录节点审计指标">
        <el-table-column prop="cluster_code" label="集群" width="120" sortable />
        <el-table-column prop="hostname" label="登录节点" min-width="160" sortable />
        <el-table-column label="审计状态" width="125">
          <template #default="{ row }"><el-tag :type="scriptTag(row.script_status)">{{ scriptText(row.script_status) }}</el-tag></template>
        </el-table-column>
        <el-table-column label="处理模式" width="135">
          <template #default="{ row }">
            <el-tag :type="row.audit_enabled && row.action_mode === 'kill' ? 'primary' : 'info'">
              {{ modeText(row) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="CPU 使用 / 阈值" min-width="205">
          <template #default="{ row }"><metric-progress :value="row.cpu_percent" :threshold="row.cpu_threshold_percent" /></template>
        </el-table-column>
        <el-table-column label="内存使用 / 阈值" min-width="205">
          <template #default="{ row }"><metric-progress :value="row.memory_percent" :threshold="row.memory_threshold_percent" /></template>
        </el-table-column>
        <el-table-column label="违规用户" width="105">
          <template #default="{ row }"><strong :class="{ danger: row.violating_users != null && row.violating_users > 0 }">{{ count(row.violating_users) }}</strong></template>
        </el-table-column>
        <el-table-column label="最近审计" min-width="175">
          <template #default="{ row }">{{ formatTime(row.last_run_at) }}</template>
        </el-table-column>
      </el-table>
    </section>

    <section class="panel">
      <div class="panel-head">
        <div><h3>自动处置统计</h3><p>只统计数据库采样中 action="cleanup" 的最终结果；指标缺失显示“未知”，不能据此判断没有处置动作。</p></div>
        <el-tag :type="summary.successful_cleanups != null && summary.successful_cleanups > 0 ? 'success' : 'info'">{{ summary.successful_cleanups == null ? '状态未知' : summary.successful_cleanups > 0 ? `成功 ${count(summary.successful_cleanups)} 次` : '暂无处置记录' }}</el-tag>
      </div>
      <el-table :data="nodes" border empty-text="暂未读取到登录节点指标">
        <el-table-column prop="cluster_code" label="集群" width="120" />
        <el-table-column prop="hostname" label="登录节点" min-width="150" />
        <el-table-column label="成功" width="90"><template #default="{ row }">{{ count(row.successful_cleanups) }}</template></el-table-column>
        <el-table-column label="失败" width="90"><template #default="{ row }">{{ count(row.failed_cleanups) }}</template></el-table-column>
        <el-table-column label="跳过" width="90"><template #default="{ row }">{{ count(row.skipped_cleanups) }}</template></el-table-column>
        <el-table-column label="最近处置结果" min-width="155">
          <template #default="{ row }">
            <el-tag v-if="row.last_cleanup_at" :type="resultTag(row.last_cleanup_result)">{{ resultText(row.last_cleanup_result) }}</el-tag>
            <span v-else>暂无</span>
          </template>
        </el-table-column>
        <el-table-column label="结果原因" min-width="190"><template #default="{ row }">{{ row.last_cleanup_at ? reasonText(row.last_cleanup_reason) : '-' }}</template></el-table-column>
        <el-table-column label="最近处置时间" min-width="175"><template #default="{ row }">{{ formatTime(row.last_cleanup_at) }}</template></el-table-column>
        <el-table-column label="最近成功时间" min-width="175"><template #default="{ row }">{{ formatTime(row.last_successful_cleanup_at) }}</template></el-table-column>
      </el-table>
    </section>

    <section class="panel">
      <div class="panel-head">
        <div><h3>当前违规用户</h3><p>仅在当前存在资源违规时显示；不展示完整命令行等敏感、高基数字段。</p></div>
        <el-tag :type="violations.length ? 'warning' : 'success'">{{ violations.length ? `${violations.length} 条` : '当前无违规' }}</el-tag>
      </div>
      <el-table :data="violations" border empty-text="当前没有检测到违规用户">
        <el-table-column prop="cluster_code" label="集群" width="120" />
        <el-table-column prop="hostname" label="登录节点" min-width="160" />
        <el-table-column prop="username" label="用户" min-width="145" />
        <el-table-column prop="uid" label="UID" width="105" />
        <el-table-column label="违规原因" min-width="150">
          <template #default="{ row }"><el-tag v-for="reason in row.reasons" :key="reason" type="warning" class="reason-tag">{{ reasonText(reason) }}</el-tag></template>
        </el-table-column>
        <el-table-column label="CPU" width="100"><template #default="{ row }">{{ percent(row.cpu_percent) }}</template></el-table-column>
        <el-table-column label="内存" width="100"><template #default="{ row }">{{ percent(row.memory_percent) }}</template></el-table-column>
        <el-table-column label="总进程" width="90"><template #default="{ row }">{{ count(row.total_process_count) }}</template></el-table-column>
        <el-table-column label="可处置" width="90"><template #default="{ row }">{{ count(row.actionable_process_count) }}</template></el-table-column>
        <el-table-column label="持续时间" width="125"><template #default="{ row }">{{ duration(row.duration_seconds) }}</template></el-table-column>
        <el-table-column label="采集时间" min-width="175"><template #default="{ row }">{{ formatTime(row.observed_at) }}</template></el-table-column>
      </el-table>

      <el-collapse v-if="processes.length" class="process-details">
        <el-collapse-item :title="`当前进程详情（已按用户和命令汇总，共 ${processes.length} 行）`" name="processes">
          <el-table :data="processes" border max-height="420">
            <el-table-column prop="cluster_code" label="集群" width="110" />
            <el-table-column prop="hostname" label="登录节点" min-width="145" />
            <el-table-column prop="username" label="用户" min-width="130" />
            <el-table-column prop="command" label="命令" min-width="260" show-overflow-tooltip />
            <el-table-column prop="process_count" label="相同进程数" width="105" />
            <el-table-column label="CPU（核）" width="110"><template #default="{ row }">{{ percent(row.cpu_core_percent) }}</template></el-table-column>
            <el-table-column label="主机 CPU" width="105"><template #default="{ row }">{{ percent(row.cpu_host_percent) }}</template></el-table-column>
            <el-table-column label="内存" width="100"><template #default="{ row }">{{ percent(row.memory_percent) }}</template></el-table-column>
            <el-table-column label="RSS" width="105"><template #default="{ row }">{{ bytes(row.rss_bytes) }}</template></el-table-column>
            <el-table-column label="采集时间" min-width="175"><template #default="{ row }">{{ formatTime(row.observed_at) }}</template></el-table-column>
          </el-table>
        </el-collapse-item>
      </el-collapse>
    </section>

    <section class="panel">
      <div class="panel-head">
        <div><h3>违规历史</h3><p>近 7 天数据库采样；同一用户连续违规且持续时间未重置的多次采样合并为一条。</p></div>
        <el-tag :type="data?.history_coverage_status === 'complete' ? 'success' : data?.history_coverage_status === 'partial' ? 'warning' : 'info'">采样覆盖：{{ coverageText(data?.history_coverage_status) }}</el-tag>
      </div>
      <p class="coverage-detail">期望采样间隔 {{ data?.history_expected_interval_seconds ?? '未知' }} 秒；窗口内最大采样间隔 {{ data ? duration(data.history_max_gap_seconds) : '未知' }}。所选窗口尚未被历史数据覆盖的首尾区间会单独说明。</p>
      <ul v-if="data?.history_coverage_reasons?.length" class="coverage-reasons"><li v-for="reason in data.history_coverage_reasons" :key="reason">{{ reason }}</li></ul>
      <div class="history-count"><el-tag type="info">{{ violationHistory.length }} 条合并记录</el-tag></div>
      <el-table :data="violationHistory" border max-height="520" empty-text="近 7 天暂无违规记录">
        <el-table-column prop="cluster_code" label="集群" width="110" />
        <el-table-column prop="hostname" label="登录节点" min-width="145" />
        <el-table-column prop="username" label="用户" min-width="125" />
        <el-table-column label="时间范围" min-width="235"><template #default="{ row }">{{ timeRange(row.started_at, row.ended_at) }}</template></el-table-column>
        <el-table-column label="原因" min-width="145"><template #default="{ row }"><el-tag v-for="reason in row.reasons" :key="reason" type="warning" class="reason-tag">{{ reasonText(reason) }}</el-tag></template></el-table-column>
        <el-table-column label="最高 CPU" width="105"><template #default="{ row }">{{ percent(row.max_cpu_percent) }}</template></el-table-column>
        <el-table-column label="最高内存" width="105"><template #default="{ row }">{{ percent(row.max_memory_percent) }}</template></el-table-column>
        <el-table-column label="进程峰值" width="125"><template #default="{ row }">{{ count(row.max_total_processes) }} / {{ count(row.max_actionable_processes) }}</template></el-table-column>
        <el-table-column label="最长持续" width="115"><template #default="{ row }">{{ historyDuration(row.max_duration_seconds) }}</template></el-table-column>
        <el-table-column label="处置状态" width="120">
          <template #default="{ row }"><el-tag :type="row.handled_at ? 'success' : 'info'">{{ row.handled_at ? '已自动处置' : '违规记录' }}</el-tag></template>
        </el-table-column>
      </el-table>
    </section>

    <section class="panel">
      <div class="panel-head">
        <div><h3>自动处置记录</h3><p>由最近动作时间指标的历史变化生成，仅展示节点、时间和最终处理结果。</p></div>
        <el-tag :type="cleanupHistory.length ? 'success' : 'info'">{{ cleanupHistory.length ? `${cleanupHistory.length} 条` : '暂无处置记录' }}</el-tag>
      </div>
      <el-table :data="cleanupHistory" border empty-text="更新后暂无自动处置动作">
        <el-table-column prop="cluster_code" label="集群" width="120" />
        <el-table-column prop="hostname" label="登录节点" min-width="160" />
        <el-table-column label="处置时间" min-width="175"><template #default="{ row }">{{ formatTime(row.action_at) }}</template></el-table-column>
        <el-table-column label="最终结果" width="120"><template #default="{ row }"><el-tag :type="resultTag(row.result)">{{ resultText(row.result) }}</el-tag></template></el-table-column>
        <el-table-column label="结果原因" min-width="200"><template #default="{ row }">{{ reasonText(row.reason) }}</template></el-table-column>
      </el-table>
    </section>

    <el-alert
      title="自动处置数据口径"
      description="成功处置只认 action=cleanup、result=success。违规历史由用户指标的连续采样合并；当同一节点的处置时间窗口内只有一个违规事件时标记为已自动处置，多用户并发时不强行归属。"
      type="info"
      show-icon
      :closable="false"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, defineComponent, h, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ElMessage, ElProgress } from 'element-plus'
import { getLoginNodeGovernance, type LoginNodeGovernanceNode, type LoginNodeGovernanceResponse, type LoginNodeGovernanceSummary } from '../api/loginNodeGovernance'

const props = withDefaults(defineProps<{ clusterId?: number; active?: boolean; refreshSeconds?: number }>(), {
  active: true,
  refreshSeconds: 0,
})
const emptySummary = (): LoginNodeGovernanceSummary => ({ node_count: 0, healthy_node_count: 0, unknown_status_nodes: 0, auto_cleanup_nodes: 0, observe_only_nodes: 0, unknown_mode_nodes: 0, violating_users: null, max_cpu_percent: null, max_memory_percent: null, successful_cleanups: null, failed_cleanups: null, skipped_cleanups: null, last_cleanup_result: '', last_cleanup_reason: '' })
const data = ref<LoginNodeGovernanceResponse>()
const loading = ref(false)
let timer: ReturnType<typeof setInterval> | undefined
const summary = computed(() => data.value?.summary || emptySummary())
const nodes = computed(() => data.value?.nodes || [])
const violations = computed(() => data.value?.violations || [])
const processes = computed(() => data.value?.processes || [])
const violationHistory = computed(() => data.value?.violation_history || [])
const cleanupHistory = computed(() => data.value?.cleanup_history || [])

const MetricProgress = defineComponent({
  name: 'MetricProgress',
  props: { value: { type: Number, default: null }, threshold: { type: Number, default: null } },
  setup(props) {
    return () => props.value == null
      ? h('div', { class: 'metric-progress unknown' }, [h('span', '未知'), h('small', `阈值 ${percent(props.threshold)}`)])
      : h('div', { class: 'metric-progress' }, [
          h('div', { class: 'metric-values' }, [h('span', percent(props.value)), h('small', `阈值 ${percent(props.threshold)}`)]),
          h(ElProgress, { percentage: Math.min(100, Math.max(0, props.value)), showText: false, strokeWidth: 7, status: props.threshold != null && props.threshold > 0 && props.value >= props.threshold ? 'exception' : 'success' }),
        ])
  },
})

async function reload() {
  if (!props.active) return
  loading.value = true
  try {
    data.value = await getLoginNodeGovernance(props.clusterId)
    if (data.value.status === 'degraded') ElMessage.warning(data.value.message || '部分数据源查询失败')
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '加载登录节点治理数据失败')
  } finally { loading.value = false }
}
function percent(value?: number | null) { return value == null ? '未知' : `${Number(value).toFixed(1)}%` }
function count(value?: number | null) { return value == null ? '未知' : Math.round(Number(value)).toLocaleString('zh-CN') }
function formatTime(value?: string) { return value ? new Date(value).toLocaleString('zh-CN', { hour12: false }) : '-' }
function timeRange(start?: string, end?: string) { if (!start) return '-'; const left = formatTime(start); const right = formatTime(end); return left === right ? left : `${left} 至 ${right}` }
function duration(seconds?: number | null) { if (seconds == null) return '未知'; const value = Number(seconds); if (value < 60) return `${Math.round(value)} 秒`; if (value < 3600) return `${Math.round(value / 60)} 分钟`; return `${(value / 3600).toFixed(1)} 小时` }
function historyDuration(seconds?: number | null) { return seconds == null ? '未知' : Number(seconds) > 0 ? duration(seconds) : '首次检测' }
function bytes(value?: number | null) { if (value == null) return '未知'; const size = Number(value); if (size < 1024) return `${size.toFixed(0)} B`; if (size < 1024 ** 2) return `${(size / 1024).toFixed(1)} KB`; if (size < 1024 ** 3) return `${(size / 1024 ** 2).toFixed(1)} MB`; return `${(size / 1024 ** 3).toFixed(1)} GB` }
function scriptText(status: string) { return ({ healthy: '运行正常', stale: '数据延迟', offline: '疑似停跑', unknown: '状态未知' } as Record<string, string>)[status] || status }
function scriptTag(status: string) { return ({ healthy: 'success', stale: 'warning', offline: 'danger', unknown: 'info' } as Record<string, 'success' | 'warning' | 'danger' | 'info'>)[status] || 'info' }
function modeText(row: LoginNodeGovernanceNode) { if (row.audit_enabled == null) return '未知'; if (!row.audit_enabled) return '审计未启用'; if (row.action_mode === 'kill') return '自动清理'; if (row.action_mode === 'log') return '仅记录'; return row.action_mode || '未知' }
function coverageText(status?: string) { return ({ complete: '完整', partial: '部分', unknown: '未知' } as Record<string, string>)[status || ''] || '未知' }
function reasonText(reason: string) { return ({ user_cpu: 'CPU 使用超限', user_mem: '内存使用超限', process_cpu: '进程 CPU 超限', process_mem: '进程内存超限', signal_sent: '信号已发送', exited_after_term: 'TERM 后已退出', verified_gone_after_kill: 'KILL 后确认退出', survived_sigkill: 'SIGKILL 后仍存在', identity_changed: '进程身份已变化', command_now_exempt: '命令属于保护范围' } as Record<string, string>)[reason] || reason || '-' }
function resultText(result?: string) { return ({ success: '成功', failed: '失败', skipped: '已跳过' } as Record<string, string>)[result || ''] || result || '未知' }
function resultTag(result?: string) { return ({ success: 'success', failed: 'danger', skipped: 'warning' } as Record<string, 'success' | 'warning' | 'danger' | 'info'>)[result || ''] || 'info' }

function resetTimer() {
  if (timer) clearInterval(timer)
  timer = undefined
  if (!props.active || props.refreshSeconds < 1) return
  timer = setInterval(() => { if (!loading.value) reload() }, props.refreshSeconds * 1000)
}

watch(() => [props.active, props.clusterId] as const, ([active], previous) => {
  resetTimer()
  if (active && (!previous || !previous[0] || props.clusterId !== previous[1])) reload()
})
watch(() => props.refreshSeconds, resetTimer)
onMounted(() => { if (props.active) reload(); resetTimer() })
onBeforeUnmount(() => { if (timer) clearInterval(timer) })
</script>

<style scoped>
.governance-panel{display:grid;gap:20px;padding-top:8px}.section-header{display:flex;align-items:flex-start;justify-content:space-between;gap:20px}.section-header h3{margin:0;color:#172033}.section-header p,.panel-head p{margin:5px 0 0;color:#6b7280}.summary-grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:14px}.summary-card{padding:20px;border:1px solid #e3e8ef;border-radius:14px;background:#fff;box-shadow:0 8px 24px rgba(31,45,61,.05)}.summary-card span,.summary-card small{display:block;color:#6b7280}.summary-card strong{display:block;margin:7px 0;color:#172033;font-size:28px;line-height:1.2}.summary-card strong.time-value{font-size:18px}.summary-card.primary strong{color:#2563eb}.summary-card.warning strong,.danger{color:#dc2626}.panel{padding:20px;border:1px solid #e3e8ef;border-radius:14px;background:#fff}.panel-head{display:flex;justify-content:space-between;align-items:flex-start;gap:20px;margin-bottom:16px}.panel-head h3{margin:0}.panel-head>span{color:#6b7280;font-size:13px}.metric-values{display:flex;justify-content:space-between;margin-bottom:5px}.metric-values small,.coverage-detail{color:#6b7280}.coverage-reasons{margin:4px 0 14px;padding-left:20px;color:#b45309}.history-count{display:flex;justify-content:flex-end;margin-bottom:12px}.metric-progress.unknown{display:flex;justify-content:space-between;color:#6b7280}.metric-progress.unknown small{color:#9ca3af}.reason-tag{margin-right:5px}.process-details{margin-top:18px}@media(max-width:1000px){.summary-grid{grid-template-columns:1fr 1fr}}@media(max-width:620px){.summary-grid{grid-template-columns:1fr}.section-header{flex-direction:column}}
</style>
