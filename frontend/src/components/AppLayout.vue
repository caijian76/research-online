<template>
  <div class="layout">
    <aside class="sidebar">
      <div class="brand">
        <div class="logo">科</div>
        <div>
          <div class="name">科研云平台(容器版)</div>
          <div class="env">Research Cloud · Container</div>
        </div>
      </div>
      <el-menu :default-active="route.path" background-color="transparent" @select="onMenuSelect">
        <div class="menu-group">我的</div>
        <el-menu-item index="/">
          <el-icon><DataBoard /></el-icon><span>工作台</span>
        </el-menu-item>
        <el-menu-item :index="auth.isAdmin ? '/my-environments' : '/environments'">
          <el-icon><Monitor /></el-icon><span>科研环境</span>
        </el-menu-item>
        <el-menu-item index="/storages">
          <el-icon><FolderOpened /></el-icon><span>共享存储</span>
        </el-menu-item>

        <template v-if="!auth.isAdmin">
          <el-menu-item index="/personal-templates">
            <el-icon><Collection /></el-icon><span>我的模板</span>
          </el-menu-item>
        </template>
        <el-menu-item index="/images">
          <el-icon><Box /></el-icon><span>自定义镜像</span>
        </el-menu-item>
        <el-menu-item index="/messages">
          <el-icon><Bell /></el-icon><span>消息中心</span>
        </el-menu-item>
        <el-menu-item index="__help__">
          <el-icon>
            <svg viewBox="0 0 1024 1024" fill="none" stroke="currentColor" stroke-width="64" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <g transform="translate(-64 -64) scale(1.125)">
                <path d="M512 256c-96-60-224-72-352-40v608c128-32 256-20 352 40 96-60 224-72 352-40V216c-128-32-256-20-352 40z" />
                <path d="M512 256v608" />
                <path d="M256 384h128M256 512h112" />
                <path d="M608 376c0-48 40-88 96-88s96 40 96 88c0 44-28 68-64 88-20 12-32 28-32 52" />
                <path d="M704 616v8" />
              </g>
            </svg>
          </el-icon><span>帮助文档</span>
        </el-menu-item>

        <template v-if="auth.isAdmin">
          <div class="menu-group">平台管理</div>
          <el-menu-item index="/platform-dashboard">
            <el-icon><DataBoard /></el-icon><span>平台工作台</span>
          </el-menu-item>
          <el-menu-item index="/environments">
            <el-icon><Monitor /></el-icon><span>全部科研环境</span>
          </el-menu-item>
          <el-menu-item index="/public-storages">
            <el-icon><FolderOpened /></el-icon><span>公共共享存储</span>
          </el-menu-item>
          <el-menu-item index="/users">
            <el-icon><User /></el-icon><span>用户管理</span>
          </el-menu-item>
          <el-menu-item index="/templates">
            <el-icon><Box /></el-icon><span>容器模板管理</span>
          </el-menu-item>
          <el-menu-item index="/admin/images">
            <el-icon><Box /></el-icon><span>自定义镜像管理</span>
          </el-menu-item>
          <el-menu-item index="/settings">
            <el-icon><Setting /></el-icon><span>平台设置</span>
          </el-menu-item>
          <el-menu-item index="/audit-logs">
            <el-icon><Document /></el-icon><span>审计日志</span>
          </el-menu-item>
          <el-menu-item index="/help/admin">
            <el-icon><EditPen /></el-icon><span>帮助文档管理</span>
          </el-menu-item>
        </template>
      </el-menu>
      <div class="sidebar-footer">{{ appVersion || 'dev' }} · K8s</div>
    </aside>

    <div class="main">
      <header class="topbar">
        <div class="crumb">{{ pageTitle }}</div>
        <div class="topbar-right">
        <el-popover v-model:visible="msgPopoverVisible" placement="bottom-end" :width="420" trigger="click" popper-class="msg-popper">
          <template #reference>
            <el-badge :value="unreadCount" :max="99" :hidden="!unreadCount" class="msg-badge">
              <button type="button" class="msg-btn" aria-label="消息通知">
                <el-icon><Bell /></el-icon>
              </button>
            </el-badge>
          </template>
          <div class="msg-panel">
            <div class="msg-panel__head">
              <span>消息通知</span>
            </div>
            <div v-if="loadingMessages" class="msg-panel__empty">加载中…</div>
            <div v-else-if="!messages.length" class="msg-panel__empty">暂无消息</div>
            <div v-else class="msg-panel__list">
              <div v-for="m in messages.slice(0, 8)" :key="m.id" class="msg-item"
                   :class="{ 'msg-item--unread': !m.read_at }" @click="openMessage(m)">
                <div class="msg-item__top">
                  <el-tag size="small" :type="categoryType(m.category)" effect="plain">{{ categoryLabel(m.category) }}</el-tag>
                  <span class="msg-item__time">{{ fmtTime(m.created_at) }}</span>
                </div>
                <div class="msg-item__title">{{ m.title }}</div>
                <div class="msg-item__content">{{ m.content }}</div>
                <div class="msg-item__actions" @click.stop>
                  <el-button v-if="!m.read_at" link type="primary" size="small" @click="markRead(m)">标为已读</el-button>
                  <el-button link type="danger" size="small" @click="removeMessage(m)">删除</el-button>
                </div>
              </div>
            </div>
            <div v-if="messages.some(m => m.read_at)" class="msg-panel__foot" @click.stop>
              <el-button link size="small" @click="clearRead">清空已读</el-button>
            </div>
          </div>
        </el-popover>
        <div class="user-chip">
          <div class="avatar">{{ initial }}</div>
          <div class="user-meta">
            <div class="user-name">{{ auth.user?.display_name || auth.user?.username }}</div>
            <div class="user-role">
              {{ auth.isAdmin ? '系统管理员' : '研发人员' }}
            </div>
          </div>
          <el-dropdown trigger="click" @command="onCommand">
            <button type="button" class="user-arrow" aria-label="打开用户菜单">
              <el-icon><ArrowDown /></el-icon>
            </button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item v-if="!auth.user?.oauth_sub" command="password">修改密码</el-dropdown-item>
                <el-dropdown-item :divided="!auth.user?.oauth_sub" command="logout">退出登录</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
        </div>
      </header>
      <router-view />
    </div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElNotification } from 'element-plus'
