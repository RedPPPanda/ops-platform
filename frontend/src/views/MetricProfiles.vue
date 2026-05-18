<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">指标与显示模板</h1>
        <p class="page-subtitle">Prometheus 解析、运行态面板与节点列表列配置</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建模板</el-button>
      </el-space>
    </div>

    <section class="panel">
      <div class="table-toolbar profile-toolbar">
        <el-input v-model="keyword" placeholder="搜索名称" clearable class="search-input" />
        <el-select v-model="scopeType" placeholder="范围" clearable class="filter-select">
          <el-option label="global" value="global" />
          <el-option label="cluster" value="cluster" />
          <el-option label="node" value="node" />
        </el-select>
      </div>
      <div class="panel-body">
        <el-table :data="items" v-loading="loading" border>
          <el-table-column prop="name" label="名称" min-width="160" />
          <el-table-column label="数据源" min-width="160">
            <template #default="{ row }">{{ row.data_source?.name || row.data_source_id }}</template>
          </el-table-column>
          <el-table-column prop="scope_type" label="范围" width="100" />
          <el-table-column label="绑定对象" min-width="150">
            <template #default="{ row }">
              {{ row.cluster?.name || row.node?.hostname || '-' }}
            </template>
          </el-table-column>
          <el-table-column prop="priority" label="优先级" width="90" />
          <el-table-column label="状态" width="90">
            <template #default="{ row }">
              <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="170" fixed="right">
            <template #default="{ row }">
              <el-button size="small" @click="openEdit(row)">编辑</el-button>
              <el-button size="small" type="danger" @click="remove(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </section>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑模板' : '新建模板'" width="940px" class="profile-dialog">
      <el-tabs v-model="activeConfigTab" class="profile-editor-tabs">
        <el-tab-pane label="基础信息" name="basic">
          <el-form label-width="100px" class="profile-form">
            <div class="form-grid">
              <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
              <el-form-item label="数据源">
                <el-select v-model="form.data_source_id" class="full-width">
                  <el-option v-for="item in dataSources" :key="item.id" :label="item.name" :value="item.id" />
                </el-select>
              </el-form-item>
              <el-form-item label="范围">
                <el-segmented v-model="form.scope_type" :options="scopeOptions" />
              </el-form-item>
              <el-form-item v-if="form.scope_type === 'cluster'" label="集群">
                <el-select v-model="form.cluster_id" class="full-width" clearable>
                  <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
                </el-select>
              </el-form-item>
              <el-form-item v-if="form.scope_type === 'node'" label="节点">
                <el-select
                  v-model="form.node_id"
                  class="full-width"
                  filterable
                  remote
                  clearable
                  :remote-method="searchNodes"
                  :loading="nodesLoading"
                  placeholder="输入主机名或 IP 搜索"
                >
                  <el-option v-for="node in nodes" :key="node.id" :label="nodeOptionLabel(node)" :value="node.id" />
                </el-select>
              </el-form-item>
              <el-form-item label="优先级">
                <el-input-number v-model="form.priority" :min="1" :max="10000" controls-position="right" />
              </el-form-item>
              <el-form-item label="启用"><el-switch v-model="form.enabled" /></el-form-item>
            </div>
            <el-form-item label="说明"><el-input v-model="form.description" /></el-form-item>

            <div class="section-title">标签映射</div>
            <div class="mapping-list compact-list">
              <div v-for="(item, index) in labelMappings" :key="index" class="mapping-row">
                <el-input v-model="item.key" placeholder="平台变量，例如 cluster / instance / role" />
                <el-input v-model="item.value" placeholder="Prometheus 标签名" />
                <el-button @click="removeLabelMapping(index)">删除</el-button>
              </div>
              <el-button @click="addLabelMapping">新增映射</el-button>
            </div>
          </el-form>
        </el-tab-pane>

        <el-tab-pane label="运行态模板" name="templates">
          <el-form label-width="100px" class="profile-form">
            <div class="section-title">状态规则</div>
            <el-form-item label="状态查询"><el-input v-model="statusForm.query" /></el-form-item>
            <el-form-item label="状态时效">
              <el-space wrap>
                <el-input-number v-model="statusForm.stale_after_seconds" :min="30" :max="86400" controls-position="right" />
                <span class="inline-label">疑似异常</span>
                <el-input-number v-model="statusForm.offline_after_seconds" :min="60" :max="86400" controls-position="right" />
                <span class="inline-label">离线</span>
                <el-input-number v-model="statusForm.cache_ttl_seconds" :min="10" :max="3600" controls-position="right" />
                <span class="inline-label">缓存 TTL</span>
              </el-space>
            </el-form-item>

            <div class="template-summary">
              <div><strong>{{ parsePanelArray(clusterPanelsText).length }}</strong><span>集群面板</span></div>
              <div><strong>{{ parsePanelArray(nodePanelsText).length }}</strong><span>节点面板</span></div>
              <div><strong>{{ parsePanelArray(nodeTableColumnsText).length }}</strong><span>节点列表列</span></div>
              <div><strong>{{ alertRules.length }}</strong><span>告警规则</span></div>
            </div>

            <div class="section-title">告警规则</div>
            <div class="alert-rule-list">
              <div v-for="(rule, index) in alertRules" :key="index" class="alert-rule-row">
                <el-input v-model="rule.key" placeholder="规则标识" />
                <el-input v-model="rule.title" placeholder="规则名称" />
                <el-select v-model="rule.severity" placeholder="等级">
                  <el-option label="warning" value="warning" />
                  <el-option label="critical" value="critical" />
                </el-select>
                <el-select v-model="rule.operator" placeholder="条件">
                  <el-option label=">" value=">" />
                  <el-option label=">=" value=">=" />
                  <el-option label="<" value="<" />
                  <el-option label="<=" value="<=" />
                  <el-option label="==" value="==" />
                  <el-option label="!=" value="!=" />
                </el-select>
                <el-input-number v-model="rule.threshold" controls-position="right" />
                <el-input v-model="rule.unit" placeholder="单位" />
                <el-input-number v-model="rule.limit" :min="1" :max="100" controls-position="right" />
                <el-button @click="removeAlertRule(index)">删除</el-button>
                <el-input v-model="rule.query" class="alert-query" type="textarea" :rows="2" placeholder="PromQL" />
              </div>
              <el-button @click="addAlertRule">新增告警规则</el-button>
            </div>

            <el-collapse v-model="templateSections" class="template-collapse">
              <el-collapse-item title="集群面板 JSON" name="cluster">
                <el-input v-model="clusterPanelsText" type="textarea" :rows="8" placeholder="[]" />
              </el-collapse-item>
              <el-collapse-item title="节点面板 JSON" name="node">
                <el-input v-model="nodePanelsText" type="textarea" :rows="8" placeholder="[]" />
              </el-collapse-item>
              <el-collapse-item title="节点列表列 JSON" name="table">
                <el-input
                  v-model="nodeTableColumnsText"
                  type="textarea"
                  :rows="8"
                  placeholder='[{"key":"node_up","title":"在线","type":"status","query":"up{instance=\"$instance\"}"}]'
                />
              </el-collapse-item>
            </el-collapse>
          </el-form>
        </el-tab-pane>

        <el-tab-pane label="测试预览" name="preview">
          <el-form label-width="100px" class="profile-form">
            <div class="preview-picker">
              <el-select v-model="previewSource" class="preview-select" @change="syncPreviewQuery">
                <el-option label="状态查询" value="status" />
                <el-option v-for="item in previewPanelOptions" :key="item.value" :label="item.label" :value="item.value" />
                <el-option label="自定义查询" value="custom" />
              </el-select>
              <el-select v-model="previewClusterID" placeholder="集群变量" clearable class="preview-select">
                <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
              </el-select>
              <el-select
                v-model="previewNodeID"
                placeholder="搜索节点变量"
                filterable
                remote
                clearable
                class="preview-select"
                :remote-method="searchNodes"
                :loading="nodesLoading"
              >
                <el-option v-for="node in nodes" :key="node.id" :label="nodeOptionLabel(node)" :value="node.id" />
              </el-select>
              <el-button type="primary" :loading="previewing" @click="runPreview">测试</el-button>
            </div>
            <el-form-item label="PromQL">
              <el-input v-model="previewQuery" type="textarea" :rows="4" placeholder='例如：up{cluster="$cluster"} 或 up{instance="$instance"}' />
            </el-form-item>
            <div v-if="previewResult" class="preview-result">
              <div class="preview-status">
                <el-tag :type="previewStatusType(previewResult.status)">{{ previewResult.status }}</el-tag>
                <span>{{ previewResult.result_type || '-' }} / {{ previewResult.result_count }} 条</span>
                <span v-if="previewResult.message">{{ previewResult.message }}</span>
              </div>
              <el-input :model-value="previewResult.rendered_query" type="textarea" :rows="2" readonly />
              <div class="variable-list">
                <el-tag v-for="(value, key) in previewResult.variables" :key="key" size="small" effect="plain">
                  {{ key }}={{ value }}
                </el-tag>
              </div>
              <el-table v-if="previewResult.samples.length" :data="previewResult.samples" size="small" border class="preview-table">
                <el-table-column label="值" width="120">
                  <template #default="{ row }">{{ formatPreviewValue(row.value) }}</template>
                </el-table-column>
                <el-table-column label="时间" width="170">
                  <template #default="{ row }">{{ formatPreviewTime(row.observed_at) }}</template>
                </el-table-column>
                <el-table-column label="标签" min-width="260">
                  <template #default="{ row }">{{ formatPreviewMetric(row.metric) }}</template>
                </el-table-column>
              </el-table>
            </div>
          </el-form>
        </el-tab-pane>

        <el-tab-pane label="高级参数" name="advanced">
          <el-form label-width="100px" class="profile-form">
            <el-form-item label="扩展参数">
              <el-input v-model="configText" type="textarea" :rows="14" placeholder="{}" />
            </el-form-item>
          </el-form>
        </el-tab-pane>
      </el-tabs>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getClusters, getNodes, type ClusterItem, type NodeItem } from '../api/assets'
