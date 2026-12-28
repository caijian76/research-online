import { defineStore } from 'pinia'
import api from '@/api'
import { closeEvents } from '@/ws'
import { clearProxyCookies, takeProxyScopes } from '@/proxyCookies'

export const useAuth = defineStore('auth', {
  state: () => ({
    token: localStorage.getItem('rp_token') || '',
    user: JSON.parse(localStorage.getItem('rp_user') || 'null')
  }),
  getters: {
    isAdmin: (s) => !!s.user?.is_platform_admin
  },
  actions: {
    async login(username, password, config = {}) {
      const data = await api.post('/auth/login', { username, password }, config)
      this.token = data.token
      this.user = data.user
      localStorage.setItem('rp_token', data.token)
      localStorage.setItem('rp_user', JSON.stringify(data.user))
      await this.fetchMe()
      return data.user
    },
    setSession(token, user) {
      this.token = token
      this.user = user
      localStorage.setItem('rp_token', token)
      localStorage.setItem('rp_user', JSON.stringify(user))
    },
    async fetchMe() {
      const data = await api.get('/me')
      this.user = data.user
      localStorage.setItem('rp_user', JSON.stringify(data.user))
      return data
    },
    logout() {
      const scopes = takeProxyScopes()
      closeEvents()
      this.token = ''
      this.user = null
      localStorage.removeItem('rp_token')
      localStorage.removeItem('rp_user')
      clearProxyCookies(scopes, true)
    }
  }
})
