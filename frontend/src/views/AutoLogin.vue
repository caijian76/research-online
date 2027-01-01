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
  padding: var(--space-5);
  background:
    radial-gradient(680px 420px at 10% -10%, rgba(31, 95, 174, .16), transparent 60%),
    var(--color-bg);
}

.autologin-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-10) var(--space-12);
  background: var(--color-surface);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-2);
}

.spinner {
  width: 36px;
  height: 36px;
  border: 3px solid var(--color-accent-soft);
  border-top-color: var(--color-accent);
  border-radius: 50%;
  animation: spin .8s linear infinite;
}

.title {
  font-family: var(--font-display);
  font-size: var(--text-md);
  font-weight: 600;
  color: var(--color-text);
}

.desc {
  font-size: var(--text-sm);
  color: var(--color-muted);
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

@media (prefers-reduced-motion: reduce) {
  .spinner { animation: none; }
}
</style>
