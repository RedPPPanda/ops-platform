<template>
  <section class="panel">
    <div class="table-toolbar job-template-toolbar">
      <div class="toolbar-left">
        <el-select v-model="selectedTemplateID" placeholder="选择作业监控模板" filterable class="template-select" @change="loadTemplateConfig">
          <el-option v-for="template in templates" :key="template.id" :label="template.name" :value="template.id" />
        </el-select>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
      </div>
      <div class="toolbar-right">
        <el-button type="primary" :loading="saving" :disabled="!currentTemplate" @click="saveConfig">保存配置</el-button>
      </div>
    </div>

    <div class="panel-body">
      <el-empty v-if="!currentTemplate" description="暂无作业监控模板" />
      <el-tabs v-else v-model="editorMode" class="config-tabs" @tab-change="handleEditorTabChange">
        <el-tab-pane label="可视化配置" name="visual">
          <div class="job-config">
            <div class="form-grid">
              <el-form-item label="疑似闲置阈值">
                <el-input-number v-model="config.idle_cpu_usage_percent" :min="0" :max="100" :step="1" controls-position="right" @change="syncVisualToJSON" />
                <span class="unit-text">% CPU 申请量</span>
              </el-form-item>
              <el-form-item label="疑似超额阈值">
                <el-input-number v-model="config.overloaded_cpu_usage_percent" :min="100" :max="1000" :step="10" controls-position="right" @change="syncVisualToJSON" />
                <span class="unit-text">% CPU 申请量</span>
              </el-form-item>
            </div>

            <div class="template-help">
              <div class="help-block">
                <div class="help-title">模板语法</div>
                <div class="help-text">
                  使用 <code v-pre>{{ field }}</code> 引用字段，使用 <code v-pre>{{ field|formatter }}</code> 套用格式化方式，例如 <code v-pre>{{ cpu|cores }}</code> 表示把 CPU 使用核数按“核数”格式显示。
                </div>
              </div>
              <div class="help-block">
                <div class="help-title">悬浮提示变量</div>
                <div class="help-text">
                  “悬浮提示模板”引用的是“悬浮变量配置”里的 <code>name</code>，每个变量通过 <code>source</code> 指向作业字段；派生字段模板则直接引用作业字段。
                </div>
              </div>
              <div class="help-block help-block-wide">
                <div class="help-title">可用字段</div>
                <div class="help-tags">
                  <el-tag v-for="item in knownColumnOptions" :key="item.key" size="small" effect="plain">{{ item.key }} / {{ item.title }}</el-tag>
                </div>
              </div>
              <div class="help-block help-block-wide">
                <div class="help-title">可用格式化器</div>
                <div class="help-tags">
                  <el-tag v-for="item in formatterOptions" :key="item.key" size="small" effect="plain" type="info">{{ item.key }} / {{ item.title }}</el-tag>
                </div>
              </div>
            </div>

            <el-tabs v-model="activeConfigTab" class="config-subtabs" stretch @tab-click="rememberConfigScroll" @tab-change="restoreConfigScroll">
              <el-tab-pane label="展示字段" name="columns">
                <div class="section-header">
                  <span>字段与悬浮提示</span>
                  <div class="section-actions">
                    <el-button size="small" type="primary" @click="addColumn">新增字段</el-button>
                    <el-button size="small" @click="restoreDefaultColumns">恢复默认字段</el-button>
                  </div>
                </div>
                <div class="table-scroll">
                  <el-table ref="columnTableRef" :data="config.columns" border size="small" class="config-table column-table">
                  <el-table-column prop="enabled" label="显示" width="82" fixed="left">
                    <template #default="{ row }"><el-switch v-model="row.enabled" @change="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="key" label="字段" width="220" sortable>
                    <template #default="{ row }">
                      <el-select v-model="row.key" filterable allow-create default-first-option class="full-width" @change="handleColumnKeyChange(row)">
                        <el-option v-for="item in knownColumnOptions" :key="item.key" :label="`${item.key} / ${item.title}`" :value="item.key" />
                      </el-select>
                    </template>
                  </el-table-column>
                  <el-table-column prop="title" label="显示名称" width="180">
                    <template #default="{ row }"><el-input v-model="row.title" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="tooltip_template" label="悬浮提示模板" width="280">
                    <template #default="{ row }"><el-input v-model="row.tooltip_template" placeholder="例如 {{items}}" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="tooltip_variables_text" label="悬浮变量配置" min-width="520">
                    <template #default="{ row }">
                      <el-input v-model="row.tooltip_variables_text" type="textarea" :autosize="{ minRows: 2, maxRows: 6 }" @input="syncVisualToJSON" />
                    </template>
                  </el-table-column>
                  <el-table-column label="操作" width="88" fixed="right">
                    <template #default="{ $index }"><el-button size="small" type="danger" @click="removeColumn($index)">删除</el-button></template>
                  </el-table-column>
                  </el-table>
                </div>
              </el-tab-pane>
              <el-tab-pane v-if="false" label="派生字段" name="derived">
                <div class="section-header">
                  <span>规则生成字段</span>
                  <div class="section-actions">
                    <el-button size="small" type="primary" @click="addDerivedField">新增派生字段</el-button>
                    <el-button size="small" @click="restoreDefaultDerivedFields">恢复默认派生字段</el-button>
                  </div>
                </div>
                <div class="table-scroll">
                  <el-table :data="config.derived_fields" border size="small" row-key="key" class="config-table derived-table" :fit="false">
                  <el-table-column prop="key" label="字段" width="180" fixed="left">
                    <template #default="{ row }"><el-input v-model="row.key" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="title" label="名称" width="180">
                    <template #default="{ row }"><el-input v-model="row.title" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="type" label="类型" width="130">
                    <template #default="{ row }">
                      <el-select v-model="row.type" class="full-width" @change="syncVisualToJSON">
                        <el-option label="条件" value="condition" />
                        <el-option label="模板" value="template" />
                      </el-select>
                    </template>
                  </el-table-column>
                  <el-table-column prop="template" label="模板" width="340">
                    <template #default="{ row }"><el-input v-model="row.template" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="default_value" label="默认值" width="320">
                    <template #default="{ row }"><el-input v-model="row.default_value" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="rules_text" label="规则 JSON" width="520">
                    <template #default="{ row }">
                      <el-input v-model="row.rules_text" type="textarea" :autosize="{ minRows: 2, maxRows: 8 }" @input="syncVisualToJSON" />
                    </template>
                  </el-table-column>
                  <el-table-column label="操作" width="88" fixed="right">
                    <template #default="{ $index }"><el-button size="small" type="danger" @click="removeDerivedField($index)">删除</el-button></template>
                  </el-table-column>
                  </el-table>
                </div>
              </el-tab-pane>
              <el-tab-pane label="查询变量" name="queries">
                <div class="section-header">
                  <span>作业数据来源</span>
                  <div class="section-actions">
                    <el-button size="small" type="primary" @click="addQuery">新增查询</el-button>
                    <el-button size="small" @click="restoreDefaultQueries">恢复默认查询</el-button>
                  </div>
                </div>
                <div class="table-scroll">
                  <el-table ref="queryTableRef" :data="config.queries" border size="small" row-key="kind" class="config-table query-table" :fit="false">
                  <el-table-column prop="enabled" label="启用" width="78" fixed="left">
                    <template #default="{ row }"><el-switch v-model="row.enabled" @change="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="variable_key" label="平台变量" width="300">
                    <template #default="{ row }">
                      <el-select v-model="row.variable_key" filterable clearable class="full-width" @change="applyQueryVariable(row)">
                        <el-option v-for="item in knownQueryKinds" :key="item.variable.key" :label="`${item.variable.name}（${item.variable.key}）`" :value="item.variable.key" />
                      </el-select>
                    </template>
                  </el-table-column>
                  <el-table-column prop="kind" label="处理器" width="220">
                    <template #default="{ row }">
                      <el-select v-model="row.kind" filterable allow-create default-first-option class="full-width" :disabled="Boolean(row.variable_key)" @change="handleQueryKindChange(row)">
                        <el-option v-for="item in knownQueryKinds" :key="item.kind" :label="`${item.kind} / ${item.title}`" :value="item.kind" />
                      </el-select>
                    </template>
                  </el-table-column>
                  <el-table-column prop="title" label="名称" width="190">
                    <template #default="{ row }"><el-input v-model="row.title" :disabled="Boolean(row.variable_key)" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="query" label="PromQL" width="560">
                    <template #default="{ row }"><el-input v-model="row.query" type="textarea" :autosize="{ minRows: 2, maxRows: 6 }" :disabled="Boolean(row.variable_key)" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="description" label="说明" width="260">
                    <template #default="{ row }"><el-input v-model="row.description" :disabled="Boolean(row.variable_key)" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column label="操作" width="88" fixed="right">
                    <template #default="{ $index }"><el-button size="small" type="danger" @click="removeQuery($index)">删除</el-button></template>
                  </el-table-column>
                  </el-table>
                </div>
              </el-tab-pane>
              <el-tab-pane label="聚合规则" name="aggregation">
                <div class="section-header">
                  <span>查询结果如何合并成作业</span>
                  <div class="section-actions">
                    <el-button size="small" type="primary" @click="addAggregationRule">新增规则</el-button>
                    <el-button size="small" @click="restoreDefaultAggregationRules">恢复默认规则</el-button>
                  </div>
                </div>
                <div class="table-scroll">
                  <el-table ref="aggregationTableRef" :data="config.aggregation_rules" border size="small" row-key="kind" class="config-table aggregation-table" :fit="false">
                  <el-table-column prop="variable_key" label="规则变量" width="300" fixed="left">
                    <template #default="{ row }">
                      <el-select v-model="row.variable_key" filterable clearable class="full-width" @change="applyAggregationVariable(row)">
                        <el-option v-for="item in knownAggregationKinds" :key="item.variable.key" :label="`${item.variable.name}（${item.variable.key}）`" :value="item.variable.key" />
                      </el-select>
                    </template>
                  </el-table-column>
                  <el-table-column prop="kind" label="Kind" width="180">
                    <template #default="{ row }">
                      <el-select v-model="row.kind" filterable allow-create default-first-option class="full-width" :disabled="Boolean(row.variable_key)" @change="handleAggregationKindChange(row)">
                        <el-option v-for="item in knownAggregationKinds" :key="item.kind" :label="`${item.kind} / ${item.title}`" :value="item.kind" />
                      </el-select>
                    </template>
                  </el-table-column>
                  <el-table-column prop="title" label="名称" width="220">
                    <template #default="{ row }"><el-input v-model="row.title" :disabled="Boolean(row.variable_key)" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column prop="actions_text" label="动作配置" width="640">
                    <template #default="{ row }">
                      <el-input v-model="row.actions_text" type="textarea" :autosize="{ minRows: 2, maxRows: 8 }" :disabled="Boolean(row.variable_key)" @input="syncVisualToJSON" />
                    </template>
                  </el-table-column>
                  <el-table-column prop="description" label="说明" width="280">
                    <template #default="{ row }"><el-input v-model="row.description" :disabled="Boolean(row.variable_key)" @input="syncVisualToJSON" /></template>
                  </el-table-column>
                  <el-table-column label="操作" width="88" fixed="right">
                    <template #default="{ $index }"><el-button size="small" type="danger" @click="removeAggregationRule($index)">删除</el-button></template>
                  </el-table-column>
                  </el-table>
                </div>
              </el-tab-pane>
            </el-tabs>
          </div>
        </el-tab-pane>
        <el-tab-pane label="JSON" name="json">
          <el-input v-model="configText" type="textarea" :rows="22" @change="syncJSONToVisual" />
        </el-tab-pane>
      </el-tabs>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref } from 'vue'