import { getDataSources, type DataSourceItem } from '../api/datasources'
import {
  createMetricProfile,
  deleteMetricProfile,
  getMetricProfiles,
  previewMetricProfile,
  updateMetricProfile,
  type MetricProfileItem,
  type MetricProfilePayload,
  type MetricProfilePreviewResponse,
} from '../api/metricProfiles'

const pageSize = 20
const loading = ref(false)
const saving = ref(false)
const items = ref<MetricProfileItem[]>([])
const dataSources = ref<DataSourceItem[]>([])
const clusters = ref<ClusterItem[]>([])
const nodes = ref<NodeItem[]>([])
const keyword = ref('')
const scopeType = ref('')
const dialogVisible = ref(false)
const editing = ref<MetricProfileItem | null>(null)
const activeConfigTab = ref('basic')
const templateSections = ref(['cluster'])
const configText = ref('{}')
const nodePanelsText = ref('[]')
const nodeTableColumnsText = ref('[]')
const clusterPanelsText = ref('[]')
const alertRules = ref<AlertRuleForm[]>([])
const previewSource = ref('status')
const previewQuery = ref('up')
const previewClusterID = ref<number | undefined>()
const previewNodeID = ref<number | undefined>()
const previewing = ref(false)
const previewResult = ref<MetricProfilePreviewResponse | null>(null)
const nodesLoading = ref(false)
const scopeOptions = [
  { label: '全局', value: 'global' },
  { label: '集群', value: 'cluster' },
  { label: '节点', value: 'node' },
]

