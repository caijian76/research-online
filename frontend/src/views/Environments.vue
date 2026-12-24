<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">科研环境</h2>
        <p class="page-sub">
          {{ auth.isAdmin
            ? '平台内全部科研环境，仅供查看与运维；新建环境请由研发团队成员操作'
            : (auth.unitAdminUnits.length
              ? '仅显示您个人创建的环境；团队内全部环境请前往「团队管理」查看'
              : '基于容器模板创建科研环境') }}
        </p>
      </div>
      <div>
        <el-button v-if="!auth.isAdmin" type="primary" @click="openCreate"><el-icon><Plus /></el-icon>&nbsp;新建环境</el-button>
      </div>
    </div>

    <div class="panel">
      <EnvTable :envs="envs" :loading="loading" @reload="load" />
    </div>

    <el-dialog v-model="createDialog" title="新建科研环境" width="680px" destroy-on-close>
      <el-form ref="formRef" :model="form" :rules="rules" label-width="0">
        <div class="tpl-form">
          <el-alert v-if="quotaBlocked" type="warning" :closable="false" show-icon style="margin-bottom:12px"
            :title="quotaBlocked" />
          <div class="tpl-section-title">基础信息</div>
          <div class="tpl-field tpl-single">
            <div class="tpl-label">模板类别</div>
            <el-select v-model="form.category_id" placeholder="选择类别" style="width: 100%" @change="onCategoryChange">
              <el-option v-for="c in categories" :key="c.id" :label="c.name" :value="c.id" />
            </el-select>
          </div>
          <div class="tpl-field tpl-single">
            <div class="tpl-label">容器模板</div>
            <el-select v-model="form.template_id" placeholder="选择模板" style="width: 100%" @change="onTemplateChange">
              <el-option v-for="t in filteredTemplates" :key="t.id" :label="t.name" :value="t.id">
                <span>{{ t.name }}</span>
                <span style="float: right">
                  <el-tag v-if="t.scope === 'unit'" size="small" type="warning" style="margin-left: 4px">本团队</el-tag>
                  <el-tag v-else size="small" type="info" style="margin-left: 4px">平台</el-tag>
                  <el-tag v-if="t.rootpv" size="small" type="success" style="margin-left: 4px">持久化</el-tag>
                  <el-tag v-if="t.ephemeral && allowEphemeral" size="small" type="info" style="margin-left: 4px">临时</el-tag>
                </span>
              </el-option>
            </el-select>
            <div v-if="selectedTemplate" class="tpl-hint">
              <div class="template-desc">
                <el-tooltip v-if="selectedTemplate.description" placement="top" effect="light" :show-after="200">
                  <template #content>
                    <div style="max-width: 480px; max-height: 320px; overflow: auto; white-space: pre-line; line-height: 1.6; word-break: break-word;">{{ selectedTemplate.description }}</div>
                  </template>
                  <span>{{ selectedTemplate.description }}</span>
                </el-tooltip>
                <span v-else>暂无描述</span>
              </div>
              <div class="mono" style="margin-top: 4px; word-break: break-all">镜像：{{ selectedTemplate.image_display || selectedTemplate.image }}</div>
            </div>
          </div>
          <div class="tpl-field tpl-single">
            <div class="tpl-label">主机名称</div>
            <el-form-item prop="name" style="margin-bottom: 0">
              <el-input v-model="form.name" maxlength="48" placeholder="留空自动生成" />
            </el-form-item>
          </div>
          <div v-if="selectedTemplate" class="tpl-field tpl-single">
            <div class="tpl-label">环境模式</div>
            <el-radio-group v-model="form.rootpv" @change="applyTemplateDefaults">
              <el-radio v-if="selectedTemplate.rootpv" :value="true">持久化</el-radio>
              <el-radio v-if="allowEphemeral && selectedTemplate.ephemeral" :value="false">
                临时
                <el-tooltip placement="top" effect="light">
                  <template #content>临时模式，环境停止后数据即还原，用户数据丢失。临时存储限制为 {{ ephemeralStorageMi }}MiB，如超额，环境可能被强制停止</template>
                  <el-icon class="mode-help"><QuestionFilled /></el-icon>
                </el-tooltip>
              </el-radio>
            </el-radio-group>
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
            <div v-if="form.rootpv" class="tpl-field">
              <div class="tpl-label">存储（GiB）</div>
              <el-input-number v-model="form.storage_gib" :min="1" :step="1" :precision="0" style="width:100%" />
            </div>
          </div>
          <div v-if="selectedQuota" class="tpl-hint" style="margin-bottom: 8px">
            配额：CPU {{ cpuCores(selectedQuota.cpu) }} 核 · 内存 {{ memGiB(selectedQuota.mem) }} GiB · 可用存储 {{ gi(selectedQuota.storage - (selectedQuota.used_storage || 0)) }} GiB
          </div>
          <div v-if="cpuHint || memHint || storageHint" class="tpl-hint hint-warn" style="margin-bottom: 8px">
            {{ cpuHint || memHint || storageHint }}
          </div>
          <div class="tpl-section-title">共享内存（可选）</div>
          <div class="tpl-svc">
            <div class="tpl-svc-name shm-name">指定共享内存(shm)大小（默认 64MiB）</div>
            <el-switch v-model="form.shm_enabled" size="small" @change="onShmToggle" />
            <div class="tpl-svc-state" :style="form.shm_enabled ? '' : 'color:var(--el-text-color-secondary)'">{{ form.shm_enabled ? '● 启用' : '○ 关闭' }}</div>
            <el-input-number v-if="form.shm_enabled" v-model="form.shm_mi" :min="1" :max="shmMaxMi" :step="256" :precision="0" size="small" controls-position="right" style="width:110px" />
            <span v-if="form.shm_enabled" class="shm-unit">MiB</span>
          </div>
          <div class="tpl-section-title">共享存储（可选）</div>
          <div class="tpl-svc">
            <div class="tpl-svc-name">启用共享存储</div>
            <el-switch v-model="form.shared_enabled" size="small" @change="onSharedToggle" />
            <div class="tpl-svc-state" :style="form.shared_enabled ? '' : 'color:var(--el-text-color-secondary)'">{{ form.shared_enabled ? '● 启用' : '○ 关闭' }}</div>
          </div>
          <template v-if="form.shared_enabled">
            <div class="tpl-field tpl-single" style="margin-top: 6px">
              <div class="tpl-label">共享存储</div>
              <el-select v-model="form.shared_storage_id" placeholder="选择共享存储" style="width: 100%" @change="onSharedStorageChange">
                <el-option v-for="s in sharedStorages" :key="s.id" :label="sharedStorageLabel(s)" :value="s.id">
                  <div class="shared-storage-option">
                    <span class="shared-storage-option-name">{{ s.name }}（{{ gi(s.size_gi) }} GiB{{ s.pvc_status === 'pending' ? '，创建中' : '' }}）</span>
                    <el-tag size="small" :type="s.scope === 'unit' ? 'warning' : 'info'">{{ s.scope === 'unit' ? '团队' : '个人' }}</el-tag>
                  </div>
                </el-option>
              </el-select>
              <div v-if="!sharedStorages.length" class="tpl-hint hint-warn" style="margin-top: 6px">
                暂无共享存储，请先到「共享存储」或「共享存储(团队)」页面创建。
              </div>
            </div>
            <div class="tpl-row tpl-2col">
              <div class="tpl-field">
                <div class="tpl-label">挂载目录</div>
                <el-input v-model="form.shared_mount_path" placeholder="/mnt/data" />
              </div>
              <div class="tpl-field">
                <div class="tpl-label">挂载权限</div>
                <el-radio-group v-model="form.shared_read_only">
                  <el-radio :value="true">只读（推荐）</el-radio>
                  <el-radio :value="false" :disabled="sharedReadOnlyForced">读写</el-radio>
                </el-radio-group>
              </div>
            </div>
            <div v-if="sharedReadOnlyForced" class="tpl-hint hint-warn" style="margin-bottom: 4px">
              团队共享存储仅创建者可读写，其他成员只能只读挂载。
            </div>
            <div class="tpl-hint" style="margin-bottom: 10px">
              目录不能为 /，且不能位于 /proc、/sys、/dev、/etc 下。个人共享存储容量计入个人存储额度，团队共享存储容量计入团队存储额度，挂载不重复占用。
            </div>
          </template>
          <div class="tpl-section-title">服务与端口</div>
          <div class="tpl-svc">
            <div class="tpl-svc-name">SSH</div>
            <div class="tpl-svc-port">监听端口：{{ selectedTemplate?.ssh_port || 22 }}</div>
            <el-switch :model-value="true" disabled size="small" />
            <div class="tpl-svc-fixed">● 提供</div>
            <el-input v-model="form.root_password" type="password" show-password maxlength="64"
              placeholder="root 密码（留空自动生成）" style="flex: 1" />
          </div>
          <div v-if="selectedTemplate?.graphical !== false" class="tpl-svc">
            <div class="tpl-svc-name">noVNC</div>
            <div class="tpl-svc-port">监听端口：{{ selectedTemplate?.vnc_port || 6901 }}</div>
            <el-switch v-model="form.graphical" size="small" />
            <div class="tpl-svc-state" :style="form.graphical ? '' : 'color:var(--el-text-color-secondary)'">{{ form.graphical ? '● 提供' : '○ 不提供' }}</div>
            <el-input v-if="form.graphical" v-model="form.vnc_password" type="password" show-password maxlength="8"
              placeholder="VNC 密码（留空自动生成）" style="flex: 1" />
          </div>
          <div v-if="selectedTemplate?.coder_enabled !== false" class="tpl-svc">
            <div class="tpl-svc-name">Coder Server</div>
            <div class="tpl-svc-port">监听端口：{{ selectedTemplate?.coder_port || 6063 }}</div>
            <el-switch v-model="form.coder_enabled" size="small" />
            <div class="tpl-svc-state" :style="form.coder_enabled ? '' : 'color:var(--el-text-color-secondary)'">{{ form.coder_enabled ? '● 提供' : '○ 不提供' }}</div>
            <el-input v-if="form.coder_enabled" v-model="form.coder_password" type="password" show-password maxlength="8"
              placeholder="Coder 密码（留空自动生成）" style="flex: 1" />
          </div>
          <div v-if="selectedTemplate?.jupyter_enabled !== false" class="tpl-svc">
            <div class="tpl-svc-name">Jupyter</div>
            <div class="tpl-svc-port">监听端口：{{ selectedTemplate?.jupyter_port || 8888 }}</div>
            <el-switch v-model="form.jupyter_enabled" size="small" />
            <div class="tpl-svc-state" :style="form.jupyter_enabled ? '' : 'color:var(--el-text-color-secondary)'">{{ form.jupyter_enabled ? '● 提供' : '○ 不提供' }}</div>
            <el-input v-if="form.jupyter_enabled" v-model="form.jupyter_password" type="password" show-password maxlength="8"
              placeholder="Jupyter 密码（留空自动生成）" style="flex: 1" />
          </div>
          <div class="tpl-custom-row" v-for="s in form.customServices" :key="s.name">
            <div class="tpl-svc-name">{{ s.name }}</div>
            <div class="tpl-svc-port">监听端口：{{ s.port }}</div>
            <el-switch v-model="s.enabled" size="small" />
            <div class="tpl-svc-state" :style="s.enabled ? '' : 'color:var(--el-text-color-secondary)'">{{ s.enabled ? '● 提供' : '○ 不提供' }}</div>
            <div class="tpl-custom-desc" :title="s.description">{{ s.description || '—' }}</div>
          </div>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="createDialog = false">取消</el-button>
        <el-button type="primary" :loading="creating" :disabled="!!quotaBlocked" @click="create">创建环境</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import api from '@/api'