import { ElMessage, type TableInstance } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getMetricTemplates, updateMetricTemplate, type MetricTemplateItem } from '../api/metricTemplates'
import { getPlatformVariables, type PlatformVariableItem } from '../api/platformVariables'

interface JobColumnConfig {
  key: string
  title: string
  enabled: boolean
  tooltip_template?: string
  tooltip_variables: TooltipVariableConfig[]
  tooltip_variables_text: string
}

interface TooltipVariableConfig {
  name: string
  title?: string
  source: string
  format?: string
  join?: string
}

interface JobQueryConfig {
  kind: string
  variable_key?: string
  title: string
  query: string
  enabled: boolean
  description?: string
}

interface AggregationActionConfig {
  op: string
  target?: string
  label?: string
  value?: string
  source?: string
  accuracy?: string
}

interface AggregationRuleConfig {
  kind: string
  variable_key?: string
  title: string
  description?: string
  actions: AggregationActionConfig[]
  actions_text: string
}

interface DerivedRuleConfig {
  field?: string
  operator?: string
  value?: string
  result?: string
  template?: string
  skip?: boolean
}

interface DerivedFieldConfig {
  key: string
  title?: string
  type: string
  expression?: string
  template?: string
  default_value?: string
  rules: DerivedRuleConfig[]
  rules_text: string
}