import api from '@/api'
import { useAuth } from '@/stores/auth'
import { connectEvents, closeEvents, onEvent } from '@/ws'
import { fmtTime } from '@/utils'

const auth = useAuth()
const route = useRoute()
const router = useRouter()

const appVersion = ref('')
const messages = ref([])
const unreadCount = ref(0)
const loadingMessages = ref(false)
const msgPopoverVisible = ref(false)
let offMessageEvent = null
let lastUnread = 0

async function loadMessages(silent = true) {
  if (!localStorage.getItem('rp_token')) return
  try {
    const data = await api.get('/messages', { silent })
    messages.value = data.messages || []
    unreadCount.value = data.unread_count || 0
    if (unreadCount.value > lastUnread && lastUnread > 0) {
      const latest = messages.value.find((m) => !m.read_at)
      ElNotification({
        title: latest ? `新消息：${latest.title}` : '收到新消息',
        message: latest ? latest.content : '请点击顶栏铃铛查看',
        type: 'info',
        duration: 6000
      })
    }
    lastUnread = unreadCount.value
  } catch { /* 静默失败，由 WS 重连兜底 */ }
}

function categoryLabel(c) {
  return { notice: '通知', request: '资源申请', approval: '审批结果', system: '系统' }[c] || '消息'
}
function categoryType(c) {
  return { notice: 'primary', request: 'warning', approval: 'success', system: 'info' }[c] || 'info'
}
async function markRead(m) {
  try {
    await api.patch(`/messages/${m.id}/read`)
    m.read_at = new Date().toISOString()
    unreadCount.value = Math.max(0, unreadCount.value - 1)
    lastUnread = unreadCount.value
  } catch (err) { ElMessage.error(err.message || '操作失败') }
}
async function removeMessage(m) {
  try {
    await api.delete(`/messages/${m.id}`)
    await loadMessages()
  } catch (err) { ElMessage.error(err.message || '删除失败') }
}
async function clearRead() {
  try {
    await api.post('/messages/clear', { only_read: true })
    await loadMessages()
    ElMessage.success('已清空已读消息')
  } catch (err) { ElMessage.error(err.message || '清空失败') }
}
function openMessage(m) {
  msgPopoverVisible.value = false
  if (m && !m.read_at) markRead(m).catch(() => {})
  router.push({ path: '/messages', query: { msg: String(m.id) } })
}

onMounted(async () => {
  connectEvents()
  offMessageEvent = onEvent('messages', () => loadMessages())
  await loadMessages(true)
  auth.fetchMe().catch(() => {})
  try {
    const data = await api.get('/version')
    appVersion.value = data.version || 'dev'
  } catch {
    appVersion.value = 'dev'
  }
})
onBeforeUnmount(() => {
  if (offMessageEvent) offMessageEvent()
  closeEvents()
})

