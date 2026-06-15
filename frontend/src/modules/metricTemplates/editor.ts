import type { PlatformVariableItem } from '../../api/platformVariables'
import type { TemplateBlockDraft } from './types'

export function blockDraftFromConfig(raw: unknown, platformVariables: PlatformVariableItem[]): TemplateBlockDraft {
  const block = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const variableKey = String(block.variable_key || '')
  const variable = platformVariables.find((item) => item.key === variableKey)
  const displayType = String(block.display_type || block.type || 'line_chart')
  return {
    key: String(block.key || variable?.config?.block_key || variable?.config?.field || variable?.key || ''),
    variable_key: variableKey,
    title: String(block.title || variable?.name || ''),
    type: displayType,
    display_type: displayType,
    unit: String(block.unit || variable?.unit || ''),
    query: String(block.query || variable?.config?.query || ''),
    node_query: String(block.node_query || variable?.config?.node_query || ''),
    ttl_seconds: typeof block.ttl_seconds === 'number' ? block.ttl_seconds : undefined,
    cache_enabled: typeof block.cache_enabled === 'boolean' ? block.cache_enabled : undefined,
    cache_mode: block.cache_mode === 'prefer_cache' || block.cache_mode === 'cache_first' ? block.cache_mode : undefined,
    cache_ttl_seconds: typeof block.cache_ttl_seconds === 'number' ? block.cache_ttl_seconds : undefined,
    stale_ttl_seconds: typeof block.stale_ttl_seconds === 'number' ? block.stale_ttl_seconds : undefined,
    row_key_text: JSON.stringify(Array.isArray(block.row_key) ? block.row_key : [], null, 2),
    queries_text: JSON.stringify(block.queries && typeof block.queries === 'object' ? block.queries : {}, null, 2),
    columns_text: JSON.stringify(Array.isArray(block.columns) ? block.columns : [], null, 2),
    description: String(block.description || ''),
  }
}

export function blockConfigFromDraft(draft: TemplateBlockDraft) {
  const displayType = draft.display_type || draft.type || 'line_chart'
  const hasVariable = Boolean(draft.variable_key.trim())
  const block: Record<string, unknown> = {
    key: draft.key.trim(),
    type: displayType,
    display_type: displayType,
  }
  if (hasVariable) {
    block.variable_key = draft.variable_key.trim()
  } else {
    block.title = draft.title.trim() || draft.key.trim()
    if (draft.unit.trim()) block.unit = draft.unit.trim()
  }
  if (draft.description.trim()) block.description = draft.description.trim()
  if (draft.ttl_seconds) block.ttl_seconds = draft.ttl_seconds
  if (typeof draft.cache_enabled === 'boolean') block.cache_enabled = draft.cache_enabled
  if (draft.cache_mode) block.cache_mode = draft.cache_mode
  if (draft.cache_ttl_seconds) block.cache_ttl_seconds = draft.cache_ttl_seconds
  if (draft.stale_ttl_seconds) block.stale_ttl_seconds = draft.stale_ttl_seconds

  if (displayType === 'table') {
    block.row_key = parseJSONField(draft.row_key_text, [])
    block.queries = parseJSONField(draft.queries_text, {})
    block.columns = parseJSONField(draft.columns_text, [])
  } else if (!hasVariable) {
    block.query = draft.query.trim()
    if (draft.node_query.trim()) block.node_query = draft.node_query.trim()
  }
  return block
}

export function newTemplateBlock(type: 'line_chart' | 'table', index: number): TemplateBlockDraft {
  if (type === 'table') {
    return {
      key: `table_${index + 1}`,
      variable_key: '',
      title: '新表格',
      type: 'table',
      display_type: 'table',
      unit: '',
      query: '',
      node_query: '',
      cache_enabled: true,
      cache_mode: 'prefer_cache',
      cache_ttl_seconds: 60,
      stale_ttl_seconds: 1800,
      row_key_text: JSON.stringify(['name'], null, 2),
      queries_text: JSON.stringify({ value: 'metric_name{site="$cluster"}' }, null, 2),
      columns_text: defaultTableColumnsText(),
      description: '',
    }
  }
  return {
    key: `metric_${index + 1}`,
    variable_key: '',
    title: '新折线图',
    type: 'line_chart',
    display_type: 'line_chart',
    unit: '',
    query: 'metric_name{site="$cluster"}',
    node_query: '',
    cache_enabled: true,
    cache_mode: undefined,
    cache_ttl_seconds: undefined,
    stale_ttl_seconds: undefined,
    row_key_text: '[]',
    queries_text: '{}',
    columns_text: '[]',
    description: '',
  }
}

export function applyTableDefaults(row: TemplateBlockDraft) {
  row.cache_enabled = true
  row.cache_mode = 'prefer_cache'
  row.cache_ttl_seconds = row.cache_ttl_seconds || 60
  row.stale_ttl_seconds = row.stale_ttl_seconds || 1800
  row.row_key_text = JSON.stringify(['name'], null, 2)
  row.queries_text = JSON.stringify({ value: 'metric_name{site="$cluster"}' }, null, 2)
  row.columns_text = defaultTableColumnsText()
}

export function parseJSONField<T>(text: string, fallback: T): T {
  try {
    return JSON.parse(text || JSON.stringify(fallback))
  } catch {
    return fallback
  }
}

export function numberOrUndefined(value: unknown) {
  const number = Number(value)
  return Number.isFinite(number) && number > 0 ? number : undefined
}

export function variableDisplayOrder(variable: PlatformVariableItem) {
  const order = Number(variable.config?.display_order)
  return Number.isFinite(order) ? order : variable.priority || 1000
}

function defaultTableColumnsText() {
  return JSON.stringify([
    { key: 'name', title: '名称', source: 'label', label: 'name' },
    { key: 'value', title: '值', source: 'metric', query: 'value', format: 'number' },
  ], null, 2)
}