import { onEvent } from '@/ws'
import { useAuth } from '@/stores/auth'
import { SERVICE_PW_RE, cpuCores, memGiB, gi, validateSharedMountPath, sharedStorageLabel, defaultSharedMountPath } from '@/utils'
import EnvTable from '@/components/EnvTable.vue'

const auth = useAuth()
const envs = ref([])
const templates = ref([])
const categories = ref([])
const sharedStorages = ref([])
const ephemeralStorageMi = ref(500)
const allowEphemeral = ref(true)
const units = ref([])
const memberships = ref([])
const loading = ref(false)
const createDialog = ref(false)
const creating = ref(false)
let servicesTemplateId = null
let offEvents = null

const form = reactive({
  unit_id: null, category_id: null, template_id: null, name: '', cpu_cores: 2, mem_gib: 4, storage_gib: 10,
  root_password: '', graphical: true, vnc_password: '',
  coder_enabled: false, coder_password: '', jupyter_enabled: false, jupyter_password: '',
  shm_enabled: false, shm_mi: 1024, rootpv: true, customServices: [],
  shared_enabled: false, shared_storage_id: null, shared_mount_path: '', shared_read_only: true
})

// 主机名 = K8s Pod 名称与 headless Service 名称；非 headless Service 使用 svc-<主机名>-<kind>
const formRef = ref(null)
const HOSTNAME_RE = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
const defaultHostnameHint = computed(() => {
  let base = (auth.user?.username || 'user').toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .replace(/-+/g, '-')
  if (!base) base = 'user'
  let name = `${base}-xxxxx`
  if (name.startsWith('svc-')) name = `ws-${name.slice(4)}`
  return name
})
const rules = {
  name: [{
    validator: (rule, value, callback) => {
      const v = (value || '').trim()
      if (!v) {
        callback()
        return
      }
      if (v.length > 48) {
        callback(new Error('主机名称最长 48 个字符'))
        return
      }
      if (!HOSTNAME_RE.test(v)) {
        callback(new Error('只能使用小写字母、数字和连字符，且需以字母或数字开头结尾'))
        return
      }
      if (v.startsWith('svc-')) {
        callback(new Error('主机名称不能以 svc- 开头，该前缀保留给平台服务'))
        return
      }
      callback()
    },
    trigger: 'blur'
  }]
}

