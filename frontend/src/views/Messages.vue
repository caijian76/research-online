<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">消息中心</h2>
        <p class="page-sub">
          站内通知与资源申请沟通；消息已读后保留，需手动清空。未读数：<b>{{ unreadCount }}</b>
        </p>
      </div>
      <div class="header-actions">
        <el-button @click="refreshAll">刷新</el-button>
        <el-button @click="clearRead" :disabled="!hasRead">清空已读</el-button>
        <el-button type="danger" plain @click="clearAll" :disabled="!messages.length">清空全部</el-button>
      </div>
    </div>

    <el-tabs v-model="tab" @tab-change="onTabChange">
      <el-tab-pane label="收件箱" name="inbox">
        <div class="panel">
          <div v-if="!messages.length" class="empty">暂无消息</div>
          <div v-else>
            <div v-for="m in messages" :key="m.id" :data-msg-id="m.id" class="msg-row"
                 :class="{ 'msg-row--unread': !m.read_at, 'msg-row--target': m.id === targetMsgId }">
              <div class="msg-row__head">
                <span v-if="!m.read_at" class="dot" />
                <el-tag size="small" :type="categoryType(m.category)" effect="plain">{{ categoryLabel(m.category) }}</el-tag>
                <span class="msg-row__title">{{ m.title }}</span>
                <span class="msg-row__spacer" />
                <span class="msg-row__meta">{{ m.sender_name }} · {{ fmtTime(m.created_at) }}</span>
              </div>
              <div class="msg-row__body">{{ m.content }}</div>
              <div class="msg-row__foot">
                <el-button v-if="m.link" link type="primary" size="small" @click="goLink(m.link, m)">查看详情</el-button>
                <el-button v-if="!m.read_at" link type="primary" size="small" @click="markRead(m)">标为已读</el-button>
                <el-button link type="danger" size="small" @click="removeMessage(m)">删除</el-button>
              </div>
            </div>
          </div>
        </div>
      </el-tab-pane>

      <el-tab-pane :label="auth.isAdmin ? '资源申请审批' : '申请资源'" name="requests">
        <div v-if="!auth.isAdmin" class="panel">
          <h3 style="margin:0 0 14px">提交资源申请（从现有资源增加额度）</h3>
          <el-form :model="reqForm" label-width="110px" label-position="left" style="max-width: 620px">
            <el-form-item label="CPU（核）">
              <el-input-number v-model="reqForm.cpu" :min="0" :max="32" :step="1" />
            </el-form-item>
            <el-form-item label="内存（GiB）">
              <el-input-number v-model="reqForm.mem" :min="0" :max="64" :step="1" />
            </el-form-item>
            <el-form-item label="存储（GiB）">
              <el-input-number v-model="reqForm.storage" :min="0" :max="200" :step="10" />
            </el-form-item>
            <el-form-item label="GPU（GiB）">
              <el-input-number v-model="reqForm.gpu" :min="0" :max="32" :step="1" />
            </el-form-item>
            <el-form-item label="申请说明" required>
              <el-input v-model="reqForm.reason" type="textarea" :rows="3" maxlength="1000" show-word-limit
                placeholder="请说明用途与预计使用周期" />
            </el-form-item>
            <div class="request-reminder">管理员会根据实际资源情况，批准或拒绝您的申请，分配的资源以管理员实际分配为准。</div>
            <el-form-item>
              <el-button type="primary" :loading="submittingReq" @click="submitRequest">提交申请</el-button>
            </el-form-item>
          </el-form>
        </div>

        <div class="panel" style="margin-top: 16px">
          <div class="list-head">
            <h3 style="margin:0">{{ auth.isAdmin ? '全部资源申请' : '我的申请记录' }}</h3>
            <el-select v-model="reqStatus" placeholder="全部状态" clearable style="width: 140px" @change="loadRequests">
              <el-option label="待审批" value="pending" />
              <el-option label="已通过" value="approved" />
              <el-option label="已驳回" value="rejected" />
            </el-select>
          </div>
          <el-table :data="requests" v-loading="loadingRequests" style="width: 100%">
            <el-table-column prop="id" label="#" width="70" />
            <el-table-column v-if="auth.isAdmin" label="申请人" width="140">
              <template #default="{ row }">{{ row.display_name || row.username }}</template>
            </el-table-column>
            <el-table-column label="申请资源" min-width="180">
              <template #default="{ row }">
                CPU {{ cpuCores(row.cpu_milli) }} 核 / 内存 {{ memGiB(row.mem_mi) }} GiB / 存储 {{ gi(row.storage_gi) }} GiB / GPU {{ gi(row.gpu_gib) }} GiB
              </template>
            </el-table-column>
            <el-table-column prop="reason" label="说明" min-width="180" show-overflow-tooltip />
            <el-table-column label="状态" width="100">
              <template #default="{ row }">
                <el-tag :type="reqStatusType(row.status)" size="small">{{ reqStatusLabel(row.status) }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="审批备注" min-width="140" show-overflow-tooltip>
              <template #default="{ row }">{{ row.review_note || '-' }}</template>
            </el-table-column>
            <el-table-column label="时间" width="160">
              <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
            </el-table-column>
            <el-table-column v-if="auth.isAdmin" label="操作" width="240" fixed="right">
              <template #default="{ row }">
                <el-button link type="primary" size="small" @click="adjustQuota(row)">调整资源</el-button>
                <template v-if="row.status === 'pending'">
                  <el-button link type="success" size="small" @click="openReview(row, 'approved')">通过</el-button>
                  <el-button link type="danger" size="small" @click="openReview(row, 'rejected')">驳回</el-button>
                </template>
                <span v-else class="muted">{{ row.reviewed_by_name }}</span>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </el-tab-pane>

      <el-tab-pane v-if="auth.isAdmin" label="发送消息" name="send">
        <div class="panel">
          <h3 style="margin:0 0 14px">发送站内消息</h3>
          <el-form :model="sendForm" label-width="110px" style="max-width: 680px">
            <el-form-item label="接收范围">
              <el-radio-group v-model="sendForm.mode">
                <el-radio-button value="all">全体用户</el-radio-button>
                <el-radio-button value="selected">指定用户</el-radio-button>
              </el-radio-group>
            </el-form-item>
            <el-form-item v-if="sendForm.mode === 'selected'" label="选择用户">
              <el-select v-model="sendForm.recipientIds" multiple filterable placeholder="选择收件人"
                style="width: 100%">
                <el-option v-for="u in users" :key="u.id" :label="`${u.display_name || u.username} (${u.username})`"
                  :value="u.id" />
              </el-select>
            </el-form-item>
            <el-form-item label="消息类别">
              <el-select v-model="sendForm.category" style="width: 180px">
                <el-option label="通知" value="notice" />
                <el-option label="系统" value="system" />
              </el-select>
            </el-form-item>
            <el-form-item label="标题">
              <el-input v-model="sendForm.title" maxlength="100" show-word-limit placeholder="消息标题" />
            </el-form-item>
            <el-form-item label="正文">
              <el-input v-model="sendForm.content" type="textarea" :rows="5" maxlength="2000" show-word-limit
                placeholder="消息内容" />
            </el-form-item>
            <el-form-item label="跳转链接">
              <el-input v-model="sendForm.link" placeholder="可选，如 /messages 或 https://..." />
            </el-form-item>
            <el-form-item>
              <el-button type="primary" :loading="sending" @click="sendMessage">发送消息</el-button>
            </el-form-item>
          </el-form>
        </div>
      </el-tab-pane>

      <el-tab-pane v-if="auth.isAdmin" label="已发送" name="sent">
        <div class="panel">
          <el-table :data="sentBatches" v-loading="loadingSent" style="width: 100%">
            <el-table-column prop="id" label="#" width="70" />
            <el-table-column prop="title" label="标题" min-width="160" />
            <el-table-column prop="content" label="内容" min-width="220" show-overflow-tooltip />
            <el-table-column label="类别" width="100">
              <template #default="{ row }">{{ categoryLabel(row.category) }}</template>
            </el-table-column>
            <el-table-column prop="recipient_count" label="收件人数" width="100" />
            <el-table-column label="发送时间" width="160">
              <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
            </el-table-column>
          </el-table>
          <div v-if="!sentBatches.length && !loadingSent" class="empty">暂无发送记录</div>
        </div>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="reviewOpen" :title="reviewStatus === 'approved' ? '通过资源申请' : '驳回资源申请'" width="460px">
      <div v-if="reviewTarget" class="review-summary">
        申请 #{{ reviewTarget.id }} · {{ reviewTarget.display_name || reviewTarget.username }}：
        CPU {{ cpuCores(reviewTarget.cpu_milli) }} 核 / 内存 {{ memGiB(reviewTarget.mem_mi) }} GiB / 存储 {{ gi(reviewTarget.storage_gi) }} GiB / GPU {{ gi(reviewTarget.gpu_gib) }} GiB
      </div>
      <p class="review-tip">审批结果会通过站内消息通知申请人；配额需管理员在「用户管理」中手动调整，不会自动生效。</p>
      <el-input v-model="reviewNote" type="textarea" :rows="3" maxlength="1000" show-word-limit
        placeholder="审批备注（可选）" />
      <template #footer>
        <el-button @click="reviewOpen = false">取消</el-button>
        <el-button :type="reviewStatus === 'approved' ? 'success' : 'danger'" :loading="submittingReview"
          @click="submitReview">确认</el-button>
      </template>
    </el-dialog>

    <UserEditDialog ref="userDialog" @saved="onQuotaUpdated" />
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '@/api'
import { useAuth } from '@/stores/auth'
import { onEvent } from '@/ws'
import { fmtTime, cpuCores, memGiB, gi } from '@/utils'
import UserEditDialog from '@/components/UserEditDialog.vue'

const auth = useAuth()
const userDialog = ref(null)
const route = useRoute()
const router = useRouter()

const tab = ref('inbox')
const messages = ref([])
const unreadCount = ref(0)
const requests = ref([])
const reqStatus = ref('')
const users = ref([])
const sentBatches = ref([])
const loadingRequests = ref(false)
const loadingSent = ref(false)
const submittingReq = ref(false)
const sending = ref(false)
const submittingReview = ref(false)

const reqForm = ref({ cpu: 0, mem: 0, storage: 0, gpu: 0, reason: '' })
const sendForm = ref({ mode: 'all', recipientIds: [], category: 'notice', title: '', content: '', link: '' })
const reviewOpen = ref(false)
const reviewTarget = ref(null)
const reviewStatus = ref('approved')
const reviewNote = ref('')
const targetMsgId = ref(Number(route.query.msg) || 0)

const hasRead = computed(() => messages.value.some((m) => m.read_at))

function categoryLabel(c) {
  return { notice: '通知', request: '资源申请', approval: '审批结果', system: '系统' }[c] || '消息'
}
function categoryType(c) {
  return { notice: 'primary', request: 'warning', approval: 'success', system: 'info' }[c] || 'info'
}
function reqStatusLabel(s) {
  return { pending: '待审批', approved: '已通过', rejected: '已驳回' }[s] || s
}
function reqStatusType(s) {
  return { pending: 'warning', approved: 'success', rejected: 'danger' }[s] || 'info'
}

async function loadMessages(silent = true) {
  try {
    const data = await api.get('/messages', { silent })
    messages.value = data.messages || []
    unreadCount.value = data.unread_count || 0
    await locateTarget()
  } catch { /* ignore */ }
}
async function locateTarget() {
  if (!targetMsgId.value) return
  const m = messages.value.find((x) => x.id === targetMsgId.value)
  if (!m) return
  if (!m.read_at) {
    try {
      await api.patch(`/messages/${m.id}/read`, null, { silent: true })
      m.read_at = new Date().toISOString()
      unreadCount.value = Math.max(0, unreadCount.value - 1)
    } catch { /* ignore */ }
  }
  await nextTick()
  const el = document.querySelector(`.msg-row[data-msg-id="${targetMsgId.value}"]`)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'center' })
}
async function loadRequests(silent = true) {
  loadingRequests.value = true
  try {
    const url = auth.isAdmin ? '/admin/resource-requests' : '/resource-requests'
    const data = await api.get(url, { silent, params: reqStatus.value ? { status: reqStatus.value } : {} })
    requests.value = data.requests || []
  } catch { /* ignore */ } finally { loadingRequests.value = false }
}
async function loadSent(silent = true) {
  if (!auth.isAdmin) return
  loadingSent.value = true
  try {
    const data = await api.get('/admin/messages/sent', { silent })
    sentBatches.value = data.batches || []
  } catch { /* ignore */ } finally { loadingSent.value = false }
}
async function loadUsers(silent = true) {
  if (!auth.isAdmin) return
  try {
    const data = await api.get('/admin/users', { silent })
    users.value = Array.isArray(data) ? data : (data.users || [])
  } catch { /* ignore */ }
}
function refreshAll() {
  loadMessages(false)
  loadRequests(false)
  loadSent(false)
  loadUsers()
}

