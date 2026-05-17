import request from './request'

export interface CapabilityPolicy {
  key: string
  name: string
  enabled: boolean
  reason: string
}

export interface RoleDefinition {
  id: number
  name: string
  display_name: string
  description: string
  built_in: boolean
  status: string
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

export interface RolePayload {
  name: string
  display_name: string
  description: string
  permissions: string[]
  status: string
}

export async function createRole(data: RolePayload): Promise<RoleDefinition> {
  return request.post('/api/v1/permissions/roles', data)
}

export async function updateRole(name: string, data: RolePayload): Promise<RoleDefinition> {
  return request.put(`/api/v1/permissions/roles/${name}`, data)
}

export async function deleteRole(name: string): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/permissions/roles/${name}`)
}
