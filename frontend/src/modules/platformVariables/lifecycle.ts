import type { PlatformVariableItem, PlatformVariablePayload } from '../../api/platformVariables'
import type { VariableLifecycleForm } from './types'

export function defaultForm(): PlatformVariablePayload {
  return {
    key: '',
    name: '',
    source_type: '',
    value_type: 'string',
    scope_type: '',
    data_source_key: undefined,
    metric_template_key: undefined,
    unit: '',
    managed_by: 'user',
    category: '',
    visibility: 'normal',
    editable: true,
    lock_fields: {},
    dimensions: {},
    config: {},
    refresh_seconds: 60,
    retention_seconds: 604800,
    priority: 100,
    enabled: true,
    description: '',
  }
}

export function defaultLifecycle(): VariableLifecycleForm {
  return {
    sourceType: '',
    parameterKind: '',
    runtimeType: '',
    parameterRole: '',
    subjectType: '',
    subjectKey: '',
    valuePath: '',
    nodeKey: '',
    field: '',
    query: '',
    kind: '',
    labelsText: '{}',
    filtersText: '[]',
    inputsText: '[]',
    transformRuleText: '{}',
    actionsText: '[]',
    availabilityScope: '',
    availabilityCallable: true,
    availabilityContexts: [],
    availabilityVisibility: 'normal',
    displayEnabled: true,
    displayOrder: 100,
    formatter: '',
    tooltipTemplate: '',
    samplingEnabled: true,
    cacheEnabled: true,
    cacheTTLSeconds: 60,
    staleSeconds: 0,
    previewLimit: 20,
    onError: 'keep_last',
  }
}

export function lifecycleFromVariable(item: PlatformVariablePayload | PlatformVariableItem): VariableLifecycleForm {
  const config = item.config || {}
  const extractRule = objectValue(config.extract_rule)
  const labels = objectValue(extractRule.labels || config.labels)
  const sourceKind = lifecycleSourceType(item.source_type, config)
  const availability = objectValue(config.availability)
  return {
    sourceType: sourceKind,
    parameterKind: stringValue(config.parameter_kind),
    runtimeType: stringValue(config.runtime_type),
    parameterRole: stringValue(config.parameter_role),
    subjectType: stringValue(extractRule.subject_type) || item.scope_type || '',
    subjectKey: normalizeTemplatePath(stringValue(extractRule.subject_key)),
    valuePath: normalizeTemplatePath(stringValue(extractRule.value)) || stringValue(config.value) || stringValue(config.field),
    nodeKey: normalizeTemplatePath(stringValue(extractRule.node_key)),
    field: stringValue(config.field),
    query: stringValue(config.query),
    kind: stringValue(config.kind),
    labelsText: JSON.stringify(unTemplateObject(labels), null, 2),
    filtersText: JSON.stringify(arrayValue(extractRule.filters || config.filters), null, 2),
    inputsText: JSON.stringify(arrayValue(config.inputs), null, 2),
    transformRuleText: JSON.stringify(objectValue(config.transform_rule), null, 2),
    actionsText: JSON.stringify(arrayValue(config.actions), null, 2),
    availabilityScope: stringValue(availability.scope),
    availabilityCallable: availability.callable === true,
    availabilityContexts: stringArrayValue(availability.contexts),
    availabilityVisibility: stringValue(availability.visibility) || 'normal',
    displayEnabled: config.display_enabled !== false,
    displayOrder: numberValue(config.display_order, item.priority || 100),
    formatter: stringValue(config.formatter),
    tooltipTemplate: stringValue(config.tooltip_template),
    samplingEnabled: config.sampling_enabled !== false,
    cacheEnabled: config.cache_enabled !== false,
    cacheTTLSeconds: numberValue(config.cache_ttl_seconds ?? config.ttl_seconds, item.refresh_seconds || 60),
    staleSeconds: numberValue(config.stale_seconds, 0),
    previewLimit: numberValue(config.limit, 20),
    onError: stringValue(config.on_error) || 'keep_last',
  }
}