interface JobConfig {
  idle_cpu_usage_percent: number
  overloaded_cpu_usage_percent: number
  show_unbounded_memory: boolean
  columns: JobColumnConfig[]
  queries: JobQueryConfig[]
  aggregation_rules: AggregationRuleConfig[]
  derived_fields: DerivedFieldConfig[]
}

const loading = ref(false)
const saving = ref(false)
const templates = ref<MetricTemplateItem[]>([])
const selectedTemplateID = ref<number>()
const platformVariables = ref<PlatformVariableItem[]>([])
const formatterOptions = [
  { key: 'bytes', title: '字节自适应单位' },
  { key: 'cores', title: 'CPU 核数' },
  { key: 'percent', title: '百分比' },
  { key: 'rate', title: '速率自适应单位' },
  { key: 'integer', title: '整数' },
  { key: 'list', title: '列表拼接' },
  { key: 'time', title: 'Unix 秒时间戳' },
  { key: 'duration', title: '秒数时长' },
]
const configText = ref('')
const editorMode = ref<'visual' | 'json'>('visual')
const activeConfigTab = ref<'columns' | 'derived' | 'queries' | 'aggregation'>('columns')
const configTabScrollTop = ref(0)
const columnTableRef = ref<TableInstance>()
const queryTableRef = ref<TableInstance>()
const aggregationTableRef = ref<TableInstance>()

const currentTemplate = computed(() => templates.value.find((item) => item.id === selectedTemplateID.value))
const knownColumnOptions = computed(() =>
  platformVariables.value
    .filter((item) => item.config?.display_section === 'job_table')
    .sort((left, right) => variableDisplayOrder(left) - variableDisplayOrder(right))
    .map((item) => ({ key: String(item.config?.field || item.key), title: item.name, variable: item })),
)
const knownQueryVariables = computed(() =>
  platformVariables.value
    .filter((item) => item.config?.display_section === 'job_query' && typeof item.config?.query === 'string' && item.config.query.trim())
    .sort((left, right) => variableDisplayOrder(left) - variableDisplayOrder(right)),
)
const knownQueryKinds = computed<Array<{ kind: string; title: string; variable: PlatformVariableItem }>>(() =>
  knownQueryVariables.value.map((item) => ({
    kind: String(item.config?.kind || item.key),
    title: item.name,
    variable: item,
  })),
)
const knownAggregationVariables = computed(() =>
  platformVariables.value
    .filter((item) => item.config?.display_section === 'job_aggregation' && Array.isArray(item.config?.actions))
    .sort((left, right) => variableDisplayOrder(left) - variableDisplayOrder(right)),
)
const knownAggregationKinds = computed<Array<{ kind: string; title: string; variable: PlatformVariableItem }>>(() =>
  knownAggregationVariables.value.map((item) => ({
    kind: String(item.config?.kind || item.key),
    title: item.name,
    variable: item,
  })),
)
const config = reactive<JobConfig>(emptyConfig())

function variableDisplayOrder(variable: PlatformVariableItem) {
  const order = Number(variable.config?.display_order)
  return Number.isFinite(order) ? order : variable.priority || 1000
}

