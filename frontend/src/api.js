import axios from 'axios'
import { ElMessage } from 'element-plus'
import { clearProxyCookies, takeProxyScopes } from './proxyCookies'

const api = axios.create({ baseURL: '/api', timeout: 30000 })

api.interceptors.request.use((cfg) => {
  const token = localStorage.getItem('rp_token')
  if (token) cfg.headers.Authorization = `Bearer ${token}`
  return cfg
})

api.interceptors.response.use(
  (res) => res.data,
  (err) => {
    const status = err.response?.status
    const msg = err.response?.data?.error || err.message || '请求失败'
    if (status === 401) {
      const scopes = takeProxyScopes()
      clearProxyCookies(scopes, true)
      localStorage.removeItem('rp_token')
      localStorage.removeItem('rp_user')
      if (location.pathname !== '/login' && location.pathname !== '/autologin') location.href = '/login?expired=1'
    } else if (!err.config?.silent) {
      ElMessage.error(msg)
    }
    const wrapped = new Error(msg)
    wrapped.status = status
    return Promise.reject(wrapped)
  }
)

export default api