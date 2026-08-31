import request from './request'
import type { DataSourceItem } from './datasources'
import type { PageResponse } from './assets'

export interface MonitorFieldCondition {
  field_key: string
  operator: 'equals' | 'not_equals' | 'equals_ci' | 'present' | 'missing' | 'slurm_node_list'
  value: string
}

export interface MonitorFieldMapping {
  id?: number
  field_key: string
  display_name: string
  source_kind: 'label' | 'value'
  source_key: string
  value_type: string
  unit: string
  role: string
  required: boolean
  unique_key_part: boolean
  missing_policy: string
  default_value: string
  ignored_values: string[]
  ignore_when: MonitorFieldCondition[]
  conflict_policy: string
  priority: number
}
export interface MonitorFieldCatalogItem { field_key: string; display_name: string; value_type: string; unit: string; role: string; definition_keys: string[]; platform_variable_key: string; mapping_count: number; available_for_mapping: boolean; inconsistent: boolean }
export interface MonitorSourceCatalogItem { key: string; name: string; origin: 'monitor_definition' | 'platform_variable'; source_mode: string; query: string; data_source: string; value_type: string; unit: string; refresh_seconds: number; retention_seconds: number; output_fields: string[]; runtime_type: string; source_variable_key?: string; enabled: boolean; published: boolean; definition_id?: number; platform_variable_id?: number; equivalent_keys: string[]; duplicate_query: boolean; rule_summary: string }

export interface MonitorDefinitionConsumerBinding { id?: number; consumer_key: string; title: string; enabled: boolean; priority: number }

export interface MonitorDefinition {
  id: number
  key: string
  name: string
  description: string
  data_source_id: number
  data_source?: DataSourceItem
  source_mode: 'metric_name' | 'promql'
  metric_name: string
  query: string
  selector: Record<string, string>
  sample_interval_seconds: number
  stale_after_seconds: number
  retention_seconds: number
  max_series: number
  max_retention_samples: number
  sensitive_fields_confirmed: boolean
  storage_policy: 'current' | 'history'
  identity_strategy: 'direct' | 'array_source_id' | 'array_display_id'
  identity_reference_definition_id?: number
  published_version_id?: number
  status: string
  enabled: boolean
  field_mappings: MonitorFieldMapping[]
  consumer_bindings: MonitorDefinitionConsumerBinding[]
  created_at: string
  updated_at: string
}

export type MonitorDefinitionPayload = Omit<MonitorDefinition, 'id' | 'data_source' | 'published_version_id' | 'status' | 'enabled' | 'created_at' | 'updated_at'>

export interface MonitorDefinitionPreview {
  query: string
  sample_count: number
  samples: Array<{ labels: Record<string, string>; value: number; mapped: Record<string, unknown>; rejected: boolean; conversion_errors: number; defaulted_fields: number; ignored_fields: number }>
}

export interface MonitorDefinitionValidation {
  valid: boolean
  issues: string[]
  query: string
  sample_count: number
  estimated_daily_samples: number
  estimated_retention_samples: number
  max_series: number
  max_retention_samples: number
  field_cardinality: Record<string, number>
  sensitive_fields: string[]
  mapped_identity_count: number
  rejected_samples: number
  conversion_errors: number
  defaulted_fields: number
  ignored_fields: number
  duplicate_samples: number
  resolved_conflicts: number
}

export interface MonitorDefinitionDependency {
  id?: number
  direction: string
  target_type: string
  target_key: string
  title: string
  metadata: Record<string, unknown>
}

export interface MonitorDefinitionRun {
  id: number
  action: string
  status: string
  diagnostics: Record<string, unknown>
  actor: string
  created_at: string
}
export interface MonitorDefinitionVersion {
  id: number
  monitor_definition_id: number
  version: number
  snapshot: Record<string, unknown>
  status: string
  created_by: string
  created_at: string
}
export interface MonitorDefinitionDualReadSummary { total_runs: number; successful_runs: number; abnormal_runs: number; matched: number; mismatched: number; missing_in_platform: number; latest_run_at?: string | null; latest_abnormal_at?: string | null }
export interface MonitorDefinitionRuntimePreview { mode: string; runtime_effect: string; published_version?: number; published_version_id?: number; query: string; total_samples: number; stable_rows: number; identity_strategy: string; identity_reference_definition_id?: number; normalized_identities: number; unresolved_identities: number; ignored_array_summaries: number; duplicate_identities: number; conflicting_identities: number; resolved_conflicts: number; rejected_samples: number; conversion_errors: number; defaulted_fields: number; ignored_fields: number; rows: Array<{ identity: string; fields: Record<string, unknown> }> }
export interface MonitorDefinitionCurrentRow { id: number; monitor_definition_id: number; identity: string; fields: Record<string, unknown>; sampled_at: string; expires_at: string }
export interface MonitorDefinitionExportPackage { schema: string; checksum: string; definitions: Array<{ key: string; published_version: number; definition: Record<string, unknown> }> }
export interface MonitorDefinitionImportPlan { valid: boolean; issues: string[]; definitions: number; runtime_effect: string; items: Array<{ key: string; action: string; data_source_key: string; identity_reference_definition_key: string; published_runtime_unchanged: boolean }> }

