<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">数据分析</h1>
        <p class="page-subtitle">{{ dashboard?.description || '基于平台归档数据进行聚合、排行和分布分析' }}</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="loadDashboard">刷新</el-button>
    </div>

    <section class="analysis-toolbar panel">
      <div class="analysis-toolbar__controls">
        <label class="analysis-filter analysis-filter--cluster">
          <span class="analysis-filter__label">分析集群</span>
          <el-select v-model="clusterID" placeholder="选择集群" filterable class="cluster-select" @change="loadDashboard">
            <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id">
              <span>{{ cluster.name }}</span>
              <span class="option-code">{{ cluster.code }}</span>
            </el-option>
          </el-select>
        </label>
        <label class="analysis-filter analysis-filter--template">
          <span class="analysis-filter__label">分析视图</span>
          <el-select v-model="templateKey" placeholder="分析模板" class="template-select" @change="handleTemplateChange">
            <el-option v-for="template in templates" :key="template.key" :label="template.title" :value="template.key" />
          </el-select>
        </label>
        <div class="analysis-filter analysis-filter--range">
          <span class="analysis-filter__label">统计周期</span>
          <el-segmented v-model="range" :options="rangeOptions" />
        </div>
        <label v-if="isAlertEffectTemplate" class="analysis-filter analysis-filter--custom">
          <span class="analysis-filter__label">自定义时间</span>
          <el-date-picker
            v-model="customTimeRange"
            type="datetimerange"
            class="analysis-time-picker"
            start-placeholder="开始时间"
            end-placeholder="结束时间"
            range-separator="至"
            :disabled-date="disableFutureDate"
            @change="handleCustomTimeRangeChange"
          />
        </label>
      </div>
      <div class="analysis-toolbar__meta">
        <span><i class="analysis-meta-dot analysis-meta-dot--primary"></i>{{ dashboard?.title || '正在加载分析视图' }}</span>
        <span>数据范围 {{ formatTime(dashboard?.from) }} — {{ formatTime(dashboard?.to) }}</span>
        <span class="analysis-cache-state">{{ dashboard?.cache_hit ? '缓存结果' : '实时刷新' }}{{ dashboard?.cached_at ? ` · ${formatTime(dashboard.cached_at)}` : '' }}</span>
      </div>
    </section>

    <template v-if="isAlertEffectTemplate">
      <section class="analysis-section" v-loading="loading">
        <div class="analysis-section__heading">
          <div>
            <h2>效果总览</h2>
            <p>管理员快速判断异常影响、通知可靠性和处置结果。</p>
          </div>
          <el-tag effect="plain">{{ selectedRangeLabel }}</el-tag>
        </div>
        <div class="analysis-kpi-grid">
          <article v-for="panel in alertOverviewPanels" :key="panel.key" class="analysis-kpi-card" :class="`analysis-kpi-card--${statTone(panel)}`">
            <div class="analysis-kpi-card__title">{{ panel.title }}</div>
            <div v-if="panel.rows.length" class="analysis-kpi-card__value">
              {{ statDisplayValue(panel) }}
            </div>
            <div v-else class="analysis-kpi-card__value analysis-kpi-card__value--empty">-</div>
            <div v-if="panel.rows.length" class="analysis-kpi-card__comparison" :class="`analysis-kpi-card__comparison--${statComparison(panel).tone}`">
              {{ statComparison(panel).text }}
            </div>
            <div class="analysis-kpi-card__context">{{ statContext(panel) }}</div>
            <div class="analysis-kpi-card__description">{{ panel.description }}</div>
          </article>
        </div>
      </section>

      <section class="analysis-section" v-loading="loading">
        <div class="analysis-section__heading">
          <div>
            <h2>告警与恢复</h2>
            <p>查看异常构成、通知负载和通知后的恢复效率。</p>
          </div>
        </div>
        <div class="analysis-grid">
          <article v-for="panel in alertOperationsPanels" :key="panel.key" class="analysis-panel" :class="{ 'analysis-panel--trend': panel.visualization === 'line' }">
            <div class="analysis-panel__header">
              <div>
                <div class="analysis-panel__title">{{ panel.title }}</div>
                <div class="analysis-panel__meta">{{ panel.description }}</div>
              </div>
              <div class="analysis-panel__summary">{{ formatPanelSummary(panel) }}</div>
            </div>
            <AnalysisChart v-if="panel.rows.length" :panel="panel" />
            <el-empty v-else :description="safeMetricMessage(panel.message) || '暂无数据'" :image-size="72" />
          </article>
        </div>
      </section>

      <section class="analysis-section" v-loading="loading">
        <div class="analysis-section__heading">
          <div>
            <h2>用户影响</h2>
            <p>同时观察异常作业比例与异常持续时间；覆盖不足时会列出未能在当前作业或历史记录中匹配的告警作业 ID 数，不将缺失记录推断为正常。</p>
          </div>
        </div>
        <div v-if="alertUserChangePanel" class="user-change-panel analysis-panel">
          <div class="analysis-panel__header">
            <div>
              <div class="analysis-panel__title">{{ alertUserChangePanel.title }}</div>
              <div class="analysis-panel__meta">{{ alertUserChangePanel.description }}</div>
            </div>
            <div class="analysis-panel__summary">共 {{ alertUserChangePanel.rows.length }} 位用户</div>
          </div>
          <div class="user-change-summary">
            <div><span>本期受影响</span><strong>{{ userChangeCounts.affected }}</strong></div>
            <div><span>已恢复</span><strong>{{ userChangeCounts.recovered }}</strong></div>
            <div><span>异常减少</span><strong>{{ userChangeCounts.improved }}</strong></div>
            <div><span>新增异常</span><strong>{{ userChangeCounts.new }}</strong></div>
            <div><span>基线或覆盖不足</span><strong>{{ userChangeCounts.needsReview }}</strong></div>
            <div><span>本期告警作业未匹配记录</span><strong>{{ formatNumber(userChangeCounts.currentMissingJobs, 0) }}</strong></div>
          </div>
          <div class="user-change-table-wrap">
            <el-table :data="paginatedUserChanges" size="small" stripe border class="user-change-table">
              <el-table-column prop="label" label="用户" min-width="120" show-overflow-tooltip />
              <el-table-column label="变化状态" width="98" align="center">
                <template #default="{ row }"><el-tag size="small" effect="light" :type="userChangeTagType(row)">{{ userChangeLabel(row) }}</el-tag></template>
              </el-table-column>
              <el-table-column label="上一周期" min-width="170">
                <template #default="{ row }">{{ userPeriodText(row, 'previous') }}</template>
              </el-table-column>
              <el-table-column label="本周期" min-width="170">
                <template #default="{ row }">{{ userPeriodText(row, 'current') }}</template>
              </el-table-column>
              <el-table-column label="异常数变化" width="110" align="right" header-align="right">
                <template #default="{ row }"><span :class="changeValueClass(numberField(row, 'abnormal_job_delta'), false)">{{ signedNumber(numberField(row, 'abnormal_job_delta'), 0) }}</span></template>
              </el-table-column>
              <el-table-column label="异常率变化" width="116" align="right" header-align="right">
                <template #default="{ row }"><span :class="userRateDeltaClass(row)">{{ userRateDeltaText(row) }}</span></template>
              </el-table-column>
            </el-table>
          </div>
          <el-pagination
            v-if="alertUserChangePanel.rows.length > userChangePageSize"
            v-model:current-page="userChangePage"
            background
            layout="prev, pager, next"
            :page-size="userChangePageSize"
            :total="alertUserChangePanel.rows.length"
            class="analysis-pagination"
          />
        </div>
        <article v-if="alertCoverageReasonPanel" class="analysis-panel coverage-reasons-panel">
          <div class="analysis-panel__header">
            <div>
              <div class="analysis-panel__title">{{ alertCoverageReasonPanel.title }}</div>
              <div class="analysis-panel__meta">{{ alertCoverageReasonPanel.description }} {{ clusterID ? `集群 ID ${clusterID} · ${range}` : '' }}</div>
            </div>
            <div class="analysis-panel__summary">未匹配 {{ formatNumber(alertCoverageReasonPanel.summary.total, 0) }} 个用户-作业组合</div>
          </div>
          <el-table v-if="alertCoverageReasonPanel.rows.length" :data="alertCoverageReasonPanel.rows" size="small" stripe border>
            <el-table-column label="原因" min-width="230"><template #default="{ row }">{{ coverageReasonLabel(row.label) }}</template></el-table-column>
            <el-table-column label="统计周期" width="110"><template #default="{ row }">{{ row.fields?.period_label || '-' }}</template></el-table-column>
            <el-table-column label="用户-作业组合" width="135" align="right"><template #default="{ row }">{{ formatNumber(row.fields?.alert_job_user_pairs, 0) }}</template></el-table-column>
            <el-table-column label="不同作业 ID" width="120" align="right"><template #default="{ row }">{{ formatNumber(row.fields?.distinct_job_ids, 0) }}</template></el-table-column>
            <el-table-column label="占缺口" width="100" align="right"><template #default="{ row }">{{ formatNumber(row.fields?.percentage, 2) }}%</template></el-table-column>
            <el-table-column label="已识别用户" width="100" align="right"><template #default="{ row }">{{ formatNumber(row.fields?.affected_users, 0) }}</template></el-table-column>
            <el-table-column label="告警时间范围" min-width="310"><template #default="{ row }">{{ formatTime(row.fields?.first_alert_at) }} — {{ formatTime(row.fields?.last_alert_at) }}</template></el-table-column>
          </el-table>
          <el-empty v-else :description="safeMetricMessage(alertCoverageReasonPanel.message) || '当前周期没有未匹配的用户告警作业'" :image-size="64" />
          <p class="coverage-reasons-note">“无保留记录，原因未知”只表示当前可查询表中没有关联记录；不能单独据此断言作业从未采集或已被清理。</p>
        </article>
        <div class="analysis-grid analysis-grid--user-rankings">
          <article v-for="panel in alertUserPanels" :key="panel.key" class="analysis-panel">
            <div class="analysis-panel__header">
              <div>
                <div class="analysis-panel__title">{{ panel.title }}</div>
                <div class="analysis-panel__meta">{{ panel.description }}</div>
              </div>
              <div class="analysis-panel__summary">{{ panel.rows.length }} 位用户</div>
            </div>
            <AnalysisChart v-if="panel.rows.length" :panel="panel" />
            <el-empty v-else :description="safeMetricMessage(panel.message) || '暂无数据'" :image-size="72" />
          </article>
        </div>
      </section>
    </template>

    <template v-else>
      <section v-if="isJobAnalysisTemplate" class="analysis-section" v-loading="loading">
        <div class="analysis-section__heading">
          <div>
            <h2>当前作业状态</h2>
            <p>以下数据为实时状态，不受上方统计周期影响。</p>
          </div>
          <el-tag effect="plain">实时</el-tag>
        </div>
        <div class="job-summary-grid">
          <article v-for="item in jobSummaryCards" :key="item.label" class="job-summary-card">
            <span>{{ item.label }}</span>
            <strong>{{ item.value }}</strong>
            <small>{{ item.note }}</small>
          </article>
        </div>
      </section>

      <section v-for="section in jobAnalysisSections" :key="section.key" class="analysis-section" v-loading="loading">
        <div class="analysis-section__heading">
          <div>
            <h2>{{ section.title }}</h2>
            <p>{{ section.description }}</p>
          </div>
        </div>
        <div class="analysis-grid" :class="{ 'analysis-grid--tables': section.key === 'efficiency' }">
          <article v-for="panel in section.panels" :key="panel.key" class="analysis-panel" :class="{ 'analysis-panel--wide': panel.visualization === 'table' }">
            <div class="analysis-panel__header">
              <div>
                <div class="analysis-panel__title">{{ panel.title }}</div>
                <div class="analysis-panel__meta">{{ panel.description || panelScopeText(panel) }}</div>
              </div>
              <div class="analysis-panel__summary">{{ formatPanelSummary(panel) }}</div>
            </div>
            <el-table v-if="panel.visualization === 'table' && panel.rows.length" :data="paginatedPanelRows(panel)" size="small" stripe border class="analysis-table" @row-click="openPanelRow(panel, $event)">
              <el-table-column prop="label" label="作业 ID" min-width="110" sortable />
              <el-table-column label="用户" min-width="120" sortable><template #default="{ row }">{{ rowField(row, 'user') || '-' }}</template></el-table-column>
              <el-table-column label="分区" min-width="130" sortable><template #default="{ row }">{{ rowField(row, 'partition') || '-' }}</template></el-table-column>
              <el-table-column :label="averageColumnTitle(panel)" min-width="130" sortable><template #default="{ row }">{{ formatAnalysisValue(row.value, panel.unit) }}</template></el-table-column>
              <el-table-column label="最小/最大" min-width="130"><template #default="{ row }">{{ formatAnalysisValue(numberField(row, 'min'), panel.unit) }} / {{ formatAnalysisValue(numberField(row, 'max'), panel.unit) }}</template></el-table-column>
              <el-table-column label="最近值" min-width="110" sortable><template #default="{ row }">{{ formatAnalysisValue(numberField(row, 'latest'), panel.unit) }}</template></el-table-column>
              <el-table-column label="运行时长" min-width="120" sortable><template #default="{ row }">{{ formatDuration(numberField(row, 'elapsed')) }}</template></el-table-column>
              <el-table-column label="连续持续" min-width="120" sortable><template #default="{ row }">{{ formatDuration(numberField(row, 'sustained_seconds')) }}</template></el-table-column>
              <el-table-column label="样本数" min-width="90" sortable><template #default="{ row }">{{ rowField(row, 'samples') || 0 }}</template></el-table-column>
              <el-table-column label="采样窗口" min-width="260"><template #default="{ row }">{{ formatTime(String(rowField(row, 'first_seen') || '')) }} - {{ formatTime(String(rowField(row, 'last_seen') || '')) }}</template></el-table-column>
            </el-table>
            <el-pagination
              v-if="panel.visualization === 'table' && panel.rows.length > analysisTablePageSize"
              v-model:current-page="tablePages[panel.key]"
              background layout="prev, pager, next" :page-size="analysisTablePageSize" :total="panel.rows.length"
              class="analysis-pagination"
            />
            <AnalysisChart v-else-if="panel.rows.length" :panel="chartPanel(panel)" />
            <el-empty v-else :description="safeMetricMessage(panel.message) || '暂无数据'" :image-size="72" />
          </article>
        </div>
      </section>
    </template>

    <section v-if="isAlertEffectTemplate" class="analysis-detail panel" v-loading="detailsLoading">
      <div class="analysis-detail__header">
        <div>
          <div class="analysis-detail__title">告警效果明细</div>
          <div class="analysis-detail__meta">按当前集群和时间范围分页展示具体对象、用户、通知和未恢复记录。</div>
        </div>
        <div class="analysis-detail__badges">
          <el-tag type="info" effect="plain">{{ detailTotal }} 条记录</el-tag>
          <el-tag v-if="detailUserFilter" closable @close="clearDetailUserFilter">用户：{{ detailUserFilter }}</el-tag>
        </div>
      </div>
      <el-tabs v-model="detailKind" @tab-change="handleDetailTabChange">
        <el-tab-pane label="节点异常" name="nodes" />
        <el-tab-pane label="用户异常" name="users" />
        <el-tab-pane label="作业异常" name="jobs" />
        <el-tab-pane label="通知汇总" name="notifications" />
        <el-tab-pane label="未恢复" name="unresolved" />
      </el-tabs>
      <div class="analysis-detail-table-wrap">
        <el-table :data="detailRows" size="small" stripe border max-height="560" class="analysis-detail-table">
          <template v-if="detailKind === 'nodes'">
            <el-table-column prop="node" label="节点" min-width="95" />
            <el-table-column prop="alert_count" label="异常" width="72" sortable align="right" header-align="right" />
            <el-table-column prop="notification_count" label="通知" width="72" sortable align="right" header-align="right" />
            <el-table-column prop="last_rule_name" label="最近类型" min-width="135" show-overflow-tooltip />
            <el-table-column label="首次异常" width="138"><template #default="{ row }">{{ compactTime(row.first_fired_at) }}</template></el-table-column>
            <el-table-column label="最近异常周期" width="138"><template #default="{ row }">{{ compactTime(row.last_fired_at) }}</template></el-table-column>
            <el-table-column label="累计告警时长" width="108" align="right" header-align="right"><template #default="{ row }">{{ formatDuration(Number(row.approx_duration_seconds)) }}</template></el-table-column>
            <el-table-column label="状态" width="84" align="center">
              <template #default="{ row }"><el-tag size="small" effect="light" :type="statusTagType(row.status)">{{ statusText(row.status) }}</el-tag></template>
            </el-table-column>
          </template>
          <template v-else-if="detailKind === 'users'">
            <el-table-column prop="user" label="用户" width="86" show-overflow-tooltip />
            <el-table-column label="作业基数" width="76" sortable align="right" header-align="right"><template #default="{ row }">{{ row.coverage_complete ? row.total_jobs : `≥ ${row.total_jobs}` }}</template></el-table-column>
            <el-table-column prop="abnormal_jobs" label="异常" width="58" sortable align="right" header-align="right" />
            <el-table-column label="异常率" width="86" sortable align="right" header-align="right"><template #default="{ row }">{{ row.coverage_complete ? formatAnalysisValue(row.abnormal_rate, '%') : '覆盖不足' }}</template></el-table-column>
            <el-table-column label="异常时占" width="88" sortable align="right" header-align="right"><template #default="{ row }">{{ row.runtime_covered ? formatAnalysisValue(Number(row.abnormal_time_ratio), '%') : '-' }}</template></el-table-column>
            <el-table-column prop="notification_count" label="通知" width="58" sortable align="right" header-align="right" />
            <el-table-column prop="resolved_alerts" label="恢复" width="58" sortable align="right" header-align="right" />
            <el-table-column prop="unresolved_alerts" label="未恢复" width="68" sortable align="right" header-align="right" />
            <el-table-column label="平均恢复" width="90" align="right" header-align="right"><template #default="{ row }">{{ formatDuration(Number(row.avg_recovery_seconds)) }}</template></el-table-column>
            <el-table-column label="最近异常周期" min-width="126"><template #default="{ row }">{{ compactTime(row.last_fired_at) }}</template></el-table-column>
            <el-table-column label="操作" width="66" align="center">
              <template #default="{ row }">
                <el-button link type="primary" @click="showUserJobs(row.user)">作业</el-button>
              </template>
            </el-table-column>
          </template>
          <template v-else-if="detailKind === 'jobs'">
            <el-table-column prop="job_id" label="作业 ID" width="82" show-overflow-tooltip />
            <el-table-column prop="user" label="用户" width="82" show-overflow-tooltip />
            <el-table-column prop="rule_name" label="告警类型" min-width="82" show-overflow-tooltip />
            <el-table-column prop="partition" label="分区" width="108" show-overflow-tooltip />
            <el-table-column prop="alert_count" label="告警周期" width="78" sortable align="right" header-align="right" />
            <el-table-column label="异常时占" width="88" sortable align="right" header-align="right"><template #default="{ row }">{{ row.runtime_covered ? formatAnalysisValue(Number(row.abnormal_time_ratio), '%') : '-' }}</template></el-table-column>
            <el-table-column prop="notification_count" label="通知" width="54" sortable align="right" header-align="right" />
            <el-table-column label="首次异常" width="126"><template #default="{ row }">{{ compactTime(row.first_fired_at) }}</template></el-table-column>
            <el-table-column label="最近异常周期" width="126"><template #default="{ row }">{{ compactTime(row.last_fired_at) }}</template></el-table-column>
            <el-table-column label="恢复耗时" width="82" align="right" header-align="right"><template #default="{ row }">{{ formatDuration(Number(row.recovery_seconds)) }}</template></el-table-column>
            <el-table-column label="状态" width="84" align="center">
              <template #default="{ row }"><el-tag size="small" effect="light" :type="statusTagType(row.status)">{{ statusText(row.status) }}</el-tag></template>
            </el-table-column>
          </template>
          <template v-else-if="detailKind === 'notifications'">
            <el-table-column prop="recipient_key" label="接收对象" min-width="160" show-overflow-tooltip />
            <el-table-column prop="channel_type" label="通道" width="90" />
            <el-table-column prop="delivery_count" label="通知" width="72" sortable align="right" header-align="right" />
            <el-table-column label="关联告警" width="78" sortable align="right" header-align="right"><template #default="{ row }">{{ Number(row.alert_count || 0) > 0 ? row.alert_count : '-' }}</template></el-table-column>
            <el-table-column prop="success_count" label="成功" width="66" sortable align="right" header-align="right" />
            <el-table-column prop="failed_count" label="失败" width="66" sortable align="right" header-align="right" />
            <el-table-column label="首次发送" width="138"><template #default="{ row }">{{ compactTime(row.first_sent_at) }}</template></el-table-column>
            <el-table-column label="最近发送" width="138"><template #default="{ row }">{{ compactTime(row.last_sent_at) }}</template></el-table-column>
          </template>
          <template v-else>
            <el-table-column prop="object_key" label="对象" width="86" show-overflow-tooltip />
            <el-table-column prop="user" label="用户" min-width="85" show-overflow-tooltip />
            <el-table-column prop="rule_name" label="告警类型" min-width="130" show-overflow-tooltip />
            <el-table-column label="级别" width="82" align="center">
              <template #default="{ row }"><el-tag size="small" effect="light" :type="severityTagType(row.severity)">{{ severityText(row.severity) }}</el-tag></template>
            </el-table-column>
            <el-table-column label="首次异常" width="126"><template #default="{ row }">{{ compactTime(row.first_fired_at) }}</template></el-table-column>
            <el-table-column label="已持续" width="74" align="right" header-align="right"><template #default="{ row }">{{ formatDuration(Number(row.duration_seconds)) }}</template></el-table-column>
            <el-table-column prop="notification_count" label="通知" width="66" sortable align="right" header-align="right" />
            <el-table-column label="最近通知" width="126"><template #default="{ row }">{{ compactTime(row.last_notified_at) }}</template></el-table-column>
            <el-table-column label="状态" width="84" align="center">
              <template #default="{ row }"><el-tag size="small" effect="light" :type="statusTagType(row.status)">{{ statusText(row.status) }}</el-tag></template>
            </el-table-column>
          </template>
        </el-table>
      </div>
      <div class="pagination-row">
        <el-pagination
          v-model:current-page="detailPage"
          :page-size="detailPageSize"
          :total="detailTotal"
          layout="prev, pager, next, total"
          @current-change="loadAlertEffectDetails"
        />
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getClusters, type ClusterItem } from '../api/assets'
import { getAlertEffectDetails, getAnalysisDashboard, getAnalysisTemplates, type AnalysisDashboard, type AnalysisPanelResult, type AnalysisTemplate } from '../api/analysis'
import AnalysisChart from '../components/analysis/AnalysisChart.vue'
import { formatNumber } from '../utils/format'
import { safeMetricMessage } from '../utils/displayErrors'

