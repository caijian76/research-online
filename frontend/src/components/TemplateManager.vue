<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">{{ isPersonalMode ? '我的模板' : '容器模板管理' }}</h2>
        <p class="page-sub">
          {{ isPersonalMode
            ? '定义仅自己可见的个人容器模板，可绑定自己制作的自定义镜像'
            : '定义平台全局模板与个人模板；全局模板对所有研发人员可用，个人模板仅创建者可见' }}
        </p>
      </div>
      <el-button type="primary" @click="openCreate">
        <el-icon><Plus /></el-icon>&nbsp;{{ isPersonalMode ? '新建个人模板' : '新建全局模板' }}
      </el-button>
    </div>

    <div class="panel">
      <div class="tpl-filter">
        <el-radio-group v-model="categoryFilter" size="small">
          <el-radio-button :value="0">全部</el-radio-button>
          <el-radio-button v-for="c in categories" :key="c.id" :value="c.id">{{ c.name }}</el-radio-button>
        </el-radio-group>
      </div>
      <el-table :data="pagedTemplates" v-loading="loading">
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag size="small" :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="类别" width="110">
          <template #default="{ row }">
            <el-tag size="small" type="info">{{ row.category_name }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column v-if="!isPersonalMode" label="范围" width="160">
          <template #default="{ row }">
            <el-tag size="small" :type="row.scope === 'platform' ? 'primary' : 'warning'">
              {{ row.scope === 'platform' ? '全局' : '个人' }}
            </el-tag>
            <span v-if="row.scope === 'personal'" class="small muted" style="margin-left: 6px">{{ row.created_by_name || '未知用户' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="模板" min-width="220">
          <template #default="{ row }">
            <el-tooltip v-if="row.description" placement="top" effect="light" :show-after="200">
              <template #content>
                <div style="max-width: 480px; max-height: 320px; overflow: auto; white-space: pre-line; line-height: 1.6; word-break: break-word;">{{ row.description }}</div>
              </template>
              <div class="tpl-name-tip" style="font-weight: 600">{{ row.name }}</div>
            </el-tooltip>
            <div v-else style="font-weight: 600">{{ row.name }}</div>
          </template>
        </el-table-column>
        <el-table-column label="镜像" min-width="240">
          <template #default="{ row }">
            <template v-if="row.custom_image_id">
              <div>{{ row.custom_image_name || ('镜像 #' + row.custom_image_id) }} <el-tag size="small" type="success">{{ row.custom_image_tag }}</el-tag></div>
              <div class="mono small muted break" :title="row.image">{{ row.image_display || row.image }}</div>
            </template>
            <span v-else class="mono">{{ row.image_display || row.image }}</span>
          </template>
        </el-table-column>
        <el-table-column label="推荐最小规格" width="190">
          <template #default="{ row }">
            {{ cpuCores(row.cpu_milli) }} 核 / {{ memGiB(row.mem_mi) }} GiB / {{ gi(row.storage_gi) }} GiB
          </template>
        </el-table-column>
        <el-table-column label="可用服务" min-width="200">
          <template #default="{ row }">
            <el-tag size="small" type="success">SSH</el-tag>
            <el-tag v-if="row.graphical !== false" size="small" type="success" style="margin-left: 4px">noVNC</el-tag>
            <el-tag v-if="row.coder_enabled !== false" size="small" type="success" style="margin-left: 4px">Coder</el-tag>
            <el-tag v-if="row.jupyter_enabled !== false" size="small" type="success" style="margin-left: 4px">Jupyter</el-tag>
            <el-tag
              v-for="s in (row.services || [])"
              :key="s.id || s.name"
              size="small"
              type="warning"
              style="margin-left: 4px"
              :title="`${s.name}:${s.port}`"
            >{{ s.name }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="150" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
            <el-button link type="danger" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <ListPager v-model:page="tplPage" v-model:size="tplPageSize" :total="tplTotal" />
      <el-empty v-if="!loading && !filteredTemplates.length" :description="isPersonalMode ? '暂无个人模板' : '暂无模板'" />
    </div>

    <el-dialog v-model="dialog" :title="editing ? (isPersonalMode ? '编辑个人模板' : '编辑模板') : (isPersonalMode ? '新建个人模板' : '新建全局模板')" width="680px" destroy-on-close>
      <div class="tpl-form">
        <div class="tpl-section-title">基础信息</div>
        <div class="tpl-field tpl-single">
          <div class="tpl-label">镜像来源</div>
          <el-radio-group v-model="form.image_mode" style="margin-bottom: 8px">
            <el-radio v-if="!isPersonalMode" value="external">外部镜像地址</el-radio>
            <el-radio value="custom">自定义镜像</el-radio>
          </el-radio-group>
          <el-input v-if="!isPersonalMode && form.image_mode === 'external'" v-model="form.image" placeholder="镜像地址:tag" />
          <template v-else>
            <el-select v-model="form.custom_image_id" placeholder="选择已发布的自定义镜像" filterable style="width: 100%" @change="onCustomImageChange">
              <el-option v-for="img in readyCustomImages" :key="img.id" :label="`${img.name} (${img.tag})`" :value="img.id">
                <span>{{ img.name }}</span>
                <span class="small muted" style="float: right">{{ img.tag }}</span>
              </el-option>
            </el-select>
            <div v-if="selectedCustomImage" class="tpl-hint" style="margin-top: 6px">
              {{ selectedCustomImage.source_template_name || '未知模板' }} / {{ selectedCustomImage.source_env_name || '未知环境' }} ·
              <span class="mono" :title="selectedCustomImage.image_ref">{{ selectedCustomImage.repository }}:{{ selectedCustomImage.tag }}</span>
            </div>
            <div v-if="sourceTemplateHint" class="tpl-hint" :class="sourceTemplateHint.warn ? 'hint-warn' : 'hint-ok'" style="margin-top: 6px">
              {{ sourceTemplateHint.text }}
            </div>
            <div v-if="!readyCustomImages.length" class="tpl-hint hint-warn" style="margin-top: 6px">
              {{ isPersonalMode ? '暂无自己制作的自定义镜像，请先在「自定义镜像」页面制作。' : '暂无已发布的自定义镜像。' }}
            </div>
          </template>
        </div>
        <div class="tpl-field tpl-single">
          <div class="tpl-label-row">
            <div class="tpl-label">模板类别</div>
            <div class="tpl-label-actions">
              <el-button v-if="!isPersonalMode && auth.isAdmin" link type="primary" size="small" @click="openCatAdmin">管理类别</el-button>
              <el-button v-if="!isPersonalMode && auth.isAdmin" link type="primary" size="small" @click="openCatCreate"><el-icon><Plus /></el-icon>&nbsp;新增类别</el-button>
            </div>
          </div>
          <el-select v-model="form.category_id" placeholder="选择类别" style="width: 100%">
            <el-option v-for="c in categories" :key="c.id" :label="c.name" :value="c.id" />
          </el-select>
        </div>
        <div class="tpl-field tpl-single">
          <div class="tpl-label">模板名称</div>
          <el-input v-model="form.name" maxlength="60" placeholder="例如 Ubuntu 24 科研桌面" />
        </div>
        <div class="tpl-field tpl-single">
          <div class="tpl-label">描述</div>
          <el-input v-model="form.description" type="textarea" :rows="2" maxlength="1000" show-word-limit />
        </div>
        <div class="tpl-section-title">推荐配置</div>
        <div class="tpl-row tpl-3col">
          <div class="tpl-field">
            <div class="tpl-label">CPU（核）</div>
            <el-input-number v-model="form.cpu_cores" :min="0.1" :step="0.5" :precision="1" style="width:100%" />
          </div>
          <div class="tpl-field">
            <div class="tpl-label">内存（GiB）</div>
            <el-input-number v-model="form.mem_gib" :min="0.25" :step="0.5" :precision="1" style="width:100%" />
          </div>
          <div class="tpl-field">
            <div class="tpl-label">存储（GiB）</div>
            <el-input-number v-model="form.storage_gib" :min="1" :step="1" :precision="0" style="width:100%" />
          </div>
        </div>
        <div class="tpl-section-title">服务与端口</div>
        <div class="tpl-svc">
          <div class="tpl-svc-name">SSH</div>
          <el-tag size="small" type="success">必选</el-tag>
          <el-input-number v-model="form.ssh_port" :min="1" :max="65535" size="small" controls-position="right" style="width:110px" />
        </div>
        <div class="tpl-svc" v-for="svc in fixedServices" :key="svc.key">
          <div class="tpl-svc-name">{{ svc.label }}</div>
          <el-switch v-model="form[svc.key]" size="small" />
          <div class="tpl-svc-state">{{ form[svc.key] ? '● 开启' : '○ 关闭' }}</div>
          <el-input-number v-if="form[svc.key]" v-model="form[svc.portKey]" :min="1" :max="65535" size="small" controls-position="right" style="width:110px" />
        </div>
        <div class="tpl-sub-title">自定义服务</div>
        <div class="tpl-custom-row" v-for="(s, i) in form.customServices" :key="i">
          <el-input v-model="s.name" placeholder="服务名称" maxlength="40" size="small" style="width:180px" />
          <el-input-number v-model="s.port" :min="1" :max="65535" size="small" controls-position="right" style="width:110px" />
          <el-input v-model="s.description" placeholder="服务说明（可选）" maxlength="200" size="small" style="flex:1; min-width:160px" />
          <el-button link type="danger" size="small" @click="removeCustomService(i)">删除</el-button>
        </div>
        <div class="tpl-custom-actions">
          <el-button size="small" plain @click="addCustomService"><el-icon><Plus /></el-icon>&nbsp;添加服务</el-button>
          <span class="tpl-svc-empty">名称支持字母、数字、点、下划线、连字符（≤40 字）；端口不能与系统服务冲突；最多 20 个</span>
        </div>
        <div class="tpl-section-title">状态</div>
        <div class="tpl-svc">
          <div class="tpl-svc-name">模板状态</div>
          <el-switch v-model="form.enabled" size="small" />
          <div class="tpl-svc-state">{{ form.enabled ? '● 启用' : '○ 停用' }}</div>
        </div>
      </div>
      <template #footer>
        <el-button @click="dialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="catDialog" title="新增模板类别" width="440px" append-to-body destroy-on-close>
      <div class="tpl-field">
        <div class="tpl-label">类别名称</div>
        <el-input v-model="catForm.name" maxlength="20" show-word-limit placeholder="例如 人工智能框架" @keyup.enter="createCategory" />
        <div class="tpl-hint" style="margin-top: 6px">类别为全局共享，所有模板均可选择；类别代码由系统自动生成，无需填写。</div>
      </div>
      <template #footer>
        <el-button @click="catDialog = false">取消</el-button>
        <el-button type="primary" :loading="catCreating" @click="createCategory">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="catAdminDialog" title="管理模板类别" width="560px" append-to-body destroy-on-close>
      <el-table :data="categories" v-loading="catLoading" size="small">
        <el-table-column prop="name" label="名称" min-width="140" />
        <el-table-column label="引用模板" width="100">
          <template #default="{ row }">{{ row.ref_count ?? 0 }}</template>
        </el-table-column>
        <el-table-column label="顺序" width="90">
          <template #default="{ $index }">
            <el-button link type="primary" title="上移" :disabled="$index === 0 || reordering" @click="moveCategory($index, -1)"><el-icon><ArrowUp /></el-icon></el-button>
            <el-button link type="primary" title="下移" :disabled="$index === categories.length - 1 || reordering" @click="moveCategory($index, 1)"><el-icon><ArrowDown /></el-icon></el-button>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="80">
          <template #default="{ row }">
            <el-button link type="danger" :disabled="(row.ref_count ?? 0) > 0 || reordering" @click="removeCategory(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <div class="tpl-hint" style="margin-top: 10px">顺序即类别在各处列表中的展示先后；仅可删除未被任何模板引用的类别。</div>
      <template #footer>
        <el-button @click="catAdminDialog = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '@/api'
import { onEvent } from '@/ws'
import { useAuth } from '@/stores/auth'
import { cpuCores, memGiB, gi } from '@/utils'
import { usePagination } from '@/pagination'
import ListPager from './ListPager.vue'

const auth = useAuth()
const props = defineProps({
  mode: { type: String, default: 'platform' }
})
const isPersonalMode = computed(() => props.mode === 'personal')
const templatesApi = computed(() => isPersonalMode.value ? '/personal-templates' : '/admin/templates')
const templates = ref([])
const categories = ref([])
const customImages = ref([])
const categoryFilter = ref(0)
const loading = ref(false)
const dialog = ref(false)
const editing = ref(null)
const saving = ref(false)
const sourceTemplateHint = ref(null)
let sourceTemplateRequest = 0
const form = reactive({
  category_id: null, name: '', description: '', image: '', image_mode: 'external', custom_image_id: null,
  cpu_cores: 2, mem_gib: 4, storage_gib: 10, ssh_port: 22, vnc_port: 6901, coder_port: 6063, jupyter_port: 8888,
  graphical: false, coder_enabled: false, jupyter_enabled: false, enabled: true,
  customServices: []
})
const readyCustomImages = computed(() => customImages.value.filter((img) => img.status === 'ready'))
const selectedCustomImage = computed(() => customImages.value.find((img) => img.id === form.custom_image_id))
const filteredTemplates = computed(() => (
  categoryFilter.value ? templates.value.filter((t) => t.category_id === categoryFilter.value) : templates.value
))
const { page: tplPage, pageSize: tplPageSize, total: tplTotal, paged: pagedTemplates, resetPage: resetTplPage } = usePagination(filteredTemplates)
watch(categoryFilter, () => resetTplPage())
const fixedServices = [
  { key: 'graphical', portKey: 'vnc_port', label: 'noVNC' },
  { key: 'coder_enabled', portKey: 'coder_port', label: 'Coder Server' },
  { key: 'jupyter_enabled', portKey: 'jupyter_port', label: 'Jupyter' }
]
const catDialog = ref(false)
const catAdminDialog = ref(false)
const catCreating = ref(false)
const catLoading = ref(false)
const reordering = ref(false)
const catForm = reactive({ name: '' })

async function loadCategories() {
  catLoading.value = true
  try {
    categories.value = await api.get('/template-categories')
  } finally {
    catLoading.value = false
  }
}

async function moveCategory(index, delta) {
  const next = categories.value.slice()
  const to = index + delta
  if (to < 0 || to >= next.length) return
  next[index] = next[to]
  next[to] = categories.value[index]
  reordering.value = true
  categories.value = next
  try {
    categories.value = await api.put('/admin/template-categories/order', { ids: next.map((c) => c.id) })
  } catch {
    await loadCategories().catch(() => {})
  } finally {
    reordering.value = false
  }
}

function openCatCreate() {
  catForm.name = ''
  catDialog.value = true
}

async function createCategory() {
  const name = catForm.name.trim()
  if (!name) return ElMessage.warning('请填写类别名称')
  catCreating.value = true
  try {
    const cat = await api.post('/template-categories', { name })
    categories.value = [...categories.value, cat]
    form.category_id = cat.id
    catDialog.value = false
    ElMessage.success(`类别「${cat.name}」已创建`)
  } finally {
    catCreating.value = false
  }
}

function openCatAdmin() {
  catAdminDialog.value = true
  loadCategories().catch(() => {})
}

async function removeCategory(row) {
  try {
    await ElMessageBox.confirm(`确定删除类别「${row.name}」吗？只有未被模板引用的类别才能删除。`, '删除模板类别',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' })
  } catch { return }
  try {
    await api.delete(`/admin/template-categories/${row.id}`)
    ElMessage.success('类别已删除')
    if (form.category_id === row.id) form.category_id = null
    await loadCategories()
  } catch {}
}

const SERVICE_NAME_RE = /^[A-Za-z0-9][A-Za-z0-9_.-]*$/
const RESERVED_SERVICE_NAMES = {
  ssh: 'SSH', sshd: 'SSH',
  vnc: 'noVNC', novnc: 'noVNC', websockify: 'noVNC',
  coder: 'Coder', codeserver: 'Coder',
  jupyter: 'Jupyter'
}

function addCustomService() {
  form.customServices.push({ name: '', port: 8080, description: '' })
}

function removeCustomService(i) {
  form.customServices.splice(i, 1)
}


async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    const [tpls, cats, imgs] = await Promise.all([
      api.get(templatesApi.value),
      api.get('/template-categories'),
      api.get('/custom-images?status=ready')
    ])
    templates.value = tpls
    categories.value = cats
    customImages.value = isPersonalMode.value ? imgs.filter((img) => img.created_by === auth.user?.id) : imgs
  } finally {
    if (!silent) loading.value = false
  }
}

function openCreate() {
  editing.value = null
  sourceTemplateRequest++
  sourceTemplateHint.value = null
  Object.assign(form, {
    category_id: categories.value[0]?.id ?? null,
    name: '', description: '', image: '', image_mode: isPersonalMode.value ? 'custom' : 'external', custom_image_id: null,
    cpu_cores: 2, mem_gib: 4, storage_gib: 10, ssh_port: 22, vnc_port: 6901, coder_port: 6063, jupyter_port: 8888,
    graphical: false, coder_enabled: false, jupyter_enabled: false, enabled: true,
    customServices: []
  })
  dialog.value = true
}

function openEdit(row) {
  editing.value = row
  sourceTemplateRequest++
  sourceTemplateHint.value = null
  Object.assign(form, {
    category_id: row.category_id,
    name: row.name,
    description: row.description,
    image: row.image,
    image_mode: row.custom_image_id ? 'custom' : (isPersonalMode.value ? 'custom' : 'external'),
    custom_image_id: row.custom_image_id || null,
    cpu_cores: Number(row.cpu_milli) / 1000,
    mem_gib: Number(row.mem_mi) / 1024,
    storage_gib: Number(row.storage_gi) || 10,
    ssh_port: row.ssh_port,
    vnc_port: row.vnc_port,
    coder_port: Number(row.coder_port) || 6063,
    jupyter_port: Number(row.jupyter_port) || 8888,
    graphical: row.graphical !== false,
    coder_enabled: row.coder_enabled !== false,
    jupyter_enabled: row.jupyter_enabled !== false,
    enabled: row.enabled,
    customServices: (row.services || []).map((s) => ({ name: s.name, port: Number(s.port), description: s.description || '' }))
  })
  dialog.value = true
}

function applySourceTemplate(tpl) {
  if (tpl.category_id) form.category_id = tpl.category_id
  form.description = tpl.description || ''
  form.cpu_cores = Number(tpl.cpu_milli) / 1000
  form.mem_gib = Number(tpl.mem_mi) / 1024
  form.storage_gib = Number(tpl.storage_gi) || 10
  form.ssh_port = Number(tpl.ssh_port) || 22
  form.vnc_port = Number(tpl.vnc_port) || 6901
  form.coder_port = Number(tpl.coder_port) || 6063
  form.jupyter_port = Number(tpl.jupyter_port) || 8888
  form.graphical = tpl.graphical !== false
  form.coder_enabled = tpl.coder_enabled !== false
  form.jupyter_enabled = tpl.jupyter_enabled !== false
  form.customServices = (tpl.services || []).map((s) => ({
    name: s.name,
    port: Number(s.port),
    description: s.description || ''
  }))
}

async function onCustomImageChange(imageId) {
  sourceTemplateRequest++
  const seq = sourceTemplateRequest
  sourceTemplateHint.value = null
  if (editing.value || !imageId) return
  try {
    const tpl = await api.get(`/custom-images/${imageId}/source-template`, { silent: true })
    if (seq !== sourceTemplateRequest || editing.value || form.custom_image_id !== imageId) return
    applySourceTemplate(tpl)
    sourceTemplateHint.value = { warn: false, text: `已带入来源模板「${tpl.name}」的参数，可继续调整` }
  } catch (err) {
    if (seq !== sourceTemplateRequest || editing.value || form.custom_image_id !== imageId) return
    sourceTemplateHint.value = { warn: true, text: err?.message || '原模板已删除或不可用，无法自动带入参数' }
  }
}

async function save() {
  if (!form.category_id) {
    ElMessage.warning('请选择模板类别')
    return
  }
  if (Number(form.storage_gib) <= 0) {
    ElMessage.warning('推荐最小存储必须大于 0')
    return
  }
  const services = []
  const seenNames = new Set()
  const seenPorts = new Set()
  const systemPorts = {
    [Number(form.ssh_port)]: 'SSH',
    [Number(form.vnc_port)]: 'noVNC',
    [Number(form.coder_port)]: 'Coder',
    [Number(form.jupyter_port)]: 'Jupyter'
  }
  for (const s of form.customServices) {
    const name = (s.name || '').trim()
    if (!name) {
      ElMessage.warning('自定义服务名称不能为空')
      return
    }
    if (name.length > 40) {
      ElMessage.warning(`自定义服务名称不能超过 40 个字符：${name}`)
      return
    }
    if (!SERVICE_NAME_RE.test(name)) {
      ElMessage.warning(`自定义服务名称只能包含字母、数字、点、下划线、连字符，且以字母或数字开头：${name}`)
      return
    }
    const key = name.toLowerCase()
    if (RESERVED_SERVICE_NAMES[key]) {
      ElMessage.warning(`自定义服务名称与系统内置服务冲突：${RESERVED_SERVICE_NAMES[key]}`)
      return
    }
    const port = Number(s.port)
    if (!Number.isInteger(port) || port < 1 || port > 65535) {
      ElMessage.warning(`自定义服务「${name}」端口需在 1-65535 之间`)
      return
    }
    if (systemPorts[port]) {
      ElMessage.warning(`自定义服务端口 ${port} 与系统 ${systemPorts[port]} 端口冲突`)
      return
    }
    if (seenNames.has(key)) {
      ElMessage.warning(`自定义服务名称重复：${name}`)
      return
    }
    if (seenPorts.has(port)) {
      ElMessage.warning(`自定义服务端口重复：${port}`)
      return
    }
    seenNames.add(key)
    seenPorts.add(port)
    services.push({ name, port, description: (s.description || '').trim() })
  }
  const useCustomImage = isPersonalMode.value || form.image_mode === 'custom'
  const payload = {
    category_id: form.category_id,
    name: form.name,
    description: form.description,
    image: useCustomImage ? '' : form.image,
    custom_image_id: useCustomImage ? form.custom_image_id : null,
    rootpv: true,
    ephemeral: true,
    cpu_milli: Math.round(Number(form.cpu_cores) * 1000),
    mem_mi: Math.round(Number(form.mem_gib) * 1024),
    storage_gi: Math.round(Number(form.storage_gib)),
    ssh_port: Number(form.ssh_port),
    vnc_port: Number(form.vnc_port),
    coder_port: Number(form.coder_port),
    jupyter_port: Number(form.jupyter_port),
    graphical: !!form.graphical,
    coder_enabled: !!form.coder_enabled,
    jupyter_enabled: !!form.jupyter_enabled,
    enabled: form.enabled,
    services
  }
  if (isPersonalMode.value && !payload.custom_image_id) {
    ElMessage.warning('个人模板只能选择自己的自定义镜像，请先制作并发布自定义镜像')
    return
  }
  if (!payload.name || (useCustomImage ? !payload.custom_image_id : !payload.image)) {
    ElMessage.warning(useCustomImage ? '请填写模板名称并选择自定义镜像' : '请填写模板名称和镜像')
    return
  }
  saving.value = true
  try {
    if (editing.value) {
      await api.patch(`${templatesApi.value}/${editing.value.id}`, payload)
      ElMessage.success('模板已更新')
    } else {
      await api.post(templatesApi.value, payload)
      ElMessage.success(isPersonalMode.value ? '个人模板已创建' : '模板已创建')
    }
    dialog.value = false
    await load()
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(`确定删除${isPersonalMode.value ? '个人模板' : '模板'}「${row.name}」吗？已创建的环境不受影响。`, '删除模板',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' })
    await api.delete(`${templatesApi.value}/${row.id}`)
    ElMessage.success('模板已删除')
    await load()
  } catch {}
}

onMounted(load)
const offEvents = onEvent('templates', () => load(true).catch(() => {}))
const offImages = onEvent('images', () => load(true).catch(() => {}))
onBeforeUnmount(() => { offEvents(); offImages() })
</script>

<style scoped>
.tpl-filter { margin-bottom: 12px; }
.tpl-filter :deep(.el-radio-group) {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.tpl-filter :deep(.el-radio-button) {
  margin-left: 0;
}
.tpl-filter :deep(.el-radio-button__inner) {
  border-left: 1px solid var(--el-border-color);
  border-radius: var(--radius-sm);
  box-shadow: none;
}
.tpl-filter :deep(.el-radio-button__inner:hover) {
  color: var(--el-color-primary);
  border-color: var(--el-color-primary-light-5);
}
.tpl-filter :deep(.el-radio-button__original-radio:checked + .el-radio-button__inner) {
  border-color: var(--el-color-primary);
  box-shadow: none;
}
.unit-tpl-toolbar { display: flex; align-items: center; justify-content: flex-end; gap: 16px; margin-bottom: 12px; }
.unit { margin-left: 8px; color: var(--color-muted); font-size: var(--text-sm); }
.tpl-name-tip {
  display: inline-block;
  cursor: help;
  border-bottom: 1px dashed var(--color-border);
  line-height: 1.4;
}

.tpl-form { padding: 2px 4px; }
.tpl-row { display: grid; gap: 16px; margin-bottom: 14px; }
.tpl-3col { grid-template-columns: repeat(3, 1fr); }
.tpl-single { margin-bottom: 14px; }
.tpl-field { min-width: 0; }
.tpl-label { font-size: var(--text-sm); margin-bottom: 6px; color: var(--el-text-color-primary); }
.tpl-label-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 6px; }
.tpl-label-row .tpl-label { margin-bottom: 0; }
.tpl-label-actions { display: flex; align-items: center; gap: 6px; }
.tpl-label-actions :deep(.el-button + .el-button) { margin-left: 0; }
.tpl-section-title { font-size: var(--text-sm); font-weight: 500; color: var(--el-text-color-primary); border-top: 1px solid var(--el-border-color-lighter); padding-top: 12px; margin: 8px 0 12px; }
.tpl-svc { display: flex; align-items: center; gap: 12px; padding: 5px 0; }
.tpl-svc-name { width: 110px; font-size: var(--text-sm); }
.tpl-svc-state { width: 52px; font-size: var(--text-xs); color: var(--el-color-primary); }
.tpl-sub-title { font-size: var(--text-sm); font-weight: 500; color: var(--el-text-color-primary); margin: 14px 0 6px; }
.tpl-custom-row { display: flex; align-items: center; gap: 12px; padding: 4px 0; }
.tpl-custom-actions { display: flex; align-items: center; gap: 12px; padding-top: 6px; }
.tpl-svc-empty { font-size: var(--text-xs); color: var(--el-text-color-secondary); }
.break { word-break: break-all; }
.tpl-hint { font-size: var(--text-xs); color: var(--el-text-color-secondary); line-height: 1.5; }
.hint-warn { color: var(--el-color-warning); }
.hint-ok { color: var(--el-color-success); }
</style>