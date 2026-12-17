import { defineStore } from 'pinia'
import api from '@/api'
import { closeEvents } from '@/ws'
import { clearProxyCookies, takeProxyScopes } from '@/proxyCookies'

export const useAuth = defineStore('auth', {
  state: () => ({
    token: localStorage.getItem('rp_token') || '',
    user: JSON.parse(localStorage.getItem('rp_user') || 'null'),
    memberships: [],
    membershipsLoaded: false
  }),
  getters: {
    isAdmin: (s) => !!s.user?.is_platform_admin,
    unitAdminUnits: (s) => s.memberships.filter((m) => m.role === 'unit_admin')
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
    async fetchMe() {
      const data = await api.get('/me')
      this.user = data.user
      this.memberships = data.memberships || []
      this.membershipsLoaded = true
      localStorage.setItem('rp_user', JSON.stringify(data.user))
      return data
    },
    logout() {
      const scopes = takeProxyScopes()
      closeEvents()
      this.token = ''
      this.user = null
      this.memberships = []
      this.membershipsLoaded = false
      localStorage.removeItem('rp_token')
      localStorage.removeItem('rp_user')
      clearProxyCookies(scopes, true)
    }
  }
})