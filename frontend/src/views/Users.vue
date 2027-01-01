<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">用户管理</h2>
        <p class="page-sub">管理平台账号、系统管理员 / 研发人员角色与个人资源配额</p>
      </div>
      <div class="header-actions">
        <el-input v-model="keyword" placeholder="搜索用户名 / 显示名 / 邮箱 / 手机号" clearable style="width: 260px">
          <template #prefix><el-icon><Search /></el-icon></template>
        </el-input>
        <el-button type="primary" @click="userDialog.openCreate()"><el-icon><Plus /></el-icon>&nbsp;新建用户</el-button>
      </div>
    </div>

    <div class="panel">
      <el-table :data="pagedUsers" v-loading="loading">
        <el-table-column label="用户" min-width="180">
          <template #default="{ row }">
            <div style="font-weight: 600">{{ row.display_name || row.username }} <el-tag v-if="row.oauth_sub" size="small" type="success" style="margin-left: 4px">头歌</el-tag></div>
            <div class="small muted mono">{{ row.username }}</div>
          </template>
        </el-table-column>
        <el-table-column prop="email" label="邮箱" min-width="160">
          <template #default="{ row }">{{ row.email || '-' }}</template>
        </el-table-column>
        <el-table-column prop="phone" label="手机号" min-width="130">
          <template #default="{ row }">{{ row.phone || '-' }}</template>
        </el-table-column>
        <el-table-column label="角色" width="120">
          <template #default="{ row }">
            <el-tag size="small" :type="row.is_platform_admin ? 'danger' : 'info'">
              {{ row.is_platform_admin ? '系统管理员' : '研发人员' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="CPU 配额 (运行中/上限)" min-width="180">
          <template #default="{ row }">
            <div>{{ cpuCores(row.used_cpu_milli) }} / {{ cpuCores(row.cpu_milli) }} 核</div>
            <el-progress :percentage="pct(row.used_cpu_milli, row.cpu_milli)" :stroke-width="4" />
          </template>
        </el-table-column>
        <el-table-column label="内存配额 (运行中/上限)" min-width="180">
          <template #default="{ row }">
            <div>{{ memGiB(row.used_mem_mi) }} / {{ memGiB(row.mem_mi) }} GiB</div>
            <el-progress :percentage="pct(row.used_mem_mi, row.mem_mi)" :stroke-width="4" color="var(--metric-mem)" />
          </template>
        </el-table-column>
        <el-table-column label="存储配额 (已用/上限)" min-width="180">
          <template #default="{ row }">
            <div>{{ gi(row.used_storage_gi) }} / {{ gi(row.storage_gi) }} GiB</div>
            <el-progress :percentage="pct(row.used_storage_gi, row.storage_gi)" :stroke-width="4" color="var(--metric-storage)" />
          </template>
        </el-table-column>
        <el-table-column label="环境" width="80" align="center">
          <template #default="{ row }">{{ row.env_count }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag size="small" :type="row.disabled ? 'info' : 'success'">{{ row.disabled ? '已禁用' : '正常' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="140" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" @click="userDialog.openEdit(row)">编辑</el-button>
            <el-button link type="danger" :disabled="row.id === auth.user?.id"
              title="不能删除自己的账号" @click="removeUser(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <ListPager v-model:page="usersPage" v-model:size="usersPageSize" :total="usersTotal" />
    </div>

    <UserEditDialog ref="userDialog" @saved="load" />
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '@/api'
import { onEvent } from '@/ws'
import { useAuth } from '@/stores/auth'
import { cpuCores, memGiB, gi, pct } from '@/utils'
import { usePagination } from '@/pagination'
import ListPager from '@/components/ListPager.vue'
import UserEditDialog from '@/components/UserEditDialog.vue'

const auth = useAuth()
const userDialog = ref(null)
const users = ref([])
const keyword = ref('')
const filteredUsers = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  if (!q) return users.value
  return users.value.filter((u) =>
    [u.username, u.display_name, u.email, u.phone].some((v) => String(v || '').toLowerCase().includes(q))
  )
})
const { page: usersPage, pageSize: usersPageSize, total: usersTotal, paged: pagedUsers, resetPage } = usePagination(filteredUsers)
watch(keyword, () => resetPage())
const loading = ref(false)

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    users.value = await api.get('/admin/users')
  } finally {
    if (!silent) loading.value = false
  }
}

async function removeUser(row) {
  try {
    await ElMessageBox.confirm(
      `确定删除用户「${row.display_name || row.username}」吗？删除后该账号及其数据将不可恢复。`,
      '删除用户',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消', confirmButtonClass: 'el-button--danger' }
    )
  } catch {
    return
  }
  try {
    await api.delete(`/admin/users/${row.id}`)
    ElMessage.success('用户已删除')
    await load()
  } catch {}
}

onMounted(() => load())
const offEvents = onEvent(['users', 'overview'], () => load(true).catch(() => {}))
onBeforeUnmount(() => offEvents())
</script>

<style scoped>
.header-actions { display: flex; align-items: center; gap: 12px; }
</style>
