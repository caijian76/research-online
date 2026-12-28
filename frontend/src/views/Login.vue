<template>
  <div class="login-wrap">
    <div class="login-hero">
      <div class="brand" style="border: none; padding: 0; height: auto">
        <div class="logo">科</div>
        <div>
          <div class="name" style="font-size: 17px">科研云平台(容器版)</div>
          <div class="env">Research Cloud Platform</div>
        </div>
      </div>
      <h1>为研发人员提供<br />开箱即用的持久化容器环境</h1>
      <p>
        基于 Kubernetes 与 RootPV 持久化根文件系统，几分钟内获得带多种功能(包含SSH文本界面、图形化界面、CodeServer、Jupyter)的科研工作空间。
        平台区分系统管理员与研发人员两级身份，支持个人资源配额与个人模板、自定义镜像能力。
      </p>
      <div class="hero-badges">
        <span>容器内容持久化</span>
        <span>SSH 直连</span>
        <span>图形化桌面</span>
        <span>个人资源配额</span>
        <span>公共共享存储</span>
        <span>模板化交付</span>
      </div>
    </div>
    <div class="login-panel">
      <div class="login-card">
        <h2>登录平台</h2>
        <div class="sub">使用系统管理员分配的账号登录</div>
        <el-alert v-if="expired" type="warning" :closable="false" show-icon title="登录状态已失效，请重新登录"
          style="margin-bottom: 16px" />
        <el-alert v-if="error" type="error" :closable="false" show-icon :title="error" style="margin-bottom: 16px" />
        <el-form :model="form" @submit.prevent="submit" label-position="top">
          <el-form-item label="用户名">
            <el-input v-model="form.username" size="large" placeholder="请输入用户名" autocomplete="username">
              <template #prefix><el-icon><User /></el-icon></template>
            </el-input>
          </el-form-item>
          <el-form-item label="密码">
            <el-input v-model="form.password" type="password" size="large" show-password placeholder="请输入密码"
              autocomplete="current-password" @keyup.enter="submit">
              <template #prefix><el-icon><Lock /></el-icon></template>
            </el-input>
          </el-form-item>
          <el-button type="primary" size="large" style="width: 100%; margin-top: 8px" :loading="loading" @click="submit">
            登录
          </el-button>
        </el-form>
        <div v-if="oauthProviders.length" class="oauth-section">
          <div class="oauth-divider"><span>其他方式登录</span></div>
          <div class="oauth-list">
            <button v-for="p in oauthProviders" :key="p.id" type="button" class="oauth-btn"
              :disabled="oauthLoading" @click="startOAuth(p)">
              <img v-if="p.icon" :src="p.icon" :alt="p.name" class="oauth-icon" />
              <span>使用{{ p.name }}登录</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useAuth } from '@/stores/auth'
import api from '@/api'

const auth = useAuth()
const router = useRouter()
const route = useRoute()
const loading = ref(false)
const oauthLoading = ref(false)
const oauthProviders = ref([])
const error = ref('')
const expired = route.query.expired === '1'
const form = reactive({ username: '', password: '' })

watch(() => [form.username, form.password], () => { error.value = '' })

function safeRedirect(target) {
  const raw = typeof target === 'string' ? target.trim() : ''
  return raw.startsWith('/') && !raw.startsWith('//') && !raw.includes('\\') ? raw : '/'
}

function loginErrorMessage(e) {
  const status = e?.status
  if (!status) return '无法连接服务器，请检查网络后重试'
  if (status === 401) return '用户名或密码错误，请检查后重试'
  if (status >= 500) return '服务暂时不可用，请稍后重试'
  return e.message || '登录失败，请稍后重试'
}

async function submit() {
  if (!form.username || !form.password) {
    error.value = '请输入用户名和密码'
    return
  }
  error.value = ''
  loading.value = true
  try {
    await auth.login(form.username.trim(), form.password, { silent: true })
    ElMessage.success('登录成功')
    router.replace(safeRedirect(route.query.redirect))
  } catch (e) {
    error.value = loginErrorMessage(e)
  } finally {
    loading.value = false
  }
}

function startOAuth(provider) {
  oauthLoading.value = true
  error.value = ''
  const sep = provider.start_url.includes('?') ? '&' : '?'
  window.location.href = provider.start_url + sep + 'redirect=' + encodeURIComponent(safeRedirect(route.query.redirect))
}

async function completeOAuth() {
  oauthLoading.value = true
  error.value = ''
  try {
    const data = await api.post('/auth/oauth/exchange', {}, { silent: true })
    auth.setSession(data.token, data.user)
    ElMessage.success('登录成功')
    router.replace(safeRedirect(route.query.redirect))
  } catch (e) {
    error.value = loginErrorMessage(e)
    router.replace({ path: '/login', query: { oauth_error: error.value } })
  } finally {
    oauthLoading.value = false
  }
}

onMounted(async () => {
  if (route.query.oauth_error) {
    error.value = String(route.query.oauth_error)
    return
  }
  if (route.query.oauth_callback === '1') {
    await completeOAuth()
    return
  }
  try {
    const data = await api.get('/auth/oauth/providers', { silent: true })
    oauthProviders.value = Array.isArray(data?.providers) ? data.providers : []
  } catch {
    oauthProviders.value = []
  }
})
</script>