const shmMaxMi = computed(() => Math.max(1, Math.floor(Number(form.mem_gib || 0) * 512)))
watch(() => form.mem_gib, () => {
  if (form.shm_enabled && form.shm_mi > shmMaxMi.value) form.shm_mi = shmMaxMi.value
})

const usableTemplates = computed(() => (
  allowEphemeral.value ? templates.value : templates.value.filter((t) => t.rootpv)
))
const filteredTemplates = computed(() => (
  form.category_id ? usableTemplates.value.filter((t) => t.category_id === form.category_id) : usableTemplates.value
))
const selectedSharedStorage = computed(() => (
  sharedStorages.value.find((s) => s.id === form.shared_storage_id) || null
))
const sharedReadOnlyForced = computed(() => {
  const s = selectedSharedStorage.value
  return !!s && s.scope === 'unit' && s.user_id !== auth.user?.id
})
const selectedTemplate = computed(() => templates.value.find((t) => t.id === form.template_id))
const selectedQuota = computed(() => {
  if (!form.unit_id) return null
  if (auth.isAdmin) {
    const u = units.value.find((x) => x.id === form.unit_id)
    if (!u) return null
    return {
      cpu: u.cpu_milli, mem: u.mem_mi, storage: u.storage_gi,
      used_cpu: u.used_cpu_milli, used_mem: u.used_mem_mi, used_storage: u.used_storage_gi
    }
  }
  const m = memberships.value.find((x) => x.unit_id === form.unit_id)
  if (!m) return null
  return { cpu: m.cpu_milli, mem: m.mem_mi, storage: m.storage_gi, used_cpu: m.used_cpu_milli, used_mem: m.used_mem_mi, used_storage: m.used_storage_gi }
})
const quotaBlocked = computed(() => {
  const q = selectedQuota.value
  if (!q) return ''
  if (form.rootpv && (q.storage - (q.used_storage || 0)) <= 0) {
    return '全部环境的存储额度已用尽，请删除不再使用的环境或联系管理员调整上限'
  }
  return ''
})

