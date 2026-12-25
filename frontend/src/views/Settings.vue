<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">平台设置</h2>
        <p class="page-sub">控制平台可分配给用户与公共共享存储的总资源上限</p>
      </div>
    </div>

    <div class="panel" v-loading="loading" style="max-width: 1080px">
      <h3 class="panel-title">平台总资源</h3>
      <el-alert type="info" :closable="false" show-icon style="margin-bottom: 18px">
        集群节点可分配：CPU {{ cpuCores(overview.cluster_cpu_milli) }} 核 · 内存 {{ memGiB(overview.cluster_mem_mi) }} GiB；
        已分配：CPU {{ cpuCores(overview.allocated?.cpu_milli) }} 核 · 内存 {{ memGiB(overview.allocated?.mem_mi) }} GiB · 存储 {{ gi(overview.allocated?.storage_gi) }} GiB。
        平台上限不能低于所有用户配额与公共共享存储容量之和。
      </el-alert>
      <el-form class="settings-form" :model="form" label-width="170px" label-position="left">
        <div class="capacity-row">
          <div class="capacity-field">
            <div class="field-label">CPU 总上限</div>
            <div class="field-control">
              <el-input-number :model-value="computedCpuCores" :precision="2" :controls="false" disabled />
              <span class="unit">核</span>
            </div>
          </div>
          <div class="capacity-field capacity-slider">
            <div class="field-label">CPU 超分率</div>
            <div class="slider-control">
              <el-slider v-model="form.cpu_overcommit_ratio" :min="1" :max="5" :step="0.1" :precision="1" />
              <el-input-number v-model="form.cpu_overcommit_ratio" :min="1" :max="5" :step="0.1" :precision="1" size="small" controls-position="right" style="width: 96px" />
            </div>
          </div>
        </div>
        <div class="capacity-row">
          <div class="capacity-field">
            <div class="field-label">内存总上限</div>
            <div class="field-control">
              <el-input-number :model-value="computedMemGib" :precision="1" :controls="false" disabled />
              <span class="unit">GiB</span>
            </div>
          </div>
          <div class="capacity-field capacity-slider">
            <div class="field-label">内存超分率</div>
            <div class="slider-control">
              <el-slider v-model="form.mem_overcommit_ratio" :min="1" :max="5" :step="0.1" :precision="1" />
              <el-input-number v-model="form.mem_overcommit_ratio" :min="1" :max="5" :step="0.1" :precision="1" size="small" controls-position="right" style="width: 96px" />
            </div>
          </div>
        </div>
        <div class="small muted capacity-formula">
          当前 worker 节点 {{ workerCount }} 个；CPU 上限 = (worker 可分配 CPU 总量 - worker 数 × 2 核) × CPU 超分率，内存上限 = (worker 可分配内存总量 - worker 数 × 4 GiB) × 内存超分率。
        </div>
        <el-form-item label="存储总上限" required>
          <el-input-number v-model="form.storage_gib" :min="1" :step="10" :precision="0" />
          <span class="unit">GiB</span>
        </el-form-item>
        <el-form-item label="单环境 CPU 上限" required>
          <el-input-number v-model="form.max_env_cpu_cores" :min="0.1" :step="1" :precision="2" />
          <span class="unit">核</span>
        </el-form-item>
        <el-form-item label="单环境内存上限" required>
          <el-input-number v-model="form.max_env_mem_gib" :min="0.5" :step="1" :precision="1" />
          <span class="unit">GiB</span>
        </el-form-item>
        <el-form-item label="单环境存储上限" required>
          <el-input-number v-model="form.max_env_storage_gib" :min="1" :step="10" :precision="0" />
          <span class="unit">GiB</span>
        </el-form-item>
        <el-form-item label="允许临时环境">
          <el-switch v-model="form.allow_ephemeral" />
          <span class="small muted" style="margin-left: 10px">关闭后禁止创建临时环境，并隐藏单个临时存储上限设置</span>
        </el-form-item>
        <el-form-item v-if="form.allow_ephemeral" label="单个临时存储上限" required>
          <el-input-number v-model="form.ephemeral_storage_mi" :min="1" :step="100" :precision="0" />
          <span class="unit">MiB</span>
          <span class="small muted" style="margin-left: 10px">临时环境 Pod 使用 ephemeral-storage 限制，超额可能被强制停止</span>
        </el-form-item>
        <el-form-item label="存储类">
          <div class="storage-class-list">
            <div class="storage-class-row">
              <el-tag>{{ overview.storage_class || '-' }}</el-tag>
              <span class="small muted">科研环境 PVC 使用的 StorageClass（部署时配置）</span>
            </div>
            <div class="storage-class-row">
              <el-tag>{{ overview.shared_storage_class || '-' }}</el-tag>
              <span class="small muted">共享存储 PVC 使用的 StorageClass（部署时配置）</span>
            </div>
          </div>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="saving" @click="save">保存设置</el-button>
        </el-form-item>
      </el-form>
    </div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import api from '@/api'
