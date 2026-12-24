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
        <el-menu-item v-if="!auth.isAdmin" index="/environments">
          <el-icon><Monitor /></el-icon><span>科研环境</span>
        </el-menu-item>
        <el-menu-item v-if="!auth.isAdmin" index="/storages">
          <el-icon><FolderOpened /></el-icon><span>共享存储</span>
        </el-menu-item>

        <template v-if="auth.unitAdminUnits.length">
          <div class="menu-group">团队管理</div>
          <el-menu-item v-for="m in auth.unitAdminUnits" :key="m.unit_id" :index="`/unit/${m.unit_id}`">
            <el-icon><OfficeBuilding /></el-icon><span>{{ m.unit_name }}</span>
          </el-menu-item>
          <el-menu-item v-if="!auth.isAdmin" index="/unit-storages">
            <el-icon><FolderOpened /></el-icon><span>共享存储(团队)</span>
          </el-menu-item>
          <el-menu-item v-if="!auth.isAdmin" index="/unit-templates">
            <el-icon><Collection /></el-icon><span>本团队模板</span>
          </el-menu-item>
          <el-menu-item v-if="!auth.isAdmin" index="/images">
            <el-icon><Box /></el-icon><span>自定义镜像</span>
          </el-menu-item>
        </template>

        <template v-if="auth.isAdmin">
          <div class="menu-group">平台管理</div>
          <el-menu-item index="/environments">
            <el-icon><Monitor /></el-icon><span>科研环境</span>
          </el-menu-item>
          <el-menu-item index="/units">
            <el-icon><OfficeBuilding /></el-icon><span>研发团队</span>
          </el-menu-item>
          <el-menu-item index="/users">
            <el-icon><User /></el-icon><span>用户管理</span>
          </el-menu-item>
          <el-menu-item index="/templates">
            <el-icon><Box /></el-icon><span>容器模板</span>
          </el-menu-item>
          <el-menu-item index="/images">
            <el-icon><Collection /></el-icon><span>自定义镜像</span>
          </el-menu-item>
          <el-menu-item index="/settings">
            <el-icon><Setting /></el-icon><span>平台设置</span>
          </el-menu-item>
          <el-menu-item index="/audit-logs">
            <el-icon><Document /></el-icon><span>审计日志</span>
          </el-menu-item>
        </template>
      </el-menu>
      <div class="sidebar-footer">{{ appVersion || 'dev' }} · K8s</div>
    </aside>

    <div class="main">
      <header class="topbar">
        <div class="crumb">{{ pageTitle }}</div>
        <el-dropdown @command="onCommand">
          <div class="user-chip">
            <div class="avatar">{{ initial }}</div>
            <div>
              <div style="font-size: 13px; font-weight: 600">{{ auth.user?.display_name || auth.user?.username }}</div>
              <div class="small muted">
                {{ auth.isAdmin ? '平台管理员' : (auth.unitAdminUnits.length ? '团队管理员' : '科研人员') }}
              </div>
            </div>
            <el-icon><ArrowDown /></el-icon>
          </div>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="password">修改密码</el-dropdown-item>
              <el-dropdown-item divided command="logout">退出登录</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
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
  environments: '科研环境',
  storages: '共享存储',
  unit: '团队管理',
  units: '研发团队管理',
  users: '用户管理',
  templates: '容器模板',
  'unit-templates': '本团队模板',
  'unit-storages': '共享存储(团队)',
  images: '自定义镜像',
  settings: '平台设置',
  'audit-logs': '审计日志',
  password: '修改密码'
}
const pageTitle = computed(() => titles[route.name] || '科研云平台(容器版)')
const initial = computed(() => (auth.user?.display_name || auth.user?.username || '?').slice(0, 1).toUpperCase())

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
.menu-group {
  color: #475569; font-size: 11px; padding: 16px 20px 6px; letter-spacing: 1px; text-transform: uppercase;
}
</style>