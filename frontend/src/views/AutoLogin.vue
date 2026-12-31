<template>
  <div class="autologin-wrap">
    <div class="autologin-card">
      <div class="spinner" aria-hidden="true"></div>
      <div class="title">正在自动登录…</div>
      <div class="desc">正在校验头歌平台登录状态，请稍候</div>
    </div>
  </div>
</template>

<script setup>
import { onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useAuth } from '@/stores/auth'
import api from '@/api'

const AUTOLOGIN_COOKIE = 'autologin_trustie'

const auth = useAuth()
const router = useRouter()
const route = useRoute()

function safeRedirect(target) {
  const raw = typeof target === 'string' ? target.trim() : ''
  return raw.startsWith('/') && !raw.startsWith('//') && !raw.includes('\\') ? raw : '/'
}

function readCookie(name) {
  const parts = document.cookie ? document.cookie.split(';') : []
  for (const part of parts) {
    const idx = part.indexOf('=')
    if (idx === -1) continue
    if (part.slice(0, idx).trim() !== name) continue
    const raw = part.slice(idx + 1).trim().replace(/^"|"$/g, '')
    try {
      return decodeURIComponent(raw)
    } catch {
      return raw
    }
  }
  return ''
}

onMounted(async () => {
  const target = safeRedirect(route.query.redirect)
  if (localStorage.getItem('rp_token')) {
    router.replace(target)
    return
  }
  try {
    const data = await api.post(
      '/auth/oauth/educoder/autologin',
      { token: readCookie(AUTOLOGIN_COOKIE) },
      { silent: true }
    )
    auth.setSession(data.token, data.user)
    ElMessage.success('登录成功')
    router.replace(target)
  } catch {
    const query = {}
    if (target !== '/') query.redirect = target
    router.replace({ path: '/login', query })
  }
})
</script>

<style scoped>
.autologin-wrap {
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  background: linear-gradient(135deg, #f0f5ff 0%, #e6f0ff 100%);
}

.autologin-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 40px 56px;
  background: #fff;
  border-radius: 12px;
  box-shadow: 0 8px 30px rgba(31, 94, 255, 0.08);
}

.spinner {
  width: 36px;
  height: 36px;
  border: 3px solid #e6edff;
  border-top-color: #409eff;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

.title {
  font-size: 16px;
  font-weight: 600;
  color: #1f2d3d;
}

.desc {
  font-size: 13px;
  color: #909399;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
