import type { PlatformVariableItem } from '../../api/platformVariables'

export interface JobColumnConfig {
  key: string
  variable_key: string
  title: string
  enabled: boolean
  tooltip_template?: string
  tooltip_variables: TooltipVariableConfig[]
  tooltip_variables_text: string
}

export interface TooltipVariableConfig {
  name: string
  title?: string
  source: string
  format?: string
  join?: string
}

export interface JobExecutionQueryConfig {
  variable_key: string
  required: boolean
  enabled: boolean
  order: number
}

export interface JobIdentityInputConfig {
  variable_key: string
  value_from: string
  label_candidates_text: string
}

export interface JobIdentityRuleConfig {
  target_variable: string
  target_field: string
  inputs: JobIdentityInputConfig[]
}

export interface JobAggregationActionConfig {
  op: string
  target_variable: string
  target: string
  label: string
  value: string
  require_valid_state: boolean
  extra: Record<string, unknown>
}

export interface JobAggregationRuleConfig {
  input_variable: string
  target_kind: string
  actions: JobAggregationActionConfig[]
}

export interface JobConfig {
  show_unbounded_memory: boolean
  columns: JobColumnConfig[]
  label_aliases_text: string
  execution_subject_type: string
  execution_identity_variable: string
  execution_merge_strategy: string
  execution_queries: JobExecutionQueryConfig[]
  identity_rules: JobIdentityRuleConfig[]
  aggregation_rules: JobAggregationRuleConfig[]
  derived_fields_text: string
  finalize_rules_text: string
  fields_text: string
  support_queries_text: string
  device_mappings_text: string
  top_configs_text: string
  summary_configs_text: string
  sort_options_text: string
  record_text: string
  valid_job_states_text: string
  health_labels_text: string
  allocation_accuracy_labels_text: string
}

export interface JobVariableOption {
  key: string
  title: string
  variable: PlatformVariableItem
}
