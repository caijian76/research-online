<template>
  <div>
    <el-table :data="pagedEnvs" v-loading="loading">
      <el-table-column label="主机名/模板名" min-width="190">
        <template #default="{ row }">
          <div style="font-weight: 600">{{ row.name }}</div>
          <el-tooltip v-if="row.image_display || row.image" placement="top" effect="light" :show-after="200">
            <template #content>
              <div class="tpl-image-tip mono">{{ row.image_display || row.image }}</div>
            </template>
            <div class="small muted tpl-name-hover">{{ row.template_name || '容器模板' }}</div>
          </el-tooltip>
          <div v-else class="small muted">{{ row.template_name || '容器模板' }}</div>
        </template>
      </el-table-column>
      <el-table-column label="名称/用户名" min-width="150">
        <template #default="{ row }">
          <div>{{ row.display_name || row.username }}</div>
          <div class="small muted mono">{{ row.username }}</div>
        </template>
      </el-table-column>
      <el-table-column label="规格" width="170">
        <template #default="{ row }">
          {{ cpuCores(row.cpu_milli) }} 核 / {{ memGiB(row.mem_mi) }} GiB
          <div class="small muted">{{ row.rootpv ? `存储 ${gi(row.storage_gi)} GiB` : '临时根目录' }}</div>
          <div v-if="row.shm_enabled" class="small muted">SHM {{ row.shm_mi }} MiB</div>
          <div v-if="row.shared_storage_id" class="small muted">
            共享 {{ row.shared_storage_name || row.shared_pvc_name }} → {{ row.shared_mount_path }}{{ row.shared_read_only ? '（只读）' : '（读写）' }}
          </div>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="120">
        <template #default="{ row }">
          <EnvStatusTag :status="row.status" :tip="row.status_message || row.status" />
        </template>
      </el-table-column>
      <el-table-column label="开启功能" width="200">
        <template #default="{ row }">
          <el-tag v-for="name in enabledFeatures(row)" :key="name" size="small" effect="plain"
            style="margin: 2px 4px 2px 0">{{ name }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="端口映射" width="180">
        <template #default="{ row }">
          <div v-for="p in nodePortMappings(row)" :key="portKey(p)" class="port-grid-row small">
            <span class="mono">{{ p.container_port }} → {{ p.node_port }}</span>
          </div>
          <div v-if="!nodePortMappings(row).length" class="small muted">无端口映射</div>
        </template>
      </el-table-column>
      <el-table-column label="创建时间" width="170">
        <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="170" fixed="right" class-name="env-actions-col">
        <template #default="{ row }">
          <el-button v-if="row.status === 'stopping'" link type="warning" disabled>停止中</el-button>
          <el-button v-else-if="row.desired_state === 'running' && !isStoppedStatus(row.status)" link type="danger" @click="confirmStop(row)">停止</el-button>
          <el-button v-else link type="success" @click="act(row, 'start', '正在启动')">启动</el-button>
          <el-button link type="primary" :disabled="row.status !== 'running'" @click="openConnect(row)">连接</el-button>
          <el-dropdown class="more-dropdown" trigger="click" @command="(cmd) => onMore(row, cmd)">
            <el-button link>更多<el-icon class="el-icon--right"><ArrowDown /></el-icon></el-button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="edit" :disabled="!isStoppedStatus(row.status)">编辑</el-dropdown-item>
                <el-dropdown-item command="ports">端口</el-dropdown-item>
                <el-dropdown-item command="snapshots"
                  :disabled="!row.rootpv || row.desired_state !== 'stopped' || row.status !== 'stopped'">快照</el-dropdown-item>
                <el-dropdown-item command="remove" divided>删除</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </template>
      </el-table-column>
    </el-table>
    <ListPager v-model:page="envPage" v-model:size="envPageSize" :total="envTotal" />
    <el-empty v-if="!loading && !envs.length" :description="emptyText" />

    <el-dialog v-model="editDialog" title="编辑科研环境" width="680px" destroy-on-close>
      <el-form v-if="editingRow" :model="form" label-width="0">
        <div class="tpl-form">
          <div v-if="ownerQuota" class="tpl-hint" style="background: var(--el-fill-color-light); border-radius: 6px; padding: 7px 10px; margin-bottom: 12px">
            所属用户 {{ editingRow.username }} 配额：CPU {{ cpuCores(ownerQuota.cpu) }} 核 · 内存 {{ memGiB(ownerQuota.mem) }} GiB · 可用存储 {{ gi(ownerQuota.storage - (ownerQuota.used_storage || 0)) }} GiB
          </div>
          <div class="tpl-section-title">基础信息</div>
          <div class="tpl-field tpl-single">
            <div class="tpl-label">容器模板</div>
            <div class="tpl-readonly">
              <span>{{ editingRow.template_name || '-' }}</span>
              <span class="tpl-readonly-note">创建后不可修改</span>
            </div>
          </div>
          <div class="tpl-field tpl-single">
            <div class="tpl-label">环境模式</div>
            <div class="tpl-readonly">
              <span>{{ editingRow.rootpv ? '持久化' : '临时' }}</span>
              <span class="tpl-readonly-note">创建后不可修改</span>
            </div>
          </div>
          <div class="tpl-field tpl-single">
            <div class="tpl-label">主机名称</div>
            <div class="tpl-readonly">
              <span>{{ editingRow.name }}</span>
              <span class="tpl-readonly-note">创建后不可修改</span>
            </div>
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
              <el-input-number v-model="form.storage_gib" :min="Number(editingRow.storage_gi)" :step="1" :precision="0" style="width:100%" />
            </div>
          </div>
          <div v-if="form.rootpv" class="tpl-hint" style="margin-bottom: 8px">
            存储只能增加，当前 {{ gi(editingRow.storage_gi) }} GiB · 增加后后台自动扩容 PVC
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
                <el-option v-for="s in envStorages" :key="s.id" :label="sharedStorageLabel(s)" :value="s.id">
                  <div class="shared-storage-option">
                    <span class="shared-storage-option-name">{{ s.name }}（{{ gi(s.size_gi) }} GiB{{ s.pvc_status === 'pending' ? '，创建中' : '' }}）</span>
                    <el-tag size="small" :type="s.scope === 'public' ? 'warning' : 'info'">{{ s.scope === 'public' ? '公共' : '个人' }}</el-tag>
                  </div>
                </el-option>
              </el-select>
              <div v-if="!envStorages.length" class="tpl-hint hint-warn" style="margin-top: 6px">
                该环境所属用户暂无共享存储。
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
                  <el-radio :value="false" :disabled="envSharedReadOnlyForced">读写</el-radio>
                </el-radio-group>
              </div>
            </div>
            <div v-if="envSharedReadOnlyForced" class="tpl-hint hint-warn" style="margin-bottom: 4px">
              公共共享存储仅创建者可读写，其他用户只能只读挂载。
            </div>
            <div class="tpl-hint" style="margin-bottom: 10px">
              目录不能为 /，且不能位于 /proc、/sys、/dev、/etc 下。个人共享存储容量计入个人存储额度，公共共享存储容量计入平台存储额度，挂载不重复占用。
            </div>
          </template>
          <div class="tpl-section-title">服务与端口</div>
          <div class="tpl-svc">
            <div class="tpl-svc-name">SSH</div>
            <div class="tpl-svc-port">监听端口：{{ editingRow?.ssh_port || 22 }}</div>
            <el-switch :model-value="true" disabled size="small" />
            <div class="tpl-svc-fixed">● 使用</div>
            <el-input v-model="form.root_password" type="password" show-password maxlength="64"
              placeholder="root 密码（留空保持原密码）" style="flex: 1" />
          </div>
          <div v-if="editingRow?.template_graphical !== false" class="tpl-svc">
            <div class="tpl-svc-name">noVNC</div>
            <div class="tpl-svc-port">监听端口：{{ editingRow?.vnc_port || 6901 }}</div>
            <el-switch v-model="form.graphical" size="small" />
            <div class="tpl-svc-state" :style="form.graphical ? '' : 'color:var(--el-text-color-secondary)'">{{ form.graphical ? '● 使用' : '○ 不使用' }}</div>
          </div>
          <div v-if="editingRow?.template_coder_enabled !== false" class="tpl-svc">
            <div class="tpl-svc-name">Coder Server</div>
            <div class="tpl-svc-port">监听端口：{{ editingRow?.coder_port || 6063 }}</div>
            <el-switch v-model="form.coder_enabled" size="small" />
            <div class="tpl-svc-state" :style="form.coder_enabled ? '' : 'color:var(--el-text-color-secondary)'">{{ form.coder_enabled ? '● 使用' : '○ 不使用' }}</div>
          </div>
          <div v-if="editingRow?.template_jupyter_enabled !== false" class="tpl-svc">
            <div class="tpl-svc-name">Jupyter</div>
            <div class="tpl-svc-port">监听端口：{{ editingRow?.jupyter_port || 8888 }}</div>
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
        <el-button @click="editDialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveEdit">保存修改</el-button>
      </template>
    </el-dialog>

    <EnvConnectDialog v-model="connectDialog" :env-id="connectEnvId" />
    <EnvPortsDialog v-model="portsDialog" :env-id="portsEnvId" :env="portsEnv" @changed="emit('reload')" />
    <SnapshotDialog v-model="snapshotDialog" :env="snapshotEnv" @restored="emit('reload')" />
  </div>
</template>

<script setup>
import { computed, reactive, ref, toRef, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '@/api'
import { useAuth } from '@/stores/auth'
import { cpuCores, memGiB, gi, isStoppedStatus, fmtTime, validateSharedMountPath, sharedStorageLabel, defaultSharedMountPath } from '@/utils'
import { usePagination } from '@/pagination'
import EnvStatusTag from './EnvStatusTag.vue'
import EnvConnectDialog from './EnvConnectDialog.vue'
import EnvPortsDialog from './EnvPortsDialog.vue'
import ListPager from './ListPager.vue'
import SnapshotDialog from './SnapshotDialog.vue'

const props = defineProps({
  envs: { type: Array, default: () => [] },
  loading: Boolean,
  emptyText: { type: String, default: '还没有科研环境' }
})
const emit = defineEmits(['reload'])
const { page: envPage, pageSize: envPageSize, total: envTotal, paged: pagedEnvs } = usePagination(toRef(props, 'envs'))

const auth = useAuth()
const editDialog = ref(false)
const editingRow = ref(null)
const ownerQuota = ref(null)
const saving = ref(false)
const connectDialog = ref(false)
const connectEnvId = ref(0)
const portsDialog = ref(false)
const portsEnvId = ref(0)
const portsEnv = ref(null)
const snapshotDialog = ref(false)
const snapshotEnv = ref(null)
const envStorages = ref([])
const maxEnvLimits = ref({ cpu: 8000, mem: 16384, storage: 100 })

const form = reactive({
  name: '', cpu_cores: 2, mem_gib: 4, storage_gib: 10,
  root_password: '', graphical: true,
  coder_enabled: false, jupyter_enabled: false,
  shm_enabled: false, shm_mi: 1024, rootpv: true, customServices: [],
  shared_enabled: false, shared_storage_id: null, shared_mount_path: '', shared_read_only: true
})

const shmMaxMi = computed(() => Math.max(1, Math.floor(Number(form.mem_gib || 0) * 512)))
watch(() => form.mem_gib, () => {
  if (form.shm_enabled && form.shm_mi > shmMaxMi.value) form.shm_mi = shmMaxMi.value
})
const selectedEnvStorage = computed(() => (
  envStorages.value.find((s) => s.id === form.shared_storage_id) || null
))
const envSharedReadOnlyForced = computed(() => {
  const s = selectedEnvStorage.value
  return !!s && s.scope === 'public' && s.user_id !== editingRow.value?.user_id
})

function openConnect(row) {
  connectEnvId.value = row.id
  connectDialog.value = true
}

function openPorts(row) {
  portsEnvId.value = row.id
  portsEnv.value = row
  portsDialog.value = true
}

function openSnapshots(row) {
  snapshotEnv.value = row
  snapshotDialog.value = true
}

function enabledFeatures(row) {
  const names = ['SSH']
  if (row.graphical) names.push('noVNC')
  if (row.coder_enabled) names.push('Coder')
  if (row.jupyter_enabled) names.push('Jupyter')
  for (const svc of row.services || []) {
    if (svc.enabled) names.push(svc.name)
  }
  return names
}

function nodePortMappings(row) {
  return (row.ports || []).filter((p) => p.node_port > 0)
}

function portKey(p) {
  return `${p.kind}-${p.container_port}-${p.node_port || 0}-${p.id || ''}`
}

function onMore(row, cmd) {
  if (cmd === 'edit') openEdit(row)
  else if (cmd === 'ports') openPorts(row)
  else if (cmd === 'snapshots') openSnapshots(row)
  else if (cmd === 'remove') remove(row)
}

async function loadOwnerQuota(row) {
  ownerQuota.value = null
  try {
    let u = null
    if (row.user_id === auth.user?.id) {
      await auth.fetchMe()
      u = auth.user
    } else {
      const users = await api.get('/admin/users')
      u = users.find((x) => x.id === row.user_id)
    }
    if (u) {
      ownerQuota.value = {
        cpu: u.cpu_milli, mem: u.mem_mi, storage: u.storage_gi,
        used_cpu: u.used_cpu_milli || 0, used_mem: u.used_mem_mi || 0, used_storage: u.used_storage_gi || 0
      }
    }
  } catch {}
}

async function openEdit(row) {
  if (!isStoppedStatus(row.status)) {
    ElMessage.warning('只能在环境停止后编辑')
    return
  }
  await loadOwnerQuota(row)
  try {
    envStorages.value = await api.get(`/environments/${row.id}/shared-storages`)
  } catch {
    envStorages.value = []
  }
  try {
    const ps = await api.get('/platform-settings')
    maxEnvLimits.value = {
      cpu: Number(ps.max_env_cpu_milli) || 8000,
      mem: Number(ps.max_env_mem_mi) || 16384,
      storage: Number(ps.max_env_storage_gi) || 100
    }
  } catch {
    maxEnvLimits.value = { cpu: 8000, mem: 16384, storage: 100 }
  }
  editingRow.value = row
  Object.assign(form, {
    name: row.name,
    cpu_cores: Number(row.cpu_milli) / 1000,
    mem_gib: Number(row.mem_mi) / 1024,
    storage_gib: Number(row.storage_gi || 0),
    root_password: '',
    graphical: !!row.graphical,
    coder_enabled: !!row.coder_enabled,
    jupyter_enabled: !!row.jupyter_enabled,
    shm_enabled: !!row.shm_enabled,
    shm_mi: Number(row.shm_mi) || 1024,
    rootpv: !!row.rootpv,
    customServices: (row.services || []).map((s) => ({
      name: s.name,
      port: Number(s.port),
      description: s.description || '',
      enabled: s.enabled !== false
    })),
    shared_enabled: !!row.shared_storage_id,
    shared_storage_id: row.shared_storage_id || null,
    shared_mount_path: row.shared_mount_path || '',
    shared_read_only: row.shared_storage_id ? !!row.shared_read_only : true
  })
  editDialog.value = true
}

function collectServices() {
  return form.customServices.map((s) => ({ name: s.name, enabled: !!s.enabled }))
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
  if (!form.shared_storage_id && envStorages.value.length) {
    const first = envStorages.value[0]
    form.shared_storage_id = first.id
    form.shared_mount_path = defaultSharedMountPath(first)
  }
  if (envSharedReadOnlyForced.value) form.shared_read_only = true
}

function onSharedStorageChange(id) {
  const s = envStorages.value.find((x) => x.id === id)
  if (s) form.shared_mount_path = defaultSharedMountPath(s)
  if (envSharedReadOnlyForced.value) form.shared_read_only = true
}

async function saveEdit() {
  const row = editingRow.value
  if (!row) return
  if (form.root_password && (form.root_password.length < 6 || form.root_password.length > 64)) {
    ElMessage.warning('root 密码长度需为 6-64 位')
    return
  }
  const oldStorage = Number(row.storage_gi || 0)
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
  const storage = row.rootpv ? Math.round(Number(form.storage_gib)) : 0
  if (row.rootpv && storage <= 0) {
    ElMessage.warning('持久化模式必须配置大于 0 的存储容量')
    return
  }
  if (storage < oldStorage) {
    ElMessage.warning(`存储只能增加，不能少于当前的 ${gi(oldStorage)} GiB`)
    return
  }
  if (cpu > maxEnvLimits.value.cpu) {
    ElMessage.warning(`单环境 CPU 不能超过平台单环境上限 ${cpuCores(maxEnvLimits.value.cpu)} 核`)
    return
  }
  if (mem > maxEnvLimits.value.mem) {
    ElMessage.warning(`单环境内存不能超过平台单环境上限 ${memGiB(maxEnvLimits.value.mem)} GiB`)
    return
  }
  if (row.rootpv && storage > maxEnvLimits.value.storage) {
    ElMessage.warning(`单环境存储不能超过平台单环境上限 ${gi(maxEnvLimits.value.storage)} GiB`)
    return
  }
  const q = ownerQuota.value
  if (q) {
    if (cpu > q.cpu || mem > q.mem) {
      ElMessage.warning('单个环境的 CPU / 内存不能超过个人资源上限')
      return
    }
    const otherStorage = Math.max(0, (q.used_storage || 0) - oldStorage)
    if (storage > q.storage - otherStorage) {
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
    if (envSharedReadOnlyForced.value) form.shared_read_only = true
  }
  saving.value = true
  try {
    await api.patch(`/environments/${row.id}`, {
      name: row.name,
      cpu_milli: cpu,
      mem_mi: mem,
      storage_gi: storage,
      root_password: form.root_password || undefined,
      graphical: form.graphical,
      coder_enabled: !!form.coder_enabled,
      jupyter_enabled: !!form.jupyter_enabled,
      shm_enabled: !!form.shm_enabled,
      shm_mi: shmMi,
      services,
      shared_storage_id: sharedStorageID,
      shared_mount_path: sharedMountPath,
      shared_read_only: !!form.shared_read_only
    })
    editDialog.value = false
    ElMessage.success('环境配置已更新，启动后生效')
    emit('reload')
  } finally {
    saving.value = false
  }
}

async function act(row, action, success) {
  try {
    await api.post(`/environments/${row.id}/${action}`)
    ElMessage.success(success)
  } catch {} finally {
    emit('reload')
  }
}

async function confirmStop(row) {
  const message = row.rootpv
    ? `确定停止环境「${row.name}」吗？运行中的进程将结束，根文件系统数据保留。`
    : `确定停止环境「${row.name}」吗？运行中的进程将结束，临时环境的根目录数据将被清除且无法恢复。`
  try {
    await ElMessageBox.confirm(
      message,
      '停止环境', { type: 'warning', confirmButtonText: '停止', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  row.status = 'stopping'
  row.status_message = '环境停止中...'
  await act(row, 'stop', row.rootpv ? '已停止，数据保留' : '已停止')
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(
      `确定删除环境「${row.name}」吗？${row.rootpv ? '其持久化根文件系统（PVC）也会被删除，数据不可恢复。' : ''}`,
      '删除环境', { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' }
    )
    await api.delete(`/environments/${row.id}`)
    ElMessage.success('环境已删除')
    emit('reload')
  } catch {}
}
</script>

<style scoped>
.shared-storage-option { display: flex; align-items: center; justify-content: space-between; gap: 8px; width: 100%; }
.shared-storage-option-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.shared-storage-option .el-tag { flex-shrink: 0; }
.tpl-name-hover {
  display: inline-block;
  cursor: help;
  border-bottom: 1px dashed var(--el-border-color);
}
.tpl-image-tip {
  max-width: 520px;
  word-break: break-all;
  line-height: 1.5;
}
.port-grid-row {
  line-height: 22px;
  white-space: nowrap;
}
.more-dropdown { margin-left: 8px; vertical-align: middle; }
:deep(.env-actions-col .cell) { padding-left: 8px; padding-right: 8px; }
:deep(.env-actions-col .el-button + .el-button) { margin-left: 8px; }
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
.tpl-hint { font-size: var(--text-xs); color: var(--el-text-color-secondary); line-height: 1.6; }
.tpl-readonly { background: var(--el-fill-color-light); border: 1px solid var(--el-border-color-lighter); border-radius: var(--radius-sm); padding: 7px 10px; font-size: var(--text-sm); color: var(--el-text-color-secondary); display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.tpl-readonly-note { font-size: var(--text-xs); color: var(--el-text-color-placeholder); }
</style>
