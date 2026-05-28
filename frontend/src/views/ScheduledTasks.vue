<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">调度任务</h1>
        <p class="page-subtitle">通过显式配置管理后台同步、缓存预热和周期任务</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button @click="triggerImport">导入配置</el-button>
        <el-button :disabled="!tasks.length" @click="exportTasks">导出配置</el-button>
        <el-button type="primary" :disabled="!hasPrometheusDataSources" @click="openCreate">新建配置</el-button>
      </el-space>
    </div>

    <el-alert
      v-if="!hasPrometheusDataSources"
      type="warning"
      :closable="false"
      show-icon
      title="当前没有 Prometheus 数据源"
      description="调度任务依赖数据源才能产生有效工作；没有导入的配置包或没有 Prometheus 数据源时，任务不会自动生成。"
    />

    <div class="stat-grid">
      <div class="stat-card">
        <div class="stat-label">任务数</div>
        <div class="stat-value">{{ tasks.length }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">Prometheus 数据源</div>
        <div class="stat-value">{{ prometheusDataSourceCount }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">启用</div>
        <div class="stat-value">{{ enabledCount }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">运行中</div>
        <div class="stat-value">{{ runningCount }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">失败</div>
        <div class="stat-value">{{ failedCount }}</div>
      </div>
    </div>

    <section class="panel">
      <div class="panel-body">
        <el-tabs v-model="activeTaskView">
          <el-tab-pane label="配置定义" name="definition">
            <el-table :data="tasks" v-loading="loading" border>
              <el-table-column prop="name" label="任务" min-width="170" />
              <el-table-column prop="key" label="Key" min-width="190" show-overflow-tooltip />
              <el-table-column prop="type" label="类型" min-width="170" />
              <el-table-column label="数据源/范围" min-width="260">
                <template #default="{ row }">{{ scopeSummary(row.type, row.config || {}) }}</template>
              </el-table-column>
              <el-table-column label="配置摘要" min-width="340" show-overflow-tooltip>
                <template #default="{ row }">{{ configSummary(row) }}</template>
              </el-table-column>
              <el-table-column label="启用" width="90">
                <template #default="{ row }">
                  <el-switch v-model="row.enabled" :loading="savingID === row.id" @change="saveTask(row)" />
                </template>
              </el-table-column>
              <el-table-column label="周期" width="150">
                <template #default="{ row }">
                  <el-input-number v-model="row.interval_seconds" :min="30" :max="86400" :step="30" controls-position="right" size="small" @change="saveTask(row)" />
                </template>
              </el-table-column>
              <el-table-column label="操作" width="150" fixed="right">
                <template #default="{ row }">
                  <el-space>
                    <el-button size="small" @click="openConfig(row)">配置</el-button>
                    <el-button size="small" type="danger" @click="removeTask(row)">删除</el-button>
                  </el-space>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>
          <el-tab-pane label="运行状态" name="runtime">
            <el-table :data="tasks" v-loading="loading" border>
              <el-table-column prop="name" label="任务" min-width="170" />
              <el-table-column prop="key" label="Key" min-width="190" show-overflow-tooltip />
              <el-table-column label="状态" width="110">
                <template #default="{ row }">
                  <el-tag :type="statusType(row.status)">{{ statusText(row.status) }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="最近开始" min-width="170">
                <template #default="{ row }">{{ formatTime(row.last_started_at) }}</template>
              </el-table-column>
              <el-table-column label="最近完成" min-width="170">
                <template #default="{ row }">{{ formatTime(row.last_finished_at) }}</template>
              </el-table-column>
              <el-table-column label="耗时" width="100">
                <template #default="{ row }">{{ formatDuration(row.last_duration_ms) }}</template>
              </el-table-column>
              <el-table-column label="次数" width="110">
                <template #default="{ row }">{{ row.run_count }} / {{ row.fail_count }}</template>
              </el-table-column>
              <el-table-column label="结果" min-width="280" show-overflow-tooltip>
                <template #default="{ row }">{{ row.last_error || row.last_message || '-' }}</template>
              </el-table-column>
              <el-table-column label="操作" width="100" fixed="right">
                <template #default="{ row }">
                  <el-button size="small" :loading="runningID === row.id" @click="runNow(row)">执行</el-button>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>
        </el-tabs>
      </div>
    </section>

    <input ref="importInput" class="hidden-input" type="file" accept="application/json" @change="handleImportFile" />

    <el-dialog v-model="configDialogVisible" :title="editingTask ? '配置编辑' : '新建配置'" width="920px">
      <div class="task-config">
        <div class="config-header">
          <div>
            <div class="config-title">{{ configForm.name || '新建调度配置' }}</div>
          </div>
          <el-tag>{{ configForm.type }}</el-tag>
        </div>
        <el-form label-width="140px">
          <div class="form-grid">
            <el-form-item label="名称">
              <el-input v-model="configForm.name" />
            </el-form-item>
            <el-form-item label="Key">
              <el-input v-model="configForm.key" />
            </el-form-item>
            <el-form-item label="类型">
              <el-select v-model="configForm.type" class="full-width" :disabled="Boolean(editingTask)" @change="handleTypeChange">
                <el-option v-for="item in taskTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
              </el-select>
            </el-form-item>
            <el-form-item label="周期">
              <el-input-number v-model="configForm.interval_seconds" :min="30" :max="86400" :step="30" controls-position="right" />
            </el-form-item>
          </div>
          <el-form-item label="启用">
            <el-switch v-model="configForm.enabled" />
          </el-form-item>

          <div class="task-section">
            <div class="task-section-title">Source</div>
            <div class="form-grid">
              <el-form-item>
                <template #label>
                  <span class="label-with-tip">
                    数据源范围
                    <el-tooltip content="决定这个任务读取哪些 Prometheus 数据源。选全部表示对当前可见的数据源都生效；选指定时只对勾选的数据源生效。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-radio-group v-model="taskScope.source">
                  <el-radio-button label="all">全部</el-radio-button>
                  <el-radio-button label="selected">指定</el-radio-button>
                </el-radio-group>
              </el-form-item>
              <el-form-item v-if="taskScope.source === 'selected'">
                <template #label>
                  <span class="label-with-tip">
                    数据源
                    <el-tooltip content="真正参与执行的 Prometheus 数据源列表。这里为空时，任务不会自动补默认数据源。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-select v-model="taskDraft.source.data_source_keys" multiple filterable class="full-width" placeholder="至少选择一个 Prometheus 数据源">
                  <el-option v-for="item in dataSources" :key="item.id" :label="item.name" :value="item.definition_key" />
                </el-select>
              </el-form-item>
              <el-form-item>
                <template #label>
                  <span class="label-with-tip">
                    集群范围
                    <el-tooltip content="决定这个任务在哪些集群上执行。选全部时由后端按当前数据源绑定的集群范围处理；选指定时只覆盖勾选的集群。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-radio-group v-model="taskScope.cluster">
                  <el-radio-button label="all">全部</el-radio-button>
                  <el-radio-button label="selected">指定</el-radio-button>
                </el-radio-group>
              </el-form-item>
              <el-form-item v-if="taskScope.cluster === 'selected'">
                <template #label>
                  <span class="label-with-tip">
                    集群
                    <el-tooltip content="任务实际执行和写入结果所覆盖的集群列表。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-select v-model="taskDraft.source.cluster_codes" multiple filterable class="full-width" placeholder="选择集群">
                  <el-option v-for="item in clusterOptions" :key="item.id" :label="clusterOptionLabel(item)" :value="item.code" />
                </el-select>
              </el-form-item>
            </div>
          </div>

          <div class="task-section">
            <div class="task-section-title">Query</div>
            <div v-if="configForm.type === 'platform_variable_sampling'" class="form-grid">
              <el-form-item>
                <template #label>
                  <span class="label-with-tip">
                    平台参数范围
                    <el-tooltip content="决定采样哪些平台参数。选全部表示当前启用参数都参与，选指定时只采样勾选项。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-radio-group v-model="taskScope.variables">
                  <el-radio-button label="all">全部</el-radio-button>
                  <el-radio-button label="selected">指定</el-radio-button>
                </el-radio-group>
              </el-form-item>
              <el-form-item v-if="taskScope.variables === 'selected'">
                <template #label>
                  <span class="label-with-tip">
                    平台参数
                    <el-tooltip content="需要采样并落到结果表里的平台参数列表。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-select v-model="taskDraft.query.variable_keys" multiple filterable class="full-width" placeholder="选择平台参数">
                  <el-option v-for="item in platformVariableOptions" :key="item.id" :label="platformVariableOptionLabel(item)" :value="item.key" />
                </el-select>
              </el-form-item>
            </div>
            <div v-if="configForm.type === 'platform_variable_sampling'" class="form-grid">
              <el-form-item>
                <template #label>
                  <span class="label-with-tip">
                    来源范围
                    <el-tooltip content="限制平台参数的来源类别，只对指定来源类型的参数进行采样。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-radio-group v-model="taskScope.sourceTypes">
                  <el-radio-button label="all">全部</el-radio-button>
                  <el-radio-button label="selected">指定</el-radio-button>
                </el-radio-group>
              </el-form-item>
              <el-form-item v-if="taskScope.sourceTypes === 'selected'">
                <template #label>
                  <span class="label-with-tip">
                    来源类型
                    <el-tooltip content="平台参数的来源分类，例如 job_monitoring、node_health、datasource、scheduler、promql。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-select v-model="taskDraft.query.source_types" multiple class="full-width" placeholder="选择来源类型">
                  <el-option v-for="item in sourceTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
                </el-select>
              </el-form-item>
            </div>
            <div v-if="configForm.type === 'platform_variable_sampling'" class="form-grid">
              <el-form-item>
                <template #label>
                  <span class="label-with-tip">
                    用途范围
                    <el-tooltip content="限制平台参数被哪些业务场景使用，例如作业查询、作业汇总、Top、节点健康。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-radio-group v-model="taskScope.usages">
                  <el-radio-button label="all">全部</el-radio-button>
                  <el-radio-button label="selected">指定</el-radio-button>
                </el-radio-group>
              </el-form-item>
              <el-form-item v-if="taskScope.usages === 'selected'">
                <template #label>
                  <span class="label-with-tip">
                    用途
                    <el-tooltip content="平台参数会在这些使用场景里出现或被消费。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-select v-model="taskDraft.query.usages" multiple class="full-width" placeholder="选择用途">
                  <el-option v-for="item in usageOptions" :key="item.value" :label="item.label" :value="item.value" />
                </el-select>
              </el-form-item>
            </div>
            <el-form-item>
              <template #label>
                <span class="label-with-tip">
                  PromQL 模板
                  <el-tooltip content="任务执行时使用的查询模板。状态同步任务必须显式配置，支持 $cluster 和 ${cluster_label} 占位。" placement="top">
                    <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                  </el-tooltip>
                </span>
              </template>
              <el-input v-model="taskDraft.query.template" type="textarea" :rows="4" placeholder='例如 up{${cluster_label}="$cluster"}' />
            </el-form-item>
          </div>

          <div class="task-section">
            <div class="task-section-title">Transform</div>
            <div class="form-grid">
              <el-form-item>
                <template #label>
                  <span class="label-with-tip">
                    模式
                    <el-tooltip content="决定查询结果在写入目标前是否要转换成别的结构。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-select v-model="taskDraft.transform.mode" class="full-width">
                  <el-option v-for="item in transformOptions" :key="item.value" :label="item.label" :value="item.value" />
                </el-select>
              </el-form-item>
            </div>
          </div>

          <div class="task-section">
            <div class="task-section-title">Sink</div>
            <div class="form-grid">
              <el-form-item>
                <template #label>
                  <span class="label-with-tip">
                    目标类型
                    <el-tooltip content="结果写入的目标类别，例如缓存或样本表。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-select v-model="taskDraft.sink.kind" class="full-width">
                  <el-option v-for="item in sinkKindOptions" :key="item.value" :label="item.label" :value="item.value" />
                </el-select>
              </el-form-item>
              <el-form-item>
                <template #label>
                  <span class="label-with-tip">
                    目标
                    <el-tooltip content="实际写入位置的名字，例如 cluster_summary、monitoring_cache、platform_variable_samples。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-input v-model="taskDraft.sink.target" />
              </el-form-item>
            </div>
            <div class="form-grid">
              <el-form-item>
                <template #label>
                  <span class="label-with-tip">
                    TTL 秒
                    <el-tooltip content="结果在缓存/结果表里保留多久。数值越大，历史越久，但占用也越高。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-input-number v-model="taskDraft.sink.ttl_seconds" :min="30" :max="604800" :step="30" controls-position="right" class="full-width" />
              </el-form-item>
              <el-form-item v-if="configForm.type === 'platform_variable_sampling'">
                <template #label>
                  <span class="label-with-tip">
                    批次大小
                    <el-tooltip content="清理过期样本时每次处理多少条，避免一次清理太重。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-input-number v-model="taskDraft.sink.cleanup_batch_size" :min="100" :max="50000" :step="100" controls-position="right" class="full-width" />
              </el-form-item>
            </div>
            <div class="form-grid">
              <el-form-item v-if="configForm.type === 'platform_variable_sampling'">
                <template #label>
                  <span class="label-with-tip">
                    清理过期
                    <el-tooltip content="是否把已过期的平台参数样本清掉。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-switch v-model="taskDraft.sink.cleanup_expired_samples" />
              </el-form-item>
              <el-form-item v-else>
                <template #label>
                  <span class="label-with-tip">
                    使用模板 TTL
                    <el-tooltip content="是否优先使用任务模板或数据源模板里配置的 TTL。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-switch v-model="taskDraft.policy.use_template_cache_ttl" />
              </el-form-item>
            </div>
          </div>

          <div class="task-section">
            <div class="task-section-title">Policy</div>
            <div class="form-grid">
              <el-form-item v-if="configForm.type === 'prometheus_status_sync'">
                <template #label>
                  <span class="label-with-tip">
                    刷新状态
                    <el-tooltip content="是否把这次任务执行结果写回集群状态缓存。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-switch v-model="taskDraft.policy.sync_cluster_status" />
              </el-form-item>
              <el-form-item v-if="configForm.type === 'monitoring_cache_warmup'">
                <template #label>
                  <span class="label-with-tip">
                    预热监控
                    <el-tooltip content="是否提前构建监控页面需要的集群健康缓存。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-switch v-model="taskDraft.policy.warm_cluster_monitoring" />
              </el-form-item>
              <el-form-item v-if="configForm.type === 'monitoring_cache_warmup'">
                <template #label>
                  <span class="label-with-tip">
                    预热表格
                    <el-tooltip content="是否提前构建节点健康表格使用的数据缓存。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-switch v-model="taskDraft.policy.warm_node_table_metrics" />
              </el-form-item>
              <el-form-item v-if="configForm.type === 'platform_variable_sampling'">
                <template #label>
                  <span class="label-with-tip">
                    单变量上限
                    <el-tooltip content="单个参数在一个集群里最多写入多少条样本，防止采样量过大。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-input-number v-model="taskDraft.policy.max_samples_per_variable" :min="100" :max="50000" :step="100" controls-position="right" class="full-width" />
              </el-form-item>
              <el-form-item v-if="configForm.type === 'platform_variable_sampling'">
                <template #label>
                  <span class="label-with-tip">
                    遵守刷新
                    <el-tooltip content="是否遵守平台参数自身的 refresh_seconds，避免采样过快或过慢。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-switch v-model="taskDraft.policy.respect_variable_refresh" />
              </el-form-item>
              <el-form-item v-if="configForm.type === 'monitoring_cache_warmup'">
                <template #label>
                  <span class="label-with-tip">
                    兜底 TTL
                    <el-tooltip content="模板里没给 TTL 时，后端默认用这个时长。" placement="top">
                      <el-icon class="label-tip-icon"><QuestionFilled /></el-icon>
                    </el-tooltip>
                  </span>
                </template>
                <el-input-number v-model="taskDraft.policy.fallback_cache_ttl_seconds" :min="30" :max="604800" :step="30" controls-position="right" class="full-width" />
              </el-form-item>
            </div>
          </div>
        </el-form>
      </div>
      <template #footer>
        <el-button @click="configDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="savingID === editingTask?.id || creating" @click="saveConfig">{{ editingTask ? '保存配置' : '创建任务' }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { QuestionFilled, Refresh } from '@element-plus/icons-vue'
import { getClusters, type ClusterItem } from '../api/assets'
import { getDataSources, type DataSourceItem } from '../api/datasources'
import { getPlatformVariables, type PlatformVariableItem } from '../api/platformVariables'
import {
  createScheduledTask,
  deleteScheduledTask,
  exportScheduledTasks,
  getScheduledTasks,
  importScheduledTasks,
  runScheduledTask,
  updateScheduledTask,
  type ScheduledTask,
  type ScheduledTaskPayload,
} from '../api/system'

type ScheduledTaskType = 'prometheus_status_sync' | 'monitoring_cache_warmup' | 'platform_variable_sampling'

interface TaskDraft {
  source: {
    kind: 'prometheus'
    data_source_keys: string[]
    cluster_codes: string[]
  }
  query: {
    mode: string
    template: string
    variable_keys: string[]
    source_types: string[]
    usages: string[]
  }
  transform: {
    mode: string
  }
  sink: {
    kind: 'cache' | 'sample_table'
    target: string
    ttl_seconds: number
    cleanup_expired_samples: boolean
    cleanup_batch_size: number
  }
  policy: {
    sync_cluster_status: boolean
    warm_cluster_monitoring: boolean
    warm_node_table_metrics: boolean
    use_template_cache_ttl: boolean
    fallback_cache_ttl_seconds: number
    max_samples_per_variable: number
    respect_variable_refresh: boolean
    cleanup_expired_samples: boolean
    cleanup_batch_size: number
  }
}

const loading = ref(false)
const savingID = ref<number>()
const runningID = ref<number>()
const creating = ref(false)
const activeTaskView = ref<'definition' | 'runtime'>('definition')
const tasks = ref<ScheduledTask[]>([])
const dataSources = ref<DataSourceItem[]>([])
const clusters = ref<ClusterItem[]>([])
const platformVariables = ref<PlatformVariableItem[]>([])
const configDialogVisible = ref(false)
const editingTask = ref<ScheduledTask | null>(null)
const importInput = ref<HTMLInputElement | null>(null)
const taskScope = reactive<{
  source: 'all' | 'selected'
  cluster: 'all' | 'selected'
  variables: 'all' | 'selected'
  sourceTypes: 'all' | 'selected'
  usages: 'all' | 'selected'
}>({
  source: 'all',
  cluster: 'all',
  variables: 'all',
  sourceTypes: 'all',
  usages: 'all',
})
const configForm = reactive<{
  key: string
  name: string
  type: ScheduledTaskType
  enabled: boolean
  interval_seconds: number
}>({
  key: '',
  name: '',
  type: 'prometheus_status_sync',
  enabled: true,
  interval_seconds: 60,
})
const taskDraft = reactive<TaskDraft>(createTaskDraft('prometheus_status_sync'))

const taskTypeOptions = [
  { label: 'Prometheus 状态同步', value: 'prometheus_status_sync' },
  { label: '监控缓存预热', value: 'monitoring_cache_warmup' },
  { label: '平台变量采样', value: 'platform_variable_sampling' },
]

const sourceTypeOptions = [
  { label: '作业监控', value: 'job_monitoring' },
  { label: '节点健康', value: 'node_health' },
  { label: '数据源', value: 'datasource' },
  { label: '调度器', value: 'scheduler' },
  { label: 'PromQL', value: 'promql' },
  { label: '转换', value: 'transform' },
]

const usageOptions = [
  { label: '作业查询', value: 'job_query' },
  { label: '作业聚合', value: 'job_aggregation' },
  { label: '作业表格', value: 'job_table' },
  { label: '作业汇总', value: 'job_summary' },
  { label: '作业 Top', value: 'job_top' },
  { label: '节点健康', value: 'node_health' },
  { label: '数据源发现', value: 'datasource_discovery' },
  { label: '调度规则', value: 'scheduler_rules' },
  { label: '监控块', value: 'monitoring_block' },
  { label: '平台参数采样', value: 'platform_variable_sampling' },
]

const transformOptions = [
  { label: '无转换', value: 'none' },
  { label: '采样转换', value: 'sample' },
  { label: '聚合转换', value: 'aggregate' },
  { label: '映射转换', value: 'map' },
]

const sinkKindOptions = [
  { label: '缓存', value: 'cache' },
  { label: '样本表', value: 'sample_table' },
]

const prometheusDataSourceCount = computed(() => dataSources.value.filter((item) => item.type === 'prometheus').length)
const hasPrometheusDataSources = computed(() => prometheusDataSourceCount.value > 0)
const enabledCount = computed(() => tasks.value.filter((item) => item.enabled).length)
const runningCount = computed(() => tasks.value.filter((item) => item.status === 'running').length)
const failedCount = computed(() => tasks.value.filter((item) => item.status === 'failed').length)
const clusterOptions = computed(() => [...clusters.value].sort((left, right) => clusterOptionLabel(left).localeCompare(clusterOptionLabel(right), 'zh-Hans-CN')))
const platformVariableOptions = computed(() =>
  [...platformVariables.value].sort((left, right) => {
    const leftScore = left.priority || 0
    const rightScore = right.priority || 0
    if (leftScore !== rightScore) return leftScore - rightScore
    return `${left.key}`.localeCompare(`${right.key}`, 'zh-Hans-CN')
  }),
)

async function loadData() {
  loading.value = true
  try {
    const taskRes = await getScheduledTasks()
    tasks.value = taskRes.items
    try {
      const dataSourceRes = await getDataSources({ page: 1, page_size: 200, type: 'prometheus' })
      dataSources.value = dataSourceRes.items
    } catch {
      dataSources.value = []
    }
    try {
      const clusterRes = await getClusters({ page: 1, page_size: 500 })
      clusters.value = clusterRes.items
    } catch {
      clusters.value = []
    }
    try {
      const variableRes = await getPlatformVariables({ page: 1, page_size: 500, enabled: true })
      platformVariables.value = variableRes.items
    } catch {
      platformVariables.value = []
    }
  } catch {
    ElMessage.error('加载调度任务失败')
  } finally {
    loading.value = false
  }
}

async function saveTask(row: ScheduledTask) {
  savingID.value = row.id
  try {
    await updateScheduledTask(row.id, {
      key: row.key,
      name: row.name,
      type: row.type,
      enabled: row.enabled,
      interval_seconds: row.interval_seconds,
      config: row.config || {},
    })
    ElMessage.success('任务已更新')
    await loadData()
  } catch {
    ElMessage.error('更新任务失败')
  } finally {
    savingID.value = undefined
  }
}

function openCreate() {
  if (!hasPrometheusDataSources.value) {
    ElMessage.warning('请先添加 Prometheus 数据源，再创建调度任务')
    return
  }
  editingTask.value = null
  configForm.type = 'prometheus_status_sync'
  configForm.key = ''
  configForm.name = ''
  configForm.enabled = true
  configForm.interval_seconds = 60
  hydrateTaskDraft(configForm.type)
  configDialogVisible.value = true
}

function openConfig(row: ScheduledTask) {
  editingTask.value = row
  configForm.key = row.key
  configForm.name = row.name
  configForm.type = row.type as ScheduledTaskType
  configForm.enabled = row.enabled
  configForm.interval_seconds = row.interval_seconds
  hydrateTaskDraft(row.type as ScheduledTaskType, row.config || {})
  configDialogVisible.value = true
}

function handleTypeChange() {
  hydrateTaskDraft(configForm.type)
}

async function saveConfig() {
  if (!configForm.key.trim() || !configForm.name.trim()) {
    ElMessage.error('名称和 Key 不能为空')
    return
  }
  if (taskScope.source === 'selected' && taskDraft.source.data_source_keys.length === 0) {
    ElMessage.error('请至少选择一个 Prometheus 数据源')
    return
  }
  if (taskScope.cluster === 'selected' && taskDraft.source.cluster_codes.length === 0) {
    ElMessage.error('请至少选择一个集群')
    return
  }
  if (configForm.type === 'platform_variable_sampling') {
    if (taskScope.variables === 'selected' && taskDraft.query.variable_keys.length === 0) {
      ElMessage.error('请至少选择一个平台参数')
      return
    }
    if (taskScope.sourceTypes === 'selected' && taskDraft.query.source_types.length === 0) {
      ElMessage.error('请至少选择一个来源类型')
      return
    }
    if (taskScope.usages === 'selected' && taskDraft.query.usages.length === 0) {
      ElMessage.error('请至少选择一个用途')
      return
    }
  }
  if (configForm.type === 'prometheus_status_sync' && !taskDraft.query.template.trim()) {
    ElMessage.error('请填写 PromQL 模板')
    return
  }
  const payload = {
    key: configForm.key.trim(),
    name: configForm.name.trim(),
    type: configForm.type,
    enabled: configForm.enabled,
    interval_seconds: configForm.interval_seconds,
    config: buildTaskConfig(),
  }
  savingID.value = editingTask.value?.id
  creating.value = !editingTask.value
  try {
    if (editingTask.value) await updateScheduledTask(editingTask.value.id, payload)
    else await createScheduledTask(payload)
    ElMessage.success(editingTask.value ? '任务配置已保存' : '任务已创建')
    configDialogVisible.value = false
    await loadData()
  } catch {
    ElMessage.error('保存任务配置失败')
  } finally {
    savingID.value = undefined
    creating.value = false
  }
}

function triggerImport() {
  importInput.value?.click()
}

async function handleImportFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  try {
    const text = await file.text()
    const raw = JSON.parse(text)
    const items = normalizeTaskPackage(raw)
    if (items.length === 0) {
      ElMessage.warning('未找到可导入的任务配置')
      return
    }
    const res = await importScheduledTasks({ items })
    const imported = Number(res.imported || 0)
    if (imported === 0) {
      ElMessage.warning('未找到可导入的任务配置')
      return
    }
    ElMessage.success(`已导入 ${imported} 个任务配置`)
    await loadData()
  } catch {
    ElMessage.error('导入配置失败')
  }
}

async function exportTasks() {
  try {
    const res = await exportScheduledTasks()
    const payload = JSON.stringify(res.items || [], null, 2)
    const blob = new Blob([payload], { type: 'application/json;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = 'scheduled-tasks-config.json'
    link.click()
    URL.revokeObjectURL(url)
  } catch {
    ElMessage.error('导出配置失败')
  }
}

function normalizeTaskPackage(raw: unknown): ScheduledTaskPayload[] {
  const items = Array.isArray(raw) ? raw : (raw as { items?: unknown } | null | undefined)?.items
  if (!Array.isArray(items)) return []
  return items
    .map((item) => {
      if (!item || typeof item !== 'object') return null
      const record = item as Record<string, unknown>
      const key = String(record.key || '').trim()
      const name = String(record.name || '').trim()
      const type = String(record.type || '').trim()
      if (!key || !name || !type) return null
      return {
        key,
        name,
        type,
        enabled: Boolean(record.enabled ?? true),
        interval_seconds: Number(record.interval_seconds || 60),
        config: record.config && typeof record.config === 'object' ? (record.config as Record<string, unknown>) : {},
      }
    })
    .filter((item): item is ScheduledTaskPayload => Boolean(item))
}

async function runNow(row: ScheduledTask) {
  runningID.value = row.id
  try {
    const res = await runScheduledTask(row.id)
    if (res.status === 'error') {
      ElMessage.warning(res.error || '任务执行失败')
    } else {
      ElMessage.success(res.message || '任务已执行')
    }
    await loadData()
  } catch {
    ElMessage.error('执行任务失败')
  } finally {
    runningID.value = undefined
  }
}

async function removeTask(row: ScheduledTask) {
  try {
    await ElMessageBox.confirm(`确认删除调度任务 ${row.name}？`, '删除调度任务', { type: 'warning' })
    await deleteScheduledTask(row.id)
    ElMessage.success('任务已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除任务失败')
  }
}

function statusType(status: string) {
  if (status === 'success') return 'success'
  if (status === 'running') return 'warning'
  if (status === 'failed') return 'danger'
  return 'info'
}

function statusText(status: string) {
  if (status === 'success') return '成功'
  if (status === 'running') return '运行中'
  if (status === 'failed') return '失败'
  return '空闲'
}

function formatTime(value?: string) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function formatDuration(value: number) {
  if (!value) return '-'
  if (value < 1000) return `${value}ms`
  return `${(value / 1000).toFixed(1)}s`
}

function configSummary(task: ScheduledTask) {
  return configSummaryFrom(task.type, task.config || {})
}

function createTaskDraft(type: string): TaskDraft {
  const draft: TaskDraft = {
    source: {
      kind: 'prometheus',
      data_source_keys: [],
      cluster_codes: [],
    },
    query: {
      mode: type,
      template: type === 'prometheus_status_sync' ? 'up{${cluster_label}="$cluster"}' : '',
      variable_keys: [],
      source_types: [],
      usages: [],
    },
    transform: {
      mode: 'none',
    },
    sink: {
      kind: type === 'platform_variable_sampling' ? 'sample_table' : 'cache',
      target:
        type === 'prometheus_status_sync'
          ? 'cluster_summary'
          : type === 'monitoring_cache_warmup'
            ? 'monitoring_cache'
            : 'platform_variable_samples',
      ttl_seconds: type === 'platform_variable_sampling' ? 604800 : 120,
      cleanup_expired_samples: type === 'platform_variable_sampling',
      cleanup_batch_size: 5000,
    },
    policy: {
      sync_cluster_status: type === 'prometheus_status_sync',
      warm_cluster_monitoring: type === 'monitoring_cache_warmup',
      warm_node_table_metrics: false,
      use_template_cache_ttl: true,
      fallback_cache_ttl_seconds: 120,
      max_samples_per_variable: 1000,
      respect_variable_refresh: true,
      cleanup_expired_samples: true,
      cleanup_batch_size: 5000,
    },
  }
  if (type === 'platform_variable_sampling') {
    draft.transform.mode = 'sample'
  }
  return draft
}

function hydrateTaskDraft(type: string, config: Record<string, unknown> = {}) {
  const next = createTaskDraft(type)
  const source = section(config, 'source')
  const query = section(config, 'query')
  const transform = section(config, 'transform')
  const sink = section(config, 'sink')
  const policy = section(config, 'policy')

  next.source.kind = stringText(source.kind, 'prometheus') as 'prometheus'
  next.source.data_source_keys = stringArray(source.data_source_keys)
  next.source.cluster_codes = stringArray(source.cluster_codes)

  next.query.mode = stringText(query.mode, type)
  next.query.template = stringText(query.template, '')
  next.query.variable_keys = stringArray(query.variable_keys)
  next.query.source_types = stringArray(query.source_types)
  next.query.usages = stringArray(query.usages)

  next.transform.mode = stringText(transform.mode, next.transform.mode)

  next.sink.kind = stringText(sink.kind, next.sink.kind) as 'cache' | 'sample_table'
  next.sink.target = stringText(sink.target, next.sink.target)
  next.sink.ttl_seconds = numberValue(sink.ttl_seconds, next.sink.ttl_seconds)
  next.sink.cleanup_expired_samples = booleanValue(sink.cleanup_expired_samples, next.sink.cleanup_expired_samples)
  next.sink.cleanup_batch_size = numberValue(sink.cleanup_batch_size, next.sink.cleanup_batch_size)

  next.policy.sync_cluster_status = booleanValue(policy.sync_cluster_status, next.policy.sync_cluster_status)
  next.policy.warm_cluster_monitoring = booleanValue(policy.warm_cluster_monitoring, next.policy.warm_cluster_monitoring)
  next.policy.warm_node_table_metrics = booleanValue(policy.warm_node_table_metrics, next.policy.warm_node_table_metrics)
  next.policy.use_template_cache_ttl = booleanValue(policy.use_template_cache_ttl, next.policy.use_template_cache_ttl)
  next.policy.fallback_cache_ttl_seconds = numberValue(policy.fallback_cache_ttl_seconds, next.policy.fallback_cache_ttl_seconds)
  next.policy.max_samples_per_variable = numberValue(policy.max_samples_per_variable, next.policy.max_samples_per_variable)
  next.policy.respect_variable_refresh = booleanValue(policy.respect_variable_refresh, next.policy.respect_variable_refresh)
  next.policy.cleanup_expired_samples = booleanValue(policy.cleanup_expired_samples, next.policy.cleanup_expired_samples)
  next.policy.cleanup_batch_size = numberValue(policy.cleanup_batch_size, next.policy.cleanup_batch_size)

  assignTaskDraft(next)
  taskScope.source = next.source.data_source_keys.length > 0 ? 'selected' : 'all'
  taskScope.cluster = next.source.cluster_codes.length > 0 ? 'selected' : 'all'
  taskScope.variables = next.query.variable_keys.length > 0 ? 'selected' : 'all'
  taskScope.sourceTypes = next.query.source_types.length > 0 ? 'selected' : 'all'
  taskScope.usages = next.query.usages.length > 0 ? 'selected' : 'all'
}

function buildTaskConfig() {
  return {
    source: {
      kind: taskDraft.source.kind,
      data_source_keys: taskScope.source === 'selected' ? [...taskDraft.source.data_source_keys] : [],
      cluster_codes: taskScope.cluster === 'selected' ? [...taskDraft.source.cluster_codes] : [],
    },
    query: {
      mode: taskDraft.query.mode,
      template: taskDraft.query.template,
      variable_keys: taskScope.variables === 'selected' ? [...taskDraft.query.variable_keys] : [],
      source_types: taskScope.sourceTypes === 'selected' ? [...taskDraft.query.source_types] : [],
      usages: taskScope.usages === 'selected' ? [...taskDraft.query.usages] : [],
    },
    transform: {
      mode: taskDraft.transform.mode,
    },
    sink: {
      kind: taskDraft.sink.kind,
      target: taskDraft.sink.target,
      ttl_seconds: taskDraft.sink.ttl_seconds,
      cleanup_expired_samples: taskDraft.sink.cleanup_expired_samples,
      cleanup_batch_size: taskDraft.sink.cleanup_batch_size,
    },
    policy: {
      sync_cluster_status: taskDraft.policy.sync_cluster_status,
      warm_cluster_monitoring: taskDraft.policy.warm_cluster_monitoring,
      warm_node_table_metrics: taskDraft.policy.warm_node_table_metrics,
      use_template_cache_ttl: taskDraft.policy.use_template_cache_ttl,
      fallback_cache_ttl_seconds: taskDraft.policy.fallback_cache_ttl_seconds,
      max_samples_per_variable: taskDraft.policy.max_samples_per_variable,
      respect_variable_refresh: taskDraft.policy.respect_variable_refresh,
      cleanup_expired_samples: taskDraft.policy.cleanup_expired_samples,
      cleanup_batch_size: taskDraft.policy.cleanup_batch_size,
    },
  }
}

function scopeSummary(type: string, config: Record<string, unknown>) {
  const source = section(config, 'source')
  if (type === 'prometheus_status_sync') {
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}`
  }
  if (type === 'monitoring_cache_warmup') {
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}`
  }
  if (type === 'platform_variable_sampling') {
    const query = section(config, 'query')
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；变量：${scopeText(query.variable_keys, '全部平台参数')}`
  }
  return JSON.stringify(config)
}

function configSummaryFrom(type: string, config: Record<string, unknown>) {
  const source = section(config, 'source')
  const query = section(config, 'query')
  const sink = section(config, 'sink')
  const policy = section(config, 'policy')
  if (type === 'prometheus_status_sync') {
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}；查询：${stringText(query.mode, 'status_sync')}；目标：${stringText(sink.target, 'cluster_summary')}；状态同步：${booleanText(policy.sync_cluster_status, true)}；转换：${stringText(section(config, 'transform').mode, 'none')}；TTL：${numberText(sink.ttl_seconds, 120)}s`
  }
  if (type === 'monitoring_cache_warmup') {
    const useTemplateTTL = booleanValue(policy.use_template_cache_ttl, true)
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}；查询：${stringText(query.mode, 'monitoring_summary')}；目标：${stringText(sink.target, 'monitoring_cache')}；集群监控：${booleanText(policy.warm_cluster_monitoring, true)}；节点表格：${booleanText(policy.warm_node_table_metrics, false)}；转换：${stringText(section(config, 'transform').mode, 'none')}；TTL：${useTemplateTTL ? '模板配置' : `${numberText(policy.fallback_cache_ttl_seconds, 120)}s`}`
  }
  if (type === 'platform_variable_sampling') {
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；变量：${scopeText(query.variable_keys, '全部平台参数')}；集群：${scopeText(source.cluster_codes, '全部集群')}；来源：${scopeText(query.source_types, '全部来源')}；用途：${scopeText(query.usages, '全部用途')}；查询：${stringText(query.mode, 'platform_variable_sampling')}；目标：${stringText(sink.target, 'platform_variable_samples')}；转换：${stringText(section(config, 'transform').mode, 'sample')}；单变量上限：${numberText(policy.max_samples_per_variable, 1000)}`
  }
  return JSON.stringify(config)
}

function section(config: Record<string, unknown>, key: string) {
  const raw = config?.[key]
  return raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
}

function scopeText(value: unknown, emptyText: string) {
  return Array.isArray(value) && value.length ? value.join(', ') : emptyText
}

function stringArray(value: unknown) {
  if (!Array.isArray(value)) return []
  return value
    .map((item) => String(item).trim())
    .filter((item) => item.length > 0)
}

function booleanText(value: unknown, fallback: boolean) {
  const next = typeof value === 'boolean' ? value : fallback
  return next ? '开启' : '关闭'
}

function booleanValue(value: unknown, fallback: boolean) {
  return typeof value === 'boolean' ? value : fallback
}

function numberText(value: unknown, fallback: number) {
  const next = Number(value)
  return Number.isFinite(next) && next > 0 ? next : fallback
}

function stringText(value: unknown, fallback: string) {
  const next = typeof value === 'string' ? value.trim() : ''
  return next || fallback
}

function numberValue(value: unknown, fallback: number) {
  const next = Number(value)
  return Number.isFinite(next) && next > 0 ? next : fallback
}

function assignTaskDraft(next: TaskDraft) {
  taskDraft.source.kind = next.source.kind
  taskDraft.source.data_source_keys = [...next.source.data_source_keys]
  taskDraft.source.cluster_codes = [...next.source.cluster_codes]
  taskDraft.query.mode = next.query.mode
  taskDraft.query.template = next.query.template
  taskDraft.query.variable_keys = [...next.query.variable_keys]
  taskDraft.query.source_types = [...next.query.source_types]
  taskDraft.query.usages = [...next.query.usages]
  taskDraft.transform.mode = next.transform.mode
  taskDraft.sink.kind = next.sink.kind
  taskDraft.sink.target = next.sink.target
  taskDraft.sink.ttl_seconds = next.sink.ttl_seconds
  taskDraft.sink.cleanup_expired_samples = next.sink.cleanup_expired_samples
  taskDraft.sink.cleanup_batch_size = next.sink.cleanup_batch_size
  taskDraft.policy.sync_cluster_status = next.policy.sync_cluster_status
  taskDraft.policy.warm_cluster_monitoring = next.policy.warm_cluster_monitoring
  taskDraft.policy.warm_node_table_metrics = next.policy.warm_node_table_metrics
  taskDraft.policy.use_template_cache_ttl = next.policy.use_template_cache_ttl
  taskDraft.policy.fallback_cache_ttl_seconds = next.policy.fallback_cache_ttl_seconds
  taskDraft.policy.max_samples_per_variable = next.policy.max_samples_per_variable
  taskDraft.policy.respect_variable_refresh = next.policy.respect_variable_refresh
  taskDraft.policy.cleanup_expired_samples = next.policy.cleanup_expired_samples
  taskDraft.policy.cleanup_batch_size = next.policy.cleanup_batch_size
}

function clusterOptionLabel(item: ClusterItem) {
  const prefix = item.code || item.name || `#${item.id}`
  const suffix = item.name && item.name !== item.code ? ` · ${item.name}` : ''
  return `${prefix}${suffix}`
}

function platformVariableOptionLabel(item: PlatformVariableItem) {
  const prefix = item.key || `#${item.id}`
  const suffix = item.name && item.name !== item.key ? ` · ${item.name}` : ''
  const tail = item.source_type ? ` · ${item.source_type}` : ''
  return `${prefix}${suffix}${tail}`
}

onMounted(loadData)
</script>

<style scoped>
.hidden-input {
  display: none;
}

.task-config {
  display: grid;
  gap: 14px;
}

.config-header {
  display: flex;
  justify-content: space-between;
  gap: 16px;
  align-items: center;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px 16px;
}

.task-config :deep(.el-form-item) {
  min-width: 0;
  margin-bottom: 10px;
}

.task-config :deep(.el-form-item__label) {
  white-space: nowrap;
  line-height: 1.2;
}

.task-config :deep(.el-form-item__content) {
  min-width: 0;
}

.full-width {
  width: 100%;
}

.label-with-tip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  white-space: nowrap;
}

.label-tip-icon {
  color: var(--el-text-color-secondary);
  cursor: help;
  font-size: 14px;
}

.config-title {
  color: var(--ops-text);
  font-size: 16px;
  font-weight: 650;
}

.config-subtitle,
.config-summary,
.config-help {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.config-help {
  border-top: 1px solid var(--ops-border);
  padding-top: 10px;
  display: grid;
  gap: 4px;
}

.config-help-title {
  color: var(--ops-text);
  font-weight: 650;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
