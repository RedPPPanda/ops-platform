import request from './request'
import type { PageResponse } from './assets'
import type { AlertEventItem, AlertRuleItem } from './alertRules'

export interface AlertNotificationChannelItem {
  id: number
  definition_source?: string
  definition_key?: string
  key: string
  name: string
  type: string
  enabled: boolean
  config: Record<string, unknown>
  description: string
  created_at: string
  updated_at: string
}

export interface AlertNotificationPolicyItem {
  id: number
  definition_source?: string
  definition_key?: string
  key: string
  name: string
  enabled: boolean
  match: Record<string, unknown>
  routes: Record<string, unknown>
  priority: number
  repeat_interval_seconds: number
  description: string
  created_at: string
  updated_at: string
}

export interface AlertNotificationDeliveryItem {
  id: number
  alert_event_id?: number | null
  alert_event?: AlertEventItem
  alert_rule_id?: number | null
  alert_rule?: AlertRuleItem
  policy_id?: number | null
  policy?: AlertNotificationPolicyItem
  policy_key: string
  channel_id: number
  channel?: AlertNotificationChannelItem
  channel_key: string
  channel_type: string
  recipient_type: string
  recipient_key: string
  recipient_address: string
  alert_count: number
  subject: string
  content_preview: string
  fingerprint: string
  event_status: string
  notify_action: string
  status: string
  request_payload: string
  response_status: number
  response_body: string
  error: string
  attempt: number
  sent_at?: string
  created_at: string
  updated_at: string
}

export type AlertNotificationChannelPayload = Omit<
  AlertNotificationChannelItem,
  'id' | 'definition_source' | 'definition_key' | 'created_at' | 'updated_at'
>

export type AlertNotificationPolicyPayload = Omit<
  AlertNotificationPolicyItem,
  'id' | 'definition_source' | 'definition_key' | 'created_at' | 'updated_at'
>

export interface AlertNotificationDispatchResult {
  events: number
  matched: number
  sent: number
  skipped: number
  failed: number
  configured: number
}

export interface AlertNotificationChannelTestResult {
  delivery: AlertNotificationDeliveryItem
  response_status: number
  response_body: string
  error: string
}

export interface UserEmailMappingItem {
  id: number
  username: string
  email: string
  source: string
  last_synced_at?: string | null
  enabled: boolean
  created_at: string
  updated_at: string
}

export interface UserEmailMappingPayload {
  username: string
  email: string
  source: string
  enabled: boolean
  last_synced_at?: string
}

export interface UserEmailSyncConfigItem {
  id: number
  key: string
  name: string
  enabled: boolean
  url: string
  method: string
  headers: Record<string, unknown>
  request_body: string
  user_query_param: string
  timeout_seconds: number
  items_path: string
  username_path: string
  email_path: string
  disable_missing: boolean
  created_at: string
  updated_at: string
}

export type UserEmailSyncConfigPayload = Omit<UserEmailSyncConfigItem, 'id' | 'created_at' | 'updated_at'>

export interface UserEmailSyncRunItem {
  id: number
  config_key: string
  status: string
  total_count: number
  created_count: number
  updated_count: number
  disabled_count: number
  error_message: string
  started_at: string
  finished_at?: string | null
  created_at: string
  updated_at: string
}

export interface UserEmailSyncResult {
  total_count: number
  created_count: number
  updated_count: number
  disabled_count: number
  message: string
}

export async function getAlertNotificationChannels(params?: { enabled?: string }): Promise<{ items: AlertNotificationChannelItem[]; total: number }> {
  return request.get('/api/v1/alert-notifications/channels', { params })
}

export async function createAlertNotificationChannel(data: AlertNotificationChannelPayload): Promise<AlertNotificationChannelItem> {
  return request.post('/api/v1/alert-notifications/channels', data)
}

export async function updateAlertNotificationChannel(id: number, data: AlertNotificationChannelPayload): Promise<AlertNotificationChannelItem> {
  return request.put(`/api/v1/alert-notifications/channels/${id}`, data)
}

