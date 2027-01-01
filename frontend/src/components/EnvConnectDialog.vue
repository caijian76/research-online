<template>
  <el-dialog :model-value="modelValue" title="连接科研环境" width="720px" destroy-on-close
    :transition="{ name: 'dialog-fade', css: false }"
    @update:model-value="$emit('update:modelValue', $event)">
    <div v-if="env" v-loading="loading">
      <div class="head">
        <div>
          <div style="font-size: 16px; font-weight: 700">{{ env.name }}</div>
          <div class="small muted">
            命名空间 <span class="mono">{{ env.namespace }}</span>
          </div>
        </div>
        <div>
          <EnvStatusTag :status="env.status" :tip="env.status_message || env.status" />
        </div>
      </div>
      <el-alert v-if="env.status !== 'running'" type="warning" :closable="false" show-icon style="margin-bottom: 14px"
        :title="env.status_message || '环境尚未运行，服务可用后即可连接'" />

      <div class="conn-grid" :class="{ single: visiblePanelCount === 1 }">
        <div class="panel inner">
          <div class="conn-head">
            <h4><el-icon><Document /></el-icon> 文本界面 (SSH)</h4>
            <el-tag size="small" type="success" effect="plain">命令行</el-tag>
          </div>
          <p class="small muted">支持任意 SSH 客户端，也可在新标签页打开浏览器终端</p>
          <div class="conn-actions">
            <el-button type="primary" :disabled="env.status !== 'running'" @click="openWebSSH">
              <el-icon><TopRight /></el-icon>&nbsp;WebSSH 终端
            </el-button>
          </div>
          <div v-if="env.ssh?.command" class="code-box">
            {{ env.ssh.command }}
            <el-button class="copy" size="small" text title="复制 SSH 命令" @click="copy(env.ssh?.command)">
              <el-icon><CopyDocument /></el-icon>
            </el-button>
          </div>
          <div v-else class="small muted" style="margin: 8px 0">
            未开启外部 SSH 端口映射，可使用 WebSSH 终端；如需 SSH 访问，请在「更多 → 端口」中添加容器端口 22 的映射。
          </div>
          <div class="kv">
            <span class="muted">主机</span><span class="mono">{{ env.ssh?.host }}</span>
            <span class="muted">端口</span><span class="mono">{{ env.ssh?.port || '-' }}</span>
            <span class="muted">用户</span><span class="mono">{{ env.ssh_user }}</span>
            <span class="muted">密码</span>
            <span>
              <span class="mono">{{ showSsh ? env.ssh?.password : '••••••••' }}</span>
              <el-button link type="primary" size="small" @click="showSsh = !showSsh">{{ showSsh ? '隐藏' : '显示' }}</el-button>
              <el-button link type="primary" size="small" @click="copy(env.ssh?.password)">复制</el-button>
            </span>
          </div>
        </div>

        <div v-if="env.graphical" class="panel inner">
          <div class="conn-head">
            <h4><el-icon><Monitor /></el-icon> 图形桌面 (noVNC)</h4>
            <el-tag size="small" type="success" effect="plain">图形界面</el-tag>
          </div>
          <p class="small muted">在浏览器中打开图形桌面</p>
          <div class="conn-actions">
            <el-button type="primary" :disabled="env.status !== 'running' || !env.vnc?.url" @click="openProxy('vnc', env.vnc?.url)">
              <el-icon><TopRight /></el-icon>&nbsp;打开 noVNC 桌面
            </el-button>
          </div>
          <div class="kv">
            <span class="muted">密码</span>
            <span>
              <span class="mono">{{ showVnc ? env.vnc?.password : '••••••••' }}</span>
              <el-button link type="primary" size="small" @click="showVnc = !showVnc">{{ showVnc ? '隐藏' : '显示' }}</el-button>
              <el-button link type="primary" size="small" @click="copy(env.vnc?.password)">复制</el-button>
            </span>
          </div>
        </div>

        <div v-if="env.coder_enabled" class="panel inner">
          <div class="conn-head">
            <h4><el-icon><Document /></el-icon> Coder Server</h4>
            <el-tag size="small" type="success" effect="plain">代码环境</el-tag>
          </div>
          <p class="small muted">在浏览器打开 Coder Server</p>
          <div class="conn-actions">
            <el-button type="primary" :disabled="env.status !== 'running' || !env.coder?.url" @click="openProxy('coder', env.coder?.url)">
              <el-icon><TopRight /></el-icon>&nbsp;打开 Coder Server
            </el-button>
          </div>
          <div class="kv">
            <span class="muted">密码</span>
            <span>
              <span class="mono">{{ showCoder ? env.coder?.password : '••••••••' }}</span>
              <el-button link type="primary" size="small" @click="showCoder = !showCoder">{{ showCoder ? '隐藏' : '显示' }}</el-button>
              <el-button link type="primary" size="small" @click="copy(env.coder?.password)">复制</el-button>
            </span>
          </div>
        </div>

        <div v-if="env.jupyter_enabled" class="panel inner">
          <div class="conn-head">
            <h4><el-icon><Document /></el-icon> Jupyter</h4>
            <el-tag size="small" type="success" effect="plain">笔记本</el-tag>
          </div>
          <p class="small muted">在浏览器打开 Jupyter</p>
          <div class="conn-actions">
            <el-button type="primary" :disabled="env.status !== 'running' || !env.jupyter?.url" @click="openProxy('jupyter', env.jupyter?.url)">
              <el-icon><TopRight /></el-icon>&nbsp;打开 Jupyter
            </el-button>
          </div>
          <div class="kv">
            <span class="muted">密码</span>
            <span>
              <span class="mono">{{ showJupyter ? env.jupyter?.password : '••••••••' }}</span>
              <el-button link type="primary" size="small" @click="showJupyter = !showJupyter">{{ showJupyter ? '隐藏' : '显示' }}</el-button>
              <el-button link type="primary" size="small" @click="copy(env.jupyter?.password)">复制</el-button>
            </span>
          </div>
        </div>
      </div>

      <div class="meta">
        <span>环境 ID：{{ env.id }}</span>
        <span>模式：{{ env.rootpv ? '持久化根文件系统' : '临时' }}</span>
        <span>规格：{{ cpuCores(env.cpu_milli) }} 核 / {{ memGiB(env.mem_mi) }} GiB / {{ gi(env.storage_gi) }} GiB</span>
        <span>创建于 {{ fmtTime(env.created_at) }}</span>
      </div>
    </div>
  </el-dialog>
