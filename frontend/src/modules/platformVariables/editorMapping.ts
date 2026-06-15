import type { PlatformVariablePayload } from '../../api/platformVariables'
import { parseJSONValue } from './lifecycle'
import type { VariableLifecycleForm } from './types'

export function subjectTypeFromLabel(label: string, lifecycle: VariableLifecycleForm, form: PlatformVariablePayload) {
  if (label.includes('job')) return 'job'
  if (label === 'instance' || label.includes('node') || label.includes('host')) return 'node'
  if (label === 'site' || label === 'cluster') return 'cluster'
  return lifecycle.subjectType || form.scope_type || 'global'
}

export function subjectKeyFromLabel(label: string) {
  return `labels.${label}`
}

export function nodeKeyFromLabel(label: string) {
  return label === 'instance' ? 'labels.instance|hostname' : `labels.${label}`
}

export function dimensionKeyFromLabel(label: string) {
  if (label === 'site') return 'cluster'
  if (label === 'instance') return 'instance'
  if (label === 'jobid') return 'job_id'
  return label
}

export function lifecycleLabelsWithDimension(labelsText: string, label: string) {
  const labels = parseJSONValue<Record<string, unknown>>(labelsText, {})
  labels[dimensionKeyFromLabel(label)] = `labels.${label}`
  return JSON.stringify(labels, null, 2)
}
