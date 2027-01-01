<template>
  <el-dialog v-model="dialog" :title="editing ? '编辑用户' : '新建用户'" width="560px" destroy-on-close>
    <el-form :model="form" label-width="100px">
      <el-form-item label="用户名" required>
        <el-input v-model="form.username" :disabled="!!editing" placeholder="3-32 位字母/数字/下划线" />
      </el-form-item>
      <el-form-item label="显示名称">
        <el-input v-model="form.display_name" maxlength="40" :disabled="isOAuthUser" />
      </el-form-item>
      <el-form-item label="邮箱">
        <el-input v-model="form.email" maxlength="120" :disabled="isOAuthUser" />
      </el-form-item>
      <el-form-item label="手机号">
        <el-input v-model="form.phone" maxlength="40" placeholder="选填" :disabled="isOAuthUser" />
      </el-form-item>
      <div v-if="isOAuthUser" class="small muted oauth-hint">
        该账号已绑定头歌平台登录：显示名称、邮箱、手机号由头歌同步，且不支持密码登录与修改密码；管理员仍可调整角色、禁用状态和资源配额。
      </div>
      <el-form-item v-if="!isOAuthUser" :label="editing ? '重置密码' : '初始密码'" :required="!editing">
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
</template>

<script setup>
import { computed, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import api from '@/api'
import { useAuth } from '@/stores/auth'
import { cpuCores, memGiB, gi } from '@/utils'

const emit = defineEmits(['saved'])
const auth = useAuth()
const dialog = ref(false)
const editing = ref(null)
const saving = ref(false)
const overview = ref({})
const form = reactive({
  username: '', display_name: '', email: '', phone: '', password: '', role: 'developer',
  cpu_cores: 0, mem_gib: 0, storage_gib: 0, disabled: false
})

const isOAuthUser = computed(() => !!editing.value?.oauth_sub)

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

async function refreshOverview() {
  try {
    overview.value = await api.get('/admin/overview', { silent: true })
  } catch { /* ignore */ }
}

function openCreate() {
  editing.value = null
  Object.assign(form, {
    username: '', display_name: '', email: '', phone: '', password: '', role: 'developer',
    cpu_cores: 0, mem_gib: 0, storage_gib: 0, disabled: false
  })
  refreshOverview()
  dialog.value = true
}

function openEdit(row) {
  editing.value = row
  Object.assign(form, {
    username: row.username,
    display_name: row.display_name,
    email: row.email,
    phone: row.phone || '',
    password: '',
    role: row.is_platform_admin ? 'admin' : 'developer',
    cpu_cores: Number(row.cpu_milli || 0) / 1000,
    mem_gib: Number(row.mem_mi || 0) / 1024,
    storage_gib: Number(row.storage_gi || 0),
    disabled: row.disabled
  })
  refreshOverview()
  dialog.value = true
}

async function openEditByID(id) {
  try {
    const list = await api.get('/admin/users')
    const row = (Array.isArray(list) ? list : (list.users || [])).find((u) => u.id === Number(id))
    if (!row) {
      ElMessage.warning('未找到对应用户')
      return
    }
    openEdit(row)
  } catch (err) {
    ElMessage.error(err.message || '加载用户信息失败')
  }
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
        phone: form.phone,
        role: form.role,
        disabled: form.disabled,
        ...quota
      }
      if (!isOAuthUser.value && form.password) payload.password = form.password
      await api.patch(`/admin/users/${editing.value.id}`, payload)
      ElMessage.success('用户已更新')
    } else {
      await api.post('/admin/users', {
        username: form.username,
        password: form.password,
        display_name: form.display_name,
        email: form.email,
        phone: form.phone,
        role: form.role,
        ...quota
      })
      ElMessage.success('用户已创建')
    }
    dialog.value = false
    if (editing.value?.id === auth.user?.id) await auth.fetchMe()
    emit('saved')
  } finally {
    saving.value = false
  }
}

defineExpose({ openCreate, openEdit, openEditByID })
</script>

<style scoped>
.unit { margin-left: 8px; color: var(--color-muted); font-size: var(--text-sm); }
.quota-max { margin-left: 12px; }
.oauth-hint { margin: -4px 0 14px 100px; line-height: 1.5; }
</style>
