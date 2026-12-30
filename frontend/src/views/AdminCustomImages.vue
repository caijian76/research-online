<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">自定义镜像管理</h2>
        <p class="page-sub">管理全平台用户制作的自定义镜像，可进行查看、下架、上架与删除</p>
      </div>
    </div>

    <div class="panel">
      <div class="toolbar">
        <el-input v-model="keyword" placeholder="搜索镜像名称 / tag / 创建人 / 描述" clearable style="width: 280px">
          <template #prefix><el-icon><Search /></el-icon></template>
        </el-input>
        <el-select v-model="statusFilter" style="width: 150px">
          <el-option v-for="opt in statusOptions" :key="opt.value" :value="opt.value" :label="opt.label" />
        </el-select>
      </div>

      <el-table :data="pagedImages" v-loading="loading">
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="statusInfo(row.status).type">{{ statusInfo(row.status).label }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="镜像" width="180">
          <template #default="{ row }">
            <div style="font-weight: 600">{{ row.name }}</div>
            <div class="mono small muted">{{ row.tag }}</div>
            <div v-if="row.description" class="small muted desc-cell">{{ row.description }}</div>
          </template>
        </el-table-column>
        <el-table-column label="创建人" width="130">
          <template #default="{ row }">{{ row.created_by_name || '-' }}</template>
        </el-table-column>
        <el-table-column label="来源" min-width="220">
          <template #default="{ row }">
            <div class="small muted">模板：{{ row.source_template_name || '-' }}</div>
            <div class="small muted">环境：{{ row.source_env_name || '-' }}</div>
            <div class="small muted">快照：{{ row.source_snapshot_name || '-' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="基础镜像 / 产物" min-width="380">
          <template #default="{ row }">
            <div class="mono small muted break" :title="row.base_image_ref">基础：{{ shortRef(row.base_image_ref) }}</div>
            <div v-if="row.manifest_digest" class="mono small break" :title="row.image_ref">产物：{{ shortRef(row.repository + ':' + row.tag) }}</div>
            <div v-if="row.manifest_digest" class="mono small muted break" :title="row.manifest_digest">digest：{{ row.manifest_digest.slice(0, 19) }}...</div>
            <div v-if="row.manifest_digest" class="small muted">引用：模板 {{ row.template_refs }} · 环境 {{ row.env_refs }}</div>
          </template>
        </el-table-column>
        <el-table-column label="大小" width="110">
          <template #default="{ row }">
            <span v-if="row.compressed_size">{{ sizeGiB(row.compressed_size) }} GiB</span>
            <span v-else>-</span>
          </template>
        </el-table-column>
        <el-table-column label="创建信息" width="170">
          <template #default="{ row }">
            <div>{{ fmtTime(row.created_at) }}</div>
            <div class="small muted">{{ row.created_by_name || '-' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="150" fixed="right">
          <template #default="{ row }">
            <el-button v-if="row.status === 'ready'" link type="warning" @click="retire(row)">下架</el-button>
            <el-button v-if="row.status === 'retired'" link type="primary" @click="republish(row)">上架</el-button>
            <el-button v-if="['ready','retired','failed'].includes(row.status)" link type="danger" @click="remove(row)">删除</el-button>
            <el-tooltip v-if="row.error" placement="top" effect="light">
              <template #content><div style="max-width:420px;white-space:pre-wrap">{{ row.error }}</div></template>
              <el-button link type="danger">失败原因</el-button>
            </el-tooltip>
          </template>
        </el-table-column>
      </el-table>
      <ListPager v-model:page="imagesPage" v-model:size="imagesPageSize" :total="imagesTotal" />
      <el-empty v-if="!loading && !filteredImages.length" description="暂无自定义镜像" />
    </div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '@/api'
import { onEvent } from '@/ws'
import { fmtTime } from '@/utils'
import { usePagination } from '@/pagination'
import ListPager from '@/components/ListPager.vue'

const images = ref([])
const keyword = ref('')
const statusFilter = ref('')
const loading = ref(false)
const statusOptions = [
  { value: '', label: '全部状态' },
  { value: 'ready', label: '已发布' },
  { value: 'retired', label: '已下架' },
  { value: 'failed', label: '制作失败' },
  { value: 'queued', label: '排队中' },
  { value: 'preparing', label: '准备中' },
  { value: 'building', label: '制作中' },
  { value: 'verifying', label: '校验中' }
]
const filteredImages = computed(() => {
  let list = images.value
  if (statusFilter.value) list = list.filter((img) => img.status === statusFilter.value)
  const q = keyword.value.trim().toLowerCase()
  if (q) {
    list = list.filter((img) =>
      [img.name, img.tag, img.created_by_name, img.description].some((v) => String(v || '').toLowerCase().includes(q))
    )
  }
  return list
})
const { page: imagesPage, pageSize: imagesPageSize, total: imagesTotal, paged: pagedImages, resetPage } = usePagination(filteredImages)
watch([keyword, statusFilter], () => resetPage())

const statusMap = {
  queued: { type: 'info', label: '排队中' },
  preparing: { type: 'warning', label: '准备中' },
  building: { type: 'warning', label: '制作中' },
  verifying: { type: 'warning', label: '校验中' },
  ready: { type: 'success', label: '已发布' },
  failed: { type: 'danger', label: '制作失败' },
  retired: { type: 'info', label: '已下架' },
  purged: { type: 'info', label: '已删除' }
}
const statusInfo = (s) => statusMap[s] || { type: 'info', label: s || '未知' }
const shortRef = (v) => {
  if (!v) return '-'
  return v.length > 72 ? `${v.slice(0, 42)}...${v.slice(-16)}` : v
}
const sizeGiB = (bytes) => (Number(bytes || 0) / 1024 / 1024 / 1024).toFixed(2)

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    const list = await api.get('/admin/custom-images')
    images.value = list.filter((img) => img.status !== 'purged')
  } finally {
    if (!silent) loading.value = false
  }
}

async function retire(row) {
  try {
    await ElMessageBox.confirm(`确定下架镜像「${row.name}」吗？下架后不能再被新模板选择，已使用该镜像的环境不受影响；tag 仍不可复用。`, '下架镜像', { type: 'warning' })
    await api.post(`/custom-images/${row.id}/retire`)
    ElMessage.success('镜像已下架')
    await load()
  } catch {}
}

async function republish(row) {
  try {
    await ElMessageBox.confirm(`确定重新上架镜像「${row.name}」吗？上架后模板可重新选择该镜像；tag 仍不可复用。`, '上架镜像', { type: 'warning' })
    await api.post(`/custom-images/${row.id}/republish`)
    ElMessage.success('镜像已上架')
    await load()
  } catch {}
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(`确定物理删除镜像「${row.name}」吗？只有未被模板或环境引用时才允许删除，删除后 tag 仍永久不可复用。`, '物理删除镜像', { type: 'warning' })
    await api.delete(`/custom-images/${row.id}`)
    ElMessage.success('镜像已删除')
    await load()
  } catch {}
}

onMounted(() => load())
const off = onEvent('images', () => load(true).catch(() => {}))
onBeforeUnmount(() => off())
</script>

<style scoped>
.toolbar { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; flex-wrap: wrap; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.break { word-break: break-all; }
.desc-cell { white-space: pre-line; line-height: 1.5; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; }
</style>
