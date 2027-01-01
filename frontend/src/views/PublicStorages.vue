<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">公共共享存储</h2>
        <p class="page-sub">
          创建平台级共享存储；管理员可在环境中读写挂载，研发人员只能只读挂载。容量计入平台存储上限。
        </p>
      </div>
      <el-button type="primary" @click="openCreate">
        <el-icon><Plus /></el-icon>&nbsp;新建公共共享存储
      </el-button>
    </div>

    <div class="quota-card">
      <div class="quota-main">
        <span class="quota-label">平台存储配额</span>
        <span class="quota-value">已分配 {{ gi(overview.allocated?.storage_gi) }} / {{ gi(overview.platform_limits?.storage_gi) }} GiB</span>
        <span class="quota-free">可用 {{ gi(freeStorageGi) }} GiB</span>
      </div>
      <el-progress :percentage="pct(overview.allocated?.storage_gi, overview.platform_limits?.storage_gi)" :stroke-width="6" color="var(--metric-storage)" />
      <div class="small muted" style="margin-top: 6px">
        已分配 = 全部用户存储配额 + 公共共享存储容量；可用 = 平台存储上限 - 已分配。
      </div>
    </div>

    <div class="panel">
      <el-table :data="pagedStorages" v-loading="loading">
        <el-table-column label="名称" min-width="180">
          <template #default="{ row }">
            <div style="font-weight: 600">{{ row.name }}</div>
            <div class="small muted">创建人 {{ row.display_name || row.username || '-' }} · 创建于 {{ fmtTime(row.created_at) }}</div>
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
        <el-table-column label="操作" width="150" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" @click="openEdit(row)">扩容</el-button>
            <el-button link type="danger" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <ListPager v-model:page="storagesPage" v-model:size="storagesPageSize" :total="storagesTotal" />
      <el-empty v-if="!loading && !storages.length" description="还没有公共共享存储" />
    </div>

    <el-dialog v-model="editDialog" title="扩容公共共享存储" width="480px" destroy-on-close>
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
            最多可扩容至 {{ gi(editMaxGi) }} GiB（平台可用 {{ gi(freeStorageGi) }} GiB）
            <span v-if="editMaxGi <= Number(editRow.size_gi)" class="hint-warn">（平台存储额度已用尽，无法扩容）</span>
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

    <el-dialog v-model="createDialog" title="新建公共共享存储" width="480px" destroy-on-close>
      <el-form :model="form" label-width="90px">
        <el-form-item label="名称" required>
          <el-input v-model="form.name" maxlength="32" placeholder="例如 dataset、shared-data"
            @input="form.name = form.name.toLowerCase()" />
          <div class="small muted form-hint">只能包含小写字母、数字和连字符，2-32 位。</div>
        </el-form-item>
        <el-form-item label="大小" required>
          <el-input-number v-model="form.size_gi" :min="1" :step="1" :precision="0" style="width: 100%" />
          <div class="small muted form-hint">
            当前平台可用 {{ gi(freeStorageGi) }} GiB<span v-if="Number(form.size_gi) > freeStorageGi" class="hint-warn">（已超出可用额度）</span>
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
import { pct, gi, fmtTime } from '@/utils'
import { usePagination } from '@/pagination'
import ListPager from '@/components/ListPager.vue'

const storages = ref([])
const { page: storagesPage, pageSize: storagesPageSize, total: storagesTotal, paged: pagedStorages } = usePagination(storages)
const overview = ref({})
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

const freeStorageGi = computed(() => {
  const limit = Number(overview.value?.platform_limits?.storage_gi || 0)
  const allocated = Number(overview.value?.allocated?.storage_gi || 0)
  return Math.max(0, limit - allocated)
})

const editMaxGi = computed(() => (editRow.value ? Number(editRow.value.size_gi) + freeStorageGi.value : 0))
const canExpand = computed(() => {
  if (!editRow.value) return false
  const target = Number(editForm.size_gi)
  return target > Number(editRow.value.size_gi) && target <= editMaxGi.value
})

const NAME_RE = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/
const pvcPreview = computed(() => `public-shared-${form.name || '<存储名>'}`)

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
    const [list, ov] = await Promise.all([
      api.get('/public-storages'),
      api.get('/admin/overview')
    ])
    storages.value = list
    overview.value = ov || {}
  } finally {
    if (!silent) loading.value = false
  }
}

function refresh() {
  if (document.visibilityState !== 'visible') return
  load(true).catch(() => {})
}

function hasPending() {
  return storages.value.some((s) => s.pvc_status === 'pending' || s.pvc_status === 'unknown')
}

async function openCreate() {
  await load(true).catch(() => {})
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
    ElMessage.warning('容量超出平台可用存储额度，请调小容量或调整平台存储上限')
    return
  }
  creating.value = true
  try {
    await api.post('/public-storages', { name, size_gi: size })
    createDialog.value = false
    ElMessage.success('公共共享存储已创建')
    await load()
  } finally {
    creating.value = false
  }
}

async function openEdit(row) {
  await load(true).catch(() => {})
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
    ElMessage.warning('扩容后超出平台可用存储额度，请调小容量或调整平台存储上限')
    return
  }
  saving.value = true
  try {
    await api.patch(`/public-storages/${row.id}`, { size_gi: size })
    editDialog.value = false
    ElMessage.success('公共共享存储已扩容')
    await load()
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(
      `确定删除公共共享存储「${row.name}」吗？其中的数据将不可恢复。若仍被环境挂载，需先解除挂载。`,
      '删除公共共享存储', { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' }
    )
    await api.delete(`/public-storages/${row.id}`)
    ElMessage.success('公共共享存储已删除')
    await load()
  } catch {}
}

onMounted(async () => {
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