const freeStorageGi = computed(() => {
  const q = selectedQuota.value
  return q ? Math.max(0, q.storage - (q.used_storage || 0)) : null
})
const storageHint = computed(() => {
  if (!form.rootpv || freeStorageGi.value === null) return ''
  if (Number(form.storage_gib) > freeStorageGi.value) {
    return `当前填写 ${form.storage_gib} GiB，超过可用存储 ${freeStorageGi.value} GiB，请调小容量或联系管理员提高配额`
  }
  return ''
})

const cpuHint = computed(() => {
  const q = selectedQuota.value
  if (!q) return ''
  if (Math.round(Number(form.cpu_cores) * 1000) > q.cpu) {
    return `当前填写 ${form.cpu_cores} 核，超过 CPU 配额 ${Number((q.cpu / 1000).toFixed(2))} 核，请调小或联系管理员提高配额`
  }
  return ''
})
const memHint = computed(() => {
  const q = selectedQuota.value
  if (!q) return ''
  if (Math.round(Number(form.mem_gib) * 1024) > q.mem) {
    return `当前填写 ${form.mem_gib} GiB，超过内存配额 ${Number((q.mem / 1024).toFixed(2))} GiB，请调小或联系管理员提高配额`
  }
  return ''
})

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    envs.value = await api.get('/environments')
  } finally {
    if (!silent) loading.value = false
  }
}