const analysisClusterStorageKey = 'ops.analysis.cluster_id'
const analysisTemplateStorageKey = 'ops.analysis.template'
const analysisRangeStorageKey = 'ops.analysis.range'
const analysisCustomRangeStorageKey = 'ops.analysis.custom_range'
const loading = ref(false)
const router = useRouter()
const clusters = ref<ClusterItem[]>([])
const templates = ref<AnalysisTemplate[]>([])
const clusterID = ref<number>()
const templateKey = ref(storedString(analysisTemplateStorageKey, ''))
const range = ref(storedString(analysisRangeStorageKey, '7d'))
const customTimeRange = ref<[Date, Date] | null>(storedDateRange(analysisCustomRangeStorageKey))
const dashboard = ref<AnalysisDashboard | null>(null)
const tablePages = ref<Record<string, number>>({})
const analysisTablePageSize = 20
const defaultRangeOptions = [
  { label: '1h', value: '1h' },
  { label: '6h', value: '6h' },
  { label: '24h', value: '24h' },
  { label: '7d', value: '7d' },
  { label: '30d', value: '30d' },
]
const alertEffectRangeOptions = [
  { label: '近7天', value: '7d' },
  { label: '近1个月', value: '30d' },
  { label: '近3个月', value: '90d' },
  { label: '近半年', value: '180d' },
  { label: '近1年', value: '365d' },
  { label: '全部历史', value: 'all' },
]
const detailsLoading = ref(false)
const detailKind = ref('users')
const detailRows = ref<Record<string, unknown>[]>([])
const detailPage = ref(1)
const detailPageSize = 20
const detailTotal = ref(0)
const detailUserFilter = ref('')
const userChangePage = ref(1)
const userChangePageSize = 15

