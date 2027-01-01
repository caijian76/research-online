<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">自定义镜像</h2>
        <p class="page-sub">
          从自己的环境已就绪快照制作自定义镜像；制作后可绑定到自己的模板
          <span v-if="!auth.isAdmin">（个人镜像 {{ images.length }}/2）</span>
        </p>
      </div>
      <el-tooltip :disabled="canCreate" content="每个用户最多创建 2 个自定义镜像，请先删除旧镜像" placement="bottom">
        <span>
          <el-button type="primary" :disabled="!canCreate" @click="openCreate">
            <el-icon><Plus /></el-icon>&nbsp;从快照制作镜像
          </el-button>
        </span>
      </el-tooltip>
    </div>

    <div class="panel">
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
      <el-empty v-if="!loading && !images.length" description="暂无自定义镜像" />
    </div>

    <el-dialog v-model="dialog" title="从环境快照制作镜像" width="680px" destroy-on-close>
      <div class="tpl-form">
        <el-alert type="info" :closable="false" show-icon style="margin-bottom: 14px"
          title="制作使用快照克隆出的临时 PVC，不会影响运行中的环境；快照创建时环境需处于停止状态。" />
        <div class="tpl-field tpl-single">
          <div class="tpl-label">容器模板（可选筛选）</div>
          <el-select v-model="form.template_id" placeholder="全部模板" clearable style="width: 100%" @change="onTemplateChange">
            <el-option v-for="t in templateOptions" :key="t.id" :value="t.id"
              :label="t.available ? t.name : `${t.name}（模板已停用或已删除）`">
              <div class="tpl-option-row">
                <span>{{ t.name }}（{{ t.count }}）</span>
                <span v-if="!t.available" class="hint-warn small">模板已停用或已删除</span>
              </div>
            </el-option>
          </el-select>
          <div class="tpl-hint" style="margin-top: 6px">仅用于筛选快照；镜像归属的模板由所选快照自动确定。</div>
        </div>
        <div class="tpl-field tpl-single">
          <div class="tpl-label">环境快照</div>
          <el-select v-model="form.snapshot_id" placeholder="选择已就绪的 RootPV 环境快照" style="width: 100%" filterable :loading="loadingSources">
            <el-option v-for="s in filteredSources" :key="s.snapshot_id" :value="s.snapshot_id"
              :disabled="!s.buildable" :label="`${s.snapshot_name} · ${s.env_name} · ${s.template_name || '模板已删除'}${s.buildable ? '' : '（不可用）'}`">
              <div class="tpl-option-row">
                <span>{{ s.snapshot_name }} · {{ s.env_name }}</span>
                <span class="muted small">{{ s.template_name || '模板已删除' }}</span>
              </div>
            </el-option>
          </el-select>
          <div v-if="!loadingSources && !filteredSources.length" class="tpl-hint hint-warn" style="margin-top: 6px">
            {{ form.template_id ? '该模板下暂无' : '暂无可选' }}已就绪的 RootPV 环境快照。请先停止环境并创建快照。
          </div>
          <div v-if="selectedSource" class="source-card">
            <div>来源环境：<b>{{ selectedSource.env_name }}</b>（{{ selectedSource.username || '-' }}）</div>
            <div>来源模板：{{ selectedSource.template_name || '模板已删除' }}<span v-if="!enabledTemplateIds.has(selectedSource.template_id)" class="hint-warn">（已停用或已删除，不影响制作）</span></div>
            <div>快照时间：{{ fmtTime(selectedSource.created_at) }} · 大小：{{ giB(selectedSource.size_bytes) }}</div>
            <div class="mono small break">基础镜像：{{ selectedSource.image }}</div>
            <div v-if="!selectedSource.buildable" class="hint-warn">{{ selectedSource.build_block_reason }}</div>
            <div v-if="selectedSource.active_builds" class="small muted">当前已有 {{ selectedSource.active_builds }} 个镜像任务使用该快照</div>
          </div>
        </div>
        <div class="tpl-field tpl-single">
          <div class="tpl-label">镜像名称</div>
          <el-input v-model="form.name" maxlength="100" placeholder="例如 Ubuntu24 CUDA 实验环境" />
        </div>
        <div class="tpl-field tpl-single">
          <div class="tpl-label">镜像 tag</div>
          <el-input v-model="form.tag" maxlength="64" placeholder="小写字母、数字、点、下划线或连字符" />
          <div class="tpl-hint">tag 永久唯一，制作失败、下架或删除后都不可再次使用，请勿使用 latest。</div>
        </div>
        <div class="tpl-field tpl-single">
          <div class="tpl-label">描述</div>
          <el-input v-model="form.description" type="textarea" :rows="2" maxlength="500" show-word-limit />
        </div>
        <el-checkbox v-model="form.confirm_publication" class="confirm-checkbox">
          <span class="confirm-text">
            我确认该快照内，不包含个人隐私和个人安全文件，并已经清理了多余的非必要文件（如安装源文件等），清理了非必要的历史记录等。
            <el-tooltip placement="top" effect="light" :show-after="200">
              <template #content>
                <div class="exclude-tip">
                  <div class="exclude-col">
                    <div class="exclude-title">文件夹</div>
                    <div v-for="p in excludedDirs" :key="p" class="mono">{{ p }}</div>
                  </div>
                  <div class="exclude-col">
                    <div class="exclude-title">文件</div>
                    <div v-for="p in excludedFiles" :key="p" class="mono">{{ p }}</div>
                  </div>
                </div>
              </template>
              <span class="exclude-hover">这些文件夹和文件</span>
            </el-tooltip>
            ，所做修改已经被系统自动忽略，不会包含在新镜像里。
          </span>
        </el-checkbox>
      </div>
      <template #footer>
        <el-button @click="dialog = false">取消</el-button>
        <el-button type="primary" :loading="creating" @click="create">开始制作</el-button>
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
import { gi, fmtTime } from '@/utils'
import { usePagination } from '@/pagination'
import ListPager from '@/components/ListPager.vue'

