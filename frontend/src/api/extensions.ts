import request from './request'

export type ExtensionConfig = Record<string, unknown>

export type ExtensionConfigFieldType = 'string' | 'number' | 'integer' | 'boolean' | 'percentage' | 'duration' | 'enum'

export interface ExtensionConfigOption {
  value: unknown
  label: string
}

export interface ExtensionConfigVisibility {
  key: string
  operator: '==' | '!=' | 'exists' | 'not_exists' | string
  value?: unknown
}

export interface ExtensionConfigField {
  key: string
  label: string
  type: ExtensionConfigFieldType
  default: unknown
  min?: number
  max?: number
  unit?: string
  description?: string
  placeholder?: string
  order?: number
  group?: string
  required?: boolean
  readonly?: boolean
  visible_when?: ExtensionConfigVisibility
  options?: ExtensionConfigOption[]
}

export interface ExtensionConfigSchema {
  version: string
  description?: string
  fields: ExtensionConfigField[]
}

export interface ExtensionConfigView {
  current: ExtensionConfig
  default: ExtensionConfig
  schema: ExtensionConfigSchema
}

export interface ExtensionRuleConditionPreview {
  metric_key: string
  operator: string
  value: unknown
}

export interface ExtensionRulePreview {
  contract_version: string
  key: string
  name: string
  extension_key: string
  object_type: string
  enabled: boolean
  conditions: ExtensionRuleConditionPreview[]
}

export type ExtensionConfigurationMode = 'generic' | 'custom' | 'readonly' | 'disabled' | string

export interface ExtensionUICapabilities {
  configuration: ExtensionConfigurationMode
  runtime: boolean
  shadow: boolean
  diagnostics: boolean
  notification_outcomes: boolean
}

export interface ExtensionRuntimeStatus {
  enabled: boolean
  cluster: string
  status: string
  last_started_at?: string
  last_finished_at?: string
  next_expected_at?: string
  last_duration_ms: number
  last_message: string
  last_error: string
  run_count: number
  fail_count: number
  observation_count?: number
  active_state_count: number
  firing_state_count: number
  partial_data_count: number
  query_failure_count: number
  current_user_count?: number
  current_running_job_count?: number
  risk_job_count?: number
  suppressed_count?: number
  last_details?: Record<string, unknown>
}

export interface ExtensionPlatformItem {
  key: string
  name: string
  version?: string
  capabilities?: string[]
  dependencies?: string[]
  editor_mode?: 'generic' | 'custom' | string
  config_editor?: string
  execution_binding?: { kind: string; key: string }
  task_id?: number
  task_type?: string
  provider: string
  enabled: boolean
  cluster: string
  interval_seconds?: number
  current_mode: 'legacy' | 'shadow' | 'active' | string
  shadow_enabled: boolean
  notification_failure_count: number
  updated_at?: string
  ui: ExtensionUICapabilities
  rule_preview?: ExtensionRulePreview
  config: ExtensionConfigView
  runtime: ExtensionRuntimeStatus
}

export interface ExtensionListResponse {
  items: ExtensionPlatformItem[]
  total: number
}

export interface ExtensionDetailResponse {
  item: ExtensionPlatformItem
}

export interface ExtensionShadowStateItem {
  cluster_id: number
  object_key: string
  object_identity?: unknown
  comparison_phase: string
  pre_send_state?: unknown
  projected_post_send_state?: unknown
  state?: unknown
  mismatch?: unknown
  mismatch_categories?: unknown
  compared_at?: string
  transition_reason?: string
}

export interface ExtensionShadowStateResponse {
  items: ExtensionShadowStateItem[]
  total: number
  note?: string
}

export interface NodeRiskShadowIncident {
  id: number
  observed_at?: string
  task_result?: string
  cluster_id: number
  cluster?: string
  node?: string
  instance?: string
  incident_id?: string
  incident_state?: string
  incident_started_at?: string
  last_risk_at?: string
  closed_at?: string
  no_risk_cycles?: number
  recovered_below_80?: boolean
  predictive?: boolean
  critical?: boolean
  current_memory_usage?: number
  memory_usage_10m_ago?: number
  memory_increase_10m?: number
  affected_jobs?: unknown[]
  affected_users?: string[]
  contributor_jobs?: unknown[]
  theoretical_notified_users?: string[]
  suppression_reason?: unknown
  dedup_reason?: string
  notification_plan?: Record<string, unknown>
  transition?: string
  partial_data?: boolean
  query_failure?: boolean
  data_quality?: unknown[]
}

export interface NodeRiskShadowSummary {
  from: string
  to: string
  critical_incident_count: number
  theoretical_notification_batches: number
  unique_affected_users: number
  average_notifications_per_user: number
  max_notifications_per_user: number
  partial_data_count: number
  query_failure_count: number
  d2_closed_count: number
  d2_reopened_count: number
  active_incident_count: number
  slurm_oom_validation_count: number
  probable_node_oom_validation_count: number
}