const dashboardPanels = computed(() => dashboard.value?.panels || [])
const isAlertEffectTemplate = computed(() => templateKey.value === 'alert-effect-analysis')
const isJobAnalysisTemplate = computed(() => templateKey.value === 'job-analysis-default')
const rangeOptions = computed(() => isAlertEffectTemplate.value ? alertEffectRangeOptions : defaultRangeOptions)
const alertOverviewPanels = computed(() => dashboardPanels.value.filter((panel) => panel.section === 'overview'))
const alertOperationsPanels = computed(() => dashboardPanels.value.filter((panel) => panel.section === 'operations'))
const alertUserChangePanel = computed(() => dashboardPanels.value.find((panel) => panel.key === 'user_change'))
const alertCoverageReasonPanel = computed(() => dashboardPanels.value.find((panel) => panel.key === 'user_coverage_reasons'))
const alertUserPanels = computed(() => dashboardPanels.value.filter((panel) => panel.section === 'users' && !['user_change', 'user_coverage_reasons'].includes(panel.key)))
const paginatedUserChanges = computed(() => {
  const rows = alertUserChangePanel.value?.rows || []
  const start = (userChangePage.value - 1) * userChangePageSize
  return rows.slice(start, start + userChangePageSize)
})
const userChangeCounts = computed(() => {
  const rows = alertUserChangePanel.value?.rows || []
  const category = (row: AnalysisPanelResult['rows'][number]) => String(row.fields?.category || '')
  return {
    affected: rows.filter((row) => Number(row.fields?.current_abnormal_jobs || 0) > 0).length,
    recovered: rows.filter((row) => category(row) === 'recovered').length,
    improved: rows.filter((row) => category(row) === 'improved').length,
    new: rows.filter((row) => category(row) === 'new').length,
    needsReview: rows.filter((row) => ['baseline_unavailable', 'coverage_incomplete'].includes(category(row))).length,
    currentMissingJobs: rows.reduce((total, row) => total + Number(row.fields?.current_missing_jobs || 0), 0),
  }
})
const jobSummaryCards = computed(() => {
  const statePanel = dashboardPanels.value.find((panel) => panel.key === 'current_state_distribution')
  const cpuPanel = dashboardPanels.value.find((panel) => panel.key === 'current_user_cpu')
  const stateValue = (states: string[]) => statePanel?.rows
    .filter((row) => states.includes(String(row.label || '').toUpperCase()))
    .reduce((total, row) => total + Number(row.value || 0), 0) || 0
  const active = statePanel?.rows.reduce((total, row) => total + Number(row.value || 0), 0) || 0
  const running = stateValue(['RUNNING', 'R'])
  const pending = stateValue(['PENDING', 'PD', 'WAITING'])
  return [
    { label: '当前活跃作业', value: formatNumber(active, 0), note: '当前纳入监控的全部作业' },
    { label: '运行中', value: formatNumber(running, 0), note: active > 0 ? `占活跃作业 ${formatNumber(running / active * 100, 1)}%` : '暂无活跃作业' },
    { label: '排队中', value: formatNumber(pending, 0), note: active > 0 ? `占活跃作业 ${formatNumber(pending / active * 100, 1)}%` : '暂无活跃作业' },
    { label: 'Top 10 用户 CPU', value: `${formatNumber(cpuPanel?.summary.total || 0, 1)} 核`, note: '当前 CPU 使用最高的10位用户合计' },
  ]
})
const jobAnalysisSections = computed(() => {
  if (!isJobAnalysisTemplate.value) {
    return [{ key: 'general', title: dashboard.value?.title || '分析结果', description: dashboard.value?.description || '', panels: dashboardPanels.value }]
  }
  const definitions = [
    { key: 'period', title: '所选周期作业统计', description: '按作业结束时间统计所选周期内的结束作业；上方卡片仍显示当前实时状态。', panelKeys: ['ended_job_state_distribution'] },
    { key: 'current', title: '实时资源概览', description: '从作业状态、用户规模和 CPU 使用三个角度查看当前负载，不受统计周期影响。', panelKeys: ['current_state_distribution', 'current_user_jobs', 'current_user_cpu'] },
    { key: 'scheduling', title: '调度与工作负载', description: '分区和排队原因展示当前状态；运行程序分布按所选周期统计。', panelKeys: ['current_partition_jobs', 'running_program_distribution', 'pending_reason_distribution', 'pending_reason_queue_seconds'] },
    { key: 'efficiency', title: '需要关注的作业', description: '展示当前运行作业在所选周期内持续低利用率或持续超额使用的情况，可点击记录进入作业监控。', panelKeys: ['long_idle_cpu_jobs', 'long_overloaded_cpu_jobs'] },
  ]
  return definitions.map((section) => ({
    ...section,
    panels: section.panelKeys.map((key) => dashboardPanels.value.find((panel) => panel.key === key)).filter((panel): panel is AnalysisPanelResult => Boolean(panel)),
  }))
})
const selectedRangeLabel = computed(() => {
  if (range.value === 'custom' && customTimeRange.value) {
    return `${compactDateTime(customTimeRange.value[0])} 至 ${compactDateTime(customTimeRange.value[1])}`
  }
  return rangeOptions.value.find((item) => item.value === range.value)?.label || '自定义时间'
})

