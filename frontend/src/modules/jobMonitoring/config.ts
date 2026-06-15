import type { JobColumnConfig, JobConfig, JobVariableOption, TooltipVariableConfig } from './types'

export function variableDisplayOrder(variable: { config?: Record<string, unknown>; priority?: number }) {
  const order = Number(variable.config?.display_order)
  return Number.isFinite(order) ? order : variable.priority || 1000
}

export function emptyConfig(): JobConfig {
  return {
    show_unbounded_memory: false,
    columns: [],
    label_aliases_text: '{}',
    execution_subject_type: 'job',
    execution_identity_variable: 'job.id',
    execution_merge_strategy: 'merge_by_identity',
    execution_queries: [],
    identity_rules: [],
    aggregation_rules: [],
    derived_fields_text: '[]',
    finalize_rules_text: '[]',
    fields_text: '[]',
    support_queries_text: '{}',
    device_mappings_text: '[]',
    top_configs_text: '[]',
    summary_configs_text: '[]',
    sort_options_text: '[]',
    record_text: '{}',
    valid_job_states_text: '[]',
    health_labels_text: '{}',
    allocation_accuracy_labels_text: '{}',
  }
}

export function normalizeConfig(raw: unknown, knownColumnOptions: JobVariableOption[]): JobConfig {
  const source = objectConfig(raw)
  const executionPlan = objectConfig(source.execution_plan)
  const columns = normalizeColumns(Array.isArray(source.columns) ? source.columns : [], knownColumnOptions)
  return {
    show_unbounded_memory: typeof source.show_unbounded_memory === 'boolean' ? source.show_unbounded_memory : false,
    columns: columns.length ? columns : defaultColumns(knownColumnOptions),
    label_aliases_text: stringifySection(source.label_aliases, {}),
    execution_subject_type: String(executionPlan.subject_type || 'job'),
    execution_identity_variable: String(executionPlan.identity_variable || 'job.id'),
    execution_merge_strategy: String(objectConfig(executionPlan.merge).strategy || 'merge_by_identity'),
    execution_queries: normalizeExecutionQueries(Array.isArray(executionPlan.queries) ? executionPlan.queries : []),
    identity_rules: normalizeIdentityRules(Array.isArray(source.identity_rules) ? source.identity_rules : []),
    aggregation_rules: normalizeAggregationRules(Array.isArray(source.aggregation_rules) ? source.aggregation_rules : []),
    derived_fields_text: stringifySection(source.derived_fields, []),
    finalize_rules_text: stringifySection(source.finalize_rules, []),
    fields_text: stringifySection(source.fields, []),
    support_queries_text: stringifySection(source.support_queries, {}),
    device_mappings_text: stringifySection(source.device_mappings, []),
    top_configs_text: stringifySection(source.top_configs, []),
    summary_configs_text: stringifySection(source.summary_configs, []),
    sort_options_text: stringifySection(source.sort_options, []),
    record_text: stringifySection(source.record, {}),
    valid_job_states_text: stringifySection(source.valid_job_states, []),
    health_labels_text: stringifySection(source.health_labels, {}),
    allocation_accuracy_labels_text: stringifySection(source.allocation_accuracy_labels, {}),
  }
}

export function serializeConfig(config: JobConfig, baseConfig: Record<string, unknown>, parseSection: (text: string, label: string, fallback: unknown) => unknown | undefined) {
  const sections = {
    label_aliases: parseSection(config.label_aliases_text, 'label_aliases', {}),
    execution_plan: buildExecutionPlan(config),
    identity_rules: buildIdentityRules(config),
    aggregation_rules: buildAggregationRules(config),
    derived_fields: parseSection(config.derived_fields_text, 'derived_fields', []),
    finalize_rules: parseSection(config.finalize_rules_text, 'finalize_rules', []),
    fields: parseSection(config.fields_text, 'fields', []),
    support_queries: parseSection(config.support_queries_text, 'support_queries', {}),
    device_mappings: parseSection(config.device_mappings_text, 'device_mappings', []),
    top_configs: parseSection(config.top_configs_text, 'top_configs', []),
    summary_configs: parseSection(config.summary_configs_text, 'summary_configs', []),
    sort_options: parseSection(config.sort_options_text, 'sort_options', []),
    record: parseSection(config.record_text, 'record', {}),
    valid_job_states: parseSection(config.valid_job_states_text, 'valid_job_states', []),
    health_labels: parseSection(config.health_labels_text, 'health_labels', {}),
    allocation_accuracy_labels: parseSection(config.allocation_accuracy_labels_text, 'allocation_accuracy_labels', {}),
  }
  if (Object.values(sections).some((item) => item === undefined)) return undefined
  return {
    ...cloneConfig(baseConfig),
    ...sections,
    show_unbounded_memory: config.show_unbounded_memory,
    columns: config.columns.map((item) => ({
      variable_key: item.variable_key,
      title: item.title,
      enabled: item.enabled,
      tooltip_template: item.tooltip_template || '',
      tooltip_variables: parseTooltipVariablesText(item.tooltip_variables_text, item.tooltip_variables),
    })),
  }
}

