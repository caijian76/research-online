<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">共享存储</h2>
        <p class="page-sub">
          创建个人共享存储，可在您的多个科研环境中同时挂载同一份数据。
        </p>
      </div>
      <div>
        <el-button type="primary" @click="openCreate">
          <el-icon><Plus /></el-icon>&nbsp;新建共享存储
        </el-button>
      </div>
    </div>

      <div class="quota-card">
        <div class="quota-main">
          <span class="quota-label">个人存储配额</span>
          <span class="quota-value">已用 {{ gi(auth.user?.used_storage_gi) }} / {{ gi(auth.user?.storage_gi) }} GiB</span>
          <span class="quota-free">可用 {{ gi(freeStorageGi) }} GiB</span>
        </div>
        <el-progress :percentage="pct(auth.user?.used_storage_gi, auth.user?.storage_gi)" :stroke-width="6" color="var(--metric-storage)" />
        <div class="small muted" style="margin-top: 6px">统计包含全部环境配置存储与个人共享存储容量。</div>
      </div>

      <div class="panel">
        <el-table :data="pagedStorages" v-loading="loading">
          <el-table-column label="名称" min-width="160">
            <template #default="{ row }">
              <div style="font-weight: 600">{{ row.name }}</div>
              <div class="small muted">创建于 {{ fmtTime(row.created_at) }}</div>
            </template>
          </el-table-column>
          <el-table-column label="大小" width="110">
            <template #default="{ row }">{{ gi(row.size_gi) }} GiB</template>
          </el-table-column>
          <el-table-column label="PVC 名称" min-width="220">
            <template #default="{ row }">
              <span class="mono">{{ row.pvc_name }}</span>
              <div class="small muted">命名空间 {{ row.namespace }}</div>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <el-tag size="small" :type="statusOf(row.pvc_status).type">{{ statusOf(row.pvc_status).label }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="130" fixed="right">
            <template #default="{ row }">
              <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
              <el-button link type="danger" @click="remove(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
        <ListPager v-model:page="storagesPage" v-model:size="storagesPageSize" :total="storagesTotal" />
        <el-empty v-if="!loading && !storages.length" description="还没有共享存储" />
      </div>

      <div v-if="!auth.isAdmin" class="panel" style="margin-top: 16px">
        <h3 class="panel-title">公共共享存储 <span class="panel-sub">由系统管理员维护，可只读挂载</span></h3>
        <el-table :data="pagedPublicStorages" v-loading="loading">
          <el-table-column label="名称" min-width="160">
            <template #default="{ row }">
              <div style="font-weight: 600">{{ row.name }}</div>
              <div class="small muted">创建人 {{ row.display_name || row.username || '-' }}</div>
            </template>
          </el-table-column>
          <el-table-column label="大小" width="110">
            <template #default="{ row }">{{ gi(row.size_gi) }} GiB</template>
          </el-table-column>
          <el-table-column label="PVC 名称" min-width="220">
            <template #default="{ row }">
              <span class="mono">{{ row.pvc_name }}</span>
              <div class="small muted">命名空间 {{ row.namespace }}</div>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <el-tag size="small" :type="statusOf(row.pvc_status).type">{{ statusOf(row.pvc_status).label }}</el-tag>
            </template>
          </el-table-column>
        </el-table>
        <ListPager v-model:page="publicStoragesPage" v-model:size="publicStoragesPageSize" :total="publicStoragesTotal" />
        <el-empty v-if="!loading && !publicStorages.length" description="暂无公共共享存储" />
      </div>

    <el-dialog v-model="editDialog" title="编辑共享存储" width="480px" destroy-on-close>
      <el-form v-if="editRow" :model="editForm" label-width="100px">
        <el-form-item label="名称">
          <div class="pvc-preview mono">{{ editRow.name }}</div>
        </el-form-item>
        <el-form-item label="当前容量">
          <div>{{ gi(editRow.size_gi) }} GiB</div>
        </el-form-item>
        <el-form-item label="扩容至" required>
          <el-input-number v-model="editForm.size_gi" :min="Number(editRow.size_gi) + 1" :step="1" :precision="0" style="width: 100%" />
          <div class="small muted form-hint">
            最大可扩容至 {{ gi(editMaxGi) }} GiB（个人可用 {{ gi(freeStorageGi) }} GiB）
            <span v-if="editMaxGi <= Number(editRow.size_gi)" class="hint-warn">（存储额度已用尽，无法扩容）</span>
          </div>
        </el-form-item>
        <el-alert type="info" :closable="false" show-icon
          title="在线扩容：直接扩大 PVC，已挂载环境无需重启。容量只能增加，不能缩小。" />
      </el-form>
      <template #footer>
        <el-button @click="editDialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" :disabled="!canExpand" @click="saveEdit">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="createDialog" title="新建共享存储" width="480px" destroy-on-close>
      <el-form :model="form" label-width="90px">
        <el-form-item label="名称" required>
          <el-input v-model="form.name" maxlength="32" placeholder="例如 dataset、shared-data"
            @input="form.name = form.name.toLowerCase()" />
          <div class="small muted form-hint">只能包含小写字母、数字和连字符，2-32 位。</div>
        </el-form-item>
        <el-form-item label="大小" required>
          <el-input-number v-model="form.size_gi" :min="1" :step="1" :precision="0" style="width: 100%" />
          <div class="small muted form-hint" v-if="auth.user?.storage_gi">
            当前可用 {{ gi(freeStorageGi) }} GiB<span v-if="Number(form.size_gi) > freeStorageGi" class="hint-warn">（已超出可用额度）</span>
          </div>
        </el-form-item>
        <el-form-item label="PVC 名称">
          <div class="pvc-preview mono">{{ pvcPreview }}</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createDialog = false">取消</el-button>
        <el-button type="primary" :loading="creating" @click="create">创建</el-button>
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
import { pct, gi, fmtTime } from '@/utils'
import { usePagination } from '@/pagination'
import ListPager from '@/components/ListPager.vue'

const auth = useAuth()
const storages = ref([])
const publicStorages = ref([])
const { page: storagesPage, pageSize: storagesPageSize, total: storagesTotal, paged: pagedStorages } = usePagination(storages)
const { page: publicStoragesPage, pageSize: publicStoragesPageSize, total: publicStoragesTotal, paged: pagedPublicStorages } = usePagination(publicStorages)
const loading = ref(false)
const createDialog = ref(false)
const creating = ref(false)
const editDialog = ref(false)
const editRow = ref(null)
const saving = ref(false)
const editForm = reactive({ size_gi: 1 })
let offEvents = null
let pollTimer = null

const form = reactive({ name: '', size_gi: 1 })

const freeStorageGi = computed(() => Math.max(0, Number(auth.user?.storage_gi || 0) - Number(auth.user?.used_storage_gi || 0)))

const editMaxGi = computed(() => (editRow.value ? Number(editRow.value.size_gi) + freeStorageGi.value : 0))
const canExpand = computed(() => {
  if (!editRow.value) return false
  const target = Number(editForm.size_gi)
  return target > Number(editRow.value.size_gi) && target <= editMaxGi.value
})

const NAME_RE = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/
function sanitizeOwner(v) {
  return (v || '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').replace(/-+/g, '-') || 'user'
}
const pvcPreview = computed(() => `${sanitizeOwner(auth.user?.username)}-${form.name || '<存储名>'}`)

function statusOf(status) {
  if (status === 'bound') return { type: 'success', label: '可用' }
  if (status === 'pending') return { type: 'warning', label: '创建中' }
  if (status === 'missing') return { type: 'danger', label: '缺失' }
  if (status === 'lost') return { type: 'danger', label: '异常' }
  return { type: 'info', label: status || '未知' }
}

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    storages.value = await api.get('/shared-storages')
    if (!auth.isAdmin) {
      publicStorages.value = await api.get('/public-storages')
    }
  } finally {
    if (!silent) loading.value = false
  }
}

