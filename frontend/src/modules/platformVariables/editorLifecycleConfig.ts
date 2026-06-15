import type { PlatformVariablePayload } from '../../api/platformVariables'
import {
  cleanConfig,
  defaultCategory,
  defaultString,
  defaultSubjectKey,
  formSourceType,
  parseJSONValue,
  stripLifecycleConfig,
  templateObject,
  templatePath,
} from './lifecycle'
import type { VariableLifecycleForm } from './types'

interface LifecycleConfigInput {
  currentConfig: Record<string, unknown>
  form: PlatformVariablePayload
  lifecycle: VariableLifecycleForm
}

export function buildLifecycleFormConfig({ currentConfig, form, lifecycle }: LifecycleConfigInput) {
  const source = lifecycle.sourceType
  const nextConfig: Record<string, unknown> = {}
  const scopeType = lifecycle.subjectType || form.scope_type || ''
  const category = scopeType ? defaultString(form.category, defaultCategory(scopeType)) : form.category

  if (source) nextConfig.source_kind = source === 'promql' ? 'prometheus' : 'variable'
  if (lifecycle.subjectType || form.scope_type) nextConfig.subject_type = lifecycle.subjectType || form.scope_type
  if (lifecycle.parameterKind) nextConfig.parameter_kind = lifecycle.parameterKind
  if (lifecycle.runtimeType) nextConfig.runtime_type = lifecycle.runtimeType
  if (lifecycle.parameterRole) nextConfig.parameter_role = lifecycle.parameterRole
  if (lifecycle.availabilityScope || lifecycle.availabilityContexts.length || lifecycle.availabilityVisibility) {
    nextConfig.availability = {
      scope: lifecycle.availabilityScope,
      callable: lifecycle.availabilityCallable,
      contexts: [...lifecycle.availabilityContexts],
      visibility: lifecycle.availabilityVisibility,
    }
  }

  if (source === 'promql') {
    nextConfig.query = lifecycle.query
    nextConfig.extract_rule = extractRuleFromLifecycle(form, lifecycle)
  }
  if (source === 'transform') {
    nextConfig.inputs = parseJSONValue(lifecycle.inputsText, [])
    nextConfig.transform_rule = parseJSONValue(lifecycle.transformRuleText, {})
  }
  if (lifecycle.kind) {
    nextConfig.kind = lifecycle.kind || currentConfig.kind || lifecycle.field || form.key
  }
  if (lifecycle.parameterKind === 'aggregation_rule') {
    nextConfig.kind = lifecycle.kind || currentConfig.kind || form.key
    nextConfig.actions = parseJSONValue(lifecycle.actionsText, [])
  }
  if (lifecycle.field || lifecycle.valuePath) nextConfig.field = lifecycle.field || lifecycle.valuePath
  if (lifecycle.runtimeType === 'scheduler') {
    nextConfig.values = currentConfig.values || []
  }

  nextConfig.display_enabled = lifecycle.displayEnabled
  nextConfig.display_order = lifecycle.displayOrder
  if (lifecycle.formatter) nextConfig.formatter = lifecycle.formatter
  if (lifecycle.tooltipTemplate) nextConfig.tooltip_template = lifecycle.tooltipTemplate
  nextConfig.sampling_enabled = lifecycle.samplingEnabled
  nextConfig.cache_enabled = lifecycle.cacheEnabled
  nextConfig.cache_ttl_seconds = lifecycle.cacheTTLSeconds
  if (lifecycle.staleSeconds > 0) nextConfig.stale_seconds = lifecycle.staleSeconds
  if (lifecycle.previewLimit > 0) nextConfig.limit = lifecycle.previewLimit
  if (lifecycle.onError) nextConfig.on_error = lifecycle.onError

  return {
    category,
    config: cleanConfig({ ...stripLifecycleConfig(currentConfig), ...nextConfig }),
    scopeType,
    sourceType: formSourceType(source),
  }
}

function extractRuleFromLifecycle(form: PlatformVariablePayload, lifecycle: VariableLifecycleForm) {
  const labels = parseJSONValue(lifecycle.labelsText, {})
  const filters = parseJSONValue(lifecycle.filtersText, [])
  const rule: Record<string, unknown> = {
    subject_type: lifecycle.subjectType || form.scope_type,
    subject_key: templatePath(lifecycle.subjectKey || defaultSubjectKey(lifecycle.subjectType)),
    value: templatePath(lifecycle.valuePath || 'value'),
    include_raw_labels: true,
    labels: templateObject(labels),
  }
  if (lifecycle.nodeKey) rule.node_key = templatePath(lifecycle.nodeKey)
  if (Array.isArray(filters) && filters.length > 0) rule.filters = filters
  return rule
}
