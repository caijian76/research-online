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
      <el-menu :default-active="route.path" router background-color="transparent" text-color="#cbd5e1">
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
        <div class="menu-external" role="button" tabindex="0" @click="openHelpTab" @keydown.enter="openHelpTab">
          <el-icon><QuestionFilled /></el-icon><span>帮助文档</span>
        </div>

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
.topbar-right { display: flex; align-items: center; gap: 18px; }
.msg-badge { display: inline-flex; align-items: center; }
.msg-btn {
  border: 1px solid #e5e7eb; background: #fff; color: #374151; width: 34px; height: 34px;
  border-radius: 8px; display: inline-flex; align-items: center; justify-content: center;
  cursor: pointer; font-size: 17px; transition: background .15s, color .15s;
}
.msg-btn:hover { background: #eff6ff; color: #2563eb; border-color: #bfdbfe; }
.msg-panel__head {
  display: flex; align-items: center; justify-content: space-between;
  font-weight: 600; font-size: 14px; padding-bottom: 10px; border-bottom: 1px solid #eef2f7;
}
.msg-panel__empty { text-align: center; color: #9ca3af; font-size: 13px; padding: 28px 0; }
.msg-panel__list { max-height: 360px; overflow-y: auto; }
.msg-item { padding: 10px 8px; margin: 0 -8px; border-bottom: 1px solid #f3f4f6; border-radius: 6px; cursor: pointer; transition: background .15s; }
.msg-item:hover { background: #f3f6ff; }
.msg-item--unread .msg-item__title { font-weight: 600; color: #111827; }
.msg-item__top { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.msg-item__time { font-size: 11px; color: #9ca3af; }
.msg-item__title { font-size: 13px; color: #374151; margin-top: 6px; }
.msg-item__content {
  font-size: 12px; color: #6b7280; margin-top: 4px; white-space: pre-wrap;
  word-break: break-word; line-height: 1.5;
}
.msg-item__actions { display: flex; justify-content: flex-end; gap: 10px; margin-top: 4px; }
.msg-panel__foot { display: flex; justify-content: flex-end; padding-top: 10px; }
.menu-external {
  display: flex; align-items: center; height: 44px; border-radius: 8px;
  padding: 0 20px; margin: 0 8px; color: #cbd5e1; cursor: pointer;
  font-size: 14px; user-select: none;
}
.menu-external:hover { background: #172033; color: #fff; }
@media (max-width: 900px) {
  .menu-external { padding: 0; justify-content: center; }
  .menu-external span { display: none; }
}
.menu-group {
  color: #475569; font-size: 11px; padding: 16px 20px 6px; letter-spacing: 1px; text-transform: uppercase;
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
  color: #6b7280;
  padding: 4px;
  border-radius: 6px;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}
.user-arrow:hover {
  background: #f3f4f6;
  color: #374151;
}
.user-arrow:focus-visible {
  background: #f3f4f6;
  box-shadow: 0 0 0 2px #e5e7eb;
}
.user-meta {
  display: flex;
  flex-direction: column;
  gap: 3px;
  line-height: 1.25;
}
.user-name {
  font-size: 13px;
  font-weight: 600;
  line-height: 1.25;
}
.user-role {
  font-size: 12px;
  line-height: 1.25;
  color: #6b7280;
}
</style>