export function lifecycleSourceType(sourceType: string, config: Record<string, unknown>) {
  const sourceKind = stringValue(config.source_kind)
  if (sourceKind === 'prometheus') return 'promql'
  if (sourceKind === 'variable') return 'transform'
  if (sourceType === 'prometheus') return 'promql'
  if (sourceType === 'variable') return 'transform'
  return 'transform'
}

export function formSourceType(source: string) {
  return source === 'promql' ? 'prometheus' : 'variable'
}

export function defaultSubjectKey(subjectType: string) {
  if (subjectType === 'job') return 'labels.job_id'
  if (subjectType === 'node') return 'labels.instance|hostname'
  if (subjectType === 'cluster') return 'labels.site'
  return 'subject_key'
}

export function defaultCategory(scopeType: string) {
  return ['job', 'node', 'cluster'].includes(scopeType) ? scopeType : 'custom'
}

export function stringValue(value: unknown) {
  return typeof value === 'string' ? value : value === undefined || value === null ? '' : String(value)
}

export function numberValue(value: unknown, fallback: number) {
  const next = Number(value)
  return Number.isFinite(next) ? next : fallback
}

export function objectValue(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {}
}

export function arrayValue(value: unknown): unknown[] {
  return Array.isArray(value) ? value : []
}

export function stringArrayValue(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  return value.map((item) => stringValue(item).trim()).filter(Boolean)
}

export function defaultString(value: string, fallback: string) {
  return value && value.trim() ? value : fallback
}

export function parseJSONValue<T>(text: string, fallback: T): T {
  try {
    const parsed = JSON.parse(text || JSON.stringify(fallback))
    return parsed as T
  } catch {
    return fallback
  }
}

export function cleanConfig(config: Record<string, unknown>) {
  const next: Record<string, unknown> = {}
  for (const [key, value] of Object.entries(config)) {
    if (value === undefined || value === null || value === '') continue
    if (Array.isArray(value) && value.length === 0) continue
    if (value && typeof value === 'object' && !Array.isArray(value) && Object.keys(value).length === 0) continue
    next[key] = value
  }
  return next
}

export function stripLifecycleConfig(config: Record<string, unknown>) {
  const lifecycleKeys = new Set([
    'query',
    'node_query',
    'extract_rule',
    'inputs',
    'transform_rule',
    'source_kind',
    'subject_type',
    'usage',
    'display_section',
    'parameter_kind',
    'runtime_type',
    'parameter_role',
    'availability',
    'display_enabled',
    'display_order',
    'field',
    'formatter',
    'tooltip_template',
    'sampling_enabled',
    'cache_enabled',
    'cache_ttl_seconds',
    'stale_seconds',
    'limit',
    'on_error',
    'kind',
    'actions',
    'filters',
    'labels',
  ])
  const next: Record<string, unknown> = {}
  for (const [key, value] of Object.entries(config)) {
    if (!lifecycleKeys.has(key)) next[key] = value
  }
  return next
}

export function templatePath(value: string) {
  const text = value.trim()
  if (!text) return ''
  if (text.startsWith('{{') && text.endsWith('}}')) return text
  if (text === 'value' || text === 'sample.value') return '{{value}}'
  if (text === 'timestamp' || text === 'sample.timestamp') return '{{timestamp}}'
  if (text.startsWith('labels.')) return `{{${text}}}`
  return text
}

export function normalizeTemplatePath(value: string) {
  const text = value.trim()
  if (text.startsWith('{{') && text.endsWith('}}')) {
    return text.slice(2, -2).trim()
  }
  return text
}

export function templateObject(value: Record<string, unknown>) {
  const result: Record<string, unknown> = {}
  for (const [key, item] of Object.entries(value)) {
    result[key] = typeof item === 'string' ? templatePath(item) : item
  }
  return result
}

export function unTemplateObject(value: Record<string, unknown>) {
  const result: Record<string, unknown> = {}
  for (const [key, item] of Object.entries(value)) {
    result[key] = typeof item === 'string' ? normalizeTemplatePath(item) : item
  }
  return result
}
