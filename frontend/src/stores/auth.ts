import { defineStore } from 'pinia'
import { login, getMe } from '../api/auth'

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

    logout() {
      this.token = ''
      this.user = null
      localStorage.removeItem('token')
      localStorage.removeItem('must_change_password')
      const portal = localStorage.getItem('portal') === 'admin' ? 'admin' : 'user'
      localStorage.removeItem('portal')
      window.location.href = portal === 'admin' ? '/admin/login' : '/login'
    },
  },
})