function refresh() {
  if (document.visibilityState !== 'visible') return
  load(true).catch(() => {})
  auth.fetchMe().catch(() => {})
}

function hasPending() {
  return storages.value.some((s) => s.pvc_status === 'pending' || s.pvc_status === 'unknown')
}

async function openCreate() {
  await auth.fetchMe().catch(() => {})
  form.name = ''
  form.size_gi = Math.min(10, Math.max(1, freeStorageGi.value || 1))
  createDialog.value = true
}

async function create() {
  const name = form.name.trim().toLowerCase()
  if (name.length < 2 || name.length > 32 || !NAME_RE.test(name)) {
    ElMessage.warning('存储名称只能包含小写字母、数字和连字符，长度 2-32，且以字母或数字开头结尾')
    return
  }
  const size = Math.round(Number(form.size_gi))
  if (!size || size <= 0) {
    ElMessage.warning('共享存储大小必须大于 0 GiB')
    return
  }
  if (size > freeStorageGi.value) {
    ElMessage.warning('容量超出个人可用存储额度，请调小容量或清理其他存储')
    return
  }
  creating.value = true
  try {
    await api.post('/shared-storages', { name, size_gi: size })
    createDialog.value = false
    ElMessage.success('共享存储已创建')
    await Promise.all([load(), auth.fetchMe().catch(() => {})])
  } finally {
    creating.value = false
  }
}

