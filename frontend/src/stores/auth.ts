import { defineStore } from 'pinia'
import { login, getMe } from '../api/auth'

interface UserInfo {
  id: number
  username: string
  nickname?: string
  role: string
  status?: string
}

export const useAuthStore = defineStore('auth', {
  state: () => ({
    token: localStorage.getItem('token') || '',
    user: null as UserInfo | null,
  }),

  actions: {
    async loginAction(username: string, password: string) {
      const res: any = await login({ username, password })
      this.token = res.token
      this.user = res.user
      localStorage.setItem('token', res.token)
      return res
    },

    async fetchMe() {
      const res: any = await getMe()
      this.user = res
      return res
    },

    logout() {
      this.token = ''
      this.user = null
      localStorage.removeItem('token')
      window.location.href = '/login'
    },
  },
})