const auth = useAuth()
const canCreate = computed(() => auth.isAdmin || images.value.length < 2)
const images = ref([])
const { page: imagesPage, pageSize: imagesPageSize, total: imagesTotal, paged: pagedImages } = usePagination(images)
const excludedDirs = ['/tmp', '/run', '/dev', '/proc', '/sys', '/var/tmp', '/var/log', '/var/cache', '/root/.ssh', '/root/.cache', '/lost+found']
const excludedFiles = ['/root/.bash_history', '/root/.zsh_history', '/etc/hostname', '/etc/hosts', '/etc/resolv.conf', '/etc/ssh/ssh_host_*']
const templates = ref([])
const sources = ref([])
const loading = ref(false)
const loadingSources = ref(false)
const dialog = ref(false)
const creating = ref(false)
const form = reactive({ template_id: null, snapshot_id: null, name: '', tag: '', description: '', confirm_publication: false })

const enabledTemplateIds = computed(() => new Set(templates.value.map((t) => t.id)))
// 筛选项由快照自身推导，避免来源模板被停用或删除后其快照无法选择
const templateOptions = computed(() => {
  const map = new Map()
  for (const s of sources.value) {
    let item = map.get(s.template_id)
    if (!item) {
      item = {
        id: s.template_id,
        name: s.template_name || `模板 #${s.template_id}`,
        count: 0,
        available: enabledTemplateIds.value.has(s.template_id)
      }
      map.set(s.template_id, item)
    }
    item.count += 1
  }
  return [...map.values()].sort((a, b) => (a.available === b.available ? 0 : a.available ? -1 : 1) || a.name.localeCompare(b.name, 'zh'))
})
const filteredSources = computed(() => {
  const id = form.template_id
  if (id === '' || id === null || id === undefined) return sources.value
  return sources.value.filter((s) => s.template_id === id)
})
const selectedSource = computed(() => sources.value.find((s) => s.snapshot_id === form.snapshot_id))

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
const giB = (bytes) => {
  const v = Number(bytes || 0) / 1024 / 1024 / 1024
  return `${v.toFixed(v >= 10 ? 0 : 1)} GiB`
}

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    const list = await api.get('/custom-images')
    images.value = list.filter((img) => img.status !== 'purged')
  } finally {
    if (!silent) loading.value = false
  }
}

