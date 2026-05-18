import request from './request'
import type { ClusterItem, NodeItem, PageResponse } from './assets'
import type { DataSourceItem } from './datasources'

export interface AlertRuleItem {
  id: number
  name: string
  key: string
  data_source_id: number
  data_source?: DataSourceItem
  scope_type: 'global' | 'cluster' | 'node' | 'label'
  cluster_id?: number
  cluster?: ClusterItem
  node_id?: number
  node?: NodeItem
  selector: Record<string, unknown>
  query: string
  operator: string
  threshold: number
  severity: string
  unit: string
  limit: number
  priority: number
  enabled: boolean
  description: string
  created_at: string
  updated_at: string
}

export type AlertRulePayload = Omit<AlertRuleItem, 'id' | 'data_source' | 'cluster' | 'node' | 'created_at' | 'updated_at'>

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
  unit: string
  message: string
  first_fired_at: string
  last_fired_at: string
  resolved_at?: string
  acknowledged_by: string
  acknowledged_at?: string
  created_at: string
  updated_at: string
}

export interface AlertEvaluationResult {
  evaluated: number
  firing: number
  resolved: number
  errors: number
}

export async function getAlertRules(params: {
  page: number
  page_size: number
  data_source_id?: number
  scope_type?: string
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
  return request.post('/api/v1/alert-rules/evaluate')
}

export async function getAlertEvents(params: {
  page: number
  page_size: number
  status?: string
  severity?: string
  cluster_id?: number
  keyword?: string
}): Promise<PageResponse<AlertEventItem>> {
  return request.get('/api/v1/alert-rules/events', { params })
}

export async function acknowledgeAlertEvent(id: number): Promise<AlertEventItem> {
  return request.post(`/api/v1/alert-rules/events/${id}/ack`)
}