async function loadData() {
  loading.value = true
  try {
    const [templateRes, variableRes] = await Promise.all([
      getMetricTemplates({ page: 1, page_size: 100, type: 'job_panel' }),
      getPlatformVariables({ page: 1, page_size: 500, source_type: 'job_monitoring', enabled: true }),
    ])
    const response = templateRes
    platformVariables.value = variableRes.items
    templates.value = response.items
    if (!selectedTemplateID.value || !templates.value.some((item) => item.id === selectedTemplateID.value)) {
      selectedTemplateID.value = templates.value[0]?.id
    }
    loadTemplateConfig()
  } catch {
    ElMessage.error('加载作业监控配置失败')
  } finally {
    loading.value = false
  }
}

function loadTemplateConfig() {
  const template = currentTemplate.value
  Object.assign(config, normalizeConfig(template?.config?.job_monitoring))
  syncVisualToJSON()
  relayoutConfigTables()
}

async function saveConfig() {
  const template = currentTemplate.value
  if (!template) return
  const nextJobConfig = editorMode.value === 'json' ? parseJSONConfig() : serializedConfig()
  if (!nextJobConfig) return
  saving.value = true
  try {
    await updateMetricTemplate(template.id, {
      name: template.name,
      type: template.type,
      enabled: template.enabled,
      description: template.description,
      config: {
        ...(template.config || {}),
        job_monitoring: nextJobConfig,
      },
    })
    ElMessage.success('作业监控配置已保存')
    await loadData()
  } catch {
    ElMessage.error('保存作业监控配置失败')
  } finally {
    saving.value = false
  }
}

function syncVisualToJSON() {
  configText.value = JSON.stringify(serializedConfig(), null, 2)
}

function syncJSONToVisual() {
  const parsed = parseJSONConfig()
  if (!parsed) return false
  Object.assign(config, normalizeConfig(parsed))
  return true
}

function parseJSONConfig() {
  try {
    const parsed = JSON.parse(configText.value || '{}')
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      ElMessage.error('作业监控配置必须是 JSON 对象')
      return undefined
    }
    return parsed as Record<string, unknown>
  } catch {
    ElMessage.error('作业监控配置必须是合法 JSON')
    return undefined
  }
}

function serializedConfig() {
  return {
    idle_cpu_usage_percent: config.idle_cpu_usage_percent,
    overloaded_cpu_usage_percent: config.overloaded_cpu_usage_percent,
    show_unbounded_memory: config.show_unbounded_memory,
    columns: config.columns.map((item) => ({
      key: item.key,
      title: item.title,
      enabled: item.enabled,
      tooltip_template: item.tooltip_template || '',
      tooltip_variables: parseTooltipVariablesText(item.tooltip_variables_text, item.tooltip_variables),
    })),
    queries: config.queries.map((item) => {
      const query: Record<string, unknown> = {
        kind: item.kind,
        enabled: item.enabled,
      }
      if (item.variable_key) {
        query.variable_key = item.variable_key
      } else {
        query.title = item.title
        query.query = item.query
        query.description = item.description || ''
      }
      return query
    }),
    aggregation_rules: config.aggregation_rules.map((item) => {
      const rule: Record<string, unknown> = {
        kind: item.kind,
      }
      if (item.variable_key) {
        rule.variable_key = item.variable_key
      } else {
        rule.title = item.title
        rule.description = item.description || ''
        rule.actions = parseAggregationActionsText(item.actions_text, item.actions)
      }
      return rule
    }),
    derived_fields: config.derived_fields.map((item) => ({
      key: item.key,
      title: item.title || '',
      type: item.type || 'template',
      expression: item.expression || '',
      template: item.template || '',
      default_value: item.default_value || '',
      rules: parseDerivedRulesText(item.rules_text, item.rules),
    })),
  }
}

function normalizeConfig(raw: unknown): JobConfig {
  const source = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const defaults = defaultConfig()
  return {
    idle_cpu_usage_percent: normalizedNumber(source.idle_cpu_usage_percent, defaults.idle_cpu_usage_percent),
    overloaded_cpu_usage_percent: normalizedNumber(source.overloaded_cpu_usage_percent, defaults.overloaded_cpu_usage_percent),
    show_unbounded_memory: typeof source.show_unbounded_memory === 'boolean' ? source.show_unbounded_memory : defaults.show_unbounded_memory,
    columns: normalizeColumns(Array.isArray(source.columns) ? source.columns : defaultColumns()),
    queries: normalizeQueries(Array.isArray(source.queries) ? source.queries : defaultQueries()),
    aggregation_rules: normalizeAggregationRules(Array.isArray(source.aggregation_rules) ? source.aggregation_rules : defaultAggregationRules()),
    derived_fields: normalizeDerivedFields(Array.isArray(source.derived_fields) ? source.derived_fields : defaultDerivedFields()),
  }
}

function normalizeQueries(rawQueries: unknown[]) {
  const queries: JobQueryConfig[] = []
  for (const raw of rawQueries) {
    if (!raw || typeof raw !== 'object') continue
    const item = raw as Record<string, unknown>
    const variableKey = String(item.variable_key || '')
    const variable = knownQueryVariables.value.find((entry) => entry.key === variableKey)
    const kind = String(item.kind || variable?.config?.kind || '')
    if (!kind && !variableKey) continue
    queries.push({
      kind,
      variable_key: variableKey,
      title: String(item.title || variable?.name || defaultQueryTitle(kind)),
      query: String(item.query || variable?.config?.query || ''),
      enabled: item.enabled !== false,
      description: String(item.description || variable?.description || ''),
    })
  }
  return queries.length ? queries : defaultQueries()
}

