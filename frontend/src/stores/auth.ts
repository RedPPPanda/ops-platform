import { defineStore } from 'pinia'
import { login, getMe } from '../api/auth'
import { getMyPermissions } from '../api/access'
import { withBasePath } from '../utils/basePath'

interface UserInfo {
  id: number
  username: string
  nickname?: string
  role: string
  status?: string
  must_change_password?: boolean
}

export const useAuthStore = defineStore('auth', {
  state: () => ({
    token: localStorage.getItem('token') || '',
    user: null as UserInfo | null,
    permissions: [] as string[],
  }),

  actions: {
    async loginAction(username: string, password: string, portal: 'admin' | 'user') {
      const res: any = await login({ username, password, portal })
      this.token = res.token
      this.user = res.user
      localStorage.setItem('token', res.token)
      localStorage.setItem('portal', portal)
      localStorage.setItem('must_change_password', String(Boolean(res.user?.must_change_password)))
      return res
    },

    async fetchMe() {
      const res: any = await getMe()
      this.user = res
      localStorage.setItem('must_change_password', String(Boolean(res.must_change_password)))
      return res
    },

    async fetchPermissions() {
      const res = await getMyPermissions()
      this.permissions = res.permissions || []
      return res
    },

    hasPermission(permission: string) {
      return this.permissions.some((grant) => permissionMatches(grant, permission))
    },

    hasAnyPermission(permissions: string[]) {
      return permissions.some((permission) => this.hasPermission(permission))
    },

    logout() {
      this.token = ''
      this.user = null
      this.permissions = []
      localStorage.removeItem('token')
      localStorage.removeItem('must_change_password')
      const portal = localStorage.getItem('portal') === 'admin' ? 'admin' : 'user'
      localStorage.removeItem('portal')
      window.location.href = withBasePath(portal === 'admin' ? '/admin/login' : '/login')
    },
  },
})

function permissionMatches(grant: string, permission: string) {
  const normalizedGrant = grant.trim()
  const normalizedPermission = permission.trim()
  if (!normalizedGrant || !normalizedPermission) return false
  if (normalizedGrant === '*' || normalizedGrant.toLowerCase() === 'all') return true
  if (normalizedGrant === normalizedPermission) return true
  if (normalizedGrant.endsWith('*')) {
    return normalizedPermission.startsWith(normalizedGrant.slice(0, -1))
  }
  return false
}