async function markRead(m) {
  try {
    await api.patch(`/messages/${m.id}/read`)
    m.read_at = new Date().toISOString()
    unreadCount.value = Math.max(0, unreadCount.value - 1)
  } catch (err) { ElMessage.error(err.message || '操作失败') }
}
async function removeMessage(m) {
  try {
    await api.delete(`/messages/${m.id}`)
    await loadMessages()
  } catch (err) { ElMessage.error(err.message || '删除失败') }
}
async function clearRead() {
  try {
    await ElMessageBox.confirm('将清空全部已读消息，未读消息会保留。确定继续吗？', '清空已读', { type: 'warning' })
    const data = await api.post('/messages/clear', { only_read: true })
    await loadMessages()
    ElMessage.success(`已清空 ${data.deleted} 条已读消息`)
  } catch (err) { if (err !== 'cancel' && err !== 'close') ElMessage.error(err.message || '清空失败') }
}
async function clearAll() {
  try {
    await ElMessageBox.confirm('将清空本人全部消息（含未读），此操作不可恢复。确定继续吗？', '清空全部', { type: 'warning' })
    const data = await api.post('/messages/clear', { only_read: false })
    await loadMessages()
    ElMessage.success(`已清空 ${data.deleted} 条消息`)
  } catch (err) { if (err !== 'cancel' && err !== 'close') ElMessage.error(err.message || '清空失败') }
}
function goLink(link, m) {
  if (m && !m.read_at) {
    api.patch(`/messages/${m.id}/read`).then(() => {
      m.read_at = new Date().toISOString()
      unreadCount.value = Math.max(0, unreadCount.value - 1)
    }).catch(() => { /* 静默，避免阻断跳转 */ })
  }
  if (link.startsWith('/')) {
    const [path, query] = link.split('?')
    if (path === '/messages') {
      const t = new URLSearchParams(query || '').get('tab')
      if (['inbox', 'requests', 'send', 'sent'].includes(t)) tab.value = t
    }
    router.push(link)
  } else window.open(link, '_blank', 'noopener,noreferrer')
}