// 后端通过 WebSocket 推送变更信号，收到后静默刷新，不再轮询。
function refreshFromEvent() {
  if (document.visibilityState === 'visible') load(true).catch(() => {})
}

async function loadOptions() {
  const [tpls, cats] = await Promise.all([
    api.get('/templates'),
    api.get('/template-categories')
  ])
  templates.value = tpls
  categories.value = cats
  try {
    const ps = await api.get('/platform-settings')
    ephemeralStorageMi.value = Number(ps.ephemeral_storage_mi) || 500
    allowEphemeral.value = ps.allow_ephemeral !== false
  } catch {
    ephemeralStorageMi.value = 500
    allowEphemeral.value = true
  }
  if (auth.isAdmin) {
    units.value = await api.get('/admin/units')
  } else {
    const me = await auth.fetchMe()
    memberships.value = me.memberships || []
    units.value = memberships.value.map((m) => ({
      id: m.unit_id,
      name: m.unit_name,
      cpu_milli: m.cpu_milli,
      mem_mi: m.mem_mi,
      storage_gi: m.storage_gi,
      used_cpu_milli: m.used_cpu_milli,
      used_mem_mi: m.used_mem_mi,
      used_storage_gi: m.used_storage_gi
    }))
    try {
      const [personal, unitStorages] = await Promise.all([
        api.get('/shared-storages').catch(() => []),
        api.get('/unit-shared-storages').catch(() => [])
      ])
      sharedStorages.value = [...personal, ...unitStorages]
    } catch {
      sharedStorages.value = []
    }
  }
}