const form = reactive<MetricProfilePayload>({
  name: '',
  data_source_id: 0,
  scope_type: 'cluster',
  cluster_id: undefined,
  node_id: undefined,
  priority: 100,
  enabled: true,
  config: {},
  description: '',
})

const labelMappings = ref<Array<{ key: string; value: string }>>([])

interface AlertRuleForm {
  key: string
  title: string
  query: string
  operator: string
  threshold: number
  severity: string
  unit: string
  limit: number
}

const statusForm = reactive({
  query: 'up',
  stale_after_seconds: 300,
  offline_after_seconds: 900,
  cache_ttl_seconds: 120,
})

const previewPanelOptions = computed(() => {
  const groups = [
    { prefix: 'cluster', label: '集群面板', text: clusterPanelsText.value },
    { prefix: 'node', label: '节点面板', text: nodePanelsText.value },
    { prefix: 'table', label: '节点列表列', text: nodeTableColumnsText.value },
  ]
  const panelOptions = groups.flatMap((group) =>
    parsePanelArray(group.text).map((item, index) => ({
      value: `${group.prefix}:${index}`,
      label: `${group.label} / ${panelTitle(item, index)}`,
    })),
  )
  const alertOptions = alertRules.value.map((rule, index) => ({
    value: `alert:${index}`,
    label: `告警规则 / ${rule.title || rule.key || `第 ${index + 1} 项`}`,
  }))
  return [...panelOptions, ...alertOptions]
})

