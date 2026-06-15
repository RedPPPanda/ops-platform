import request from './request'
import type { ClusterItem, NodeItem, PageResponse } from './assets'
import type { DataSourceItem } from './datasources'
import type { MetricTemplateItem } from './metricTemplates'

export interface PlatformVariableItem {
  id: number
  definition_source?: string
  definition_key?: string
  key: string
  name: string
  source_type: string
  value_type: string
  scope_type: string
  data_source_id?: number
  data_source_key?: string
  data_source?: DataSourceItem
  metric_template_id?: number
  metric_template_key?: string
  metric_template?: MetricTemplateItem
  unit: string
  managed_by: string
  category: string
  visibility: string
  editable: boolean
  lock_fields: Record<string, unknown>
  dimensions: Record<string, unknown>
  config: Record<string, unknown>
  refresh_seconds: number
  retention_seconds: number
  priority: number
  enabled: boolean
  description: string
  created_at: string
  updated_at: string
}

export type PlatformVariablePayload = Omit<
  PlatformVariableItem,
  | 'id'
  | 'definition_source'
  | 'definition_key'
  | 'data_source_id'
  | 'metric_template_id'
  | 'data_source'
  | 'metric_template'
  | 'created_at'
  | 'updated_at'
>

export interface PlatformVariablePreviewSample {
  cluster_id?: number
  cluster?: ClusterItem
  node_id?: number
  node?: NodeItem
  subject_type: string
  subject_key: string
  labels: Record<string, unknown>
  value_number?: number
  value_string?: string
  value_bool?: boolean
  status: string
  observed_at: string
}

export interface PlatformVariablePreviewResponse {
  variable: PlatformVariableItem
  samples: PlatformVariablePreviewSample[]
  columns: Array<{ key: string; title: string; type: string }>
  lineage: PlatformVariableLineageItem[]
  message: string
}

export interface PlatformVariableLineageItem {
  stage: string
  title: string
  variable_key?: string
  kind?: string
  field?: string
  query?: string
  description?: string
}

export interface PlatformVariableReferenceItem {
  source_type: string
  source_id: number
  source_name: string
  relation_type: string
  path: string
  description: string
}

export interface PlatformVariableValueOption {
  value: string
  label: string
  source: string
  count: number
  description: string
}

export interface PlatformVariableDerivedRule {
  field: string
  operator: string
  value: string
  result: string
  source: string
  conditions?: Array<{ field: string; operator: string; value: string }>
}

export interface PlatformVariableMetadata {
  variable: PlatformVariableItem
  value_options: PlatformVariableValueOption[]
  derived_rules: PlatformVariableDerivedRule[]
}

export interface PlatformVariableSchemaOption {
  label: string
  value: string
  description?: string
}

export interface PlatformVariableSchemaDefaults {
  source_type: string
  value_type: string
  managed_by: string
  visibility: string
  refresh_seconds: number
  retention_seconds: number
  priority: number
  availability_scope: string
  availability_visibility: string
  cache_ttl_seconds: number
  on_error: string
}

export interface PlatformVariableFieldSchema {
  key: string
  label: string
  section: string
  required: boolean
  validation_level?: string
  value_type?: string
  description?: string
  applies_to?: string[]
}

export interface PlatformVariableKindSchema {
  kind: string
  label: string
  description?: string
  source_types?: string[]
  runtime_types?: string[]
  required?: string[]
  fields: PlatformVariableFieldSchema[]
}

export interface PlatformVariableSchema {
  source_types: PlatformVariableSchemaOption[]
  value_types: PlatformVariableSchemaOption[]
  categories: PlatformVariableSchemaOption[]
  parameter_kinds: PlatformVariableSchemaOption[]
  parameter_kind_schemas: PlatformVariableKindSchema[]
  runtime_types: PlatformVariableSchemaOption[]
  parameter_roles: PlatformVariableSchemaOption[]
  availability_scopes: PlatformVariableSchemaOption[]
  availability_contexts: PlatformVariableSchemaOption[]
  availability_visibilities: PlatformVariableSchemaOption[]
  formatters: PlatformVariableSchemaOption[]
  on_error_strategies: PlatformVariableSchemaOption[]
  defaults: PlatformVariableSchemaDefaults
}

export async function getPlatformVariables(params: {
  page: number
  page_size: number
  source_type?: string
  source_kind?: string
  parameter_kind?: string
  parameter_role?: string
  runtime_type?: string
  subject_type?: string
  availability_scope?: string
  availability_context?: string
  value_type?: string
  managed_by?: string
  category?: string
  visibility?: string
  editable?: boolean
  enabled?: boolean
  keyword?: string
}): Promise<PageResponse<PlatformVariableItem>> {
  return request.get('/api/v1/platform-variables', { params })
}

export async function createPlatformVariable(data: PlatformVariablePayload): Promise<PlatformVariableItem> {
  return request.post('/api/v1/platform-variables', data)
}

export async function updatePlatformVariable(id: number, data: PlatformVariablePayload): Promise<PlatformVariableItem> {
  return request.put(`/api/v1/platform-variables/${id}`, data)
}

export async function deletePlatformVariable(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/platform-variables/${id}`)
}

export async function getPlatformVariableReferences(
  id: number,
): Promise<{ items: PlatformVariableReferenceItem[]; total: number }> {
  return request.get(`/api/v1/platform-variables/${id}/references`)
}

export async function getPlatformVariableMetadata(id: number): Promise<PlatformVariableMetadata> {
  return request.get(`/api/v1/platform-variables/${id}/metadata`)
}

export async function getPlatformVariableSchema(): Promise<PlatformVariableSchema> {
  return request.get('/api/v1/platform-variables/schema')
}

export async function previewPlatformVariable(
  id: number,
  data: { cluster_id?: number; node_id?: number; limit?: number },
): Promise<PlatformVariablePreviewResponse> {
  return request.post(`/api/v1/platform-variables/${id}/preview`, data)
}

export async function previewPlatformVariableDraft(data: {
  variable: PlatformVariablePayload
  cluster_id?: number
  node_id?: number
  limit?: number
}): Promise<PlatformVariablePreviewResponse> {
  return request.post('/api/v1/platform-variables/preview', data)
}