async function submitRequest() {
  if (!reqForm.value.reason.trim()) { ElMessage.warning('请填写申请说明'); return }
  if (!Number(reqForm.value.cpu || 0) && !Number(reqForm.value.mem || 0) && !Number(reqForm.value.storage || 0) && !Number(reqForm.value.gpu || 0)) {
    ElMessage.warning('请至少申请一项资源'); return
  }
  submittingReq.value = true
  try {
    await api.post('/resource-requests', {
      cpu_milli: Math.round(Number(reqForm.value.cpu || 0) * 1000),
      mem_mi: Math.round(Number(reqForm.value.mem || 0) * 1024),
      storage_gi: Number(reqForm.value.storage || 0),
      gpu_gib: Number(reqForm.value.gpu || 0),
      reason: reqForm.value.reason.trim()
    })
    reqForm.value = { cpu: 0, mem: 0, storage: 0, gpu: 0, reason: '' }
    await loadRequests(false)
    ElMessage.success('申请已提交，管理员收到后将会通知您审批结果')
  } catch (err) { ElMessage.error(err.message || '提交失败') } finally { submittingReq.value = false }
}
function adjustQuota(row) {
  userDialog.value?.openEditByID(row.user_id)
}
function onQuotaUpdated() {
  loadMessages(true)
  loadRequests(true)
}
function openReview(row, status) {
  reviewTarget.value = row
  reviewStatus.value = status
  reviewNote.value = ''
  reviewOpen.value = true
}
async function submitReview() {
  submittingReview.value = true
  try {
    await api.post(`/admin/resource-requests/${reviewTarget.value.id}/review`, {
      status: reviewStatus.value,
      review_note: reviewNote.value.trim()
    })
    reviewOpen.value = false
    await loadRequests(false)
    ElMessage.success('审批完成，已通知申请人')
  } catch (err) { ElMessage.error(err.message || '审批失败') } finally { submittingReview.value = false }
}
async function sendMessage() {
  if (!sendForm.value.title.trim()) { ElMessage.warning('请填写标题'); return }
  if (sendForm.value.mode === 'selected' && !sendForm.value.recipientIds.length) {
    ElMessage.warning('请选择收件人'); return
  }
  sending.value = true
  try {
    const data = await api.post('/admin/messages', {
      recipient_ids: sendForm.value.mode === 'all' ? 'all' : sendForm.value.recipientIds,
      category: sendForm.value.category,
      title: sendForm.value.title.trim(),
      content: sendForm.value.content.trim(),
      link: sendForm.value.link.trim()
    })
    sendForm.value.title = ''
    sendForm.value.content = ''
    sendForm.value.link = ''
    await loadSent(false)
    ElMessage.success(`已发送给 ${data.sent} 位用户`)
  } catch (err) { ElMessage.error(err.message || '发送失败') } finally { sending.value = false }
}
function onTabChange(name) {
  if (name === 'requests') loadRequests(false)
  else if (name === 'send') loadUsers()
  else if (name === 'sent') loadSent(false)
}

