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
            <el-icon><Box /></el-icon><span>容器模板</span>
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
                <el-dropdown-item command="password">修改密码</el-dropdown-item>
                <el-dropdown-item divided command="logout">退出登录</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </header>
      <router-view />
    </div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import api from '@/api'
import { useAuth } from '@/stores/auth'
import { connectEvents, closeEvents } from '@/ws'

const auth = useAuth()
const route = useRoute()
const router = useRouter()

const appVersion = ref('')

onMounted(async () => {
  connectEvents()
  auth.fetchMe().catch(() => {})
  try {
    const data = await api.get('/version')
    appVersion.value = data.version || 'dev'
  } catch {
    appVersion.value = 'dev'
  }
})
onBeforeUnmount(() => closeEvents())

const titles = {
  dashboard: '工作台',
  'platform-dashboard': '平台工作台',
  environments: '科研环境',
  'my-environments': '科研环境',
  storages: '共享存储',
  'public-storages': '公共共享存储',
  users: '用户管理',
  templates: '容器模板',
  'personal-templates': '我的模板',
  images: '自定义镜像',
  settings: '平台设置',
  'audit-logs': '审计日志',
  'help-admin': '帮助文档管理',
  help: '帮助文档',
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