async function loadInitialData() {
  const [clusterRes, templateRes] = await Promise.all([
    getClusters({ page: 1, page_size: 100 }),
    getAnalysisTemplates(),
  ])
  clusters.value = clusterRes.items
  templates.value = templateRes.items
  const storedClusterID = storedNumber(analysisClusterStorageKey)
  clusterID.value = clusters.value.find((item) => item.id === storedClusterID)?.id || clusters.value[0]?.id
  if (!templateKey.value || !templates.value.some((item) => item.key === templateKey.value)) {
    templateKey.value = templates.value.find((item) => item.key === 'job-analysis-default')?.key || templates.value[0]?.key || ''
  }
  const selectedTemplate = templates.value.find((item) => item.key === templateKey.value)
  if (selectedTemplate?.default_range && !storedString(analysisRangeStorageKey, '')) {
    range.value = selectedTemplate.default_range
  }
  if (range.value === 'custom' && !customTimeRange.value) {
    range.value = selectedTemplate?.default_range || '30d'
  }
  await loadDashboard()
}

async function loadDashboard() {
  if (!clusterID.value || !templateKey.value) return
  loading.value = true
  try {
    const customRange = currentCustomQueryRange()
    dashboard.value = await getAnalysisDashboard(templateKey.value, {
      cluster_id: clusterID.value,
      range: range.value,
      from: customRange?.from,
      to: customRange?.to,
    })
    storeNumber(analysisClusterStorageKey, clusterID.value)
    storeString(analysisTemplateStorageKey, templateKey.value)
    storeString(analysisRangeStorageKey, range.value)
    userChangePage.value = 1
  } catch (error) {
    ElMessage.error('加载分析数据失败')
  } finally {
    loading.value = false
  }
  if (isAlertEffectTemplate.value) {
    detailPage.value = 1
    await loadAlertEffectDetails()
  }
}

