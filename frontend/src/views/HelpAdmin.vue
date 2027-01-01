<template>
  <div class="help-admin">
    <div class="ha-toolbar">
      <div>
        <div class="ha-title">帮助文档管理</div>
        <div class="ha-sub">使用 Markdown 编辑平台帮助内容，保存后立即对所有登录用户生效</div>
      </div>
      <div class="ha-actions">
        <el-button @click="load">刷新</el-button>
        <el-button @click="openGroupDialog">分组排序</el-button>
        <el-button @click="openImageDialog">图片管理</el-button>
        <el-button type="primary" @click="startNew">+ 新建文档</el-button>
      </div>
    </div>

    <div class="ha-body">
      <aside class="ha-list">
        <el-input v-model="filter" placeholder="搜索标题 / 分组 / 标识" clearable size="small" />
        <div v-for="group in filteredGroups" :key="group.name" class="ha-list__group">
          <div class="ha-list__group-name">{{ group.name }}</div>
          <button v-for="doc in group.docs" :key="doc.id" type="button"
                  class="ha-list__item" :class="{ active: selected && selected.id === doc.id }"
                  @click="selectDoc(doc)">
            <span class="ha-list__item-title">{{ doc.title }}</span>
            <span class="ha-list__item-meta">
              <span>{{ doc.slug }}</span>
              <el-tag v-if="!doc.published" size="mini" type="warning" effect="plain">草稿</el-tag>
            </span>
          </button>
        </div>
        <div v-if="!filteredGroups.length" class="ha-list__empty">暂无文档</div>
      </aside>

      <section class="ha-editor">
        <div v-if="!form" class="ha-placeholder">从左侧选择一篇文档，或点击「新建文档」</div>
        <template v-else>
          <div class="ha-form">
            <el-row :gutter="12">
              <el-col :span="10">
                <div class="ha-field"><label>文档标题</label><el-input v-model="form.title" placeholder="如：快速开始" /></div>
              </el-col>
              <el-col :span="7">
                <div class="ha-field"><label>文档标识（slug）</label><el-input v-model="form.slug" placeholder="quick-start" /></div>
              </el-col>
              <el-col :span="7">
                <div class="ha-field"><label>侧栏分组</label><el-input v-model="form.group_name" placeholder="使用指南" /></div>
              </el-col>
            </el-row>
            <el-row :gutter="12">
              <el-col :span="6">
                <div class="ha-field"><label>排序值</label><el-input-number v-model="form.sort" :min="-10000" :max="10000" controls-position="right" style="width:100%" /></div>
              </el-col>
              <el-col :span="18">
                <div class="ha-field ha-field--switch">
                  <label>发布状态</label>
                  <el-switch v-model="form.published" active-text="已发布（登录用户可见）" inactive-text="草稿（仅管理员可见）" />
                  <span v-if="form.updated_by_name" class="ha-updated">最近由 {{ form.updated_by_name }} 更新</span>
                </div>
              </el-col>
            </el-row>
          </div>

          <div class="ha-editor-bar">
            <div class="ha-mode">
              <el-radio-group v-model="mode" size="small">
                <el-radio-button value="edit">编辑 Markdown</el-radio-button>
                <el-radio-button value="split">分屏预览</el-radio-button>
                <el-radio-button value="preview">仅预览</el-radio-button>
              </el-radio-group>
              <el-tag v-if="isDirty" size="small" type="warning" effect="plain">未保存</el-tag>
              <span class="ha-size">内容 {{ contentBytes }} / 512 KB</span>
            </div>
            <div class="ha-editor-actions">
              <input ref="imageInput" type="file" accept="image/png,image/jpeg,image/webp,image/gif" hidden @change="onImageFile">
              <el-button size="small" :loading="uploading" @click="imageInput?.click()">上传图片</el-button>
              <el-button v-if="selected" type="danger" plain size="small" @click="removeDoc">删除</el-button>
              <el-button type="primary" size="small" :loading="saving" @click="saveDoc">保存</el-button>
            </div>
          </div>

          <div class="ha-panes" :class="'ha-panes--' + mode">
            <textarea v-if="mode !== 'preview'" v-model="form.content" class="ha-textarea"
                      spellcheck="false" placeholder="在此输入 Markdown 内容…（可粘贴或拖拽图片）"
                      @paste="onPaste" @drop="onDrop" @dragover.prevent></textarea>
            <div v-if="mode !== 'edit'" class="ha-preview md-body" v-html="previewHtml"></div>
          </div>
        </template>
      </section>
    </div>

    <el-dialog v-model="groupDialog" title="侧栏分组排序" width="440px">
      <div class="ha-group-tip">调整顺序后，帮助页左侧目录与管理后台列表将同步更新。</div>
      <div v-for="(name, idx) in groupNames" :key="name" class="ha-group-row">
        <span class="ha-group-name">{{ name }}</span>
        <div class="ha-group-btns">
          <el-button size="small" :disabled="idx === 0" @click="moveGroup(idx, -1)">上移</el-button>
          <el-button size="small" :disabled="idx === groupNames.length - 1" @click="moveGroup(idx, 1)">下移</el-button>
        </div>
      </div>
      <template #footer>
        <el-button @click="groupDialog = false">取消</el-button>
        <el-button type="primary" :loading="savingGroups" @click="saveGroupOrder">保存顺序</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="imageDialog" title="帮助文档图片管理" width="780px" top="6vh">
      <div class="ha-img-tip">图片存于数据库并按 sha256 去重；仅可删除未被任何帮助文档引用的图片。</div>
      <el-table :data="assets" v-loading="assetsLoading" size="small" max-height="440">
        <el-table-column label="预览" width="88">
          <template #default="{ row }">
            <img class="ha-img-thumb" :src="'/api/help/assets/' + row.filename" :alt="row.filename">
          </template>
        </el-table-column>
        <el-table-column label="文件名" min-width="200">
          <template #default="{ row }"><span class="small mono" :title="row.filename">{{ row.filename }}</span></template>
        </el-table-column>
        <el-table-column label="大小" width="100">
          <template #default="{ row }">{{ fmtSize(row.size_bytes) }}</template>
        </el-table-column>
        <el-table-column label="上传人" width="120">
          <template #default="{ row }">{{ row.uploaded_by_name || '-' }}</template>
        </el-table-column>
        <el-table-column label="上传时间" width="165">
          <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="引用状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="isAssetUsed(row.filename) ? 'info' : 'success'">
              {{ isAssetUsed(row.filename) ? '已引用' : '未使用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="90">
          <template #default="{ row }">
            <el-button size="small" type="danger" plain :disabled="isAssetUsed(row.filename)"
                       @click="removeAsset(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <div class="ha-img-summary">
        共 {{ assets.length }} 张图片，占用 {{ fmtSize(totalAssetBytes) }}，其中 {{ unusedAssets.length }} 张未使用
      </div>
      <template #footer>
        <el-button :disabled="!unusedAssets.length" type="danger" plain :loading="cleaning"
                   @click="cleanupUnusedAssets">清理全部未使用图片（{{ unusedAssets.length }}）</el-button>
        <el-button @click="imageDialog = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '@/api'
import { renderHelpMarkdown } from '@/helpMarkdown'
import { fmtTime } from '@/utils'
import { onEvent } from '@/ws'

const docs = ref([])
const selected = ref(null)
const form = ref(null)
const filter = ref('')
const mode = ref('split')
const saving = ref(false)
const baseline = ref(null)
const dirtyFields = ['slug', 'title', 'group_name', 'sort', 'content', 'published']
const isDirty = computed(() => {
  if (!form.value) return false
  if (!baseline.value) return true
  return dirtyFields.some((k) => form.value[k] !== baseline.value[k])
})
const groupOrder = ref([])
const groupDialog = ref(false)
const groupNames = ref([])
const savingGroups = ref(false)
const imageInput = ref(null)
const uploading = ref(false)
const imageDialog = ref(false)
const assets = ref([])
const assetsLoading = ref(false)
const cleaning = ref(false)
let offEvent = null

const filteredGroups = computed(() => {
  const q = filter.value.trim().toLowerCase()
  const map = new Map()
  for (const doc of docs.value) {
    if (q && !((doc.title || '').toLowerCase().includes(q) ||
      (doc.group_name || '').toLowerCase().includes(q) ||
      (doc.slug || '').toLowerCase().includes(q))) continue
    const name = doc.group_name || '其他'
    if (!map.has(name)) map.set(name, [])
    map.get(name).push(doc)
  }
  const ordered = []
  for (const name of groupOrder.value) {
    if (map.has(name)) { ordered.push({ name, docs: map.get(name) }); map.delete(name) }
  }
  for (const [name, list] of map) ordered.push({ name, docs: list })
  return ordered
})

const contentBytes = computed(() => new Blob([form.value?.content || '']).size)
const previewHtml = computed(() => renderHelpMarkdown(form.value?.content || ''))
const allDocContent = computed(() => docs.value.map((d) => d.content || '').join('\n'))
const unusedAssets = computed(() => assets.value.filter((a) => !isAssetUsed(a.filename)))
const totalAssetBytes = computed(() => assets.value.reduce((s, a) => s + (a.size_bytes || 0), 0))

function isAssetUsed(filename) {
  return !!filename && allDocContent.value.includes(filename)
}

function fmtSize(bytes) {
  const n = Number(bytes) || 0
  if (n < 1024) return n + ' B'
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB'
  return (n / 1024 / 1024).toFixed(2) + ' MB'
}

async function loadAssets() {
  assetsLoading.value = true
  try {
    const data = await api.get('/admin/help/images', { silent: true })
    assets.value = data.assets || []
  } catch (err) {
    ElMessage.error(err.message || '加载图片列表失败')
  } finally {
    assetsLoading.value = false
  }
}

function openImageDialog() {
  imageDialog.value = true
  loadAssets()
}

async function removeAsset(row) {
  if (isAssetUsed(row.filename)) return
  try {
    await ElMessageBox.confirm(`确定删除图片「${row.filename}」吗？此操作不可恢复。`, '确认删除', {
      type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消'
    })
  } catch { return }
  try {
    await api.delete(`/admin/help/images/${row.id}`)
    ElMessage.success('图片已删除')
  } catch (err) {
    ElMessage.error(err.message || '删除失败')
  }
  await loadAssets()
}

async function cleanupUnusedAssets() {
  const targets = unusedAssets.value
  if (!targets.length) return
  const size = targets.reduce((s, a) => s + (a.size_bytes || 0), 0)
  try {
    await ElMessageBox.confirm(
      `将删除 ${targets.length} 张未被任何文档引用的图片，共 ${fmtSize(size)}。此操作不可恢复，确定继续吗？`,
      '清理未使用图片',
      { type: 'warning', confirmButtonText: '确认清理', cancelButtonText: '取消' }
    )
  } catch { return }
  cleaning.value = true
  let deleted = 0
  let failed = 0
  try {
    for (const a of targets) {
      try {
        await api.delete(`/admin/help/images/${a.id}`, { silent: true })
        deleted++
      } catch {
        failed++
      }
    }
    if (failed) ElMessage.warning(`已删除 ${deleted} 张，${failed} 张删除失败（可能刚被引用）`)
    else ElMessage.success(`已清理 ${deleted} 张未使用图片`)
    await loadAssets()
  } finally {
    cleaning.value = false
  }
}

function toForm(doc) {
  return {
    id: doc.id,
    slug: doc.slug,
    title: doc.title,
    group_name: doc.group_name,
    sort: doc.sort,
    content: doc.content,
    published: doc.published,
    updated_by_name: doc.updated_by_name || ''
  }
}

function applyForm(doc) {
  selected.value = doc
  form.value = toForm(doc)
  baseline.value = toForm(doc)
}

async function load(silent = false) {
  try {
    const data = await api.get('/admin/help/docs', { silent })
    docs.value = data.docs || []
    groupOrder.value = (data.groups || []).map((g) => g.name)
    if (!selected.value && docs.value.length && !isDirty.value) {
      const first = filteredGroups.value[0]?.docs[0] || docs.value[0]
      applyForm(first)
    }
    if (selected.value) {
      const fresh = docs.value.find((d) => d.id === selected.value.id)
      if (fresh && !isDirty.value) applyForm(fresh)
    }
  } catch (err) {
    if (!silent) ElMessage.error(err.message || '加载帮助文档失败')
  }
}

function openGroupDialog() {
  const names = new Set()
  for (const d of docs.value) names.add(d.group_name || '其他')
  const ordered = []
  for (const n of groupOrder.value) if (names.has(n)) { ordered.push(n); names.delete(n) }
  groupNames.value = ordered.concat(Array.from(names))
  groupDialog.value = true
}

function moveGroup(idx, delta) {
  const target = idx + delta
  if (target < 0 || target >= groupNames.value.length) return
  const arr = groupNames.value.slice()
  const [item] = arr.splice(idx, 1)
  arr.splice(target, 0, item)
  groupNames.value = arr
}

async function saveGroupOrder() {
  savingGroups.value = true
  try {
    await api.put('/admin/help/groups/order', { names: groupNames.value })
    ElMessage.success('分组顺序已保存')
    groupDialog.value = false
    await load(true)
  } catch (err) {
    ElMessage.error(err.message || '保存分组顺序失败')
  } finally {
    savingGroups.value = false
  }
}

function insertAtCursor(text) {
  const el = document.querySelector('.ha-textarea')
  if (!el) { form.value.content += '\n' + text; return }
  const start = el.selectionStart ?? form.value.content.length
  const end = el.selectionEnd ?? start
  form.value.content = form.value.content.slice(0, start) + text + form.value.content.slice(end)
  nextTick(() => { el.focus(); el.setSelectionRange(start + text.length, start + text.length) })
}

async function uploadImage(file) {
  if (!file || !form.value) return
  if (file.size > 5 * 1024 * 1024) { ElMessage.error('图片不能超过 5MB'); return }
  const fd = new FormData()
  fd.append('file', file)
  uploading.value = true
  try {
    const data = await api.post('/admin/help/images', fd)
    const alt = (file.name || '图片').replace(/\.[^.]+$/, '')
    insertAtCursor(`![${alt}](${data.url})`)
    if (imageDialog.value) loadAssets()
    ElMessage.success('图片已上传并插入')
  } catch (err) {
    ElMessage.error(err.message || '上传图片失败')
  } finally {
    uploading.value = false
  }
}

function onImageFile(e) {
  const file = e.target.files?.[0]
  uploadImage(file)
  e.target.value = ''
}

function onPaste(e) {
  const items = e.clipboardData?.items
  if (!items) return
  for (const item of items) {
    if (item.type.startsWith('image/')) {
      e.preventDefault()
      uploadImage(item.getAsFile())
      return
    }
  }
}

function onDrop(e) {
  const file = e.dataTransfer?.files?.[0]
  if (file && file.type.startsWith('image/')) {
    e.preventDefault()
    uploadImage(file)
  }
}

async function confirmLeave() {
  if (!form.value || !isDirty.value) return true
  try {
    await ElMessageBox.confirm('当前文档有未保存的修改，是否保存后再切换？', '未保存的修改', {
      distinguishCancelAndClose: true,
      confirmButtonText: '保存并切换',
      cancelButtonText: '放弃修改',
      type: 'warning'
    })
    return await saveDoc()
  } catch (action) {
    if (action === 'cancel') return true
    return false
  }
}

async function selectDoc(doc) {
  if (!(await confirmLeave())) return
  applyForm(doc)
}

async function startNew() {
  if (!(await confirmLeave())) return
  selected.value = null
  form.value = {
    id: null,
    slug: '',
    title: '',
    group_name: '使用指南',
    sort: 100,
    content: '# 新建文档\n\n在此编写内容…\n',
    published: true,
    updated_by_name: ''
  }
  baseline.value = null
}

async function saveDoc() {
  if (!form.value) return false
  if (contentBytes.value > 512 * 1024) {
    ElMessage.error('文档内容不能超过 512KB')
    return false
  }
  saving.value = true
  try {
    const payload = {
      slug: form.value.slug,
      title: form.value.title,
      group_name: form.value.group_name,
      sort: form.value.sort,
      content: form.value.content,
      published: form.value.published
    }
    const url = selected.value ? `/admin/help/docs/${selected.value.id}` : '/admin/help/docs'
    const method = selected.value ? 'patch' : 'post'
    const data = await api[method](url, payload)
    applyForm(data.doc)
    await load(true)
    ElMessage.success('已保存，帮助页面已同步更新')
    return true
  } catch (err) {
    ElMessage.error(err.message || '保存失败')
    return false
  } finally {
    saving.value = false
  }
}

async function removeDoc() {
  if (!selected.value) return
  try {
    await ElMessageBox.confirm(`确定删除文档「${selected.value.title}」吗？此操作不可撤销。`, '确认删除', {
      type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消'
    })
  } catch { return }
  try {
    await api.delete(`/admin/help/docs/${selected.value.id}`)
    ElMessage.success('已删除')
    selected.value = null
    form.value = null
    baseline.value = null
    await load(true)
  } catch (err) {
    ElMessage.error(err.message || '删除失败')
  }
}

onMounted(() => {
  load()
  offEvent = onEvent('help', () => {
    if (isDirty.value) ElMessage.info('帮助文档已被其他管理员更新，请刷新查看')
    else load(true)
  })
})

onBeforeUnmount(() => {
  if (offEvent) offEvent()
})
</script>

<style scoped>
.help-admin { padding: 24px; max-width: 1600px; }
.ha-toolbar { display: flex; justify-content: space-between; align-items: center; gap: 16px; margin-bottom: 20px; }
.ha-title { font-size: var(--text-lg); font-weight: 600; color: var(--color-text); }
.ha-sub { font-size: var(--text-sm); color: var(--color-muted); margin-top: 4px; }
.ha-actions { display: flex; gap: 10px; }
.ha-body { display: grid; grid-template-columns: 280px minmax(0, 1fr); gap: 18px; align-items: start; }
.ha-list { background: var(--white); border: 1px solid var(--color-border); border-radius: var(--radius-md); padding: 12px; max-height: calc(100vh - 180px); overflow-y: auto; }
.ha-list__group { margin-top: 14px; }
.ha-list__group-name { font-size: var(--text-xs); font-weight: 600; color: var(--color-muted); padding: 0 6px 6px; }
.ha-list__item { display: flex; flex-direction: column; width: 100%; text-align: left; border: 1px solid transparent;
  background: transparent; border-radius: var(--radius-sm); padding: 8px 10px; cursor: pointer; font: inherit; margin-bottom: 4px; }
.ha-list__item:hover { background: var(--color-accent-soft); }
.ha-list__item.active { background: var(--color-accent-soft); border-color: var(--color-accent-border); }
.ha-list__item-title { font-size: var(--text-base); font-weight: 600; color: var(--color-text); }
.ha-list__item-meta { display: flex; align-items: center; justify-content: space-between; gap: 8px; font-size: var(--text-xs); color: var(--color-faint); margin-top: 2px; }
.ha-list__empty { color: var(--color-faint); text-align: center; padding: 24px 0; font-size: var(--text-sm); }
.ha-editor { background: var(--white); border: 1px solid var(--color-border); border-radius: var(--radius-md); padding: 16px; min-width: 0; }
.ha-placeholder { color: var(--color-faint); text-align: center; padding: 80px 0; }
.ha-form { border-bottom: 1px solid var(--color-border-subtle); padding-bottom: 14px; }
.ha-field label { display: block; font-size: var(--text-xs); font-weight: 600; color: var(--color-text-secondary); margin-bottom: 6px; }
.ha-field--switch { display: flex; align-items: center; gap: 14px; padding-top: 24px; }
.ha-field--switch label { margin: 0; }
.ha-updated { font-size: var(--text-xs); color: var(--color-faint); margin-left: auto; }
.ha-editor-bar { display: flex; justify-content: space-between; align-items: center; gap: 12px; padding: 12px 0; flex-wrap: wrap; }
.ha-mode { display: flex; align-items: center; gap: 12px; }
.ha-size { font-size: var(--text-xs); color: var(--color-faint); }
.ha-editor-actions { display: flex; gap: 8px; }
.ha-body :deep(.el-input__wrapper) { box-shadow: 0 0 0 1px var(--color-border) inset; }
.ha-panes { display: grid; gap: 12px; }
.ha-panes--edit { grid-template-columns: 1fr; }
.ha-panes--preview { grid-template-columns: 1fr; }
.ha-panes--split { grid-template-columns: 1fr 1fr; }
.ha-textarea { width: 100%; min-height: 460px; border: 1px solid var(--color-border); border-radius: var(--radius-sm); padding: 12px;
  font-family: var(--font-mono); font-size: var(--text-sm); line-height: 1.6; resize: vertical; outline: none; }
.ha-textarea:focus { border-color: var(--color-accent); }
.ha-preview { min-height: 460px; border: 1px solid var(--color-border-subtle); border-radius: var(--radius-sm); padding: 16px 20px;
  overflow-y: auto; background: var(--white); font-size: var(--text-base); line-height: 1.75; color: var(--color-text); }
.ha-preview :deep(h1) { font-size: 1.65rem; font-weight: 400; margin: 0 0 14px; }
.ha-preview :deep(h2) { font-size: 1.2857rem; font-weight: 600; margin: 24px 0 12px; padding-bottom: 6px; border-bottom: 1px solid var(--color-border-subtle); }
.ha-preview :deep(h3) { font-size: 1.1428rem; font-weight: 600; margin: 18px 0 8px; }
.ha-preview :deep(code:not([class^="language"])) { background: var(--color-info-soft); border: 1px solid var(--color-accent-border); border-radius: 2px; padding: 1px 4px; }
.ha-preview :deep(blockquote) { background: var(--color-warning-soft); padding: 10px 14px; border-left: 3px solid var(--color-warning); margin: 14px 0; }
.ha-preview :deep(table) { border-collapse: collapse; width: 100%; margin: 14px 0; font-size: var(--text-base); }
.ha-preview :deep(th), :deep(.ha-preview td) { border: 1px solid var(--color-border); padding: 7px 10px; text-align: left; }
.ha-preview :deep(th) { background: var(--color-surface-subtle); font-weight: 700; }
.ha-preview :deep(pre) { background: var(--color-code-bg); color: var(--color-code-text); padding: 14px; border-radius: 5px; overflow-x: auto; }
.ha-preview :deep(pre code) { background: transparent; border: 0; color: inherit; padding: 0; }
.ha-preview :deep(img) { max-width: 100%; height: auto; }
.ha-img-tip { font-size: var(--text-sm); color: var(--color-muted); margin-bottom: 12px; }
.ha-img-thumb { width: 60px; height: 40px; object-fit: cover; border-radius: 4px; border: 1px solid var(--color-border); display: block; }
.ha-img-summary { margin-top: 12px; font-size: var(--text-sm); color: var(--color-muted); }
.ha-group-tip { font-size: var(--text-sm); color: var(--color-muted); margin-bottom: 12px; }
.ha-group-row { display: flex; align-items: center; justify-content: space-between; padding: 8px 10px; border: 1px solid var(--color-border-subtle); border-radius: var(--radius-sm); margin-bottom: 8px; }
.ha-group-name { font-weight: 600; color: var(--color-text); font-size: var(--text-base); }
.ha-group-btns { display: flex; gap: 6px; }
@media (max-width: 960px) {
  .ha-body { grid-template-columns: 1fr; }
  .ha-list { max-height: 260px; }
  .ha-panes--split { grid-template-columns: 1fr; }
}
</style>
