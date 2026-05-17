import request from './request'

export interface LoginParams {
  username: string
  password: string
}

export function login(data: LoginParams) {
  return request.post('/api/v1/auth/login', data)
}

export function getMe() {
  return request.get('/api/v1/auth/me')
}