import { onEvent } from '@/ws'
import { cpuCores, memGiB, gi } from '@/utils'

const loading = ref(false)
const saving = ref(false)
const overview = ref({})
const form = reactive({ cpu_cores: 8, mem_gib: 16, storage_gib: 500, cpu_overcommit_ratio: 1, mem_overcommit_ratio: 1, max_env_cpu_cores: 8, max_env_mem_gib: 16, max_env_storage_gib: 100, ephemeral_storage_mi: 500, allow_ephemeral: true })

const workerCount = computed(() => {
  if (overview.value.worker_count !== undefined) return Number(overview.value.worker_count) || 0
  return (overview.value.nodes || []).filter((n) => n.role === 'worker').length
})
const cpuBaseMilli = computed(() => Math.max(0, Number(overview.value.cluster_cpu_milli || 0) - workerCount.value * 2000))
const memBaseMi = computed(() => Math.max(0, Number(overview.value.cluster_mem_mi || 0) - workerCount.value * 4096))
const computedCpuMilli = computed(() => Math.round(cpuBaseMilli.value * (Number(form.cpu_overcommit_ratio) || 1)))
const computedMemMi = computed(() => Math.round(memBaseMi.value * (Number(form.mem_overcommit_ratio) || 1)))
const computedCpuCores = computed(() => computedCpuMilli.value / 1000)
const computedMemGib = computed(() => computedMemMi.value / 1024)

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    overview.value = await api.get('/admin/overview')
    const l = overview.value.platform_limits
    form.cpu_cores = Number(l.cpu_milli) / 1000
    form.mem_gib = Number(l.mem_mi) / 1024
    form.cpu_overcommit_ratio = Number(l.cpu_overcommit_ratio) || 1
    form.mem_overcommit_ratio = Number(l.mem_overcommit_ratio) || 1
    form.storage_gib = Number(l.storage_gi)
    form.max_env_cpu_cores = Number(l.max_env_cpu_milli) / 1000
    form.max_env_mem_gib = Number(l.max_env_mem_mi) / 1024
    form.max_env_storage_gib = Number(l.max_env_storage_gi)
    form.ephemeral_storage_mi = Number(l.ephemeral_storage_mi) || 500
    form.allow_ephemeral = l.allow_ephemeral !== false
  } finally {
    if (!silent) loading.value = false
  }
}

async function save() {
  if (computedCpuMilli.value <= 0 || computedMemMi.value <= 0) {
    ElMessage.warning('扣除工作节点预留后可分配资源不足，无法计算平台总资源上限')
    return
  }
  saving.value = true
  try {
    await api.put('/admin/settings', {
      cpu_milli: computedCpuMilli.value,
      mem_mi: computedMemMi.value,
      storage_gi: Math.round(Number(form.storage_gib)),
      cpu_overcommit_ratio: Math.round(Number(form.cpu_overcommit_ratio) * 10) / 10,
      mem_overcommit_ratio: Math.round(Number(form.mem_overcommit_ratio) * 10) / 10,
      max_env_cpu_milli: Math.round(Number(form.max_env_cpu_cores) * 1000),
      max_env_mem_mi: Math.round(Number(form.max_env_mem_gib) * 1024),
      max_env_storage_gi: Math.round(Number(form.max_env_storage_gib)),
      ephemeral_storage_mi: Math.round(Number(form.ephemeral_storage_mi)),
      allow_ephemeral: !!form.allow_ephemeral
    })
    ElMessage.success('平台资源上限已更新')
    await load()
  } finally {
    saving.value = false
  }
}

onMounted(load)
const offEvents = onEvent(['settings', 'overview'], () => {
  if (!saving.value) load(true).catch(() => {})
})
onBeforeUnmount(() => offEvents())
</script>

<style scoped>
.unit { margin-left: 8px; color: #6b7280; font-size: 13px; }
.settings-form :deep(.el-form-item__label)::before {
  content: '*';
  margin-right: 4px;
  visibility: hidden;
}
.settings-form :deep(.el-form-item.is-required:not(.is-no-asterisk) > .el-form-item__label)::before {
  visibility: visible;
  color: var(--el-color-danger);
}
.capacity-row { display: flex; gap: 16px; flex-wrap: wrap; margin-bottom: 12px; }
.capacity-field { flex: 1; min-width: 210px; }
.capacity-field.capacity-slider { flex: 1.4; }
.field-label { font-size: 14px; color: var(--el-text-color-regular); margin-bottom: 8px; font-weight: 500; }
.field-control { display: flex; align-items: center; }
.field-control :deep(.el-input-number) { width: 180px; flex: 0 0 180px; }
.slider-control { display: flex; align-items: center; gap: 12px; width: 100%; }
.slider-control :deep(.el-slider) { flex: none; width: 150px; min-width: 0; }
.capacity-formula { margin: 0 0 18px; line-height: 1.6; }
.storage-class-list { display: flex; flex-direction: column; gap: 6px; width: 100%; }
.storage-class-row { display: flex; align-items: center; gap: 10px; }
</style>