</template>

<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import api from '@/api'
import { onEvent } from '@/ws'
import { rememberProxyScope } from '@/proxyCookies'
import { copyText, cpuCores, memGiB, gi, fmtTime } from '@/utils'
import EnvStatusTag from './EnvStatusTag.vue'

const props = defineProps({ modelValue: Boolean, envId: Number })
const emit = defineEmits(['update:modelValue'])

const env = ref(null)
const loading = ref(false)
const showSsh = ref(false)
const showVnc = ref(false)
const showCoder = ref(false)
const showJupyter = ref(false)

// 面板数：SSH 恒定存在，其余三项按开关显示。只有 1 个面板时保持与其他卡片相同尺寸并居中。
const visiblePanelCount = computed(() => {
  if (!env.value) return 1
  return 1 + (env.value.graphical ? 1 : 0) + (env.value.coder_enabled ? 1 : 0) + (env.value.jupyter_enabled ? 1 : 0)
})

async function load(silent = false) {
  if (!props.envId) return
  if (!silent) loading.value = true
  try {
    env.value = await api.get(`/environments/${props.envId}`)
  } finally {
    if (!silent) loading.value = false
  }
}

// 环境状态/端口变化由 WebSocket 信号驱动；仅弹窗打开时静默刷新。
const offEvents = onEvent(['env', 'environments', 'ports'], () => {
  if (props.modelValue) load(true).catch(() => {})
})
onBeforeUnmount(() => offEvents())

watch(
  () => [props.modelValue, props.envId],
  ([open]) => {
    if (open) {
      showSsh.value = false
      showVnc.value = false
      showCoder.value = false
      showJupyter.value = false
      load()
    }
  }
)

async function copy(text) {
  if (!text) return
  if (await copyText(text)) ElMessage.success('已复制')
}

function closeDialog() {
  emit('update:modelValue', false)
}

async function openProxy(kind, url) {
  if (!url || !env.value?.id) return
  const target = new URL(url, window.location.origin).toString()
  const envId = env.value.id
  // 点击后先关闭弹窗，再打开新标签页。
  closeDialog()
  // 同步打开空白窗口，避免 await 之后被浏览器拦截弹窗。
  const win = window.open('about:blank', '_blank')
  try {
    await api.post(`/environments/${envId}/proxy-session/${kind}`)
    rememberProxyScope(envId, kind)
    if (win) win.location.replace(target)
    else window.open(target, '_blank', 'noopener')
  } catch (e) {
    if (win) win.close()
    ElMessage.warning(e.message || '打开失败')
  }
}

function openWebSSH() {
  const id = env.value?.id
  if (!id) return
  closeDialog()
  window.open(`/webssh/${id}`, '_blank', 'noopener')
}

defineExpose({ reload: load })
</script>

<style scoped>
.head { display: flex; align-items: flex-start; justify-content: space-between; margin-bottom: 14px; }
.conn-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; align-items: stretch; }
.conn-grid.single { grid-template-columns: 1fr 1fr; }
.conn-grid.single > .panel { grid-column: 1 / -1; width: 100%; max-width: calc(50% - 8px); justify-self: center; }
.inner { margin-bottom: 0; padding: 18px; display: flex; flex-direction: column; }
.conn-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.inner h4 { margin: 0; display: flex; align-items: center; gap: 6px; font-size: var(--text-base); font-weight: 600; }
.inner > p { margin: 8px 0 0; line-height: 1.5; min-height: 36px; }
.conn-actions { margin: 10px 0; }
.conn-actions .el-button { width: 100%; margin-left: 0; }
.code-box { margin-bottom: 0; }
.code-box .copy { color: var(--color-sidebar-muted); }
.kv { display: grid; grid-template-columns: 44px 1fr; row-gap: 8px; font-size: var(--text-sm); margin-top: 12px; align-items: center; }
.meta { display: flex; gap: 18px; flex-wrap: wrap; color: var(--color-muted); font-size: var(--text-xs); margin-top: 16px; border-top: 1px solid var(--color-border-subtle); padding-top: 12px; }
@media (max-width: 700px) { .conn-grid { grid-template-columns: 1fr; } }
</style>