async function openCreate() {
  if (auth.isAdmin) {
    ElMessage.warning('平台管理员仅可查看与运维环境，新建环境请由研发团队成员操作')
    return
  }
  try {
    await loadOptions()
  } catch {
    return
  }
  if (!memberships.value.length) {
    ElMessage.warning('您还没有加入任何团队，请联系管理员')
    return
  }
  if (memberships.value.length > 1) {
    ElMessage.warning('您隶属于多个团队，系统无法自动确定所属团队，请联系管理员')
    return
  }
  form.unit_id = memberships.value[0].unit_id
  const firstCategory = categories.value.find((c) => usableTemplates.value.some((t) => t.category_id === c.id))
    || categories.value[0]
  form.category_id = firstCategory?.id ?? null
  form.template_id = usableTemplates.value.find((t) => t.category_id === form.category_id)?.id || null
  form.name = ''
  form.cpu_cores = 2
  form.mem_gib = 4
  form.storage_gib = 10
  form.root_password = ''
  form.graphical = true
  form.vnc_password = ''
  form.coder_enabled = false
  form.coder_password = ''
  form.jupyter_enabled = false
  form.jupyter_password = ''
  form.shm_enabled = false
  form.shm_mi = 1024
  form.rootpv = true
  form.customServices = []
  form.shared_enabled = false
  form.shared_storage_id = null
  form.shared_mount_path = ''
  form.shared_read_only = true
  servicesTemplateId = null
  applyTemplateDefaults()
  createDialog.value = true
}

function onCategoryChange() {
  form.template_id = filteredTemplates.value[0]?.id || null
  applyTemplateDefaults()
}

function onTemplateChange() {
  applyTemplateDefaults()
}

function onShmToggle(enabled) {
  if (enabled && (!form.shm_mi || form.shm_mi > shmMaxMi.value)) {
    form.shm_mi = Math.min(1024, shmMaxMi.value)
  }
}

function onSharedToggle(enabled) {
  if (!enabled) {
    form.shared_storage_id = null
    form.shared_mount_path = ''
    form.shared_read_only = true
    return
  }
  if (!form.shared_storage_id && sharedStorages.value.length) {
    const first = sharedStorages.value[0]
    form.shared_storage_id = first.id
    form.shared_mount_path = defaultSharedMountPath(first)
  }
  if (sharedReadOnlyForced.value) form.shared_read_only = true
}

function onSharedStorageChange(id) {
  const s = sharedStorages.value.find((x) => x.id === id)
  if (s) form.shared_mount_path = defaultSharedMountPath(s)
  if (sharedReadOnlyForced.value) form.shared_read_only = true
}

function applyTemplateDefaults() {
  const t = selectedTemplate.value
  if (!t) {
    form.customServices = []
    servicesTemplateId = null
    return
  }
  if (!allowEphemeral.value) {
    form.rootpv = true
  } else {
    if (form.rootpv && !t.rootpv) form.rootpv = false
    if (!form.rootpv && !t.ephemeral) form.rootpv = true
  }
  form.cpu_cores = Math.max(0.1, Number(t.cpu_milli) / 1000)
  form.mem_gib = Math.max(0.25, Number(t.mem_mi) / 1024)
  form.storage_gib = form.rootpv ? (Number(t.storage_gi) || 10) : 0
  // 模板不提供的服务：强制关闭且不渲染开关；提供的服务：默认开启，用户可自行关闭。
  form.graphical = t.graphical !== false
  form.coder_enabled = t.coder_enabled !== false
  form.jupyter_enabled = t.jupyter_enabled !== false
  if (!form.graphical) form.vnc_password = ''
  if (!form.coder_enabled) form.coder_password = ''
  if (!form.jupyter_enabled) form.jupyter_password = ''
  // 模板自定义服务在此只能选择是否使用；仅在更换模板时重新初始化，避免切换其它选项时丢失开关状态。
  if (servicesTemplateId !== t.id) {
    servicesTemplateId = t.id
    form.customServices = (t.services || []).map((s) => ({
      name: s.name,
      port: Number(s.port),
      description: s.description || '',
      enabled: true
    }))
  }
}

function collectServices() {
  return form.customServices.map((s) => ({ name: s.name, enabled: !!s.enabled }))
}

