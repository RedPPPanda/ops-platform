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