const titles = {
  dashboard: '工作台',
  'platform-dashboard': '平台工作台',
  environments: '科研环境',
  'my-environments': '科研环境',
  storages: '共享存储',
  'public-storages': '公共共享存储',
  users: '用户管理',
  templates: '容器模板管理',
  'personal-templates': '我的模板',
  images: '自定义镜像',
  'admin-images': '自定义镜像管理',
  settings: '平台设置',
  'audit-logs': '审计日志',
  'help-admin': '帮助文档管理',
  help: '帮助文档',
  messages: '消息中心',
  password: '修改密码'
}
const pageTitle = computed(() => {
  if (route.name === 'environments' && auth.isAdmin) return '全部科研环境'
  return titles[route.name] || '科研云平台(容器版)'
})
const initial = computed(() => (auth.user?.display_name || auth.user?.username || '?').slice(0, 1).toUpperCase())

function openHelpTab() {
  window.open('/help', '_blank', 'noopener,noreferrer')
}

function onMenuSelect(index) {
  if (index === '__help__') {
    openHelpTab()
    return
  }
  router.push(index)
}

function onCommand(cmd) {
  if (cmd === 'logout') {
    auth.logout()
    router.push('/login')
  } else if (cmd === 'password') {
    router.push('/password')
  }
}
</script>

<style scoped>
.topbar-right { display: flex; align-items: center; gap: var(--space-4); }
.msg-badge { display: inline-flex; align-items: center; }
.msg-btn {
  border: 1px solid var(--color-border); background: var(--white); color: var(--color-text-secondary); width: 44px; height: 44px;
  border-radius: var(--radius-sm); display: inline-flex; align-items: center; justify-content: center;
  cursor: pointer; font-size: 17px; transition: background var(--dur-fast) ease-out, color var(--dur-fast) ease-out;
}
.msg-btn:hover { background: var(--color-accent-soft); color: var(--color-accent); border-color: var(--color-accent-border); }
.msg-panel__head {
  display: flex; align-items: center; justify-content: space-between;
  font-weight: 600; font-size: var(--text-base); padding-bottom: var(--space-3); border-bottom: 1px solid var(--color-border-subtle);
}
.msg-panel__empty { text-align: center; color: var(--color-faint); font-size: var(--text-sm); padding: var(--space-6) 0; }
.msg-panel__list { max-height: 360px; overflow-y: auto; }
.msg-item { padding: var(--space-3) var(--space-2); margin: 0 calc(var(--space-2) * -1); border-bottom: 1px solid var(--color-border-subtle); border-radius: var(--radius-sm); cursor: pointer; transition: background var(--dur-fast) ease-out; }
.msg-item:hover { background: var(--color-accent-soft); }
.msg-item--unread .msg-item__title { font-weight: 600; color: var(--color-text); }
.msg-item__top { display: flex; align-items: center; justify-content: space-between; gap: var(--space-2); }
.msg-item__time { font-size: var(--text-xxs); color: var(--color-faint); font-variant-numeric: tabular-nums; }
.msg-item__title { font-size: var(--text-sm); color: var(--color-text-secondary); margin-top: var(--space-2); }
.msg-item__content {
  font-size: var(--text-xs); color: var(--color-muted); margin-top: var(--space-1); white-space: pre-wrap;
  word-break: break-word; line-height: var(--lh-normal);
}
.msg-item__actions { display: flex; justify-content: flex-end; gap: var(--space-3); margin-top: var(--space-1); }
.msg-panel__foot { display: flex; justify-content: flex-end; padding-top: var(--space-3); }
.menu-group {
  color: var(--color-sidebar-muted); font-size: var(--text-xxs);
  padding: var(--space-4) var(--space-5) var(--space-2);
  letter-spacing: .08em; text-transform: uppercase;
}
.user-chip {
  cursor: default;
}
.topbar :deep(.el-dropdown .el-tooltip__trigger),
.topbar :deep(.el-dropdown [tabindex]),
.topbar :deep(.el-dropdown [tabindex]:focus-visible),
.user-arrow {
  outline: none;
}
.user-arrow {
  border: none;
  background: transparent;
  color: var(--color-muted);
  padding: 4px;
  border-radius: var(--radius-sm);
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}
.user-arrow:hover {
  background: var(--color-border-subtle);
  color: var(--color-text-secondary);
}
.user-arrow:focus-visible {
  background: var(--color-border-subtle);
  box-shadow: 0 0 0 2px var(--color-border);
}
.user-meta {
  display: flex;
  flex-direction: column;
  gap: 3px;
  line-height: 1.25;
}
.user-name {
  font-size: var(--text-sm);
  font-weight: 600;
  line-height: 1.25;
}
.user-role {
  font-size: var(--text-xs);
  line-height: 1.25;
  color: var(--color-muted);
}
</style>