async function loadData() {
  loading.value = true
  try {
    const [profilesRes, sourcesRes, clustersRes, nodesRes] = await Promise.all([
      getMetricProfiles({ page: 1, page_size: pageSize, keyword: keyword.value, scope_type: scopeType.value }),
      getDataSources({ page: 1, page_size: 100 }),
      getClusters({ page: 1, page_size: 100 }),
      getNodes({ page: 1, page_size: 200, sort_by: 'hostname', sort_order: 'asc' }),
    ])
    items.value = profilesRes.items
    dataSources.value = sourcesRes.items
    clusters.value = clustersRes.items
    nodes.value = nodesRes.items
  } catch (error) {
    ElMessage.error('加载指标配置失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  Object.assign(form, {
    name: '',
    data_source_id: dataSources.value[0]?.id || 0,
    scope_type: 'cluster',
    cluster_id: clusters.value[0]?.id,
    node_id: undefined,
    priority: 100,
    enabled: true,
    config: {},
    description: '',
  })
  resetParserForm({})
  configText.value = '{}'
  nodePanelsText.value = '[]'
  nodeTableColumnsText.value = '[]'
  clusterPanelsText.value = '[]'
  alertRules.value = []
  previewSource.value = 'status'
  previewQuery.value = statusForm.query
  previewClusterID.value = form.cluster_id || clusters.value[0]?.id
  previewNodeID.value = undefined
  previewResult.value = null
  activeConfigTab.value = 'basic'
  dialogVisible.value = true
}

function openEdit(item: MetricProfileItem) {
  editing.value = item
  Object.assign(form, {
    name: item.name,
    data_source_id: item.data_source_id,
    scope_type: item.scope_type,
    cluster_id: item.cluster_id,
    node_id: item.node_id,
    priority: item.priority,
    enabled: item.enabled,
    config: item.config || {},
    description: item.description,
  })
  resetParserForm(item.config || {})
  configText.value = JSON.stringify(advancedConfig(item.config || {}), null, 2)
  nodePanelsText.value = JSON.stringify(configPanels(item.config || {}, 'node_panels'), null, 2)
  nodeTableColumnsText.value = JSON.stringify(configPanels(item.config || {}, 'node_table_columns'), null, 2)
  clusterPanelsText.value = JSON.stringify(configPanels(item.config || {}, 'cluster_panels'), null, 2)
  alertRules.value = configAlertRules(item.config || {})
  previewSource.value = 'status'
  previewQuery.value = statusForm.query
  previewClusterID.value = item.cluster_id || item.cluster?.id || clusters.value[0]?.id
  previewNodeID.value = item.node_id || undefined
  previewResult.value = null
  activeConfigTab.value = 'basic'
  dialogVisible.value = true
}