export async function deleteAlertNotificationChannel(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/alert-notifications/channels/${id}`)
}

export async function testAlertNotificationChannel(id: number): Promise<AlertNotificationChannelTestResult> {
  return request.post(`/api/v1/alert-notifications/channels/${id}/test`, {})
}

export async function getAlertNotificationPolicies(params?: { enabled?: string }): Promise<{ items: AlertNotificationPolicyItem[]; total: number }> {
  return request.get('/api/v1/alert-notifications/policies', { params })
}

export async function createAlertNotificationPolicy(data: AlertNotificationPolicyPayload): Promise<AlertNotificationPolicyItem> {
  return request.post('/api/v1/alert-notifications/policies', data)
}

export async function updateAlertNotificationPolicy(id: number, data: AlertNotificationPolicyPayload): Promise<AlertNotificationPolicyItem> {
  return request.put(`/api/v1/alert-notifications/policies/${id}`, data)
}

export async function deleteAlertNotificationPolicy(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/alert-notifications/policies/${id}`)
}

export async function getAlertNotificationDeliveries(params: {
  page: number
  page_size: number
  status?: string
  policy_key?: string
  channel_key?: string
  event_status?: string
}): Promise<PageResponse<AlertNotificationDeliveryItem>> {
  return request.get('/api/v1/alert-notifications/deliveries', { params })
}

export async function dispatchAlertNotifications(): Promise<AlertNotificationDispatchResult> {
  return request.post('/api/v1/alert-notifications/dispatch')
}

export async function getUserEmailMappings(params: {
  page: number
  page_size: number
  q?: string
  enabled?: string
  source?: string
}): Promise<PageResponse<UserEmailMappingItem>> {
  return request.get('/api/v1/alert-notifications/user-email-mappings', { params })
}

export async function createUserEmailMapping(data: UserEmailMappingPayload): Promise<UserEmailMappingItem> {
  return request.post('/api/v1/alert-notifications/user-email-mappings', data)
}

export async function updateUserEmailMapping(id: number, data: UserEmailMappingPayload): Promise<UserEmailMappingItem> {
  return request.put(`/api/v1/alert-notifications/user-email-mappings/${id}`, data)
}

export async function deleteUserEmailMapping(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/alert-notifications/user-email-mappings/${id}`)
}

export async function enableUserEmailMapping(id: number): Promise<UserEmailMappingItem> {
  return request.post(`/api/v1/alert-notifications/user-email-mappings/${id}/enable`)
}

export async function disableUserEmailMapping(id: number): Promise<UserEmailMappingItem> {
  return request.post(`/api/v1/alert-notifications/user-email-mappings/${id}/disable`)
}

export async function getUserEmailSyncConfig(): Promise<UserEmailSyncConfigItem> {
  return request.get('/api/v1/alert-notifications/user-email-sync/config')
}

export async function getUserEmailSyncConfigs(): Promise<{ items: UserEmailSyncConfigItem[]; total: number }> {
  return request.get('/api/v1/alert-notifications/user-email-sync/configs')
}

export async function updateUserEmailSyncConfig(data: UserEmailSyncConfigPayload): Promise<UserEmailSyncConfigItem> {
  return request.put('/api/v1/alert-notifications/user-email-sync/config', data)
}

export async function updateUserEmailSyncConfigByID(id: number, data: UserEmailSyncConfigPayload): Promise<UserEmailSyncConfigItem> {
  return request.put(`/api/v1/alert-notifications/user-email-sync/configs/${id}`, data)
}

export async function runUserEmailSync(): Promise<UserEmailSyncResult> {
  return request.post('/api/v1/alert-notifications/user-email-sync/run')
}

export async function getUserEmailSyncRuns(params: {
  page: number
  page_size: number
}): Promise<PageResponse<UserEmailSyncRunItem>> {
  return request.get('/api/v1/alert-notifications/user-email-sync/runs', { params })
}
