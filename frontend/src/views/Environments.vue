<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">{{ allEnvironments ? '全部科研环境' : '科研环境' }}</h2>
        <p class="page-sub">
          {{ allEnvironments ? '平台内全部科研环境，可进行查看、运维等操作' : '基于容器模板创建并管理自己的科研环境' }}
        </p>
      </div>
      <div>
        <el-button v-if="!allEnvironments" type="primary" @click="openCreate"><el-icon><Plus /></el-icon>&nbsp;新建环境</el-button>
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
            <div class="tpl-label">选择镜像</div>
            <el-cascader
              v-model="form.template_id"
              :options="templateTree"
              :props="{ expandTrigger: 'hover', emitPath: false }"
              :show-all-levels="false"
              placeholder="请选择容器模板"
              style="width: 100%"
              @change="onTemplateChange"
            >
              <template #default="{ data }">
                <el-tooltip
                  v-if="data.template"
                  placement="right"
                  effect="light"
                  :show-after="200"
                  :disabled="!data.template.description"
                >
                  <template #content>
                    <div style="max-width: 480px; max-height: 320px; overflow: auto; white-space: pre-line; line-height: 1.6; word-break: break-word;">{{ data.template.description }}</div>
                  </template>
                  <div class="tpl-cascader-option">
                    <span>{{ data.template.name }}</span>
                    <span class="tpl-cascader-tags">
                      <el-tag v-if="data.template.scope === 'personal'" size="small" type="warning">个人</el-tag>
                      <el-tag v-else size="small" type="info">平台</el-tag>
                      <el-tag v-if="data.template.rootpv" size="small" type="success">持久化</el-tag>
                      <el-tag v-if="data.template.ephemeral && allowEphemeral" size="small" type="info">临时</el-tag>
                    </span>
                  </div>
                </el-tooltip>
                <span v-else>{{ data.label }}</span>
              </template>
            </el-cascader>
            <div v-if="selectedTemplate" class="tpl-hint">
              <div class="mono" style="margin-top: 4px; word-break: break-all">镜像：{{ selectedTemplate.image_display || selectedTemplate.image }}</div>
            </div>
          </div>
          <div class="tpl-field tpl-single">
            <div class="tpl-label">主机名称</div>
            <el-form-item prop="name" style="margin-bottom: 0">
              <el-input v-model="form.name" :maxlength="maxSuffixLen" placeholder="留空自动生成">
                <template #prepend>{{ usernamePrefix }}-</template>
              </el-input>
            </el-form-item>
            <div class="tpl-hint" style="margin-top: 6px">
              最终主机名：<span class="mono">{{ fullHostname || `${usernamePrefix}-自动生成` }}</span>
            </div>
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
            <br>单环境上限：CPU {{ cpuCores(maxEnvCpuMilli) }} 核 · 内存 {{ memGiB(maxEnvMemMi) }} GiB · 存储 {{ gi(maxEnvStorageGi) }} GiB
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
                    <el-tag size="small" :type="s.scope === 'public' ? 'warning' : 'info'">{{ s.scope === 'public' ? '公共' : '个人' }}</el-tag>
                  </div>
                </el-option>
              </el-select>
              <div v-if="!sharedStorages.length" class="tpl-hint hint-warn" style="margin-top: 6px">
                暂无可用共享存储，请先到「共享存储」页面创建个人存储。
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
              公共共享存储仅创建者可读写，其他用户只能只读挂载。
            </div>
            <div class="tpl-hint" style="margin-bottom: 10px">
              目录不能为 /，且不能位于 /proc、/sys、/dev、/etc 下。个人共享存储容量计入个人存储额度，公共共享存储容量计入平台存储额度，挂载不重复占用。
            </div>
          </template>
          <div class="tpl-section-title">服务与端口</div>
          <div class="tpl-svc">
            <div class="tpl-svc-name">SSH</div>
            <div class="tpl-svc-port">监听端口：{{ selectedTemplate?.ssh_port || 22 }}</div>
            <el-switch :model-value="true" disabled size="small" />
            <div class="tpl-svc-fixed">● 使用</div>
            <el-input v-model="form.root_password" type="password" show-password maxlength="64"
              placeholder="root 密码（留空自动生成）" style="flex: 1" />
          </div>
          <div v-if="selectedTemplate?.graphical !== false" class="tpl-svc">
            <div class="tpl-svc-name">noVNC</div>
            <div class="tpl-svc-port">监听端口：{{ selectedTemplate?.vnc_port || 6901 }}</div>
            <el-switch v-model="form.graphical" size="small" />
            <div class="tpl-svc-state" :style="form.graphical ? '' : 'color:var(--el-text-color-secondary)'">{{ form.graphical ? '● 使用' : '○ 不使用' }}</div>
          </div>
          <div v-if="selectedTemplate?.coder_enabled !== false" class="tpl-svc">
            <div class="tpl-svc-name">Coder Server</div>
            <div class="tpl-svc-port">监听端口：{{ selectedTemplate?.coder_port || 6063 }}</div>
            <el-switch v-model="form.coder_enabled" size="small" />
            <div class="tpl-svc-state" :style="form.coder_enabled ? '' : 'color:var(--el-text-color-secondary)'">{{ form.coder_enabled ? '● 使用' : '○ 不使用' }}</div>
          </div>
          <div v-if="selectedTemplate?.jupyter_enabled !== false" class="tpl-svc">
            <div class="tpl-svc-name">Jupyter</div>
            <div class="tpl-svc-port">监听端口：{{ selectedTemplate?.jupyter_port || 8888 }}</div>
            <el-switch v-model="form.jupyter_enabled" size="small" />
            <div class="tpl-svc-state" :style="form.jupyter_enabled ? '' : 'color:var(--el-text-color-secondary)'">{{ form.jupyter_enabled ? '● 使用' : '○ 不使用' }}</div>
          </div>
          <div class="tpl-custom-row" v-for="s in form.customServices" :key="s.name">
            <div class="tpl-svc-name">{{ s.name }}</div>
            <div class="tpl-svc-port">监听端口：{{ s.port }}</div>
            <el-switch v-model="s.enabled" size="small" />
            <div class="tpl-svc-state" :style="s.enabled ? '' : 'color:var(--el-text-color-secondary)'">{{ s.enabled ? '● 使用' : '○ 不使用' }}</div>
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
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import api from '@/api'
import { onEvent } from '@/ws'
import { useAuth } from '@/stores/auth'
import { cpuCores, memGiB, gi, validateSharedMountPath, sharedStorageLabel, defaultSharedMountPath } from '@/utils'
import EnvTable from '@/components/EnvTable.vue'