async function save() {
  let extra: Record<string, unknown>
  let nodePanels: unknown
  let nodeTableColumns: unknown
  let clusterPanels: unknown
  try {
    extra = JSON.parse(configText.value || '{}')
  } catch (error) {
    ElMessage.error('扩展参数必须是合法 JSON')
    return
  }
  try {
    nodePanels = JSON.parse(nodePanelsText.value || '[]')
  } catch (error) {
    ElMessage.error('节点面板必须是合法 JSON')
    return
  }
  try {
    nodeTableColumns = JSON.parse(nodeTableColumnsText.value || '[]')
  } catch (error) {
    ElMessage.error('节点列表列必须是合法 JSON')
    return
  }
  try {
    clusterPanels = JSON.parse(clusterPanelsText.value || '[]')
  } catch (error) {
    ElMessage.error('集群面板必须是合法 JSON')
    return
  }
  if (!Array.isArray(nodePanels) || !Array.isArray(nodeTableColumns) || !Array.isArray(clusterPanels)) {
    ElMessage.error('面板配置必须是 JSON 数组')
    return
  }

  const payload = { ...form, config: buildConfig(extra, nodePanels, nodeTableColumns, clusterPanels) }
  if (payload.scope_type !== 'cluster') payload.cluster_id = undefined
  if (payload.scope_type !== 'node') payload.node_id = undefined

  saving.value = true
  try {
    if (editing.value) {
      await updateMetricProfile(editing.value.id, payload)
    } else {
      await createMetricProfile(payload)
    }
    ElMessage.success('指标配置已保存')
    dialogVisible.value = false
    await loadData()
  } catch (error) {
    ElMessage.error('保存指标配置失败')
  } finally {
    saving.value = false
  }
}

