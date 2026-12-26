<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">用户管理</h2>
        <p class="page-sub">管理平台账号、系统管理员 / 研发人员角色与个人资源配额</p>
      </div>
      <el-button type="primary" @click="openCreate"><el-icon><Plus /></el-icon>&nbsp;新建用户</el-button>
    </div>

    <div class="panel">
      <el-table :data="pagedUsers" v-loading="loading">
        <el-table-column label="用户" min-width="180">
          <template #default="{ row }">
            <div style="font-weight: 600">{{ row.display_name || row.username }}</div>
            <div class="small muted mono">{{ row.username }}</div>
          </template>
        </el-table-column>
        <el-table-column prop="email" label="邮箱" min-width="160">
          <template #default="{ row }">{{ row.email || '-' }}</template>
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
            <el-progress :percentage="pct(row.used_mem_mi, row.mem_mi)" :stroke-width="4" color="#7c3aed" />
          </template>
        </el-table-column>
        <el-table-column label="存储配额 (已用/上限)" min-width="180">
          <template #default="{ row }">
            <div>{{ gi(row.used_storage_gi) }} / {{ gi(row.storage_gi) }} GiB</div>
            <el-progress :percentage="pct(row.used_storage_gi, row.storage_gi)" :stroke-width="4" color="#059669" />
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
            <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
            <el-button link type="danger" :disabled="row.id === auth.user?.id"
              title="不能删除自己的账号" @click="removeUser(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <ListPager v-model:page="usersPage" v-model:size="usersPageSize" :total="usersTotal" />
    </div>

    <el-dialog v-model="dialog" :title="editing ? '编辑用户' : '新建用户'" width="560px" destroy-on-close>
      <el-form :model="form" label-width="100px">
        <el-form-item label="用户名" required>
          <el-input v-model="form.username" :disabled="!!editing" placeholder="3-32 位字母/数字/下划线" />
        </el-form-item>
        <el-form-item label="显示名称">
          <el-input v-model="form.display_name" maxlength="40" />
        </el-form-item>
        <el-form-item label="邮箱">
          <el-input v-model="form.email" maxlength="120" />
        </el-form-item>
        <el-form-item :label="editing ? '重置密码' : '初始密码'" :required="!editing">
          <el-input v-model="form.password" type="password" show-password :placeholder="editing ? '留空则不修改' : '至少 8 位'" />
        </el-form-item>
        <el-form-item label="角色" required>
          <el-select v-model="form.role" style="width: 100%">
            <el-option label="系统管理员" value="admin" />
            <el-option label="研发人员" value="developer" />
          </el-select>
          <div class="small muted" style="width: 100%; margin-top: 4px">
            {{ form.role === 'admin'
              ? '拥有平台配置、用户、模板、镜像、共享存储与全部环境的完整管理权限'
              : '可创建和管理自己的环境、共享存储、个人模板与自定义镜像' }}
          </div>
        </el-form-item>
        <el-form-item label="CPU 配额" required>
          <el-input-number v-model="form.cpu_cores" :min="0" :step="0.5" :precision="2" />
          <span class="unit">核</span>
          <span v-if="maxQuota" class="small muted quota-max">最大可分配 {{ cpuCores(maxQuota.cpu_milli) }} 核</span>
        </el-form-item>
        <el-form-item label="内存配额" required>
          <el-input-number v-model="form.mem_gib" :min="0" :step="1" :precision="1" />
          <span class="unit">GiB</span>
          <span v-if="maxQuota" class="small muted quota-max">最大可分配 {{ memGiB(maxQuota.mem_mi) }} GiB</span>
        </el-form-item>
        <el-form-item label="存储配额" required>
          <el-input-number v-model="form.storage_gib" :min="0" :step="1" :precision="0" />
          <span class="unit">GiB</span>
          <span v-if="maxQuota" class="small muted quota-max">最大可分配 {{ gi(maxQuota.storage_gi) }} GiB</span>
        </el-form-item>
        <el-form-item v-if="editing" label="禁用账号">
          <el-switch v-model="form.disabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '@/api'
