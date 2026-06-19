import axios from 'axios'
import { withBasePath } from '../utils/basePath'

const request = axios.create({
  baseURL: '',
  timeout: 10000,
})

request.interceptors.request.use((config) => {
  const token = localStorage.getItem('token')
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

request.interceptors.response.use(
  (response) => response.data,
  (error) => {
    const requestUrl = String(error.config?.url || '')
    const isLoginRequest = requestUrl.includes('/api/v1/auth/login')
    if (error.response?.status === 401 && !isLoginRequest) {
      const portal = localStorage.getItem('portal') === 'admin' ? 'admin' : 'user'
      localStorage.removeItem('token')
      window.location.href = withBasePath(portal === 'admin' ? '/admin/login' : '/login')
    }
    return Promise.reject(error)
  },
)

export default request