function normalizeAggregationRules(rawRules: unknown[]) {
  const rules: AggregationRuleConfig[] = []
  for (const raw of rawRules) {
    if (!raw || typeof raw !== 'object') continue
    const item = raw as Record<string, unknown>
    const variableKey = String(item.variable_key || '')
    const variable = knownAggregationVariables.value.find((entry) => entry.key === variableKey)
    const kind = String(item.kind || variable?.config?.kind || '')
    if (!kind && !variableKey) continue
    const actions = normalizeAggregationActions(Array.isArray(item.actions) ? item.actions : Array.isArray(variable?.config?.actions) ? variable.config.actions : [])
    rules.push({
      kind,
      variable_key: variableKey,
      title: String(item.title || variable?.name || defaultAggregationTitle(kind)),
      description: String(item.description || variable?.description || ''),
      actions,
      actions_text: JSON.stringify(actions, null, 2),
    })
  }
  return rules.length ? rules : defaultAggregationRules()
}

function normalizeAggregationActions(rawActions: unknown[]) {
  const actions: AggregationActionConfig[] = []
  for (const raw of rawActions) {
    if (!raw || typeof raw !== 'object') continue
    const item = raw as Record<string, unknown>
    const op = String(item.op || '')
    if (!op) continue
    const next: AggregationActionConfig = { op }
    for (const key of ['target', 'label', 'value', 'source', 'accuracy'] as const) {
      if (item[key] !== undefined && item[key] !== null && String(item[key]) !== '') {
        next[key] = String(item[key])
      }
    }
    actions.push(next)
  }
  return actions
}

function normalizeColumns(rawColumns: unknown[]) {
  const columns: JobColumnConfig[] = []
  for (const raw of rawColumns) {
    if (!raw || typeof raw !== 'object') continue
    const item = raw as Record<string, unknown>
    const key = String(item.key || '')
    if (!key) continue
    const tooltipVariables = normalizeTooltipVariables(Array.isArray(item.tooltip_variables) ? item.tooltip_variables : defaultColumnTooltipVariables(key))
    columns.push({
      key,
      title: String(item.title || defaultColumnTitle(key)),
      enabled: item.enabled !== false,
      tooltip_template: String(item.tooltip_template || defaultColumnTooltip(key)),
      tooltip_variables: tooltipVariables,
      tooltip_variables_text: JSON.stringify(tooltipVariables, null, 2),
    })
  }
  return columns.length ? columns : defaultColumns()
}

function normalizedNumber(value: unknown, fallback: number) {
  const next = Number(value)
  return Number.isFinite(next) ? next : fallback
}

function defaultConfig(): JobConfig {
  return {
    idle_cpu_usage_percent: 10,
    overloaded_cpu_usage_percent: 120,
    show_unbounded_memory: false,
    columns: defaultColumns(),
    queries: defaultQueries(),
    aggregation_rules: defaultAggregationRules(),
    derived_fields: [],
  }
}

function emptyConfig(): JobConfig {
  return {
    idle_cpu_usage_percent: 10,
    overloaded_cpu_usage_percent: 120,
    show_unbounded_memory: false,
    columns: [],
    queries: [],
    aggregation_rules: [],
    derived_fields: [],
  }
}

function defaultColumns(): JobColumnConfig[] {
  return knownColumnOptions.value.map((item) => {
    const variable = item.variable
    const tooltipVariables = tooltipVariablesFromVariable(variable) || defaultColumnTooltipVariables(item.key)
    return {
      key: item.key,
      title: item.title,
      enabled: true,
      tooltip_template: String(variable.config?.tooltip_template || defaultColumnTooltip(item.key)),
      tooltip_variables: tooltipVariables,
      tooltip_variables_text: JSON.stringify(tooltipVariables, null, 2),
    }
  })
}

function defaultQueries(): JobQueryConfig[] {
  return knownQueryVariables.value.map((variable) => ({
    kind: String(variable.config?.kind || variable.key),
    variable_key: variable.key,
    title: variable.name,
    query: String(variable.config?.query || ''),
    enabled: variable.config?.display_enabled !== false,
    description: variable.description || '',
  }))
}

function defaultAggregationRules(): AggregationRuleConfig[] {
  return knownAggregationVariables.value.map((variable) => {
    const actions = normalizeAggregationActions(Array.isArray(variable.config?.actions) ? variable.config.actions : [])
    return {
      kind: String(variable.config?.kind || variable.key),
      variable_key: variable.key,
      title: variable.name,
      description: variable.description || '',
      actions,
      actions_text: JSON.stringify(actions, null, 2),
    }
  })
}

function addColumn() {
  config.columns.push({ key: 'custom_field', title: '自定义字段', enabled: true, tooltip_template: '', tooltip_variables: [], tooltip_variables_text: '[]' })
  syncVisualToJSON()
  relayoutConfigTables()
}

function removeColumn(index: number) {
  config.columns.splice(index, 1)
  syncVisualToJSON()
  relayoutConfigTables()
}

function restoreDefaultColumns() {
  config.columns = defaultColumns()
  syncVisualToJSON()
  relayoutConfigTables()
}

