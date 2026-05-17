import request from './request'

export interface UserItem {
  id: number
  username: string
  nickname?: string
  role: string
  status?: string
  created_at: string
  updated_at: string
}

export interface UserListResponse {
  items: UserItem[]
}

export async function getUsers(): Promise<UserListResponse> {
  return request.get('/api/v1/users')
}

export interface CreateUserPayload {
  username: string
  password: string
  nickname: string
  role: string
  status: string
}

export interface UpdateUserPayload {
  nickname: string
  role: string
  status: string
}

export async function createUser(data: CreateUserPayload): Promise<UserItem> {
  return request.post('/api/v1/users', data)
}

export async function updateUser(id: number, data: UpdateUserPayload): Promise<UserItem> {
  return request.put(`/api/v1/users/${id}`, data)
}

export async function resetUserPassword(id: number, password: string): Promise<{ updated: boolean }> {
  return request.put(`/api/v1/users/${id}/password`, { password })
}

export async function deleteUser(id: number): Promise<{ deleted: boolean }> {
  return request.delete(`/api/v1/users/${id}`)
}
