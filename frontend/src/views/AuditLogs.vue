<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">审计日志</h2>
        <p class="page-sub">登录与平台管理操作记录，按时间倒序排列；仅平台管理员可查看</p>
      </div>
      <div class="header-actions">
        <el-button :loading="exporting" @click="exportCsv">
          <el-icon><Download /></el-icon>&nbsp;导出 CSV
        </el-button>
        <el-button type="danger" plain :loading="deleting" @click="cleanup">
          <el-icon><Delete /></el-icon>&nbsp;删除7天以前的日志
        </el-button>
      </div>
    </div>

    <div class="panel">
      <el-form :inline="true" :model="filters" class="filter-form" @submit.prevent>
        <el-form-item label="操作者">
          <el-input v-model="filters.username" placeholder="用户名，模糊匹配" clearable
            style="width: 160px" @keyup.enter="search" />
        </el-form-item>
        <el-form-item label="操作类型">
          <el-select v-model="filters.action" placeholder="全部" clearable filterable style="width: 180px">
            <el-option v-for="(label, key) in actionLabels" :key="key" :label="label" :value="key" />
          </el-select>
        </el-form-item>
        <el-form-item label="关键字">
          <el-input v-model="filters.keyword" placeholder="目标 / 详情" clearable
            style="width: 180px" @keyup.enter="search" />
        </el-form-item>
        <el-form-item label="时间范围">
          <el-date-picker v-model="dateRange" type="daterange" unlink-panels
            range-separator="至" start-placeholder="开始日期" end-placeholder="结束日期"
            :shortcuts="shortcuts" style="width: 260px" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" @click="search">查询</el-button>
          <el-button @click="reset">重置</el-button>
        </el-form-item>
      </el-form>

      <el-table :data="logs" v-loading="loading" size="small" row-key="id">
        <el-table-column prop="id" label="ID" width="80" />
        <el-table-column label="时间" width="175">
          <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="操作者" width="150">
          <template #default="{ row }">
            <div style="font-weight: 600">{{ row.username || '-' }}</div>
            <div class="small muted mono">ID {{ row.user_id }}</div>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="140">
          <template #default="{ row }">
            <el-tag size="small" :type="tagType(row.action)">{{ actionLabels[row.action] || row.action }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="目标对象" min-width="180">
          <template #default="{ row }">{{ row.target || '-' }}</template>
        </el-table-column>
        <el-table-column label="详情" min-width="220">
          <template #default="{ row }">
            <span class="mono small">{{ row.detail || '-' }}</span>
          </template>
        </el-table-column>
      </el-table>

      <div class="pager">
        <el-pagination background layout="total, sizes, prev, pager, next, jumper"
          :total="total" v-model:current-page="page" v-model:page-size="pageSize"
          :page-sizes="[20, 50, 100, 200]" @size-change="onSizeChange" @current-change="load" />
      </div>
    </div>
  </div>
</template>

<script setup>
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '@/api'
import { onEvent } from '@/ws'
import { fmtTime } from '@/utils'

const actionLabels = {
  login: '登录',
  change_password: '修改密码',
  update_platform_limits: '更新平台限额',
  create_user: '新建用户',
  update_user: '编辑用户',
  delete_user: '删除用户',
  create_template: '新建全局模板',
  update_template: '编辑模板',
  delete_template: '删除模板',
  create_personal_template: '新建个人模板',
  update_personal_template: '编辑个人模板',
  delete_personal_template: '删除个人模板',
  create_template_category: '新增模板类别',
  delete_template_category: '删除模板类别',
  reorder_template_categories: '调整模板类别顺序',
  create_environment: '新建环境',
  update_environment: '编辑环境',
  start_environment: '启动环境',
  stop_environment: '停止环境',
  delete_environment: '删除环境',
  create_snapshot: '创建快照',
  delete_snapshot: '删除快照',
  restore_snapshot: '恢复快照',
  create_env_port: '添加端口映射',
  delete_env_port: '删除端口映射',
  create_custom_image: '制作自定义镜像',
  retire_custom_image: '下架自定义镜像',
  republish_custom_image: '上架自定义镜像',
  purge_custom_image: '删除自定义镜像',
  create_shared_storage: '创建共享存储',
  update_shared_storage: '扩容共享存储',
  delete_shared_storage: '删除共享存储',
  create_public_storage: '创建公共共享存储',
  update_public_storage: '扩容公共共享存储',
  delete_public_storage: '删除公共共享存储',
  delete_audit_logs: '清理审计日志',
  help_doc_create: '新建帮助文档',
  help_doc_update: '编辑帮助文档',
  help_doc_delete: '删除帮助文档',
  help_doc_groups_reorder: '调整帮助文档分组顺序',
  help_image_upload: '上传帮助文档图片',
  help_image_delete: '删除帮助文档图片',
  message_send: '发送站内消息',
  message_read: '标记消息已读',
  message_delete: '删除站内消息',
  message_clear: '清空站内消息',
  resource_request_create: '提交资源申请',
  resource_request_review: '审批资源申请'
}

const shortcuts = [
  {
    text: '今天',
    value: () => {
      const end = new Date()
      const start = new Date()
      start.setHours(0, 0, 0, 0)
      return [start, end]
    }
  },
  {
    text: '最近 7 天',
    value: () => {
      const end = new Date()
      const start = new Date()
      start.setDate(start.getDate() - 6)
      start.setHours(0, 0, 0, 0)
      end.setHours(23, 59, 59, 999)
      return [start, end]
    }
  },
  {
    text: '最近 30 天',
    value: () => {
      const end = new Date()
      const start = new Date()
      start.setDate(start.getDate() - 29)
      start.setHours(0, 0, 0, 0)
      end.setHours(23, 59, 59, 999)
      return [start, end]
    }
  }
]

const logs = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const loading = ref(false)
const exporting = ref(false)
const deleting = ref(false)
const filters = reactive({ username: '', action: '', keyword: '' })
const dateRange = ref([])

function queryParams() {
  const params = {
    page: page.value,
    page_size: pageSize.value,
    username: filters.username,
    action: filters.action,
    keyword: filters.keyword
  }
  if (Array.isArray(dateRange.value) && dateRange.value[0] && dateRange.value[1]) {
    const from = new Date(dateRange.value[0])
    const to = new Date(dateRange.value[1])
    from.setHours(0, 0, 0, 0)
    to.setHours(23, 59, 59, 999)
    params.from = from.toISOString()
    params.to = to.toISOString()
  }
  return params
}

function tagType(action) {
  if (!action) return 'info'
  if (action.includes('delete') || action.includes('remove') || action.includes('stop')) return 'danger'
  if (action.includes('create') || action.includes('start') || action.includes('restore')) return 'success'
  if (action.includes('update') || action.includes('change')) return 'warning'
  return 'primary'
}

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    const data = await api.get('/admin/audit-logs', { params: queryParams() })
    logs.value = data.items || []
    total.value = data.total || 0
  } catch {} finally {
    if (!silent) loading.value = false
  }
}