function handleColumnKeyChange(row: JobColumnConfig) {
  const variable = knownColumnOptions.value.find((item) => item.key === row.key)?.variable
  if (!row.title || row.title === '自定义字段') {
    row.title = variable?.name || defaultColumnTitle(row.key)
  }
  if (!row.tooltip_template) {
    row.tooltip_template = String(variable?.config?.tooltip_template || defaultColumnTooltip(row.key))
  }
  if (!row.tooltip_variables_text || row.tooltip_variables_text === '[]') {
    const tooltipVariables = (variable && tooltipVariablesFromVariable(variable)) || defaultColumnTooltipVariables(row.key)
    row.tooltip_variables = tooltipVariables
    row.tooltip_variables_text = JSON.stringify(tooltipVariables, null, 2)
  }
  syncVisualToJSON()
}

function handleEditorTabChange(name: string | number) {
  if (name === 'json') {
    syncVisualToJSON()
    return
  }
  syncJSONToVisual()
}

function rememberConfigScroll() {
  configTabScrollTop.value = window.scrollY
}

function restoreConfigScroll() {
  const top = configTabScrollTop.value
  nextTick(() => {
    window.requestAnimationFrame(() => {
      window.scrollTo({ top, left: window.scrollX, behavior: 'auto' })
      relayoutConfigTables()
    })
  })
}

function relayoutConfigTables() {
  nextTick(() => {
    window.requestAnimationFrame(() => {
      columnTableRef.value?.doLayout()
      queryTableRef.value?.doLayout()
      aggregationTableRef.value?.doLayout()
    })
  })
}

function addQuery() {
  config.queries.push({ kind: 'custom', variable_key: '', title: '自定义查询', enabled: true, query: '', description: '' })
  syncVisualToJSON()
  relayoutConfigTables()
}

function removeQuery(index: number) {
  config.queries.splice(index, 1)
  syncVisualToJSON()
  relayoutConfigTables()
}

function restoreDefaultQueries() {
  config.queries = defaultQueries()
  syncVisualToJSON()
  relayoutConfigTables()
}

function addAggregationRule() {
  config.aggregation_rules.push({ kind: 'custom', variable_key: '', title: '自定义聚合规则', description: '', actions: [], actions_text: '[]' })
  syncVisualToJSON()
  relayoutConfigTables()
}

function removeAggregationRule(index: number) {
  config.aggregation_rules.splice(index, 1)
  syncVisualToJSON()
  relayoutConfigTables()
}

function restoreDefaultAggregationRules() {
  config.aggregation_rules = defaultAggregationRules()
  syncVisualToJSON()
  relayoutConfigTables()
}

function handleAggregationKindChange(row: AggregationRuleConfig) {
  const variable = knownAggregationKinds.value.find((item) => item.kind === row.kind)?.variable
  if (variable && !row.variable_key) {
    row.variable_key = variable.key
    applyAggregationVariable(row)
    return
  }
  if (!row.title || row.title === '自定义聚合规则') {
    row.title = defaultAggregationTitle(row.kind)
  }
  syncVisualToJSON()
}

function applyAggregationVariable(row: AggregationRuleConfig) {
  const variable = knownAggregationVariables.value.find((item) => item.key === row.variable_key)
  if (!variable) {
    syncVisualToJSON()
    return
  }
  const actions = normalizeAggregationActions(Array.isArray(variable.config?.actions) ? variable.config.actions : [])
  row.kind = String(variable.config?.kind || row.kind || variable.key)
  row.title = variable.name
  row.description = variable.description || ''
  row.actions = actions
  row.actions_text = JSON.stringify(actions, null, 2)
  syncVisualToJSON()
}

function normalizeDerivedFields(rawFields: unknown[]) {
  const fields: DerivedFieldConfig[] = []
  for (const raw of rawFields) {
    if (!raw || typeof raw !== 'object') continue
    const item = raw as Record<string, unknown>
    const key = String(item.key || '')
    if (!key) continue
    const rules = normalizeDerivedRules(Array.isArray(item.rules) ? item.rules : [])
    fields.push({
      key,
      title: String(item.title || ''),
      type: String(item.type || 'template'),
      expression: String(item.expression || ''),
      template: String(item.template || ''),
      default_value: String(item.default_value || ''),
      rules,
      rules_text: JSON.stringify(rules, null, 2),
    })
  }
  return fields.length ? fields : defaultDerivedFields()
}

function normalizeDerivedRules(rawRules: unknown[]) {
  const rules: DerivedRuleConfig[] = []
  for (const raw of rawRules) {
    if (!raw || typeof raw !== 'object') continue
    const item = raw as Record<string, unknown>
    rules.push({
      field: String(item.field || ''),
      operator: String(item.operator || ''),
      value: String(item.value || ''),
      result: String(item.result || ''),
      template: String(item.template || ''),
      skip: item.skip === true,
    })
  }
  return rules
}

function parseDerivedRulesText(text: string, fallback: DerivedRuleConfig[]) {
  try {
    const parsed = JSON.parse(text || '[]')
    return normalizeDerivedRules(Array.isArray(parsed) ? parsed : [])
  } catch {
    return fallback
  }
}

