import request from './request'

export interface AuditLog {
  id: number
  user_id?: number
  username: string
  action: string
  resource: string
  method: string
  path: string
  status: number
  client_ip: string
  user_agent: string
  message: string
  created_at: string
}

export interface AuditLogListResponse {
  items: AuditLog[]
  total: number
  page: number
  page_size: number
}

export async function getAuditLogs(params: { page: number; page_size: number }): Promise<AuditLogListResponse> {
  return request.get('/api/v1/audit/logs', { params })
}