function search() {
  page.value = 1
  load()
}

function onSizeChange() {
  page.value = 1
  load()
}

function reset() {
  Object.assign(filters, { username: '', action: '', keyword: '' })
  dateRange.value = []
  search()
}

async function exportCsv() {
  exporting.value = true
  try {
    const base = queryParams()
    delete base.page
    delete base.page_size
    const first = await api.get('/admin/audit-logs', { params: { ...base, page: 1, page_size: 500 } })
    const all = [...(first.items || [])]
    const pages = Math.ceil((first.total || 0) / 500)
    for (let p = 2; p <= pages && p <= 20; p++) {
      const data = await api.get('/admin/audit-logs', { params: { ...base, page: p, page_size: 500 } })
      all.push(...(data.items || []))
    }
    if (all.length < (first.total || 0)) {
      ElMessage.warning(`记录较多，仅导出前 ${all.length} 条，请缩小时间范围后重试`)
    }
    const esc = (v) => `"${String(v ?? '').replace(/"/g, '""')}"`
    const rows = [['ID', '时间', '操作者ID', '操作者', '操作', '目标对象', '详情']]
    for (const l of all) {
      rows.push([l.id, fmtTime(l.created_at), l.user_id, l.username, actionLabels[l.action] || l.action, l.target, l.detail])
    }
    const csv = '\uFEFF' + rows.map((r) => r.map(esc).join(',')).join('\r\n')
    const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }))
    const a = document.createElement('a')
    a.href = url
    a.download = `审计日志_${new Date().toISOString().slice(0, 10)}.csv`
    a.click()
    URL.revokeObjectURL(url)
  } catch {} finally {
    exporting.value = false
  }
}

async function cleanup() {
  deleting.value = true
  try {
    const preview = await api.delete('/admin/audit-logs', { params: { days: 7, dry_run: 1 } })
    const count = preview.count || 0
    if (!count) {
      ElMessage.info('没有 7 天以前的日志需要清理')
      return
    }
    try {
      await ElMessageBox.confirm(
        `将永久删除 ${count} 条 7 天以前的审计日志（截止时间 ${fmtTime(preview.cutoff)}）。此操作不可恢复，确定继续吗？`,
        '清理审计日志',
        {
          type: 'warning',
          confirmButtonText: '确认删除',
          cancelButtonText: '取消',
          confirmButtonClass: 'el-button--danger'
        }
      )
    } catch {
      return
    }
    const result = await api.delete('/admin/audit-logs', { params: { days: 7 } })
    ElMessage.success(`已删除 ${result.deleted} 条审计日志`)
    await load()
  } catch {} finally {
    deleting.value = false
  }
}

onMounted(load)
const offEvents = onEvent('audit', () => load(true).catch(() => {}))
onBeforeUnmount(() => offEvents())
</script>

<style scoped>
.header-actions {
  display: flex;
  gap: 8px;
}
.filter-form {
  margin-bottom: 4px;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