function handleTemplateChange() {
  const selectedTemplate = templates.value.find((item) => item.key === templateKey.value)
  const nextRange = selectedTemplate?.default_range || rangeOptions.value[0]?.value || '7d'
  if (range.value !== nextRange) {
    range.value = nextRange
    return
  }
  if (range.value !== 'custom' && !rangeOptions.value.some((item) => item.value === range.value)) {
    range.value = rangeOptions.value[0]?.value || '7d'
    return
  }
  loadDashboard()
}

async function loadAlertEffectDetails() {
  if (!clusterID.value || !isAlertEffectTemplate.value) return
  detailsLoading.value = true
  try {
    const res = await getAlertEffectDetails(detailKind.value, {
      cluster_id: clusterID.value,
      range: range.value,
      ...(currentCustomQueryRange() || {}),
      page: detailPage.value,
      page_size: detailPageSize,
      user: detailKind.value === 'jobs' ? detailUserFilter.value || undefined : undefined,
    })
    detailRows.value = res.items || []
    detailTotal.value = res.total || 0
  } finally {
    detailsLoading.value = false
  }
}

function handleCustomTimeRangeChange() {
  if (!customTimeRange.value) return
  storeDateRange(analysisCustomRangeStorageKey, customTimeRange.value)
  if (range.value === 'custom') {
    loadDashboard()
    return
  }
  range.value = 'custom'
}

function currentCustomQueryRange() {
  if (range.value !== 'custom' || !customTimeRange.value) return undefined
  return {
    from: customTimeRange.value[0].toISOString(),
    to: customTimeRange.value[1].toISOString(),
  }
}

function disableFutureDate(value: Date) {
  return value.getTime() > Date.now()
}

async function handleDetailTabChange() {
  if (detailKind.value !== 'jobs') {
    detailUserFilter.value = ''
  }
  detailPage.value = 1
  await loadAlertEffectDetails()
}

async function showUserJobs(user: unknown) {
  const username = String(user || '').trim()
  if (!username) return
  detailUserFilter.value = username
  detailKind.value = 'jobs'
  detailPage.value = 1
  await loadAlertEffectDetails()
}

async function clearDetailUserFilter() {
  detailUserFilter.value = ''
  detailPage.value = 1
  await loadAlertEffectDetails()
}

function formatPanelSummary(panel: AnalysisPanelResult) {
  if (!panel.rows.length) return '-'
  if (panel.key === 'ended_job_state_distribution') {
    return `总结束作业 ${formatNumber(panel.summary.total, 0)}`
  }
  if (panel.visualization === 'line') {
    const latest = panel.rows[panel.rows.length - 1]
    return `最新 ${formatAnalysisValue(latest?.value, panel.unit)} · ${panel.rows.length} 个时间点`
  }
  if (panel.visualization === 'pie') {
    return `共 ${formatNumber(panel.summary.total, 0)} 项`
  }
  if (panel.key === 'notification_recovery_rate') {
    return `${panel.rows.length} 个恢复窗口`
  }
  if (panel.key === 'pending_reason_queue_seconds') {
    return `${panel.rows.length} 种排队原因`
  }
  if (panel.unit === 's') {
    return `${panel.rows.length} 个告警类型`
  }
  const digits = panel.unit === 's' || panel.unit === 'count' || panel.op === 'count' ? 0 : 1
  const unit = panel.unit === 'count' ? '' : panel.unit || ''
  return `${panel.summary.count} 项 / ${formatNumber(panel.summary.total, digits)}${unit}`
}

function chartPanel(panel: AnalysisPanelResult): AnalysisPanelResult {
  if (panel.key !== 'ended_job_state_distribution') return panel
  const labels: Record<string, string> = {
    COMPLETED: '已完成',
    CD: '已完成',
    FAILED: '失败',
    F: '失败',
    CANCELLED: '已取消',
    CANCELED: '已取消',
    CA: '已取消',
    TIMEOUT: '超时',
    TO: '超时',
    NODE_FAIL: '节点故障',
    OUT_OF_MEMORY: '内存超限',
    PREEMPTED: '被抢占',
  }
  return {
    ...panel,
    rows: panel.rows.map((row) => ({
      ...row,
      label: labels[String(row.label || '').trim().toUpperCase()] || row.label,
    })),
  }
}

function statContext(panel: AnalysisPanelResult) {
  const row = panel.rows[0]
  if (!row) return safeMetricMessage(panel.message) || '所选时段暂无数据'
  const fields = row.fields || {}
  const count = (key: string) => formatNumber(Number(fields[key] || 0), 0)
  switch (panel.key) {
    case 'job_abnormal_rate': return `${count('abnormal_jobs')} 个异常 / ${fields.coverage_complete === true ? '' : '至少 '}${count('total_jobs')} 个已记录作业`
    case 'affected_user_rate': return `${count('affected_users')} 位受影响 / ${fields.coverage_complete === true ? '' : '至少 '}${count('total_users')} 位已记录用户`
    case 'node_abnormal_rate': return `${count('abnormal_nodes')} 个异常 / ${fields.coverage_complete === true ? '' : '至少 '}${count('total_nodes')} 个已知节点`
    case 'notification_success_rate': return `${count('successful')} 次成功 / ${count('deliveries')} 次投递`
    case 'average_recovery_duration': return `中位 ${formatDuration(Number(fields.median || 0))} · P90 ${formatDuration(Number(fields.p90 || 0))} · ${count('recovered_events')} 个告警`
    case 'unresolved_count': return '截至所选时间段末'
    default: return row.label
  }
}

