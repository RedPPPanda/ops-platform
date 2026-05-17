import request from './request'

export interface CapabilityPolicy {
  key: string
  name: string
  enabled: boolean
  reason: string
}

export interface RoleDefinition {
  name: string
  display_name: string
  description: string
  permissions: string[]
}

export interface MyPermissions {
  role: string
  permissions: string[]
  capabilities: CapabilityPolicy[]
}

export interface RoleListResponse {
  items: RoleDefinition[]
  capabilities: CapabilityPolicy[]
}

export async function getMyPermissions(): Promise<MyPermissions> {
  return request.get('/api/v1/permissions/me')
}

export async function getRoles(): Promise<RoleListResponse> {
  return request.get('/api/v1/permissions/roles')
}