watch(() => route.query.tab, (t) => {
  if (['inbox', 'requests', 'send', 'sent'].includes(t)) tab.value = t
}, { immediate: true })

watch(() => route.query.msg, (v) => {
  targetMsgId.value = Number(v) || 0
  if (targetMsgId.value) {
    tab.value = 'inbox'
    locateTarget()
  }
}, { immediate: true })

let offEvent = null
onMounted(async () => {
  offEvent = onEvent('messages', () => {
    loadMessages()
    loadRequests()
    loadSent()
  })
  await Promise.all([loadMessages(), loadRequests(), loadSent(), loadUsers()])
})
onBeforeUnmount(() => { if (offEvent) offEvent() })
</script>

<style scoped>
.empty { text-align: center; color: var(--color-faint); font-size: var(--text-sm); padding: var(--space-8) 0; }
.list-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 12px; }
.msg-row { padding: 14px 0; border-bottom: 1px solid var(--color-border-subtle); }
.msg-row:last-child { border-bottom: none; }
.msg-row--unread { background: var(--color-accent-soft); }
.msg-row--target { background: var(--color-accent-soft); box-shadow: inset 3px 0 0 var(--color-accent); padding-left: 12px; padding-right: 12px; margin: 0 -12px; border-radius: var(--radius-sm); }
.msg-row__head { display: flex; align-items: center; gap: 8px; }
.msg-row__title { font-size: var(--text-base); font-weight: 600; color: var(--color-text); }
.msg-row__spacer { flex: 1; }
.msg-row__meta { font-size: var(--text-xs); color: var(--color-faint); }
.msg-row__body { font-size: var(--text-sm); color: var(--color-text-secondary); white-space: pre-wrap; line-height: 1.6; margin: 8px 0 4px; }
.msg-row__foot { display: flex; justify-content: flex-end; gap: 12px; }
.dot { width: 7px; height: 7px; border-radius: 50%; background: var(--color-accent); flex: 0 0 7px; }
.review-summary { font-size: var(--text-sm); color: var(--color-text-secondary); margin-bottom: 8px; }
.review-tip { font-size: var(--text-xs); color: var(--color-muted); margin: 0 0 10px; }
.request-reminder { margin: -8px 0 16px 110px; font-size: var(--text-xs); color: var(--color-muted); line-height: 1.6; }
</style>