async function remove(item: MetricProfileItem) {
  try {
    await ElMessageBox.confirm(`确认删除指标配置 ${item.name}？`, '删除指标配置', { type: 'warning' })
    await deleteMetricProfile(item.id)
    ElMessage.success('指标配置已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error('删除指标配置失败')
  }
}

function resetParserForm(config: Record<string, unknown>) {
  const mapping = configObject(config.label_mapping)
  const entries = Object.entries({
    cluster: stringConfig(mapping, 'cluster', stringConfig(config, 'cluster_label', 'cluster')),
    instance: stringConfig(mapping, 'instance', stringConfig(config, 'instance_label', 'instance')),
    role: stringConfig(mapping, 'role', stringConfig(config, 'role_label', 'role')),
    job: stringConfig(mapping, 'job', stringConfig(config, 'job_label', 'job')),
    ...mapping,
  }).filter(([, value]) => typeof value === 'string' && value)
  labelMappings.value = entries.map(([key, value]) => ({ key, value: String(value) }))

  const status = configObject(config.status)
  Object.assign(statusForm, {
    query: stringConfig(status, 'query', stringConfig(config, 'status_query', 'up')),
    stale_after_seconds: numberConfig(status, 'stale_after_seconds', numberConfig(config, 'stale_after_seconds', 300)),
    offline_after_seconds: numberConfig(status, 'offline_after_seconds', numberConfig(config, 'offline_after_seconds', 900)),
    cache_ttl_seconds: numberConfig(status, 'cache_ttl_seconds', numberConfig(config, 'cache_ttl_seconds', 120)),
  })
}

function buildConfig(extra: Record<string, unknown>, nodePanels: unknown[], nodeTableColumns: unknown[], clusterPanels: unknown[]) {
  const label_mapping = labelMappings.value.reduce<Record<string, string>>((result, item) => {
    const key = item.key.trim()
    const value = item.value.trim()
    if (key && value) result[key] = value
    return result
  }, {})

  return {
    ...extra,
    label_mapping,
    status: {
      query: statusForm.query || 'up',
      stale_after_seconds: statusForm.stale_after_seconds || 300,
      offline_after_seconds: statusForm.offline_after_seconds || 900,
      cache_ttl_seconds: statusForm.cache_ttl_seconds || 120,
    },
    node_panels: nodePanels,
    node_table_columns: nodeTableColumns,
    cluster_panels: clusterPanels,
    monitoring_rules: buildAlertRules(),
  }
}

function advancedConfig(config: Record<string, unknown>) {
  const result = { ...config }
  delete result.label_mapping
  delete result.status
  delete result.panels
  delete result.node_panels
  delete result.node_table_columns
  delete result.cluster_panels
  delete result.monitoring_rules
  delete result.cluster_label
  delete result.instance_label
  delete result.role_label
  delete result.job_label
  delete result.status_query
  delete result.stale_after_seconds
  delete result.offline_after_seconds
  delete result.cache_ttl_seconds
  return result
}

function configAlertRules(config: Record<string, unknown>): AlertRuleForm[] {
  const raw = Array.isArray(config.monitoring_rules) ? config.monitoring_rules : []
  return raw.filter((item) => item && typeof item === 'object').map((item, index) => {
    const rule = item as Record<string, unknown>
    return {
      key: stringConfig(rule, 'key', `rule_${index + 1}`),
      title: stringConfig(rule, 'title', stringConfig(rule, 'key', `规则 ${index + 1}`)),
      query: stringConfig(rule, 'query', ''),
      operator: stringConfig(rule, 'operator', '>'),
      threshold: numberConfig(rule, 'threshold', 0),
      severity: stringConfig(rule, 'severity', 'warning'),
      unit: stringConfig(rule, 'unit', ''),
      limit: numberConfig(rule, 'limit', 10),
    }
  })
}

function buildAlertRules() {
  return alertRules.value
    .map((rule) => ({
      key: rule.key.trim(),
      title: rule.title.trim(),
      query: rule.query.trim(),
      operator: rule.operator || '>',
      threshold: Number(rule.threshold) || 0,
      severity: rule.severity || 'warning',
      unit: rule.unit.trim(),
      limit: Number(rule.limit) || 10,
    }))
    .filter((rule) => rule.key && rule.title && rule.query)
}

function addAlertRule() {
  alertRules.value.push({
    key: `rule_${alertRules.value.length + 1}`,
    title: '',
    query: '',
    operator: '>',
    threshold: 0,
    severity: 'warning',
    unit: '',
    limit: 10,
  })
}

function removeAlertRule(index: number) {
  alertRules.value.splice(index, 1)
}

function configPanels(config: Record<string, unknown>, key: 'node_panels' | 'node_table_columns' | 'cluster_panels') {
  if (Array.isArray(config[key])) return config[key]
  if (key === 'node_panels' && Array.isArray(config.panels)) return config.panels
  return []
}

function addLabelMapping() {
  labelMappings.value.push({ key: '', value: '' })
}

function removeLabelMapping(index: number) {
  labelMappings.value.splice(index, 1)
}

async function searchNodes(query: string) {
  nodesLoading.value = true
  try {
    const res = await getNodes({
      page: 1,
      page_size: 200,
      keyword: query,
      sort_by: 'hostname',
      sort_order: 'asc',
    })
    nodes.value = res.items
  } catch (error) {
    ElMessage.error('搜索节点失败')
  } finally {
    nodesLoading.value = false
  }
}

function nodeOptionLabel(node: NodeItem) {
  return `${node.cluster?.name || node.cluster_id} / ${node.hostname}`
}

async function runPreview() {
  let extra: Record<string, unknown>
  let nodePanels: unknown[]
  let nodeTableColumns: unknown[]
  let clusterPanels: unknown[]
  try {
    extra = JSON.parse(configText.value || '{}')
    nodePanels = parseRequiredPanelArray(nodePanelsText.value, '节点面板')
    nodeTableColumns = parseRequiredPanelArray(nodeTableColumnsText.value, '节点列表列')
    clusterPanels = parseRequiredPanelArray(clusterPanelsText.value, '集群面板')
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '测试配置必须是合法 JSON')
    return
  }
  if (!previewQuery.value.trim()) {
    ElMessage.error('PromQL 不能为空')
    return
  }

  previewing.value = true
  try {
    previewResult.value = await previewMetricProfile({
      data_source_id: form.data_source_id,
      cluster_id: previewClusterID.value,
      node_id: previewNodeID.value,
      config: buildConfig(extra, nodePanels, nodeTableColumns, clusterPanels),
      query: previewQuery.value,
    })
  } catch (error) {
    ElMessage.error('测试查询失败')
  } finally {
    previewing.value = false
  }
}

function syncPreviewQuery() {
  previewResult.value = null
  if (previewSource.value === 'status') {
    previewQuery.value = statusForm.query
    return
  }
  if (previewSource.value === 'custom') return

  const [group, indexText] = previewSource.value.split(':')
  const index = Number(indexText)
  if (group === 'alert') {
    const query = alertRules.value[index]?.query
    if (query) previewQuery.value = query
    return
  }

  const sourceText = group === 'cluster' ? clusterPanelsText.value : group === 'node' ? nodePanelsText.value : nodeTableColumnsText.value
  const panel = parsePanelArray(sourceText)[index]
  const query = panel?.query
  if (typeof query === 'string') previewQuery.value = query
}