export interface ExtensionShadowDiagnosticsResponse {
  extension_key: string
  supplement_key: string
  comparison_phase: string
  from: string
  to: string
  retention_days: number
  incidents: NodeRiskShadowIncident[]
  incident_history: NodeRiskShadowIncident[]
  validation_records: Array<Record<string, unknown>>
  summaries: Record<string, NodeRiskShadowSummary>
  coverage: Record<string, unknown>
}

export interface ExtensionShadowAggregate {
  extension_key: string
  comparison_phase: string
  cluster_id: number
  evaluation_count: number
  object_count: number
  rule_match_count: number
  mismatch_counts: Record<string, number>
  hard_mismatch_counts: Record<string, number>
  quality_mismatch_counts: Record<string, number>
  other_mismatch_counts: Record<string, number>
  shadow_error_count: number
  legacy_error_count: number
  partial_data_count: number
  query_failure_count: number
}

export interface ExtensionNotificationAggregate {
  extension_key: string
  comparison_phase: string
  cluster_id: number
  outcome_count: number
  preparation_failure_count: number
  sender_failure_count: number
  delivery_success_count: number
  retry_pending_count: number
  retry_unresolved_count: number
  duplicate_delivery_count: number
}

export interface ExtensionShadowGate {
  eligible: boolean
  hard_gate_passed: boolean
  no_data: boolean
  comparable_phase: string
  health_window?: ExtensionShadowHealthWindow
  excluded_non_comparable_rows: number
  blocking_mismatch_types: string[]
  data_review_required: string[]
  operational_review_reasons: string[]
  current_mismatch_counts?: Record<string, number>
  current_shadow_error_count?: number
  current_legacy_error_count?: number
  current_partial_data_count?: number
  current_query_failure_count?: number
  notification_preparation_failures: number
  notification_sender_failures: number
  duplicate_notification_count: number
  retry_pending_count?: number
  retry_unresolved_count: number
}

export interface ExtensionShadowHealthGroup {
  extension_key: string
  comparison_phase: string
  cluster_id: number
  required_cycles: number
  observed_cycles: number
  healthy_cycles: number
  complete: boolean
  stale: boolean
  from?: string
  to?: string
  max_age_seconds: number
}

export interface ExtensionShadowHealthWindow {
  strategy: string
  required_cycles: number
  complete: boolean
  insufficient_cycles: boolean
  stale_data: boolean
  from?: string
  to?: string
  groups: ExtensionShadowHealthGroup[]
}

export interface ExtensionShadowValidationResponse {
  from: string
  to: string
  items: ExtensionShadowAggregate[]
  mismatches: Array<{
    extension_key: string
    comparison_phase: string
    cluster_id: number
    mismatch_type: string
    class: string
    count: number
  }>
  notification_outcomes: ExtensionNotificationAggregate[]
  gate: ExtensionShadowGate
}

export interface ExtensionNotificationOutcome {
  id: number
  time: string
  extension_key: string
  rule_key: string
  comparison_phase: string
  cluster_id: number
  user_or_object: string
  object_keys?: string[]
  preparation_status: string
  sender_called: boolean
  http_status: number
  delivery_status: string
  last_error: string
  next_retry_at?: string
  last_notification_at?: string
  fingerprint: string
  retry_status: string
  provider_error?: string
  response_body?: string
  notification_sequence: number
}

export interface ExtensionNotificationOutcomeResponse {
  items: ExtensionNotificationOutcome[]
  total: number
  limit: number
}

export interface ExtensionNotificationOutcomeParams {
  status?: 'success' | 'failed' | 'pending' | '429' | '400'
  cluster_id?: number
  user?: string
  limit?: number
}

export async function getExtensions(): Promise<ExtensionListResponse> {
  return request.get('/api/v1/system/extensions')
}

export async function getExtension(key: string): Promise<ExtensionDetailResponse> {
  return request.get(`/api/v1/system/extensions/${encodeURIComponent(key)}`)
}

export async function updateExtensionConfig(key: string, config: ExtensionConfig): Promise<ExtensionDetailResponse> {
  return request.put(`/api/v1/system/extensions/${encodeURIComponent(key)}/config`, { config })
}

export async function getExtensionShadowState(key: string): Promise<ExtensionShadowStateResponse> {
  return request.get(`/api/v1/system/extensions/${encodeURIComponent(key)}/shadow-state`)
}

export async function getExtensionShadowDiagnostics(key: string): Promise<ExtensionShadowDiagnosticsResponse> {
  return request.get(`/api/v1/system/extensions/${encodeURIComponent(key)}/shadow-diagnostics`, {
    params: { supplement_key: 'slurm-node-risk', comparison_phase: 'pre_send' },
  })
}

export async function getExtensionNotificationOutcomes(
  key: string,
  params: ExtensionNotificationOutcomeParams = {},
): Promise<ExtensionNotificationOutcomeResponse> {
  return request.get(`/api/v1/system/extensions/${encodeURIComponent(key)}/notification-outcomes`, { params })
}

export async function getExtensionShadowValidation(
  extensionKey: string,
): Promise<ExtensionShadowValidationResponse> {
  return request.get('/api/v1/monitoring/shadow-validation', { params: { extension_key: extensionKey } })
}