async function loadTemplates() {
  templates.value = await api.get('/templates')
}

async function loadSources() {
  loadingSources.value = true
  try {
    sources.value = await api.get('/custom-images/source-snapshots')
  } finally {
    loadingSources.value = false
  }
}

async function openCreate() {
  try {
    await Promise.all([loadTemplates(), loadSources()])
  } catch { return }
  form.template_id = null
  form.snapshot_id = null
  form.name = ''
  form.tag = `img-${Date.now().toString(36)}`
  form.description = ''
  form.confirm_publication = false
  dialog.value = true
}

function onTemplateChange() {
  if (form.snapshot_id && !filteredSources.value.some((s) => s.snapshot_id === form.snapshot_id)) {
    form.snapshot_id = null
  }
}

async function create() {
  if (!form.snapshot_id) return ElMessage.warning('请选择环境快照')
  if (!form.name.trim()) return ElMessage.warning('请填写镜像名称')
  if (!form.tag.trim()) return ElMessage.warning('请填写镜像 tag')
  if (!form.confirm_publication) return ElMessage.warning('请勾选发布确认')
  creating.value = true
  try {
    await api.post('/custom-images', {
      snapshot_id: form.snapshot_id,
      name: form.name.trim(),
      description: form.description.trim(),
      tag: form.tag.trim(),
      confirm_publication: form.confirm_publication
    })
    ElMessage.success('镜像制作任务已提交')
    dialog.value = false
    await load()
  } finally {
    creating.value = false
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

onMounted(async () => {
  await load()
  loadTemplates().catch(() => {})
})
const off = onEvent('images', () => load(true).catch(() => {}))
onBeforeUnmount(() => off())
</script>

<style scoped>
.mono { font-family: var(--font-mono); }
.break { word-break: break-all; }
.desc-cell { white-space: pre-line; line-height: 1.5; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; }
.tpl-form { padding: 2px 4px; }
.tpl-single { margin-bottom: 14px; }
.tpl-field { min-width: 0; }
.tpl-label { font-size: var(--text-sm); margin-bottom: 6px; color: var(--el-text-color-primary); }
.tpl-hint { font-size: var(--text-xs); color: var(--el-text-color-secondary); margin-top: 6px; line-height: 1.5; }
.hint-warn { color: var(--el-color-warning); font-size: var(--text-xs); }
.source-card { margin-top: 10px; padding: 10px 12px; border: 1px solid var(--el-border-color-lighter); border-radius: var(--radius-sm); background: var(--el-fill-color-lighter); font-size: var(--text-sm); line-height: 1.8; }
.tpl-option-row { display: flex; align-items: center; justify-content: space-between; gap: 16px; }
.confirm-checkbox { height: auto; align-items: flex-start; white-space: normal; }
.confirm-checkbox :deep(.el-checkbox__input) { margin-top: 2px; }
.confirm-checkbox :deep(.el-checkbox__label) { white-space: normal; line-height: 1.6; }
.confirm-text { font-size: var(--text-sm); color: var(--el-text-color-regular); }
.exclude-hover { cursor: help; border-bottom: 1px dashed var(--el-border-color); }
.exclude-tip { display: grid; grid-template-columns: 1fr 1fr; gap: 18px; min-width: 460px; font-size: var(--text-xs); line-height: 1.6; }
.exclude-col { min-width: 0; }
.exclude-title { font-weight: 600; margin-bottom: 4px; color: var(--el-text-color-primary); }
</style>