async function create() {
  if (formRef.value) {
    try {
      await formRef.value.validate()
    } catch {
      return
    }
  }
  if (!form.unit_id || !form.category_id || !form.template_id) {
    ElMessage.warning('请选择模板类别和模板')
    return
  }
  if (form.root_password && (form.root_password.length < 6 || form.root_password.length > 64)) {
    ElMessage.warning('root 密码长度需为 6-64 位')
    return
  }
  if (form.graphical && form.vnc_password && (form.vnc_password.length < 6 || form.vnc_password.length > 8)) {
    ElMessage.warning('VNC 密码长度需为 6-8 位')
    return
  }
  if (form.coder_enabled && form.coder_password && !SERVICE_PW_RE.test(form.coder_password)) {
    ElMessage.warning('Coder 密码需为不超过 8 位的字母或数字')
    return
  }
  if (form.jupyter_enabled && form.jupyter_password && !SERVICE_PW_RE.test(form.jupyter_password)) {
    ElMessage.warning('Jupyter 密码需为不超过 8 位的字母或数字')
    return
  }
  const cpu = Math.round(Number(form.cpu_cores) * 1000)
  const mem = Math.round(Number(form.mem_gib) * 1024)
  const shmMi = form.shm_enabled ? Math.round(Number(form.shm_mi)) : 0
  if (form.shm_enabled) {
    if (shmMi <= 0) {
      ElMessage.warning('大 SHM 大小必须大于 0 MiB')
      return
    }
    if (shmMi * 2 > mem) {
      ElMessage.warning('大 SHM 大小不能超过内存的二分之一')
      return
    }
  }
  const t = selectedTemplate.value
  if (!t) {
    ElMessage.warning('请选择容器模板')
    return
  }
  if (!form.rootpv && !allowEphemeral.value) {
    ElMessage.warning('平台未开启临时环境')
    return
  }
  if (form.rootpv && !t.rootpv) {
    ElMessage.warning('该模板不支持持久化模式')
    return
  }
  if (!form.rootpv && !t.ephemeral) {
    ElMessage.warning('该模板不支持临时模式')
    return
  }
  const rootPV = !!form.rootpv
  const storage = rootPV ? Math.round(Number(form.storage_gib)) : 0
  if (rootPV && storage <= 0) {
    ElMessage.warning('持久化模式必须配置大于 0 的存储容量')
    return
  }
  const q = selectedQuota.value
  if (q) {
    if (cpu > q.cpu || mem > q.mem) {
      ElMessage.warning('单个环境的 CPU / 内存不能超过个人资源上限')
      return
    }
    if (storage > q.storage - (q.used_storage || 0)) {
      ElMessage.warning('全部环境的存储总量将超出个人上限')
      return
    }
  }
  const services = collectServices()
  let sharedStorageID = 0
  let sharedMountPath = ''
  if (form.shared_enabled) {
    if (!form.shared_storage_id) {
      ElMessage.warning('请选择要挂载的共享存储')
      return
    }
    const msg = validateSharedMountPath(form.shared_mount_path)
    if (msg) {
      ElMessage.warning(msg)
      return
    }
    sharedStorageID = form.shared_storage_id
    sharedMountPath = form.shared_mount_path.trim()
    if (sharedReadOnlyForced.value) form.shared_read_only = true
  }
  creating.value = true
  try {
    await api.post('/environments', {
      name: form.name.trim(),
      cpu_milli: cpu,
      mem_mi: mem,
      storage_gi: storage,
      root_password: form.root_password || undefined,
      graphical: form.graphical,
      vnc_password: form.graphical ? form.vnc_password || undefined : undefined,
      coder_enabled: !!form.coder_enabled,
      coder_password: form.coder_enabled ? form.coder_password || undefined : undefined,
      jupyter_enabled: !!form.jupyter_enabled,
      jupyter_password: form.jupyter_enabled ? form.jupyter_password || undefined : undefined,
      shm_enabled: !!form.shm_enabled,
      shm_mi: shmMi,
      unit_id: form.unit_id,
      template_id: form.template_id,
      rootpv: rootPV,
      services,
      shared_storage_id: sharedStorageID,
      shared_mount_path: sharedMountPath,
      shared_read_only: !!form.shared_read_only
    })
    createDialog.value = false
    ElMessage.success('环境已创建，尚未启动；请在列表中点击「启动」后连接')
    await load()
  } finally {
    creating.value = false
  }
}