const auth = useAuth()
const route = useRoute()
const mineOnly = computed(() => route.name === 'my-environments')
const allEnvironments = computed(() => auth.isAdmin && !mineOnly.value)
const envs = ref([])
const templates = ref([])
const categories = ref([])
const sharedStorages = ref([])
const ephemeralStorageMi = ref(500)
const allowEphemeral = ref(true)
const maxEnvCpuMilli = ref(8000)
const maxEnvMemMi = ref(16384)
const maxEnvStorageGi = ref(100)
const loading = ref(false)
const createDialog = ref(false)
const creating = ref(false)
let servicesTemplateId = null
let offEvents = null

const form = reactive({
  template_id: null, name: '', cpu_cores: 2, mem_gib: 4, storage_gib: 10,
  root_password: '', graphical: true,
  coder_enabled: false, jupyter_enabled: false,
  shm_enabled: false, shm_mi: 1024, rootpv: true, customServices: [],
  shared_enabled: false, shared_storage_id: null, shared_mount_path: '', shared_read_only: true
})

// 主机名 = K8s Pod 名称与 headless Service 名称；非 headless Service 使用 svc-<主机名>-<kind>
const formRef = ref(null)
const HOSTNAME_RE = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
const usernamePrefix = computed(() => {
  let base = (auth.user?.username || 'user').toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .replace(/-+/g, '-')
  if (base.length > 42) base = base.slice(0, 42).replace(/-+$/g, '')
  if (!base) base = 'user'
  if (base.startsWith('svc-')) base = `ws-${base.slice(4)}`
  return base
})
const maxSuffixLen = computed(() => Math.max(1, 48 - usernamePrefix.value.length - 1))
const fullHostname = computed(() => {
  const suffix = (form.name || '').trim()
  return suffix ? `${usernamePrefix.value}-${suffix}` : ''
})
const rules = {
  name: [{
    validator: (rule, value, callback) => {
      const v = (value || '').trim()
      if (!v) {
        callback()
        return
      }
      if (v.length > maxSuffixLen.value) {
        callback(new Error(`主机名称后缀最长 ${maxSuffixLen.value} 个字符`))
        return
      }
      if (!HOSTNAME_RE.test(v)) {
        callback(new Error('名称只能使用小写字母、数字和连字符，且需以字母或数字开头结尾'))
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
const templateTree = computed(() => (
  categories.value
    .map((c) => ({
      value: c.id,
      label: c.name,
      children: usableTemplates.value
        .filter((t) => t.category_id === c.id)
        .map((t) => ({ value: t.id, label: t.name, template: t }))
    }))
    .filter((c) => c.children.length > 0)
))
const selectedSharedStorage = computed(() => (
  sharedStorages.value.find((s) => s.id === form.shared_storage_id) || null
))
const sharedReadOnlyForced = computed(() => {
  const s = selectedSharedStorage.value
  return !!s && s.scope === 'public' && s.user_id !== auth.user?.id
})
const selectedTemplate = computed(() => templates.value.find((t) => t.id === form.template_id))
const selectedQuota = computed(() => {
  const u = auth.user
  if (!u) return null
  return {
    cpu: u.cpu_milli || 0,
    mem: u.mem_mi || 0,
    storage: u.storage_gi || 0,
    used_cpu: u.used_cpu_milli || 0,
    used_mem: u.used_mem_mi || 0,
    used_storage: u.used_storage_gi || 0
  }
})
const quotaBlocked = computed(() => {
  const q = selectedQuota.value
  if (!q) return ''
  if (q.cpu <= 0 && q.mem <= 0 && q.storage <= 0) {
    return '管理员尚未为您分配资源上限，请联系系统管理员'
  }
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
  if (!form.rootpv) return ''
  if (Number(form.storage_gib) > maxEnvStorageGi.value) {
    return `当前填写 ${form.storage_gib} GiB，超过单环境存储上限 ${gi(maxEnvStorageGi.value)} GiB，请调小容量`
  }
  if (freeStorageGi.value === null) return ''
  if (Number(form.storage_gib) > freeStorageGi.value) {
    return `当前填写 ${form.storage_gib} GiB，超过可用存储 ${freeStorageGi.value} GiB，请调小容量或联系管理员提高配额`
  }
  return ''
})

const cpuHint = computed(() => {
  const cpuMilli = Math.round(Number(form.cpu_cores) * 1000)
  if (cpuMilli > maxEnvCpuMilli.value) {
    return `当前填写 ${form.cpu_cores} 核，超过单环境 CPU 上限 ${cpuCores(maxEnvCpuMilli.value)} 核，请调小或联系管理员调整平台设置`
  }
  const q = selectedQuota.value
  if (!q) return ''
  if (cpuMilli > q.cpu) {
    return `当前填写 ${form.cpu_cores} 核，超过 CPU 配额 ${Number((q.cpu / 1000).toFixed(2))} 核，请调小或联系管理员提高配额`
  }
  return ''
})
const memHint = computed(() => {
  const memMi = Math.round(Number(form.mem_gib) * 1024)
  if (memMi > maxEnvMemMi.value) {
    return `当前填写 ${form.mem_gib} GiB，超过单环境内存上限 ${memGiB(maxEnvMemMi.value)} GiB，请调小或联系管理员调整平台设置`
  }
  const q = selectedQuota.value
  if (!q) return ''
  if (memMi > q.mem) {
    return `当前填写 ${form.mem_gib} GiB，超过内存配额 ${Number((q.mem / 1024).toFixed(2))} GiB，请调小或联系管理员提高配额`
  }
  return ''
})

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    envs.value = await api.get('/environments', mineOnly.value ? { params: { mine: 1 } } : undefined)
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
    maxEnvCpuMilli.value = Number(ps.max_env_cpu_milli) || 8000
    maxEnvMemMi.value = Number(ps.max_env_mem_mi) || 16384
    maxEnvStorageGi.value = Number(ps.max_env_storage_gi) || 100
  } catch {
    ephemeralStorageMi.value = 500
    allowEphemeral.value = true
    maxEnvCpuMilli.value = 8000
    maxEnvMemMi.value = 16384
    maxEnvStorageGi.value = 100
  }
  await auth.fetchMe().catch(() => {})
  try {
    const [personal, publicList] = await Promise.all([
      api.get('/shared-storages').catch(() => []),
      api.get('/public-storages').catch(() => [])
    ])
    sharedStorages.value = [...personal, ...publicList]
  } catch {
    sharedStorages.value = []
  }
}

async function openCreate() {
  try {
    await loadOptions()
  } catch {
    return
  }
  form.template_id = null
  form.name = ''
  form.cpu_cores = 2
  form.mem_gib = 4
  form.storage_gib = 10
  form.root_password = ''
  form.graphical = true
  form.coder_enabled = false
  form.jupyter_enabled = false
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
  form.cpu_cores = Math.min(Math.max(0.1, Number(t.cpu_milli) / 1000), maxEnvCpuMilli.value / 1000)
  form.mem_gib = Math.min(Math.max(0.25, Number(t.mem_mi) / 1024), maxEnvMemMi.value / 1024)
  form.storage_gib = form.rootpv ? Math.min(Number(t.storage_gi) || 10, maxEnvStorageGi.value) : 0
  // 模板不提供的服务：强制关闭且不渲染开关；提供的服务：默认开启，用户可自行关闭。
  form.graphical = t.graphical !== false
  form.coder_enabled = t.coder_enabled !== false
  form.jupyter_enabled = t.jupyter_enabled !== false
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
  if (!form.template_id) {
    ElMessage.warning('请选择容器模板')
    return
  }
  if (form.root_password && (form.root_password.length < 6 || form.root_password.length > 64)) {
    ElMessage.warning('root 密码长度需为 6-64 位')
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
  if (cpu > maxEnvCpuMilli.value) {
    ElMessage.warning(`单环境 CPU 不能超过平台单环境上限 ${cpuCores(maxEnvCpuMilli.value)} 核`)
    return
  }
  if (mem > maxEnvMemMi.value) {
    ElMessage.warning(`单环境内存不能超过平台单环境上限 ${memGiB(maxEnvMemMi.value)} GiB`)
    return
  }
  if (rootPV && storage > maxEnvStorageGi.value) {
    ElMessage.warning(`单环境存储不能超过平台单环境上限 ${gi(maxEnvStorageGi.value)} GiB`)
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
      name: fullHostname.value,
      cpu_milli: cpu,
      mem_mi: mem,
      storage_gi: storage,
      root_password: form.root_password || undefined,
      graphical: form.graphical,
      coder_enabled: !!form.coder_enabled,
      jupyter_enabled: !!form.jupyter_enabled,
      shm_enabled: !!form.shm_enabled,
      shm_mi: shmMi,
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
watch(mineOnly, () => {
  envs.value = []
  load()
})
</script>

<style scoped>
.tpl-cascader-option { display: flex; align-items: center; justify-content: space-between; gap: 12px; width: 100%; min-width: 180px; }
.tpl-cascader-tags { display: inline-flex; align-items: center; gap: 4px; flex-shrink: 0; }
.shared-storage-option { display: flex; align-items: center; justify-content: space-between; gap: 8px; width: 100%; }
.shared-storage-option-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.shared-storage-option .el-tag { flex-shrink: 0; }
.quota-hint {
  background: var(--color-surface-subtle); border: 1px dashed var(--color-border); border-radius: var(--radius-md);
  padding: 8px 12px; font-size: var(--text-xs); margin: 0 0 14px; color: var(--color-text-secondary);
}
.unit { margin-left: 8px; color: var(--color-muted); font-size: var(--text-sm); }
.mem-line { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; width: 100%; }
.mem-line :deep(.el-input-number) { width: 110px; }
.shm-block {
  display: inline-flex; align-items: center; gap: 6px; margin-left: 12px; padding-left: 12px;
  border-left: 1px solid var(--color-border);
}
.shm-block :deep(.el-input-number) { width: 120px; }
.shm-label { font-size: var(--text-sm); color: var(--color-text-secondary); }
.shm-help { font-size: var(--text-base); color: var(--color-muted); cursor: help; }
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
.tpl-label { font-size: var(--text-sm); margin-bottom: 6px; color: var(--el-text-color-primary); }
.tpl-section-title { font-size: var(--text-sm); font-weight: 500; color: var(--el-text-color-primary); border-top: 1px solid var(--el-border-color-lighter); padding-top: 12px; margin: 8px 0 12px; }
.tpl-svc { display: flex; align-items: center; gap: 12px; padding: 5px 0; }
.tpl-svc-name { width: 110px; font-size: var(--text-sm); flex-shrink: 0; }
.tpl-svc-state, .tpl-svc-fixed { width: 56px; font-size: var(--text-xs); color: var(--el-color-primary); flex-shrink: 0; }
.shm-name { width: auto; white-space: nowrap; }
.shm-unit { font-size: var(--text-sm); color: var(--el-text-color-regular); }
.tpl-sub-title { font-size: var(--text-sm); color: var(--el-text-color-primary); margin: 14px 0 6px; }
.tpl-custom-row { display: flex; align-items: center; gap: 12px; padding: 4px 0; }
.tpl-custom-row .tpl-svc-name { width: auto; min-width: 110px; max-width: 180px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tpl-svc-port { width: 104px; font-size: var(--text-xs); color: var(--el-text-color-regular); flex-shrink: 0; white-space: nowrap; }
.tpl-custom-desc { flex: 1; min-width: 0; font-size: var(--text-xs); color: var(--el-text-color-secondary); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tpl-custom-actions { display: flex; align-items: center; gap: 12px; padding-top: 6px; }
.tpl-svc-empty { font-size: var(--text-xs); color: var(--el-text-color-secondary); }
.mode-help { margin-left: 4px; color: var(--el-text-color-secondary); vertical-align: -2px; }
.tpl-hint { font-size: var(--text-xs); color: var(--el-text-color-secondary); line-height: 1.6; }
.tpl-hint .template-desc { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; word-break: break-word; }
.hint-warn { color: var(--color-warning); }
</style>