function statDisplayValue(panel: AnalysisPanelResult) {
  const row = panel.rows[0]
  if (!row) return '-'
  if (['job_abnormal_rate', 'affected_user_rate', 'node_abnormal_rate'].includes(panel.key) && row.fields?.coverage_complete !== true) {
    return '覆盖不足'
  }
  return formatAnalysisValue(row.value, panel.unit)
}

function statComparison(panel: AnalysisPanelResult): { text: string; tone: 'positive' | 'negative' | 'neutral' } {
  if (range.value === 'all') return { text: '全部历史不做同期比较', tone: 'neutral' }
  const row = panel.rows[0]
  const fields = row?.fields || {}
  if (['job_abnormal_rate', 'affected_user_rate', 'node_abnormal_rate'].includes(panel.key) && fields.coverage_complete !== true) {
    return { text: '缺少可核对的分母，不计算比例', tone: 'neutral' }
  }
  const previous = Number(fields.previous_value)
  const delta = Number(fields.delta)
  const lacksBaseline = (panel.key === 'notification_success_rate' && Number(fields.previous_deliveries || 0) === 0)
    || (panel.key === 'average_recovery_duration' && Number(fields.previous_recovered_events || 0) === 0)
    || (panel.key === 'job_abnormal_rate' && Number(fields.previous_total_jobs || 0) === 0)
    || (panel.key === 'affected_user_rate' && Number(fields.previous_total_users || 0) === 0)
    || (['job_abnormal_rate', 'affected_user_rate', 'node_abnormal_rate'].includes(panel.key) && fields.previous_coverage_complete !== true)
  const lacksCurrent = (panel.key === 'notification_success_rate' && Number(fields.deliveries || 0) === 0)
    || (panel.key === 'average_recovery_duration' && Number(fields.recovered_events || 0) === 0)
  if (!row || !Number.isFinite(previous) || !Number.isFinite(delta) || lacksCurrent || lacksBaseline) {
    return { text: '上一周期暂无可比数据', tone: 'neutral' }
  }
  if (Math.abs(delta) < 0.0001) return { text: '与上一周期持平', tone: 'neutral' }
  const higherIsBetter = panel.key === 'notification_success_rate'
  const improved = higherIsBetter ? delta > 0 : delta < 0
  const arrow = delta > 0 ? '↑' : '↓'
  let change = `${formatNumber(Math.abs(delta), 1)} 个百分点`
  if (panel.unit === 's') change = formatDuration(Math.abs(delta))
  if (panel.unit === 'count') change = formatNumber(Math.abs(delta), 0)
  return { text: `较上一周期 ${arrow} ${change}`, tone: improved ? 'positive' : 'negative' }
}

function statTone(panel: AnalysisPanelResult) {
  if (panel.key === 'notification_success_rate') return 'reliability'
  if (panel.key === 'average_recovery_duration') return 'recovery'
  if (panel.key === 'unresolved_count') return 'outstanding'
  return 'impact'
}

function statusTagType(status: unknown): '' | 'success' | 'warning' | 'danger' | 'info' {
  const value = String(status || '').toLowerCase()
  if (value === 'resolved' || value === 'success' || value === 'normal') return 'success'
  if (value === 'firing' || value === 'failed' || value === 'error') return 'danger'
  if (value === 'pending' || value === 'warning') return 'warning'
  return 'info'
}

function statusText(status: unknown) {
  const value = String(status || '').toLowerCase()
  if (value === 'resolved') return '已恢复'
  if (value === 'firing') return '告警中'
  if (value === 'success') return '成功'
  if (value === 'failed') return '失败'
  return String(status || '-')
}

function severityTagType(severity: unknown): '' | 'success' | 'warning' | 'danger' | 'info' {
  const value = String(severity || '').toLowerCase()
  if (value === 'critical' || value === 'fatal') return 'danger'
  if (value === 'warning' || value === 'warn') return 'warning'
  return 'info'
}

function severityText(severity: unknown) {
  const value = String(severity || '').toLowerCase()
  if (value === 'critical') return '严重'
  if (value === 'warning' || value === 'warn') return '警告'
  if (value === 'info') return '提示'
  return String(severity || '-')
}

function userChangeLabel(row: { fields?: Record<string, unknown> }) {
  const labels: Record<string, string> = {
    recovered: '已恢复', improved: '异常减少', new: '新增异常', baseline_unavailable: '首次观察', coverage_incomplete: '覆盖不足', persistent: '持续异常', no_activity: '本期无作业', unchanged: '基本持平',
  }
  return labels[String(row.fields?.category || '')] || '待观察'
}

function coverageReasonLabel(reason: unknown) {
  const labels: Record<string, string> = {
    user_identity_missing: '告警作业缺少用户身份',
    record_outside_selected_window: '作业记录存在，但时间未覆盖所选周期',
    job_id_present_user_mismatch: '作业 ID 存在，但用户身份不一致',
    job_sample_without_summary: '保留了作业采样，但缺少作业汇总记录',
    node_sample_without_job_summary: '保留了节点采样，但缺少作业汇总记录',
    job_event_without_summary: '保留了作业事件，但缺少作业汇总记录',
    array_parent_identity_candidate: '疑似数组作业父子 ID 不一致（待核实）',
    accounting_recovery_no_persistable_record: '已尝试恢复，但当前 accounting 来源未提供可持久化的终态作业记录',
    no_retained_record_unknown: '无保留记录，原因未知',
  }
  const value = String(reason || '')
  return labels[value] || value || '未知原因'
}

function userChangeTagType(row: { fields?: Record<string, unknown> }): '' | 'success' | 'warning' | 'danger' | 'info' {
  const category = String(row.fields?.category || '')
  if (category === 'recovered' || category === 'improved') return 'success'
  if (category === 'new') return 'danger'
  if (category === 'baseline_unavailable') return 'info'
  if (category === 'coverage_incomplete') return 'warning'
  if (category === 'persistent') return 'warning'
  return 'info'
}

function userPeriodText(row: { fields?: Record<string, unknown> }, period: 'current' | 'previous') {
  const total = Number(row.fields?.[`${period}_total_jobs`] || 0)
  const abnormal = Number(row.fields?.[`${period}_abnormal_jobs`] || 0)
  const rate = Number(row.fields?.[`${period}_rate`] || 0)
  const missingJobs = Number(row.fields?.[`${period}_missing_jobs`] || 0)
  const coverageComplete = row.fields?.[`${period}_coverage_complete`] === true
  if (total <= 0) return abnormal > 0 ? `无作业基线 · ${formatNumber(abnormal, 0)} 个异常` : '无已知作业'
  if (!coverageComplete) {
    const reason = missingJobs > 0
      ? `${formatNumber(missingJobs, 0)} 个告警作业 ID 未匹配记录`
      : '归档覆盖待核实'
    return `${formatNumber(abnormal, 0)} 个异常 / 至少 ${formatNumber(total, 0)} 个已记录作业 · ${reason}`
  }
  return `${formatNumber(abnormal, 0)} / ${formatNumber(total, 0)} 个作业 · ${formatNumber(rate, 1)}%`
}

function signedNumber(value: number | undefined, digits: number) {
  const numericValue = Number(value)
  if (!Number.isFinite(numericValue) || Math.abs(numericValue) < 0.0001) return formatNumber(0, digits)
  return `${numericValue > 0 ? '+' : '−'}${formatNumber(Math.abs(numericValue), digits)}`
}