export interface MonitorDefinitionJobComparison {
  mode: string
  runtime_effect: string
  query: string
  mapping: Record<string, { source_kind: string; source_key: string }>
  compared_fields: string[]
  unsupported_mapped_fields: string[]
  field_stats: Record<string, { raw_present: number; platform_present: number; matched: number; mismatched: number; raw_missing: number; platform_missing: number }>
  raw_sample_count: number
  raw_jobs_with_id: number
  raw_samples_missing_job_id: number
  raw_samples_rejected: number
  ignored_array_summaries: number
  raw_fields_ignored: number
  raw_job_ids_with_duplicates: number
  raw_job_ids_with_conflicts: number
  raw_samples_unknown_cluster: number
  platform_active_jobs_scanned: number
  matched: number
  mismatched: number
  missing_in_platform: number
  ambiguous_platform_job_ids: number
  samples: Array<Record<string, unknown>>
  notes: string[]
}

export function getMonitorDefinitions(params: { page: number; page_size: number; keyword?: string }): Promise<PageResponse<MonitorDefinition>> {
  return request.get('/api/v1/monitor-definitions', { params })
}
export function getMonitorFieldCatalog(): Promise<{ items: MonitorFieldCatalogItem[]; total: number }> { return request.get('/api/v1/monitor-definitions/field-catalog') }
export function getMonitorSourceCatalog(): Promise<{ items: MonitorSourceCatalogItem[]; total: number; definition_count: number; existing_rule_count: number; duplicate_query_groups: number }> { return request.get('/api/v1/monitor-definitions/source-catalog') }
export function exportPublishedMonitorDefinitions(): Promise<MonitorDefinitionExportPackage> {
  return request.get('/api/v1/monitor-definitions/export')
}
export function previewMonitorDefinitionImport(data: MonitorDefinitionExportPackage): Promise<MonitorDefinitionImportPlan> {
  return request.post('/api/v1/monitor-definitions/import/preview', data)
}
export function importMonitorDefinitionsAsDrafts(data: MonitorDefinitionExportPackage): Promise<{ status: string; created: number; updated: number; runtime_effect: string; plan: MonitorDefinitionImportPlan }> {
  return request.post('/api/v1/monitor-definitions/import', data)
}

export function createMonitorDefinition(data: MonitorDefinitionPayload): Promise<MonitorDefinition> {
  return request.post('/api/v1/monitor-definitions', data)
}

export function updateMonitorDefinition(id: number, data: MonitorDefinitionPayload): Promise<MonitorDefinition> {
  return request.put(`/api/v1/monitor-definitions/${id}`, data)
}

export function previewMonitorDefinition(data: MonitorDefinitionPayload): Promise<MonitorDefinitionPreview> {
  return request.post('/api/v1/monitor-definitions/preview', data, { timeout: 30000 })
}

export function validateMonitorDefinition(id: number): Promise<MonitorDefinitionValidation> {
  return request.post(`/api/v1/monitor-definitions/${id}/validate`)
}

export function compareMonitorDefinitionCurrentJobs(id: number): Promise<MonitorDefinitionJobComparison> {
  return request.post(`/api/v1/monitor-definitions/${id}/compare-current-jobs`, undefined, { timeout: 30000 })
}

export function publishMonitorDefinition(id: number): Promise<{ status: string; diagnostics: MonitorDefinitionValidation; runtime_effect: string }> {
  return request.post(`/api/v1/monitor-definitions/${id}/publish`)
}

export function getMonitorDefinitionDependencies(id: number): Promise<{ items: MonitorDefinitionDependency[]; draft_items: MonitorDefinitionDependency[]; active_items: MonitorDefinitionDependency[]; active_version?: MonitorDefinitionVersion; total: number }> {
  return request.get(`/api/v1/monitor-definitions/${id}/dependencies`)
}

export function getMonitorDefinitionRuns(id: number): Promise<{ items: MonitorDefinitionRun[]; total: number }> {
  return request.get(`/api/v1/monitor-definitions/${id}/runs`)
}
export function getMonitorDefinitionVersions(id: number): Promise<{ items: MonitorDefinitionVersion[]; total: number; published_version_id?: number }> {
  return request.get(`/api/v1/monitor-definitions/${id}/versions`)
}
export function rollbackMonitorDefinitionVersion(id: number, version: number): Promise<{ status: string; restored_version: number; runtime_effect: string }> {
  return request.post(`/api/v1/monitor-definitions/${id}/versions/${version}/rollback`)
}
export function getMonitorDefinitionDualReadSummary(id: number): Promise<MonitorDefinitionDualReadSummary> { return request.get(`/api/v1/monitor-definitions/${id}/dual-read-summary`) }
export function previewMonitorDefinitionRuntimeRows(id: number): Promise<MonitorDefinitionRuntimePreview> { return request.post(`/api/v1/monitor-definitions/${id}/runtime-preview`, undefined, { timeout: 30000 }) }
export function materializeMonitorDefinition(id: number): Promise<{ status: string; stored_rows: number; storage_policy: string; sampled_at: string }> { return request.post(`/api/v1/monitor-definitions/${id}/materialize`, undefined, { timeout: 30000 }) }
export function getMonitorDefinitionCurrentRows(id: number, page = 1, pageSize = 100): Promise<PageResponse<MonitorDefinitionCurrentRow>> { return request.get(`/api/v1/monitor-definitions/${id}/results/current`, { params: { page, page_size: pageSize } }) }
