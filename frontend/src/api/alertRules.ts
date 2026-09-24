import request from './request'
import type { ClusterItem, NodeItem, PageResponse } from './assets'
import type { DataSourceItem } from './datasources'
import type { PlatformVariableItem } from './platformVariables'

export interface AlertRuleItem {
  id: number
  definition_source?: string
  definition_key?: string
  name: string
  key: string
  rule_type: 'promql' | 'variable' | 'job_idle_window'
  data_source_id?: number
  data_source_key?: string
  data_source?: DataSourceItem
  variable_id?: number
  variable_key?: string
  variable?: PlatformVariableItem
  scope_type: 'global' | 'cluster' | 'node' | 'label'
  cluster_id?: number
  cluster_code?: string
  cluster?: ClusterItem
  node_id?: number
  node_hostname?: string
  node?: NodeItem
  selector: Record<string, unknown>
  query: string
  operator: string
  threshold: number
  value_string: string
  for_seconds: number
  group_by: Record<string, unknown>
  severity: string
  unit: string
  limit: number
  priority: number
  enabled: boolean
  description: string
  created_at: string
  updated_at: string
}

export type AlertRulePayload = Omit<
  AlertRuleItem,
  | 'id'
  | 'definition_source'
  | 'definition_key'
  | 'data_source_id'
  | 'variable_id'
  | 'cluster_id'
  | 'node_id'
  | 'data_source'
  | 'variable'
  | 'cluster'
  | 'node'
  | 'created_at'
  | 'updated_at'
>

export interface AlertEventItem {
  id: number
  alert_rule_id: number
  alert_rule?: AlertRuleItem
  cluster_id: number
  cluster?: ClusterItem
  node_id?: number
  node?: NodeItem
  fingerprint: string
  hostname: string
  metric_key: string
  title: string
  severity: string
  status: string
  value: number
  value_text: string
  unit: string
  labels: Record<string, unknown>
  message: string
  first_fired_at: string
  last_fired_at: string
  resolved_at?: string
  acknowledged_by: string
  acknowledged_at?: string
  created_at: string
  updated_at: string
}

export interface AlertEventHistoryItem {
  id: number
  alert_event_id?: number
  alert_rule_id: number
  alert_rule?: AlertRuleItem
  cluster_id: number
  cluster?: ClusterItem
  node_id?: number
  node?: NodeItem
  fingerprint: string
  hostname: string
  metric_key: string
  title: string
  severity: string
  action: string
  status_before: string
  status_after: string
  value: number
  value_text: string
  unit: string
  labels: Record<string, unknown>
  message: string
  actor: string
  occurred_at: string
  created_at: string
}

export interface AlertEvaluationResult {
  evaluated: number
  firing: number
  resolved: number
  errors: number
}

export interface AlertRuleImpactSampleStatus {
  count: number
  latest_observed_at?: string
}

export interface AlertRuleImpactItem {
  rule_id: number
  rule_key: string
  rule_name: string
  rule_type: AlertRuleItem['rule_type']
  enabled: boolean
  direct_variable?: string
  variables?: string[]
  stable_fields?: string[]
  derived_variables?: string[]
  monitor_definitions?: string[]
  runtime_stages?: string[]
  legacy_producer_variables?: string[]
  migration_status: string
  requires_consumer_switch: boolean
  sample_status: AlertRuleImpactSampleStatus
}

export interface AlertRuleImpactResponse {
  mode: 'read_only_impact_audit'
  runtime_effect: 'read_only'
  items: AlertRuleImpactItem[]
  total: number
  job_related_rules: number
  legacy_dependency_rules: number
  rules_requiring_consumer_switch: number
}

export async function getAlertRules(params: {
  page: number
  page_size: number
  data_source_id?: number
  scope_type?: string
  severity?: string
  keyword?: string
}): Promise<PageResponse<AlertRuleItem>> {
  return request.get('/api/v1/alert-rules', { params })
}

export async function createAlertRule(data: AlertRulePayload): Promise<AlertRuleItem> {
  return request.post('/api/v1/alert-rules', data)
}

export async function updateAlertRule(id: number, data: AlertRulePayload): Promise<AlertRuleItem> {
  return request.put(`/api/v1/alert-rules/${id}`, data)
}

export async function deleteAlertRule(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/alert-rules/${id}`)
}

export async function evaluateAlertRules(): Promise<AlertEvaluationResult> {
  return request.post('/api/v1/alert-rules/evaluate', undefined, { timeout: 120000 })
}

export async function getAlertRuleImpact(): Promise<AlertRuleImpactResponse> {
  return request.get('/api/v1/alert-rules/impact')
}

export async function getAlertEvents(params: {
  page: number
  page_size: number
  alert_event_id?: number
  status?: string
  severity?: string
  cluster_id?: number
  keyword?: string
}): Promise<PageResponse<AlertEventItem>> {
  return request.get('/api/v1/alert-rules/events', { params })
}

export async function getAlertEventHistory(params: {
  page: number
  page_size: number
  alert_event_id?: number
  status?: string
  action?: string
  severity?: string
  cluster_id?: number
  keyword?: string
}): Promise<PageResponse<AlertEventHistoryItem>> {
  return request.get('/api/v1/alert-rules/events/history', { params })
}

export async function acknowledgeAlertEvent(id: number): Promise<AlertEventItem> {
  return request.post(`/api/v1/alert-rules/events/${id}/ack`)
}