import { onEvent } from '@/ws'
import { useAuth } from '@/stores/auth'
import { cpuCores, memGiB, gi, pct, fmtTime } from '@/utils'
import { usePagination } from '@/pagination'
import ListPager from '@/components/ListPager.vue'

const auth = useAuth()
const users = ref([])
const { page: usersPage, pageSize: usersPageSize, total: usersTotal, paged: pagedUsers } = usePagination(users)
const overview = ref({})
const loading = ref(false)
const dialog = ref(false)
const editing = ref(null)
const saving = ref(false)
const form = reactive({
  username: '', display_name: '', email: '', password: '', role: 'developer',
  cpu_cores: 2, mem_gib: 4, storage_gib: 10, disabled: false
})

const maxQuota = computed(() => {
  const limits = overview.value.platform_limits
  const allocated = overview.value.allocated
  if (!limits || !allocated) return null
  const own = editing.value || {}
  return {
    cpu_milli: Math.max(0, Number(limits.cpu_milli || 0) - (Number(allocated.cpu_milli || 0) - Number(own.cpu_milli || 0))),
    mem_mi: Math.max(0, Number(limits.mem_mi || 0) - (Number(allocated.mem_mi || 0) - Number(own.mem_mi || 0))),
    storage_gi: Math.max(0, Number(limits.storage_gi || 0) - (Number(allocated.storage_gi || 0) - Number(own.storage_gi || 0)))
  }
})

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    const [userList, ov] = await Promise.all([
      api.get('/admin/users'),
      api.get('/admin/overview').catch(() => null)
    ])
    users.value = userList
    if (ov) overview.value = ov
  } finally {
    if (!silent) loading.value = false
  }
}

function openCreate() {
  editing.value = null
  Object.assign(form, {
    username: '', display_name: '', email: '', password: '', role: 'developer',
    cpu_cores: 2, mem_gib: 4, storage_gib: 10, disabled: false
  })
  dialog.value = true
}

function openEdit(row) {
  editing.value = row
  Object.assign(form, {
    username: row.username,
    display_name: row.display_name,
    email: row.email,
    password: '',
    role: row.is_platform_admin ? 'admin' : 'developer',
    cpu_cores: Number(row.cpu_milli || 0) / 1000,
    mem_gib: Number(row.mem_mi || 0) / 1024,
    storage_gib: Number(row.storage_gi || 0),
    disabled: row.disabled
  })
  dialog.value = true
}

async function save() {
  if (!form.username) {
    ElMessage.warning('请输入用户名')
    return
  }
  if (!editing.value && (!form.password || form.password.length < 8)) {
    ElMessage.warning('初始密码至少 8 位')
    return
  }
  const quota = {
    cpu_milli: Math.round(Number(form.cpu_cores) * 1000),
    mem_mi: Math.round(Number(form.mem_gib) * 1024),
    storage_gi: Math.round(Number(form.storage_gib))
  }
  if (quota.cpu_milli < 0 || quota.mem_mi < 0 || quota.storage_gi < 0) {
    ElMessage.warning('资源配额不能为负数')
    return
  }
  saving.value = true
  try {
    if (editing.value) {
      const payload = {
        display_name: form.display_name,
        email: form.email,
        role: form.role,
        disabled: form.disabled,
        ...quota
      }
      if (form.password) payload.password = form.password
      await api.patch(`/admin/users/${editing.value.id}`, payload)
      ElMessage.success('用户已更新')
    } else {
      await api.post('/admin/users', {
        username: form.username,
        password: form.password,
        display_name: form.display_name,
        email: form.email,
        role: form.role,
        ...quota
      })
      ElMessage.success('用户已创建')
    }
    dialog.value = false
    await load()
    if (editing.value?.id === auth.user?.id) await auth.fetchMe()
  } finally {
    saving.value = false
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
.unit { margin-left: 8px; color: #6b7280; font-size: 13px; }
.quota-max { margin-left: 12px; }
</style>
