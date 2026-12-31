import { createRouter, createWebHistory } from 'vue-router'
import { useAuth } from '@/stores/auth'

const routes = [
  { path: '/login', component: () => import('@/views/Login.vue'), meta: { public: true } },
  { path: '/autologin', component: () => import('@/views/AutoLogin.vue'), meta: { public: true } },
  { path: '/help', name: 'help', component: () => import('@/views/HelpDocs.vue') },
  { path: '/webssh/:id', name: 'webssh', component: () => import('@/views/WebSSH.vue') },
  {
    path: '/',
    component: () => import('@/components/AppLayout.vue'),
    children: [
      { path: '', name: 'dashboard', component: () => import('@/views/Dashboard.vue') },
      { path: 'platform-dashboard', name: 'platform-dashboard', component: () => import('@/views/Dashboard.vue'), meta: { admin: true } },
      { path: 'environments', name: 'environments', component: () => import('@/views/Environments.vue') },
      { path: 'my-environments', name: 'my-environments', component: () => import('@/views/Environments.vue') },
      { path: 'storages', name: 'storages', component: () => import('@/views/SharedStorages.vue') },
      { path: 'public-storages', name: 'public-storages', component: () => import('@/views/PublicStorages.vue'), meta: { admin: true } },
      { path: 'users', name: 'users', component: () => import('@/views/Users.vue'), meta: { admin: true } },
      { path: 'templates', name: 'templates', component: () => import('@/views/Templates.vue'), meta: { admin: true } },
      { path: 'admin/images', name: 'admin-images', component: () => import('@/views/AdminCustomImages.vue'), meta: { admin: true } },
      { path: 'personal-templates', name: 'personal-templates', component: () => import('@/views/PersonalTemplates.vue') },
      { path: 'images', name: 'images', component: () => import('@/views/CustomImages.vue') },
      { path: 'settings', name: 'settings', component: () => import('@/views/Settings.vue'), meta: { admin: true } },
      { path: 'audit-logs', name: 'audit-logs', component: () => import('@/views/AuditLogs.vue'), meta: { admin: true } },
      { path: 'help/admin', name: 'help-admin', component: () => import('@/views/HelpAdmin.vue'), meta: { admin: true } },
      { path: 'messages', name: 'messages', component: () => import('@/views/Messages.vue') },
      { path: 'password', name: 'password', component: () => import('@/views/Password.vue') }
    ]
  },
  { path: '/:pathMatch(.*)*', redirect: '/' }
]

const router = createRouter({ history: createWebHistory(), routes })

router.beforeEach(async (to) => {
  if (to.meta.public) return true
  const token = localStorage.getItem('rp_token')
  if (!token) return { path: '/login', query: { redirect: to.fullPath } }
  const auth = useAuth()
  if (!auth.user) {
    try {
      await auth.fetchMe()
    } catch {
      auth.logout()
      return { path: '/login' }
    }
  }
  if (to.meta.admin && !auth.isAdmin) return { path: '/' }
  return true
})

export default router