function userRateDeltaText(row: { fields?: Record<string, unknown> }) {
  if (row.fields?.baseline_comparable !== true) return '无同期基线'
  const delta = numberField(row, 'rate_delta')
  if (typeof delta !== 'number') return '-'
  return `${signedNumber(delta, 1)} 个百分点`
}

function userRateDeltaClass(row: { fields?: Record<string, unknown> }) {
  if (row.fields?.baseline_comparable !== true) return 'change-value change-value--neutral'
  return changeValueClass(numberField(row, 'rate_delta'), false)
}

function changeValueClass(value: number | undefined, higherIsBetter: boolean) {
  const numericValue = Number(value)
  if (!Number.isFinite(numericValue) || Math.abs(numericValue) < 0.0001) return 'change-value change-value--neutral'
  const improved = higherIsBetter ? numericValue > 0 : numericValue < 0
  return `change-value change-value--${improved ? 'positive' : 'negative'}`
}

function averageColumnTitle(panel: AnalysisPanelResult) {
  if (panel.metric_variable) return '连续片段平均'
  return '平均值'
}

function paginatedPanelRows(panel: AnalysisPanelResult) {
  const page = tablePages.value[panel.key] || 1
  const start = (page - 1) * analysisTablePageSize
  return panel.rows.slice(start, start + analysisTablePageSize)
}

function openPanelRow(panel: AnalysisPanelResult, row: { label: string; fields?: Record<string, unknown> }) {
  const action = panel.row_action
  if (!action || action.type !== 'route' || !action.path) return
  const query: Record<string, string> = {}
  for (const [key, value] of Object.entries(action.query || {})) {
    query[key] = resolveRowActionValue(value, row)
  }
  router.push({ path: action.path, query })
}

function resolveRowActionValue(value: string, row: { label: string; fields?: Record<string, unknown> }) {
  if (value === '$cluster_id') return clusterID.value ? String(clusterID.value) : ''
  if (value === '$label') return row.label
  if (value.startsWith('$fields.')) return String(row.fields?.[value.slice('$fields.'.length)] || '')
  return value
}

function rowField(row: { fields?: Record<string, unknown> }, key: string) {
  return row.fields?.[key]
}

function numberField(row: { fields?: Record<string, unknown> }, key: string) {
  const raw = row.fields?.[key]
  if (raw === null || raw === undefined || raw === '') return undefined
  const value = Number(raw)
  return Number.isFinite(value) ? value : undefined
}

function formatAnalysisValue(value: number | null | undefined, unit: string) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  if (unit === 's') return formatDuration(value)
  const digits = unit === 's' || unit === 'count' ? 0 : 1
  const suffix = unit === 'count' ? '' : unit
  return `${formatNumber(value, digits)}${suffix || ''}`
}

function compactDateTime(value: Date) {
  const pad = (item: number) => String(item).padStart(2, '0')
  return `${value.getFullYear()}-${pad(value.getMonth() + 1)}-${pad(value.getDate())} ${pad(value.getHours())}:${pad(value.getMinutes())}`
}

function formatDuration(value?: number) {
  if (typeof value !== 'number' || !Number.isFinite(value) || value <= 0) return '-'
  if (value >= 86400) return `${formatNumber(value / 86400, 1)}d`
  if (value >= 3600) return `${formatNumber(value / 3600, 1)}h`
  if (value >= 60) return `${formatNumber(value / 60, 0)}m`
  return `${formatNumber(value, 0)}s`
}

function panelScopeText(panel: AnalysisPanelResult) {
  const filterText = panel.filters && Object.keys(panel.filters).length
    ? `，过滤：${Object.entries(panel.filters).map(([key, value]) => `${key}=${value}`).join('、')}`
    : ''
  if (panel.metric_variable) {
  return `采样变量：${panel.metric_variable}，阈值：${panel.condition} ${panel.threshold}${panel.unit || ''}，连续至少：${formatDuration(panel.min_sustained_seconds)}，最少样本：${panel.min_samples}`
  }
  return `统计口径：${panel.op}(${panel.metric})，分组：${panel.group_by}${filterText}`
}

function formatTime(value?: string) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function compactTime(value?: string) {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '-'
  const pad = (item: number) => String(item).padStart(2, '0')
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function storedNumber(key: string) {
  if (typeof window === 'undefined') return undefined
  const value = Number(window.localStorage.getItem(key))
  return Number.isFinite(value) && value > 0 ? value : undefined
}

function storedString(key: string, fallback: string) {
  if (typeof window === 'undefined') return fallback
  return window.localStorage.getItem(key) || fallback
}

function storeNumber(key: string, value?: number) {
  if (typeof window === 'undefined' || !value) return
  window.localStorage.setItem(key, String(value))
}

function storeString(key: string, value: string) {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(key, value)
}

function storedDateRange(key: string): [Date, Date] | null {
  if (typeof window === 'undefined') return null
  try {
    const values = JSON.parse(window.localStorage.getItem(key) || '[]')
    if (!Array.isArray(values) || values.length !== 2) return null
    const start = new Date(values[0])
    const end = new Date(values[1])
    if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime()) || start >= end) return null
    return [start, end]
  } catch {
    return null
  }
}

function storeDateRange(key: string, value: [Date, Date]) {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(key, JSON.stringify(value.map((item) => item.toISOString())))
}

watch(range, () => loadDashboard())

onMounted(() => {
  loadInitialData().catch(() => ElMessage.error('加载分析配置失败'))
})
</script>

<style scoped>
.analysis-toolbar {
  margin-bottom: 2px;
  overflow: visible;
}

.analysis-toolbar__controls {
  display: flex;
  flex-wrap: wrap;
  align-items: end;
  gap: 14px;
  padding: 16px 18px;
}

.analysis-filter {
  min-width: 0;
}

.analysis-filter--cluster {
  flex: 1 1 200px;
  max-width: 240px;
}

.analysis-filter--template {
  flex: 1 1 180px;
  max-width: 220px;
}

.analysis-filter--range {
  flex: 2 1 420px;
}

.analysis-filter--custom {
  flex: 1 1 330px;
}

.analysis-filter__label {
  display: block;
  margin-bottom: 7px;
  color: var(--ops-text-muted);
  font-size: 12px;
  font-weight: 650;
  line-height: 1;
}

.analysis-filter :deep(.el-select),
.analysis-filter :deep(.el-date-editor),
.analysis-filter :deep(.el-segmented) {
  width: 100%;
}

.analysis-toolbar__meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 22px;
  min-height: 39px;
  padding: 10px 18px;
  border-top: 1px solid var(--ops-border);
  background: var(--ops-surface-muted);
  color: var(--ops-text-muted);
  font-size: 12px;
}

.analysis-toolbar__meta span {
  display: inline-flex;
  align-items: center;
}

.analysis-meta-dot {
  width: 7px;
  height: 7px;
  margin-right: 7px;
  border-radius: 50%;
  background: var(--ops-text-muted);
}

.analysis-meta-dot--primary {
  background: var(--ops-primary);
  box-shadow: 0 0 0 3px rgba(31, 111, 235, 0.1);
}

.analysis-cache-state {
  margin-left: auto;
}

.cluster-select {
  width: 240px;
}

.template-select {
  width: 220px;
}

.analysis-time-picker {
  width: 360px;
}

.analysis-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-items: start;
  gap: 14px;
}