function defaultDerivedFields(): DerivedFieldConfig[] {
  return normalizeDerivedFields([
    {
      key: 'cpu_usage_percent',
      title: 'CPU 利用率',
      type: 'expression',
      expression: 'cpu / allocated_cpu * 100',
      rules: [
        { field: 'allocated_cpu', operator: 'missing', skip: true },
        { field: 'allocated_cpu', operator: 'lte', value: '0', skip: true },
      ],
    },
    {
      key: 'health',
      title: '作业健康状态',
      type: 'condition',
      default_value: 'normal',
      rules: [
        { field: 'allocated_cpu', operator: 'missing', result: 'unknown' },
        { field: 'allocated_cpu', operator: 'lte', value: '0', result: 'unknown' },
        { field: 'cpu_usage_percent', operator: 'lt', value: '$idle_cpu_usage_percent', result: 'idle' },
        { field: 'cpu_usage_percent', operator: 'gt', value: '$overloaded_cpu_usage_percent', result: 'overloaded' },
      ],
    },
    {
      key: 'health_message',
      title: '作业健康说明',
      type: 'condition',
      default_value: '实际 {{cpu|cores}} / 申请 {{allocated_cpu|cores}}，约 {{cpu_usage_percent|percent}}',
      rules: [
        { field: 'allocated_cpu', operator: 'missing', template: '缺少 Job 级申请 CPU，无法判断闲置或超额运行' },
        { field: 'allocated_cpu', operator: 'lte', value: '0', template: '缺少 Job 级申请 CPU，无法判断闲置或超额运行' },
        { field: 'cpu_usage_percent', operator: 'lt', value: '$idle_cpu_usage_percent', template: 'CPU 使用低于申请量的 {{idle_cpu_usage_percent|percent}}；实际 {{cpu|cores}} / 申请 {{allocated_cpu|cores}}，约 {{cpu_usage_percent|percent}}' },
        { field: 'cpu_usage_percent', operator: 'gt', value: '$overloaded_cpu_usage_percent', template: 'CPU 使用高于申请量的 {{overloaded_cpu_usage_percent|percent}}，疑似超额运行或节点负载过高；实际 {{cpu|cores}} / 申请 {{allocated_cpu|cores}}，约 {{cpu_usage_percent|percent}}' },
      ],
    },
    {
      key: 'allocation_help',
      title: '申请量来源说明',
      type: 'template',
      template: '来自 Job 级 Slurm 申请 CPU 指标。',
      rules: [
        { field: 'allocation_accuracy', operator: 'eq', value: 'none', template: '缺少 Slurm 申请量指标。' },
      ],
    },
  ])
}

function addDerivedField() {
  config.derived_fields.push({ key: 'custom_field', title: '自定义派生字段', type: 'template', expression: '', template: '', default_value: '', rules: [], rules_text: '[]' })
  syncVisualToJSON()
}

function removeDerivedField(index: number) {
  config.derived_fields.splice(index, 1)
  syncVisualToJSON()
}

function restoreDefaultDerivedFields() {
  config.derived_fields = defaultDerivedFields()
  syncVisualToJSON()
}

function handleQueryKindChange(row: JobQueryConfig) {
  const variable = knownQueryKinds.value.find((item) => item.kind === row.kind)?.variable
  if (variable && !row.variable_key) {
    row.variable_key = variable.key
    applyQueryVariable(row)
    return
  }
  if (!row.title || row.title === '自定义查询') {
    row.title = defaultQueryTitle(row.kind)
  }
  syncVisualToJSON()
}

function applyQueryVariable(row: JobQueryConfig) {
  const variable = knownQueryVariables.value.find((item) => item.key === row.variable_key)
  if (!variable) {
    syncVisualToJSON()
    return
  }
  row.kind = String(variable.config?.kind || row.kind || variable.key)
  row.title = variable.name
  row.query = String(variable.config?.query || '')
  row.description = variable.description || ''
  syncVisualToJSON()
}

function defaultQueryTitle(kind: string) {
  return knownQueryKinds.value.find((item) => item.kind === kind)?.title || kind
}

function defaultAggregationTitle(kind: string) {
  return knownAggregationKinds.value.find((item) => item.kind === kind)?.title || kind
}

function parseAggregationActionsText(text: string, fallback: AggregationActionConfig[]) {
  try {
    const parsed = JSON.parse(text || '[]')
    if (!Array.isArray(parsed)) return fallback
    const actions = normalizeAggregationActions(parsed)
    return actions.length ? actions : fallback
  } catch {
    return fallback
  }
}

function defaultColumnTitle(key: string) {
  const variable = knownColumnOptions.value.find((item) => item.key === key)?.variable
  if (variable) return variable.name
  const titles: Record<string, string> = {
    job_id: 'Job ID',
    user: '用户',
    job_name: '名称',
    state: '状态',
    health: '健康',
    nodes: '节点',
    programs: '程序',
    partition: '分区',
    roles: '节点类型',
    submit_time: '提交时间',
    start_time: '开始时间',
    elapsed_seconds: '运行时长',
    queue_seconds: '排队时长',
    time_limit_seconds: '时间限制',
    time_left_seconds: '剩余时间',
    cpu: 'CPU 使用核数',
    allocated_cpu: '申请核数',
    cpu_usage_percent: 'CPU 利用率',
    memory: '作业内存',
    read_bps: '读取',
    write_bps: '写入',
    processes: '进程',
    allocated_gpu: '申请 GPU',
    gpu_usage_percent: 'GPU 利用率',
    gpu_memory: 'GPU 显存',
    gpu_processes: 'GPU 进程',
    gpu_identity: 'GPU 序号',
    observed_at: '观测时间',
  }
  return titles[key] || key
}

