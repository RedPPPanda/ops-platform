import type { PlatformVariablePayload } from '../../api/platformVariables'
import { parseJSONValue } from './lifecycle'
import type { VariableLifecycleForm } from './types'

interface SchemaFieldContext {
  currentConfig: Record<string, unknown>
  form: PlatformVariablePayload
  lifecycle: VariableLifecycleForm
}

export function schemaValidationLevel(field: { required?: boolean; validation_level?: string }) {
  if (field.validation_level) return field.validation_level
  return field.required ? 'blocking' : ''
}

export function schemaFieldFilled(context: SchemaFieldContext, path: string) {
  const value = schemaFieldValue(context, path)
  if (value === undefined || value === null) return false
  if (typeof value === 'string') return value.trim() !== ''
  if (Array.isArray(value)) return value.length > 0
  if (typeof value === 'object') return Object.keys(value).length > 0
  return true
}

export function schemaFieldApplies(context: SchemaFieldContext, field: { applies_to?: string[] }) {
  if (!field.applies_to?.length) return true
  return field.applies_to.every((condition) => schemaConditionMatches(context, condition))
}

export function schemaFieldValue({ currentConfig, form, lifecycle }: SchemaFieldContext, path: string) {
  if (path === 'source_type') return form.source_type
  if (path === 'value_type') return form.value_type
  if (path === 'scope_type') return form.scope_type
  if (path === 'config.parameter_kind') return lifecycle.parameterKind || currentConfig.parameter_kind
  if (path === 'config.runtime_type') return lifecycle.runtimeType || currentConfig.runtime_type
  if (path === 'config.parameter_role') return lifecycle.parameterRole || currentConfig.parameter_role
  if (path === 'config.subject_type') return lifecycle.subjectType || form.scope_type || currentConfig.subject_type
  if (path === 'config.query') return lifecycle.query || currentConfig.query
  if (path === 'config.field') return lifecycle.field || currentConfig.field
  if (path === 'config.kind') return lifecycle.kind || currentConfig.kind
  if (path === 'config.inputs') return parseJSONValue(lifecycle.inputsText, currentConfig.inputs || [])
  if (path === 'config.transform_rule') return parseJSONValue(lifecycle.transformRuleText, currentConfig.transform_rule || {})
  if (path === 'config.actions') return parseJSONValue(lifecycle.actionsText, currentConfig.actions || [])
  if (path === 'config.availability') {
    return {
      scope: lifecycle.availabilityScope,
      callable: lifecycle.availabilityCallable,
      contexts: lifecycle.availabilityContexts,
      visibility: lifecycle.availabilityVisibility,
    }
  }
  if (path === 'config.availability.scope') return lifecycle.availabilityScope
  if (path === 'config.availability.callable') return lifecycle.availabilityCallable
  if (path === 'config.availability.contexts') return lifecycle.availabilityContexts
  if (path === 'config.availability.visibility') return lifecycle.availabilityVisibility
  if (path === 'config.extract_rule.subject_type') return lifecycle.subjectType
  if (path === 'config.extract_rule.subject_key') return lifecycle.subjectKey
  if (path === 'config.extract_rule.value') return lifecycle.valuePath
  if (path === 'config.generated_by') return currentConfig.generated_by
  return getPathValue({ ...form, config: currentConfig }, path)
}

function schemaConditionMatches(context: SchemaFieldContext, condition: string) {
  const [rawKey, ...rest] = condition.split('=')
  const key = rawKey?.trim()
  const expected = rest.join('=').trim()
  if (!key) return false
  const path = ['source_type', 'value_type', 'scope_type'].includes(key) ? key : `config.${key}`
  const value = schemaFieldValue(context, path)
  return String(value ?? '').trim() === expected
}

function getPathValue(source: Record<string, unknown>, path: string) {
  return path.split('.').reduce<unknown>((current, key) => {
    if (!current || typeof current !== 'object') return undefined
    return (current as Record<string, unknown>)[key]
  }, source)
}
