<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">{{ isPlatformView ? '平台工作台' : '我的工作台' }}</h2>
        <p class="page-sub">
          {{ isPlatformView ? '集群资源、用户配额分配与环境运行概览' : '查看个人资源配额并快速进入科研环境' }}
        </p>
      </div>
    </div>

    <template v-if="isPlatformView">
      <div class="stat-grid" v-loading="loading">
        <div class="stat-card">
          <div class="stat-icon"><Cpu /></div>
          <div class="label">CPU 已分配 / 平台上限</div>
          <div class="value">{{ cpuCores(overview.allocated?.cpu_milli) }} <span class="small muted">/ {{ cpuCores(overview.platform_limits?.cpu_milli) }} 核</span></div>
          <el-progress :percentage="pct(overview.allocated?.cpu_milli, overview.platform_limits?.cpu_milli)" :stroke-width="6" style="margin-top: 10px" />
          <div class="hint">可分配余额 {{ cpuCores(remainingCpuMilli) }} 核</div>
        </div>
        <div class="stat-card">
          <div class="stat-icon" style="color: var(--metric-mem); background: var(--metric-mem-soft)"><Coin /></div>
          <div class="label">内存 已分配 / 平台上限</div>
          <div class="value">{{ memGiB(overview.allocated?.mem_mi) }} <span class="small muted">/ {{ memGiB(overview.platform_limits?.mem_mi) }} GiB</span></div>
          <el-progress :percentage="pct(overview.allocated?.mem_mi, overview.platform_limits?.mem_mi)" :stroke-width="6" color="var(--metric-mem)" style="margin-top: 10px" />
          <div class="hint">可分配余额 {{ memGiB(remainingMemMi) }} GiB</div>
        </div>
        <div class="stat-card">
          <div class="stat-icon" style="color: var(--metric-storage); background: var(--color-success-soft)"><FolderOpened /></div>
          <div class="label">存储 已分配 / 平台上限</div>
          <div class="value">{{ gi(overview.allocated?.storage_gi) }} <span class="small muted">/ {{ gi(overview.platform_limits?.storage_gi) }} GiB</span></div>
          <el-progress :percentage="pct(overview.allocated?.storage_gi, overview.platform_limits?.storage_gi)" :stroke-width="6" color="var(--metric-storage)" style="margin-top: 10px" />
          <div class="hint">StorageClass: {{ overview.storage_class }}</div>
        </div>
        <div class="stat-card">
          <div class="stat-icon" style="color: var(--metric-users); background: var(--metric-users-soft)"><OfficeBuilding /></div>
          <div class="label">用户 / 环境</div>
          <div class="value">{{ overview.user_count || 0 }} <span class="small muted">/ {{ overview.env_count || 0 }}</span></div>
          <div class="hint">运行中环境 {{ overview.running_env_count || 0 }} 个</div>
        </div>
      </div>

      <div class="panel">
        <h3 class="panel-title">集群节点 <span class="panel-sub">共 {{ overview.nodes?.length || 0 }} 个节点</span></h3>
        <el-table :data="overview.nodes || []" size="small">
          <el-table-column prop="name" label="节点" min-width="160" />
          <el-table-column label="角色" width="130">
            <template #default="{ row }">
              <el-tag size="small" :type="row.role === 'control-plane' ? 'warning' : 'info'">{{ row.role }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <el-tag size="small" :type="row.ready ? 'success' : 'danger'">{{ row.ready ? 'Ready' : 'NotReady' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="可分配 CPU" width="150">
            <template #default="{ row }">{{ cpuCores(row.cpu_milli) }} 核</template>
          </el-table-column>
          <el-table-column label="可分配内存" width="150">
            <template #default="{ row }">{{ memGiB(row.mem_mi) }} GiB</template>
          </el-table-column>
        </el-table>
      </div>

      <div class="panel">
        <h3 class="panel-title">管理入口</h3>
        <div class="quick-grid">
          <div class="quick" @click="$router.push('/environments')">
            <el-icon><Monitor /></el-icon>
            <div><b>科研环境</b><span>查看与运维平台内全部环境</span></div>
          </div>
          <div class="quick" @click="$router.push('/users')">
            <el-icon><User /></el-icon>
            <div><b>用户管理</b><span>角色管理与个人资源配额</span></div>
          </div>
          <div class="quick" @click="$router.push('/templates')">
            <el-icon><Box /></el-icon>
            <div><b>容器模板</b><span>镜像、规格与 RootPV 配置</span></div>
          </div>
          <div class="quick" @click="$router.push('/settings')">
            <el-icon><Setting /></el-icon>
            <div><b>平台设置</b><span>平台总资源上限</span></div>
          </div>
        </div>
      </div>
    </template>

    <template v-else>
      <div class="stat-grid">
        <div class="stat-card">
          <div class="stat-icon"><Monitor /></div>
          <div class="label">我的科研环境</div>
          <div class="value">{{ envs.length }}</div>
          <div class="hint">运行中 {{ runningCount }} 个</div>
        </div>
        <div class="stat-card">
          <div class="stat-icon" style="color: var(--metric-storage); background: var(--color-success-soft)"><Coin /></div>
          <div class="label">个人资源配额</div>
          <div class="value unit-names">{{ cpuCores(auth.user?.cpu_milli) }} 核 / {{ memGiB(auth.user?.mem_mi) }} GiB</div>
          <div class="hint">存储上限 {{ gi(auth.user?.storage_gi) }} GiB · 研发人员</div>
        </div>
      </div>

      <div class="panel">
        <div class="panel-title-row">
          <h3 class="panel-title">个人资源配额</h3>
          <el-button v-if="!auth.isAdmin" type="primary" size="small" @click="$router.push('/messages?tab=requests')">申请资源</el-button>
        </div>
        <el-empty v-if="!(auth.user?.cpu_milli || auth.user?.mem_mi || auth.user?.storage_gi)" description="您暂时未分配资源配额，请点击申请资源按钮先申请资源额度" />
        <div v-else class="quota-row">
          <div class="quota-head">
            <div><b>{{ auth.user?.display_name || auth.user?.username }}</b></div>
          </div>
          <div class="quota-bars">
            <div>
              <span class="small muted">CPU 运行中 {{ cpuCores(auth.user?.used_cpu_milli) }} / {{ cpuCores(auth.user?.cpu_milli) }} 核</span>
              <el-progress :percentage="pct(auth.user?.used_cpu_milli, auth.user?.cpu_milli)" :stroke-width="6" />
            </div>
            <div>
              <span class="small muted">内存 运行中 {{ memGiB(auth.user?.used_mem_mi) }} / {{ memGiB(auth.user?.mem_mi) }} GiB</span>
              <el-progress :percentage="pct(auth.user?.used_mem_mi, auth.user?.mem_mi)" :stroke-width="6" color="var(--metric-mem)" />
            </div>
            <div>
              <span class="small muted">存储 已用 {{ gi(auth.user?.used_storage_gi) }} / {{ gi(auth.user?.storage_gi) }} GiB</span>
              <el-progress :percentage="pct(auth.user?.used_storage_gi, auth.user?.storage_gi)" :stroke-width="6" color="var(--metric-storage)" />
            </div>
          </div>
        </div>
      </div>

      <div class="panel">
        <h3 class="panel-title">最近环境</h3>
        <el-table :data="envs.slice(0, 5)" size="small">
          <el-table-column prop="name" label="名称" min-width="160" />
          <el-table-column prop="username" label="创建人" width="150" />
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <EnvStatusTag :status="row.status" />
            </template>
          </el-table-column>
          <el-table-column label="操作" width="100">
            <template #default>
              <el-button link type="primary" @click="$router.push(auth.isAdmin ? '/my-environments' : '/environments')">查看</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </template>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import api from '@/api'
import { onEvent } from '@/ws'
import { useAuth } from '@/stores/auth'
import { cpuCores, memGiB, gi, pct } from '@/utils'
import EnvStatusTag from '@/components/EnvStatusTag.vue'

const auth = useAuth()
const route = useRoute()
const isPlatformView = computed(() => route.name === 'platform-dashboard')
const loading = ref(false)
const overview = ref({})
const envs = ref([])
const runningCount = computed(() => envs.value.filter((e) => e.status === 'running').length)
const remainingCpuMilli = computed(() => Math.max(0, Number(overview.value.platform_limits?.cpu_milli || 0) - Number(overview.value.allocated?.cpu_milli || 0)))
const remainingMemMi = computed(() => Math.max(0, Number(overview.value.platform_limits?.mem_mi || 0) - Number(overview.value.allocated?.mem_mi || 0)))

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    if (isPlatformView.value) {
      overview.value = await api.get('/admin/overview')
    } else {
      await auth.fetchMe()
      envs.value = await api.get('/environments', { params: { mine: 1 } })
    }
  } finally {
    if (!silent) loading.value = false
  }
}
onMounted(load)
watch(isPlatformView, () => {
  overview.value = {}
  envs.value = []
  load()
})
const offEvents = onEvent(['overview', 'environments', 'env', 'users'], () => load(true).catch(() => {}))
onBeforeUnmount(() => offEvents())
</script>

<style scoped>
.panel-title-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.panel-title-row .panel-title { margin-bottom: 14px; }
.quick-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 12px; }
.quick {
  display: flex; gap: 12px; align-items: center; padding: 16px; border: 1px solid var(--color-border-subtle);
  border-radius: var(--radius-lg); cursor: pointer; transition: all .15s;
}
.quick:hover { border-color: var(--color-accent-border); background: var(--color-accent-soft); transform: translateY(-1px); }
.quick .el-icon {
  flex: 0 0 42px; width: 42px; height: 42px; font-size: 22px;
  color: var(--color-accent); background: var(--color-accent-soft); border-radius: 9px;
}
.quick b { display: block; font-size: var(--text-base); }
.quick span { font-size: var(--text-xs); color: var(--color-muted); }
.stat-card .value.unit-names { font-size: var(--text-lg); line-height: 1.35; word-break: break-all; }
.quota-row { border-bottom: 1px solid var(--color-border-subtle); padding: 14px 0; }
.quota-row:last-child { border-bottom: none; }
.quota-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 12px; }
.quota-bars { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 16px; }
</style>