export function defaultColumns(knownColumnOptions: JobVariableOption[]): JobColumnConfig[] {
  return knownColumnOptions.map((item) => {
    const variable = item.variable
    const tooltipVariables = tooltipVariablesFromVariable(variable) || []
    return {
      key: item.key,
      variable_key: variable.key,
      title: item.title,
      enabled: true,
      tooltip_template: String(variable.config?.tooltip_template || ''),
      tooltip_variables: tooltipVariables,
      tooltip_variables_text: JSON.stringify(tooltipVariables, null, 2),
    }
  })
}

export function tooltipVariablesFromVariable(variable: { config?: Record<string, unknown> }): TooltipVariableConfig[] | undefined {
  const raw = variable.config?.tooltip_variables
  if (!Array.isArray(raw)) return undefined
  const items = normalizeTooltipVariables(raw)
  return items.length ? items : undefined
}

export function normalizeTooltipVariables(rawVariables: unknown[]) {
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

export function parseTooltipVariablesText(text: string, fallback: TooltipVariableConfig[]) {
  try {
    const parsed = JSON.parse(text || '[]')
    if (!Array.isArray(parsed)) return fallback
    return normalizeTooltipVariables(parsed)
  } catch {
    return fallback
  }
}

export function objectConfig(raw: unknown): Record<string, unknown> {
  return raw && typeof raw === 'object' && !Array.isArray(raw) ? raw as Record<string, unknown> : {}
}

export function cloneConfig(raw: Record<string, unknown>) {
  return JSON.parse(JSON.stringify(raw || {})) as Record<string, unknown>
}

export function stringifySection(value: unknown, fallback: unknown) {
  return JSON.stringify(value === undefined || value === null ? fallback : value, null, 2)
}

export function numberValue(value: unknown, fallback: number) {
  const next = Number(value)
  return Number.isFinite(next) ? next : fallback
}

function normalizeColumns(rawColumns: unknown[], knownColumnOptions: JobVariableOption[]) {
  const columns: JobColumnConfig[] = []
  for (const raw of rawColumns) {
    if (!raw || typeof raw !== 'object') continue
    const item = raw as Record<string, unknown>
    const variableKey = String(item.variable_key || '')
    const legacyKey = String(item.key || '')
    const variable = knownColumnOptions.find((entry) => entry.variable.key === variableKey)?.variable
      || knownColumnOptions.find((entry) => entry.key === legacyKey)?.variable
    if (!variable) continue
    const key = String(variable.config?.field || variable.key)
    const tooltipVariables = normalizeTooltipVariables(Array.isArray(item.tooltip_variables) ? item.tooltip_variables : Array.isArray(variable?.config?.tooltip_variables) ? variable.config.tooltip_variables : [])
    columns.push({
      key,
      variable_key: variable.key,
      title: String(item.title || variable?.name || key),
      enabled: item.enabled !== false,
      tooltip_template: String(item.tooltip_template || variable?.config?.tooltip_template || ''),
      tooltip_variables: tooltipVariables,
      tooltip_variables_text: JSON.stringify(tooltipVariables, null, 2),
    })
  }
  return columns
}

function normalizeExecutionQueries(rawQueries: unknown[]) {
  return rawQueries
    .filter((raw) => raw && typeof raw === 'object')
    .map((raw) => {
      const item = raw as Record<string, unknown>
      return {
        variable_key: String(item.variable_key || ''),
        required: item.required === true,
        enabled: item.enabled !== false,
        order: numberValue(item.order, 100),
      }
    })
}

function normalizeIdentityRules(rawRules: unknown[]) {
  return rawRules
    .filter((raw) => raw && typeof raw === 'object')
    .map((raw) => {
      const item = raw as Record<string, unknown>
      const inputs = Array.isArray(item.inputs) ? item.inputs : []
      return {
        target_variable: String(item.target_variable || 'job.id'),
        target_field: String(item.target_field || 'job_id'),
        inputs: inputs
          .filter((input) => input && typeof input === 'object')
          .map((input) => {
            const entry = input as Record<string, unknown>
            return {
              variable_key: String(entry.variable_key || ''),
              value_from: String(entry.value_from || 'labels'),
              label_candidates_text: stringArray(entry.label_candidates).join(', '),
            }
          }),
      }
    })
}

function normalizeAggregationRules(rawRules: unknown[]) {
  return rawRules
    .filter((raw) => raw && typeof raw === 'object')
    .map((raw) => {
      const item = raw as Record<string, unknown>
      return {
        input_variable: String(item.input_variable || ''),
        target_kind: String(item.target_kind || ''),
        actions: normalizeAggregationActions(Array.isArray(item.actions) ? item.actions : []),
      }
    })
}

function normalizeAggregationActions(rawActions: unknown[]) {
  return rawActions
    .filter((raw) => raw && typeof raw === 'object')
    .map((raw) => {
      const item = raw as Record<string, unknown>
      const extra: Record<string, unknown> = {}
      for (const [key, value] of Object.entries(item)) {
        if (!['op', 'target_variable', 'target', 'label', 'value', 'require_valid_state'].includes(key)) {
          extra[key] = value
        }
      }
      return {
        op: String(item.op || ''),
        target_variable: String(item.target_variable || ''),
        target: String(item.target || ''),
        label: String(item.label || ''),
        value: String(item.value || ''),
        require_valid_state: item.require_valid_state === true,
        extra,
      }
    })
}

function buildExecutionPlan(config: JobConfig) {
  return {
    subject_type: config.execution_subject_type || 'job',
    identity_variable: config.execution_identity_variable || 'job.id',
    merge: { strategy: config.execution_merge_strategy || 'merge_by_identity' },
    queries: config.execution_queries
      .filter((item) => item.variable_key.trim())
      .map((item) => ({
        variable_key: item.variable_key.trim(),
        required: item.required,
        enabled: item.enabled,
        order: numberValue(item.order, 100),
      })),
  }
}

function buildIdentityRules(config: JobConfig) {
  return config.identity_rules
    .filter((rule) => rule.target_variable.trim())
    .map((rule) => ({
      target_variable: rule.target_variable.trim(),
      target_field: rule.target_field.trim(),
      inputs: rule.inputs
        .filter((input) => input.variable_key.trim())
        .map((input) => ({
          variable_key: input.variable_key.trim(),
          value_from: input.value_from.trim() || 'labels',
          label_candidates: splitCSV(input.label_candidates_text),
        })),
    }))
}

function buildAggregationRules(config: JobConfig) {
  const rules: Array<Record<string, unknown>> = []
  for (const rule of config.aggregation_rules) {
    if (!rule.input_variable.trim()) continue
    rules.push({
      input_variable: rule.input_variable.trim(),
      target_kind: rule.target_kind.trim(),
      actions: rule.actions
        .filter((action) => action.op.trim())
        .map((action) => {
          const next: Record<string, unknown> = { ...action.extra, op: action.op.trim() }
          if (action.target_variable.trim()) next.target_variable = action.target_variable.trim()
          if (action.target.trim()) next.target = action.target.trim()
          if (action.label.trim()) next.label = action.label.trim()
          if (action.value.trim()) next.value = action.value.trim()
          if (action.require_valid_state) next.require_valid_state = true
          return next
        }),
    })
  }
  return rules
}

function splitCSV(text: string) {
  return text.split(',').map((item) => item.trim()).filter(Boolean)
}

function stringArray(value: unknown) {
  if (!Array.isArray(value)) return []
  return value.map((item) => String(item).trim()).filter(Boolean)
}
