import request from './request'
import type { PageResponse } from './assets'

export interface UserMessageItem {
  id: number
  recipient_id: number
  recipient_name: string
  source_type: string
  source_id: string
  source_key: string
  category: string
  severity: string
  title: string
  content: string
  status: string
  action_url: string
  context: Record<string, unknown>
  delivery_id?: number | null
  alert_event_id?: number | null
  alert_rule_id?: number | null
  read_at?: string | null
  created_at: string
  updated_at: string
}

export interface MessageQuery {
  page: number
  page_size: number
  status?: string
  category?: string
  severity?: string
  recipient?: string
}

export interface ManualMessagePayload {
  recipient_names: string[]
  roles: string[]
  category: string
  severity: string
  title: string
  content: string
  action_url?: string
  context?: Record<string, unknown>
}

export async function getMyMessages(params: MessageQuery): Promise<PageResponse<UserMessageItem>> {
  return request.get('/api/v1/messages/my', { params })
}

export async function getAllMessages(params: MessageQuery): Promise<PageResponse<UserMessageItem>> {
  return request.get('/api/v1/messages/all', { params })
}

export async function createManualMessage(data: ManualMessagePayload): Promise<{ items: UserMessageItem[]; total: number }> {
  return request.post('/api/v1/messages/all', data)
}

export async function getMyMessageSummary(): Promise<{ unread: number }> {
  return request.get('/api/v1/messages/my/summary')
}

export async function markMyMessageRead(id: number): Promise<UserMessageItem> {
  return request.put(`/api/v1/messages/my/${id}/read`)
}

export async function markAllMyMessagesRead(category?: string): Promise<{ updated: boolean }> {
  return request.put('/api/v1/messages/my/read', null, { params: { category } })
}

export async function markUserMessageRead(id: number): Promise<UserMessageItem> {
  return request.put(`/api/v1/messages/all/${id}/read`)
}