onMounted(async () => {
  await loadOptions()
  await load()
  offEvents = onEvent(['environments', 'env', 'overview'], refreshFromEvent)
})
onBeforeUnmount(() => { if (offEvents) offEvents() })
</script>

<style scoped>
.shared-storage-option { display: flex; align-items: center; justify-content: space-between; gap: 8px; width: 100%; }
.shared-storage-option-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.shared-storage-option .el-tag { flex-shrink: 0; }
.quota-hint {
  background: #f8fafc; border: 1px dashed #dbe3ee; border-radius: 8px;
  padding: 8px 12px; font-size: 12px; margin: 0 0 14px; color: #374151;
}
.unit { margin-left: 8px; color: #6b7280; font-size: 13px; }
.mem-line { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; width: 100%; }
.mem-line :deep(.el-input-number) { width: 110px; }
.shm-block {
  display: inline-flex; align-items: center; gap: 6px; margin-left: 12px; padding-left: 12px;
  border-left: 1px solid #dcdfe6;
}
.shm-block :deep(.el-input-number) { width: 120px; }
.shm-label { font-size: 13px; color: #374151; }
.shm-help { font-size: 14px; color: #6b7280; cursor: help; }
.template-desc {
  white-space: pre-line; line-height: 1.5; word-break: break-word; cursor: help;
  display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; overflow: hidden;
}

.tpl-form { padding: 2px 4px; }
.tpl-row { display: grid; gap: 16px; margin-bottom: 14px; }
.tpl-3col { grid-template-columns: repeat(3, minmax(0, 1fr)); }
.tpl-2col { grid-template-columns: repeat(2, minmax(0, 1fr)); }
.tpl-single { margin-bottom: 14px; }
.tpl-field { min-width: 0; }
.tpl-label { font-size: 13px; margin-bottom: 6px; color: var(--el-text-color-primary); }
.tpl-section-title { font-size: 13px; font-weight: 500; color: var(--el-text-color-primary); border-top: 1px solid var(--el-border-color-lighter); padding-top: 12px; margin: 8px 0 12px; }
.tpl-svc { display: flex; align-items: center; gap: 12px; padding: 5px 0; }
.tpl-svc-name { width: 110px; font-size: 13px; flex-shrink: 0; }
.tpl-svc-state, .tpl-svc-fixed { width: 56px; font-size: 12px; color: var(--el-color-primary); flex-shrink: 0; }
.shm-name { width: auto; white-space: nowrap; }
.shm-unit { font-size: 13px; color: var(--el-text-color-regular); }
.tpl-sub-title { font-size: 13px; color: var(--el-text-color-primary); margin: 14px 0 6px; }
.tpl-custom-row { display: flex; align-items: center; gap: 12px; padding: 4px 0; }
.tpl-custom-row .tpl-svc-name { width: auto; min-width: 110px; max-width: 180px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tpl-svc-port { width: 104px; font-size: 12px; color: var(--el-text-color-regular); flex-shrink: 0; white-space: nowrap; }
.tpl-custom-desc { flex: 1; min-width: 0; font-size: 12px; color: var(--el-text-color-secondary); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tpl-custom-actions { display: flex; align-items: center; gap: 12px; padding-top: 6px; }
.tpl-svc-empty { font-size: 12px; color: var(--el-text-color-secondary); }
.mode-help { margin-left: 4px; color: var(--el-text-color-secondary); vertical-align: -2px; }
.tpl-hint { font-size: 12px; color: var(--el-text-color-secondary); line-height: 1.6; }
.tpl-hint .template-desc { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; word-break: break-word; }
.hint-warn { color: #e6a23c; }
</style>