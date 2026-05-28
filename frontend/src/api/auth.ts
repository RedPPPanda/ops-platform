import request from './request'

export interface LoginParams {
  username: string
  password: string
  portal: 'admin' | 'user'
}

export interface ChangePasswordParams {
  password: string
}

export function login(data: LoginParams) {
  return request.post('/api/v1/auth/login', data)
}

export function getMe() {
  return request.get('/api/v1/auth/me')
}

export function changePassword(data: ChangePasswordParams) {
  return request.put('/api/v1/auth/password', data)
}