.analysis-grid--tables {
  grid-template-columns: 1fr;
}

.analysis-panel--wide {
  grid-column: 1 / -1;
}

.job-summary-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  margin: 16px 0 20px;
}

.job-summary-card {
  min-width: 0;
  padding: 15px 17px;
  border: 1px solid var(--ops-border);
  border-radius: var(--ops-radius);
  background: linear-gradient(145deg, var(--ops-surface), var(--ops-surface-muted));
  box-shadow: var(--ops-shadow);
}

.job-summary-card span,
.job-summary-card small {
  display: block;
  color: var(--ops-text-muted);
}

.job-summary-card span {
  font-size: 12px;
  font-weight: 650;
}

.job-summary-card strong {
  display: block;
  margin: 8px 0 5px;
  color: var(--ops-text);
  font-size: 27px;
  line-height: 1;
}

.job-summary-card small {
  overflow: hidden;
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.analysis-section {
  margin-bottom: 8px;
  padding-top: 4px;
}

.analysis-section__heading {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 13px;
  padding-left: 12px;
  border-left: 3px solid var(--ops-primary);
}

.analysis-section__heading h2 {
  margin: 0;
  color: var(--ops-text);
  font-size: 17px;
  font-weight: 700;
}

.analysis-section__heading p {
  margin: 4px 0 0;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.analysis-kpi-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

.analysis-kpi-card {
  position: relative;
  min-width: 0;
  min-height: 156px;
  padding: 16px 17px 15px;
  overflow: hidden;
  border: 1px solid var(--ops-border);
  border-radius: var(--ops-radius);
  background: var(--ops-surface);
  box-shadow: var(--ops-shadow);
}

.analysis-kpi-card::before {
  position: absolute;
  inset: 0 auto 0 0;
  width: 3px;
  background: var(--kpi-accent, var(--ops-primary));
  content: '';
}

.analysis-kpi-card--impact {
  --kpi-accent: #d97706;
}

.analysis-kpi-card--reliability {
  --kpi-accent: var(--ops-primary);
}

.analysis-kpi-card--recovery {
  --kpi-accent: var(--ops-success);
}

.analysis-kpi-card--outstanding {
  --kpi-accent: var(--ops-danger);
}

.analysis-kpi-card__title {
  color: var(--ops-text-muted);
  font-size: 13px;
  font-weight: 650;
}

.analysis-kpi-card__value {
  margin-top: 10px;
  color: var(--ops-text);
  font-size: 30px;
  font-weight: 750;
  line-height: 1.1;
}

.analysis-kpi-card__value--empty {
  color: #94a3b8;
}

.analysis-kpi-card__comparison {
  margin-top: 7px;
  font-size: 12px;
  font-weight: 650;
}

.analysis-kpi-card__comparison--positive,
.change-value--positive {
  color: var(--ops-success);
}

.analysis-kpi-card__comparison--negative,
.change-value--negative {
  color: var(--ops-danger);
}

.analysis-kpi-card__comparison--neutral,
.change-value--neutral {
  color: var(--ops-text-muted);
}

.analysis-kpi-card__context {
  margin-top: 8px;
  color: var(--ops-text);
  font-size: 12px;
}

.analysis-kpi-card__description {
  min-height: 34px;
  margin-top: 8px;
  color: var(--ops-text-muted);
  font-size: 12px;
  line-height: 1.45;
}

.analysis-panel {
  min-width: 0;
  background: var(--ops-surface);
  border: 1px solid var(--ops-border);
  border-radius: var(--ops-radius);
  padding: 16px;
  box-shadow: var(--ops-shadow);
}

.analysis-panel--trend {
  border-top-color: #bfd4f6;
}

.analysis-panel__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 8px;
}

.analysis-panel__header > div {
  min-width: 0;
}

.analysis-panel__title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
}

.analysis-panel__meta {
  max-width: 620px;
  color: var(--ops-text-muted);
  font-size: 12px;
  margin-top: 3px;
}

.analysis-panel__summary {
  flex: 0 0 auto;
  padding: 4px 8px;
  border-radius: 999px;
  background: var(--ops-surface-muted);
  color: var(--ops-text-muted);
  font-size: 12px;
  white-space: nowrap;
}

.coverage-reasons-panel {
  margin-top: 16px;
}

.coverage-reasons-note {
  margin: 10px 0 0;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.analysis-table {
  margin-top: 8px;
}

.user-change-panel {
  margin-bottom: 14px;
}

.user-change-summary {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 10px;
  margin: 14px 0;
}

.user-change-summary > div {
  padding: 12px 14px;
  border: 1px solid var(--ops-border);
  border-radius: var(--ops-radius);
  background: var(--ops-surface-muted);
}

.user-change-summary span {
  display: block;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.user-change-summary strong {
  display: block;
  margin-top: 6px;
  color: var(--ops-text);
  font-size: 22px;
  line-height: 1;
}

.user-change-table-wrap {
  overflow: hidden;
  border-radius: var(--ops-radius);
}

.user-change-table {
  width: 100%;
  font-size: 12px;
}

.change-value {
  font-variant-numeric: tabular-nums;
  font-weight: 650;
}

.analysis-grid--user-rankings {
  margin-top: 14px;
}

.analysis-table :deep(.el-table__row) {
  cursor: pointer;
}

.analysis-pagination {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
  margin-top: 10px;
}

.analysis-detail {
  margin-top: 18px;
  padding: 18px;
}

.analysis-detail__header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
}

.analysis-detail__title {
  color: #111827;
  font-size: 16px;
  font-weight: 700;
}

.analysis-detail__meta {
  margin-top: 4px;
  color: #6b7280;
  font-size: 12px;
}

.analysis-detail__badges {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 8px;
}

.analysis-detail-table {
  width: 100%;
  font-size: 12px;
}

.analysis-detail :deep(.el-tabs__header) {
  margin: 0 0 12px;
}

.analysis-detail :deep(.el-tabs__nav-wrap) {
  padding: 0 4px;
}

.analysis-detail-table-wrap {
  overflow: hidden;
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  background: #ffffff;
}

.analysis-detail-table :deep(.el-table__header th) {
  background: #f8fafc;
  color: #475569;
  font-weight: 650;
}

.analysis-detail-table :deep(.el-table__cell) {
  padding: 9px 4px;
}

.analysis-detail-table :deep(.cell) {
  padding: 0 4px;
  line-height: 1.35;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  word-break: keep-all;
}

.analysis-detail-table :deep(th .cell) {
  color: var(--ops-text-muted);
  font-size: 12px;
  line-height: 1.2;
  white-space: nowrap;
}

.pagination-row {
  display: flex;
  justify-content: flex-end;
  padding: 14px 4px 0;
}

.option-code {
  color: #94a3b8;
  float: right;
  font-size: 12px;
  margin-left: 12px;
}

@media (max-width: 1100px) {
  .analysis-grid {
    grid-template-columns: 1fr;
  }

  .analysis-toolbar__controls {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .analysis-filter--cluster,
  .analysis-filter--template {
    max-width: none;
  }

  .cluster-select,
  .template-select,
  .analysis-time-picker {
    width: 100%;
  }

  .analysis-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .job-summary-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 760px) {
  .analysis-toolbar__controls {
    grid-template-columns: 1fr;
  }

  .analysis-cache-state {
    width: 100%;
    margin-left: 0;
  }

  .user-change-summary {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .job-summary-grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 680px) {
  .analysis-kpi-grid {
    grid-template-columns: 1fr;
  }
}
</style>