function parsePanelArray(value: string): Array<Record<string, unknown>> {
  try {
    const parsed = JSON.parse(value || '[]')
    return Array.isArray(parsed) ? parsed.filter((item) => item && typeof item === 'object') as Array<Record<string, unknown>> : []
  } catch (error) {
    return []
  }
}

function parseRequiredPanelArray(value: string, label: string): unknown[] {
  const parsed = JSON.parse(value || '[]')
  if (!Array.isArray(parsed)) throw new Error(`${label}必须是 JSON 数组`)
  return parsed
}

function panelTitle(item: Record<string, unknown>, index: number) {
  const title = typeof item.title === 'string' && item.title.trim() ? item.title : undefined
  const key = typeof item.key === 'string' && item.key.trim() ? item.key : undefined
  return title || key || `第 ${index + 1} 项`
}

function previewStatusType(value: string) {
  if (value === 'normal') return 'success'
  if (value === 'no_data') return 'warning'
  if (value === 'error') return 'danger'
  return 'info'
}

function formatPreviewValue(value?: number) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  if (Math.abs(value) >= 100) return value.toFixed(0)
  if (Math.abs(value) >= 10) return value.toFixed(1)
  return value.toFixed(2)
}

function formatPreviewTime(value?: string) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function formatPreviewMetric(metric: Record<string, string>) {
  return Object.entries(metric || {}).map(([key, value]) => `${key}=${value}`).join(', ')
}

function configObject(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value) ? (value as Record<string, unknown>) : {}
}

function stringConfig(config: Record<string, unknown>, key: string, fallback: string) {
  const value = config[key]
  return typeof value === 'string' && value ? value : fallback
}

function numberConfig(config: Record<string, unknown>, key: string, fallback: number) {
  const value = config[key]
  if (typeof value === 'number') return value
  if (typeof value === 'string') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return fallback
}

watch([keyword, scopeType], () => {
  loadData()
})

onMounted(loadData)
</script>

<style scoped>
.profile-toolbar {
  flex-wrap: wrap;
  justify-content: flex-start;
}

.search-input {
  max-width: 260px;
}

.filter-select {
  width: 160px;
}

.full-width {
  width: 100%;
}

.profile-form {
  padding-top: 4px;
}

.profile-editor-tabs {
  min-height: 520px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 18px;
}

.section-title {
  margin: 10px 0 12px;
  color: var(--ops-text);
  font-size: 13px;
  font-weight: 700;
}

.mapping-list {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.mapping-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr) auto;
  gap: 10px;
}

.compact-list {
  padding-left: 100px;
}

.inline-label {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.template-summary {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  margin: 12px 0;
}

.template-summary > div {
  padding: 12px 14px;
  border: 1px solid var(--ops-border);
  border-radius: var(--ops-radius);
  background: var(--ops-surface-muted);
}

.template-summary strong {
  display: block;
  color: var(--ops-text);
  font-size: 22px;
  line-height: 1.2;
}

.template-summary span {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.template-collapse {
  border-top: 1px solid var(--ops-border);
  margin-top: 14px;
}

.alert-rule-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-bottom: 12px;
}

.alert-rule-row {
  display: grid;
  grid-template-columns:
    minmax(120px, 0.9fr)
    minmax(140px, 1fr)
    120px
    96px
    130px
    90px
    120px
    auto;
  gap: 10px;
  align-items: start;
  padding: 12px;
  border: 1px solid var(--ops-border);
  border-radius: var(--ops-radius);
  background: var(--ops-surface-muted);
}

.alert-query {
  grid-column: 1 / -1;
}

.preview-picker {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 14px;
}

.preview-select {
  width: 210px;
}

.preview-result {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-top: 12px;
}

.preview-status,
.variable-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 14px;
  align-items: center;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.preview-table {
  width: 100%;
}

@media (max-width: 760px) {
  .form-grid,
  .template-summary,
  .alert-rule-row {
    grid-template-columns: 1fr;
  }

  .alert-query {
    grid-column: auto;
  }

  .compact-list {
    padding-left: 0;
  }
}
</style>