function tooltipVariablesFromVariable(variable: PlatformVariableItem): TooltipVariableConfig[] | undefined {
  const raw = variable.config?.tooltip_variables
  if (!Array.isArray(raw)) return undefined
  const items = normalizeTooltipVariables(raw)
  return items.length ? items : undefined
}

function defaultColumnTooltip(key: string) {
  const tooltips: Record<string, string> = {
    user: '{{value}}',
    job_name: '{{value}}',
    health: '{{message}}',
    nodes: '{{items}}',
    programs: '{{items}}',
    partition: '{{value}}',
    roles: '{{items}}',
    allocated_cpu: '{{help}}',
    gpu_identity: '{{items}}',
  }
  return tooltips[key] || ''
}

function defaultColumnTooltipVariables(key: string): TooltipVariableConfig[] {
  const variables: Record<string, TooltipVariableConfig[]> = {
    user: [{ name: 'value', title: '用户', source: 'user' }],
    job_name: [{ name: 'value', title: '作业名称', source: 'job_name' }],
    health: [{ name: 'message', title: '健康说明', source: 'health_message' }],
    nodes: [{ name: 'items', title: '完整节点列表', source: 'nodes', format: 'list', join: ', ' }],
    programs: [{ name: 'items', title: '完整程序列表', source: 'programs', format: 'list', join: ', ' }],
    partition: [{ name: 'value', title: '分区', source: 'partition' }],
    roles: [{ name: 'items', title: '完整节点类型列表', source: 'roles', format: 'list', join: ', ' }],
    submit_time: [{ name: 'value', title: '提交时间', source: 'submit_time', format: 'time' }],
    start_time: [{ name: 'value', title: '开始时间', source: 'start_time', format: 'time' }],
    allocated_cpu: [{ name: 'help', title: '申请核数说明', source: 'allocation_help' }],
    gpu_identity: [{ name: 'items', title: 'GPU 序号或 UUID', source: 'gpu_identity', format: 'list', join: ', ' }],
  }
  return variables[key] || []
}

function normalizeTooltipVariables(rawVariables: unknown[]) {
  const variables: TooltipVariableConfig[] = []
  for (const raw of rawVariables) {
    if (!raw || typeof raw !== 'object') continue
    const item = raw as Record<string, unknown>
    const name = String(item.name || '')
    const source = String(item.source || '')
    if (!name || !source) continue
    variables.push({
      name,
      title: String(item.title || ''),
      source,
      format: String(item.format || ''),
      join: String(item.join || ', '),
    })
  }
  return variables
}

function parseTooltipVariablesText(text: string, fallback: TooltipVariableConfig[]) {
  try {
    const parsed = JSON.parse(text || '[]')
    if (!Array.isArray(parsed)) return fallback
    return normalizeTooltipVariables(parsed)
  } catch {
    return fallback
  }
}

onMounted(loadData)
</script>

<style scoped>
.job-template-toolbar {
  align-items: center;
}

.toolbar-left,
.toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.toolbar-left {
  min-width: 0;
  flex: 1 1 420px;
}

.toolbar-right {
  flex: 0 0 auto;
  margin-left: auto;
}

.template-select {
  width: min(360px, 100%);
  flex: 0 1 360px;
}

.panel-body,
.config-tabs,
.job-config,
.config-subtabs {
  min-width: 0;
  max-width: 100%;
}

.config-tabs :deep(.el-tabs__content),
.config-subtabs :deep(.el-tabs__content) {
  overflow: hidden;
}

.job-config {
  display: grid;
  gap: 14px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

.unit-text {
  margin-left: 8px;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.template-help {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
  padding: 12px;
  border: 1px solid var(--ops-border);
  border-radius: 8px;
  background: #fbfcfe;
  min-width: 0;
}

.help-block {
  min-width: 0;
}

.help-block-wide {
  grid-column: 1 / -1;
}

.help-title {
  margin-bottom: 6px;
  color: var(--ops-text);
  font-size: 13px;
  font-weight: 600;
}

.help-text {
  color: var(--ops-text-muted);
  font-size: 12px;
  line-height: 1.7;
}

.help-text code {
  padding: 1px 5px;
  border-radius: 4px;
  background: #eef2f7;
  color: var(--ops-text);
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace;
  font-size: 12px;
}

.help-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  min-width: 0;
}

.column-toolbar {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.section-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-weight: 600;
  margin-bottom: 10px;
  min-width: 0;
}

.section-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  justify-content: flex-end;
}

.table-scroll {
  width: 100%;
  max-width: 100%;
  overflow: hidden;
}

.config-table {
  width: 100%;
  max-width: 100%;
}

.table-scroll :deep(.el-textarea__inner) {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace;
  font-size: 12px;
  line-height: 1.45;
}

.full-width {
  width: 100%;
}

@media (max-width: 900px) {
  .job-template-toolbar {
    align-items: stretch;
  }

  .toolbar-left,
  .toolbar-right {
    width: 100%;
    flex-basis: 100%;
  }

  .toolbar-right {
    margin-left: 0;
    justify-content: flex-end;
  }

  .template-select {
    flex: 1 1 auto;
  }

  .section-header {
    align-items: flex-start;
    flex-direction: column;
  }

  .section-actions {
    justify-content: flex-start;
  }

  .template-help {
    grid-template-columns: 1fr;
  }

  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