async function openEdit(row) {
  await auth.fetchMe().catch(() => {})
  editRow.value = row
  editForm.size_gi = Math.min(editMaxGi.value, Number(row.size_gi) + 1)
  editDialog.value = true
}

async function saveEdit() {
  const row = editRow.value
  if (!row) return
  const size = Math.round(Number(editForm.size_gi))
  if (!size || size <= Number(row.size_gi)) {
    ElMessage.warning('共享存储只能扩容，不能缩小或保持不变')
    return
  }
  if (size > editMaxGi.value) {
    ElMessage.warning('扩容后超出个人可用存储额度，请调小容量或清理其他存储')
    return
  }
  saving.value = true
  try {
    await api.patch(`/shared-storages/${row.id}`, { size_gi: size })
    editDialog.value = false
    ElMessage.success('共享存储已扩容')
    await Promise.all([load(), auth.fetchMe().catch(() => {})])
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(
      `确定删除共享存储「${row.name}」吗？其中的数据将不可恢复。若仍被环境挂载，需先解除挂载。`,
      '删除共享存储', { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' }
    )
    await api.delete(`/shared-storages/${row.id}`)
    ElMessage.success('共享存储已删除')
    await Promise.all([load(), auth.fetchMe().catch(() => {})])
  } catch {}
}

onMounted(async () => {
  await auth.fetchMe().catch(() => {})
  await load()
  offEvents = onEvent(['storages', 'overview'], refresh)
  pollTimer = setInterval(() => {
    if (document.visibilityState === 'visible' && hasPending()) load(true).catch(() => {})
  }, 8000)
})
onBeforeUnmount(() => {
  if (offEvents) offEvents()
  if (pollTimer) clearInterval(pollTimer)
})
</script>

<style scoped>
.quota-card {
  background: var(--color-surface-subtle); border: 1px dashed var(--color-border); border-radius: var(--radius-md);
  padding: 14px 16px; margin-bottom: 16px;
}
.quota-main { display: flex; align-items: baseline; gap: 12px; flex-wrap: wrap; margin-bottom: 8px; }
.quota-label { font-size: var(--text-sm); color: var(--color-muted); }
.quota-value { font-size: var(--text-base); font-weight: 600; }
.quota-free { font-size: var(--text-xs); color: var(--metric-storage); }
.form-hint { margin-top: 4px; line-height: 1.5; }
.hint-warn { color: var(--color-warning); }
.pvc-preview {
  width: 100%; background: var(--el-fill-color-light); border: 1px solid var(--el-border-color-lighter);
  border-radius: var(--radius-sm); padding: 6px 10px; font-size: var(--text-xs); word-break: break-all;
}
</style>
