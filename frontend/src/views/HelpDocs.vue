<template>
  <div class="help-shell">
    <header class="hd-header">
      <div class="hd-header__inner">
        <button class="hd-menu" type="button" aria-label="打开目录" @click="navOpen = !navOpen">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M3 6h18M3 12h18M3 18h18"/></svg>
        </button>
        <a class="hd-logo" href="#/help/intro" title="帮助文档首页">
          <svg viewBox="0 0 64 64" fill="none" xmlns="http://www.w3.org/2000/svg">
            <rect x="4" y="4" width="56" height="56" rx="14" fill="rgba(255,255,255,.18)"/>
            <path d="M20 42V22l12 14 12-14v20" stroke="#fff" stroke-width="5" stroke-linecap="round" stroke-linejoin="round"/>
            <circle cx="32" cy="17" r="4" fill="#fff"/>
          </svg>
        </a>
        <a class="hd-title" href="#/help/intro">科研云平台帮助文档</a>
        <div class="hd-spacer"></div>
        <div class="hd-search" :class="{ open: searchOpen, 'has-value': !!keyword }">
          <form class="hd-search__form" @submit.prevent>
            <svg class="hd-search__icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/>
            </svg>
            <input ref="searchInput" v-model="keyword" class="hd-search__input" type="search"
                   placeholder="搜索文档 (Ctrl+K)" autocomplete="off" @focus="searchOpen = !!keyword"
                   @input="searchOpen = !!keyword">
            <button v-if="keyword" class="hd-search__clear" type="button" @click="keyword = ''; searchOpen = false">×</button>
          </form>
          <div v-if="searchOpen" class="hd-search__output">
            <button v-for="hit in searchResults" :key="hit.slug" type="button"
                    class="hd-search__item" @click="goDoc(hit.slug); keyword = ''; searchOpen = false">
              <span class="hd-search__item-title">{{ hit.title }}</span>
              <span class="hd-search__item-group">{{ hit.group_name }}</span>
            </button>
            <div v-if="!searchResults.length" class="hd-search__empty">未找到相关文档</div>
          </div>
        </div>
      </div>
    </header>

    <div v-if="navOpen" class="hd-overlay" @click="navOpen = false"></div>

    <aside class="hd-sidebar" :class="{ open: navOpen }">
      <nav class="hd-nav">
        <div class="hd-nav__title">帮助文档</div>
        <div v-for="group in groups" :key="group.name" class="hd-nav__group"
             :class="{ collapsed: collapsedGroups[group.name] }">
          <button class="hd-nav__group-btn" type="button" @click="toggleGroup(group.name)">
            <span>{{ group.name }}</span>
            <svg class="hd-nav__chevron" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M7 10l5 5 5-5z"/></svg>
          </button>
          <ul class="hd-nav__list">
            <li v-for="doc in group.docs" :key="doc.slug">
              <a class="hd-nav__link" :class="{ active: doc.slug === currentSlug }"
                 :href="'#/help/' + doc.slug" @click="onNavClick">{{ doc.title }}</a>
            </li>
          </ul>
        </div>
        <div v-if="!docs.length && !loading" class="hd-empty-tip">暂无已发布文档</div>
      </nav>
    </aside>

    <main class="hd-main">
      <div class="hd-main__inner">
        <div class="hd-content">
          <div v-if="loading" class="hd-state">正在加载帮助文档…</div>
          <div v-else-if="error" class="hd-state hd-state--error">{{ error }}</div>
          <template v-else-if="currentDoc">
            <div class="hd-page-head">
              <h1>{{ currentDoc.title }}</h1>
              <p class="hd-page-meta">
                {{ currentDoc.group_name }}
                <span v-if="currentDoc.updated_by_name"> · 最近更新：{{ currentDoc.updated_by_name }} · {{ formatTime(currentDoc.updated_at) }}</span>
              </p>
            </div>
            <div ref="bodyEl" class="md-body" @click="onBodyClick"></div>
            <nav class="hd-pager">
              <a v-if="prevDoc" class="hd-pager__link" :href="'#/help/' + prevDoc.slug" @click="onNavClick">
                <span class="hd-pager__dir">« 上一页</span><span class="hd-pager__title">{{ prevDoc.title }}</span>
              </a>
              <a v-if="nextDoc" class="hd-pager__link hd-pager__link--next" :href="'#/help/' + nextDoc.slug" @click="onNavClick">
                <span class="hd-pager__dir">下一页 »</span><span class="hd-pager__title">{{ nextDoc.title }}</span>
              </a>
            </nav>
          </template>
          <div v-else class="hd-state">请选择左侧文档</div>
        </div>

        <aside v-if="toc.length" class="hd-toc">
          <div class="hd-toc__title">本页内容</div>
          <ul class="hd-toc__list">
            <li v-for="item in toc" :key="item.id">
              <a class="hd-toc__link" :class="{ 'hd-toc__link--nested': item.level >= 3, active: item.id === activeHeading }"
                 :href="'#' + item.id" @click.prevent="scrollToHeading(item.id)">{{ item.text }}</a>
            </li>
          </ul>
        </aside>
        <div v-else class="hd-toc-placeholder" aria-hidden="true"></div>
      </div>
    </main>
    <div class="hd-toast" :class="{ show: toastVisible }">{{ toastText }}</div>
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import api from '@/api'
import { renderHelpMarkdown } from '@/helpMarkdown'
import { onEvent } from '@/ws'

const docs = ref([])
const loading = ref(true)
const error = ref('')
const currentSlug = ref('')
const collapsedGroups = reactive({})
const navOpen = ref(false)
const keyword = ref('')
const searchOpen = ref(false)
const searchInput = ref(null)
const bodyEl = ref(null)
const toc = ref([])
const activeHeading = ref('')
const toastText = ref('')
const toastVisible = ref(false)
let toastTimer = null
let offEvent = null
let scrollTicking = false

const groupOrder = ref([])

const groups = computed(() => {
  const map = new Map()
  for (const doc of docs.value) {
    const name = doc.group_name || '其他'
    if (!map.has(name)) map.set(name, [])
    map.get(name).push(doc)
  }
  const ordered = []
  for (const name of groupOrder.value) {
    if (map.has(name)) {
      ordered.push({ name, docs: map.get(name) })
      map.delete(name)
    }
  }
  for (const [name, list] of map) ordered.push({ name, docs: list })
  return ordered
})

const firstSlug = computed(() => groups.value[0]?.docs[0]?.slug || docs.value[0]?.slug || '')

const currentIndex = computed(() => docs.value.findIndex((d) => d.slug === currentSlug.value))
const currentDoc = computed(() => currentIndex.value >= 0 ? docs.value[currentIndex.value] : null)
const prevDoc = computed(() => currentIndex.value > 0 ? docs.value[currentIndex.value - 1] : null)
const nextDoc = computed(() => currentIndex.value >= 0 && currentIndex.value < docs.value.length - 1 ? docs.value[currentIndex.value + 1] : null)

const searchResults = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  if (!q) return []
  return docs.value.filter((d) =>
    (d.title || '').toLowerCase().includes(q) ||
    (d.group_name || '').toLowerCase().includes(q) ||
    (d.content || '').toLowerCase().includes(q)
  ).slice(0, 20)
})

function showToast(msg) {
  toastText.value = msg
  toastVisible.value = true
  clearTimeout(toastTimer)
  toastTimer = setTimeout(() => { toastVisible.value = false }, 1800)
}

function formatTime(ts) {
  if (!ts) return ''
  const d = new Date(ts)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
}

function parseHash() {
  const m = /^#\/help\/([a-z0-9-]+)/.exec(location.hash || '')
  return m ? m[1] : ''
}

function goDoc(slug) {
  if (!slug) return
  const target = '#/help/' + slug
  if (location.hash === target) applyHash()
  else location.hash = target
}

function toggleGroup(name) {
  collapsedGroups[name] = !collapsedGroups[name]
}

function onNavClick(e) {
  navOpen.value = false
  const href = e.currentTarget.getAttribute('href') || ''
  const m = /^#\/help\/([a-z0-9-]+)/.exec(href)
  if (m && location.hash === '#/help/' + m[1]) {
    e.preventDefault()
    applyHash()
  }
}

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    const data = await api.get('/help/docs', { silent })
    docs.value = data.docs || []
    groupOrder.value = (data.groups || []).map((g) => g.name)
    error.value = ''
    if (!docs.value.some((d) => d.slug === currentSlug.value)) {
      currentSlug.value = parseHash() || firstSlug.value
    }
  } catch (err) {
    if (!silent) error.value = err.message || '加载帮助文档失败'
  } finally {
    loading.value = false
  }
  await nextTick()
  if (!error.value) applyHash()
}

function applyHash() {
  const slug = parseHash()
  const target = (slug && docs.value.some((d) => d.slug === slug))
    ? slug
    : (!currentSlug.value ? firstSlug.value : currentSlug.value)
  const changed = !!target && target !== currentSlug.value
  currentSlug.value = target
  renderBody()
  if (changed) window.scrollTo({ top: 0, behavior: 'auto' })
}

function renderBody() {
  const el = bodyEl.value
  if (!el) return
  el.textContent = ''
  if (!currentDoc.value) { toc.value = []; return }
  el.innerHTML = renderHelpMarkdown(currentDoc.value.content)

  // 为标题生成锚点与永久链接
  const items = []
  const headings = el.querySelectorAll('h2, h3')
  headings.forEach((h, idx) => {
    const id = 'doc-h-' + idx
    h.id = id
    h.classList.add('md-heading')
    const link = document.createElement('a')
    link.className = 'headerlink'
    link.href = '#' + id
    link.title = '复制永久链接'
    link.textContent = '#'
    h.appendChild(link)
    items.push({ id, level: Number(h.tagName.slice(1)), text: h.textContent.replace(/#$/, '').trim() })
  })
  toc.value = items
  activeHeading.value = ''

  // 代码块添加复制按钮
  el.querySelectorAll('pre').forEach((pre) => {
    const wrap = document.createElement('div')
    wrap.className = 'code-wrap'
    const btn = document.createElement('button')
    btn.type = 'button'
    btn.className = 'copy-btn'
    btn.textContent = '复制'
    btn.addEventListener('click', () => {
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(pre.textContent).then(() => showToast('已复制代码'), () => showToast('复制失败'))
      } else {
        showToast('当前环境不支持自动复制')
      }
    })
    pre.parentNode.insertBefore(wrap, pre)
    wrap.appendChild(btn)
    wrap.appendChild(pre)
  })
}

function onBodyClick(e) {
  const a = e.target.closest ? e.target.closest('a') : null
  if (!a) return
  const href = a.getAttribute('href') || ''
  if (href.startsWith('#/help/')) {
    e.preventDefault()
    goDoc(href.slice(1))
  } else if (href.startsWith('#doc-h-')) {
    e.preventDefault()
    scrollToHeading(href.slice(1))
  }
}

function scrollToHeading(id) {
  const el = document.getElementById(id)
  if (!el) return
  el.scrollIntoView({ behavior: 'smooth', block: 'start' })
  activeHeading.value = id
}

function onScroll() {
  if (scrollTicking) return
  scrollTicking = true
  requestAnimationFrame(() => {
    let active = ''
    for (const item of toc.value) {
      const el = document.getElementById(item.id)
      if (el && el.getBoundingClientRect().top <= 120) active = item.id
    }
    activeHeading.value = active
    scrollTicking = false
  })
}

function onKeydown(e) {
  if ((e.ctrlKey || e.metaKey) && e.key === 'k') {
    e.preventDefault()
    searchInput.value?.focus()
  }
  if (e.key === 'Escape') searchOpen.value = false
}

onMounted(() => {
  load()
  window.addEventListener('hashchange', applyHash)
  window.addEventListener('scroll', onScroll, { passive: true })
  document.addEventListener('keydown', onKeydown)
  document.addEventListener('click', (e) => {
    if (searchOpen.value && !e.target.closest('.hd-search')) searchOpen.value = false
  })
  offEvent = onEvent('help', () => load(true))
})

onBeforeUnmount(() => {
  window.removeEventListener('hashchange', applyHash)
  window.removeEventListener('scroll', onScroll)
  document.removeEventListener('keydown', onKeydown)
  clearTimeout(toastTimer)
  if (offEvent) offEvent()
})
</script>

<style scoped>
:root { --hd-primary: #3760f4; --hd-slider: #ebEEf5; --hd-border: #e4e7ed; }
.help-shell { --hd-primary: #3760f4; --hd-accent: #5e7ff6; --hd-slider: #ebeef5; --hd-border: #e4e7ed;
  min-height: 100vh; font-size: 16px; line-height: 1.75; color: #333; background: #fff; }
.help-shell a { color: var(--hd-primary); text-decoration: none; }
.help-shell a:hover { text-decoration: underline; }
.hd-header { position: fixed; top: 0; left: 0; right: 0; height: 60px; background: var(--hd-primary);
  color: #fff; z-index: 100; display: flex; align-items: center; padding: 0 20px; box-shadow: 0 1px 3px rgba(0,0,0,.12); }
.hd-header__inner { display: flex; align-items: center; width: 100%; gap: 12px; }
.hd-header a, .hd-header a:hover { color: #fff; text-decoration: none; }
.hd-menu { display: none; border: 0; background: transparent; color: #fff; cursor: pointer; padding: 4px; }
.hd-menu svg { width: 24px; height: 24px; display: block; }
.hd-logo svg { width: 32px; height: 32px; display: block; }
.hd-title { font-size: 1.3rem; font-weight: 500; white-space: nowrap; }
.hd-spacer { flex: 1; }
.hd-search { position: relative; width: min(320px, 36vw); }
.hd-search__form { background: rgba(255,255,255,.2); border-radius: 4px; display: flex; align-items: center; height: 36px; }
.hd-search__form:focus-within { background: rgba(255,255,255,.32); }
.hd-search__icon { width: 18px; height: 18px; margin-left: 11px; opacity: .9; flex: 0 0 auto; }
.hd-search__input { border: 0; outline: 0; background: transparent; color: #fff; font-size: 15px; padding: 0 10px; width: 100%; height: 100%; }
.hd-search__input::placeholder { color: rgba(255,255,255,.85); }
.hd-search__clear { border: 0; background: transparent; color: #fff; cursor: pointer; font-size: 18px; padding: 0 10px; }
.hd-search__output { display: none; position: absolute; top: 44px; right: 0; width: min(440px, 88vw); max-height: 60vh;
  overflow: auto; background: #fff; border-radius: 6px; box-shadow: 0 8px 30px rgba(0,0,0,.18); z-index: 200; }
.hd-search.open .hd-search__output { display: block; }
.hd-search__item { display: flex; flex-direction: column; width: 100%; text-align: left; border: 0; border-bottom: 1px solid #f0f2f5;
  background: #fff; padding: 10px 14px; cursor: pointer; font: inherit; color: #333; }
.hd-search__item:hover { background: #edf5ff; }
.hd-search__item-title { font-weight: 600; font-size: 14px; color: var(--hd-primary); }
.hd-search__item-group { font-size: 12px; color: #888; }
.hd-search__empty { padding: 14px; color: #888; font-size: 14px; }
.hd-overlay { display: none; }
.hd-sidebar { position: fixed; top: 60px; left: 0; bottom: 0; width: 240px; background: var(--hd-slider);
  overflow-y: auto; padding: 20px 0 32px 24px; z-index: 90; }
.hd-nav__title { font-size: 1.3rem; font-weight: 500; margin-bottom: 18px; color: #222; }
.hd-nav__group { margin-bottom: 6px; }
.hd-nav__group-btn { display: flex; align-items: center; justify-content: space-between; width: 100%; border: 0;
  background: transparent; color: #222; font: inherit; font-size: 1rem; font-weight: 600; padding: 10px 14px 10px 0; text-align: left; cursor: pointer; }
.hd-nav__group-btn:hover { color: var(--hd-primary); }
.hd-nav__chevron { width: 14px; height: 14px; transition: transform .2s; opacity: .55; }
.hd-nav__group.collapsed .hd-nav__chevron { transform: rotate(-90deg); }
.hd-nav__group.collapsed .hd-nav__list { display: none; }
.hd-nav__list { list-style: none; margin: 0; padding: 0; }
.hd-nav__link { display: block; padding: 6px 10px 6px 24px; color: #555; font-size: 14.5px; border-radius: 4px; }
.hd-nav__link:hover { color: var(--hd-primary); background: rgba(55,96,244,.07); text-decoration: none; }
.hd-nav__link.active { color: var(--hd-primary) !important; background: rgba(55,96,244,.12); font-weight: 600; position: relative; }
.hd-nav__link.active:before { content: ''; position: absolute; left: 10px; top: 7px; bottom: 7px; width: 3px; border-radius: 2px; background: var(--hd-primary); }
.hd-empty-tip { color: #888; font-size: 14px; padding: 12px 0; }
.hd-main { margin-left: 240px; padding-top: 60px; min-height: 100vh; }
.hd-main__inner { display: flex; justify-content: center; padding: 0 32px 80px; }
.hd-content { flex: 1; min-width: 0; max-width: 900px; padding: 32px 36px 24px; }
.hd-toc { position: sticky; top: 60px; align-self: flex-start; max-height: calc(100vh - 60px); overflow-y: auto; width: 240px; flex: 0 0 240px; padding: 32px 20px 32px 0; }
.hd-toc-placeholder { width: 240px; flex: 0 0 240px; }
.hd-toc__title { font-size: 1.14rem; font-weight: 500; margin-bottom: 18px; }
.hd-toc__list { list-style: none; margin: 0; padding: 0; border-left: 2px solid var(--hd-border); }
.hd-toc__link { display: block; margin-left: -2px; border-left: 2px solid transparent; padding: 4px 0 4px 12px;
  font-size: 13.5px; color: #666; }
.hd-toc__link:hover { color: var(--hd-primary); text-decoration: none; }
.hd-toc__link--nested { padding-left: 22px; }
.hd-toc__link.active { color: var(--hd-primary); border-left-color: var(--hd-primary); font-weight: 600; }
.hd-page-head { margin-bottom: 24px; padding-bottom: 16px; border-bottom: 1px solid #edf0f5; }
.hd-page-head h1 { font-size: 2rem; font-weight: 400; margin: 0 0 8px; line-height: 1.35; }
.hd-page-meta { color: #6b7280; font-size: 13px; margin: 0; }
.hd-state { padding: 40px 0; color: #6b7280; text-align: center; }
.hd-state--error { color: #dc2626; }
.hd-pager { display: flex; justify-content: space-between; gap: 16px; margin-top: 48px; padding-top: 18px; border-top: 1px solid var(--hd-border); }
.hd-pager__link { display: flex; flex-direction: column; border: 1px solid var(--hd-border); border-radius: 6px;
  padding: 10px 16px; min-width: 160px; max-width: 46%; }
.hd-pager__link:hover { border-color: var(--hd-primary); background: #edf5ff; text-decoration: none; }
.hd-pager__link--next { margin-left: auto; text-align: right; }
.hd-pager__dir { font-size: 12px; color: #6b7280; }
.hd-pager__title { font-size: 15px; font-weight: 600; }
.hd-toast { position: fixed; bottom: 28px; left: 50%; transform: translateX(-50%) translateY(20px); background: #161a1d;
  color: #fff; padding: 9px 18px; border-radius: 5px; font-size: 14px; opacity: 0; pointer-events: none; transition: all .25s; z-index: 300; }
.hd-toast.show { opacity: 1; transform: translateX(-50%) translateY(0); }
:deep(.md-body h1) { font-size: 1.65rem; font-weight: 400; margin: 28px 0 14px; }
:deep(.md-body h2) { font-size: 1.2857rem; font-weight: 600; margin: 36px 0 14px; padding-bottom: 8px; border-bottom: 1px solid #edf0f5; }
:deep(.md-body h3) { font-size: 1.1428rem; font-weight: 600; margin: 26px 0 10px; }
:deep(.md-heading) { position: relative; scroll-margin-top: 84px; }
:deep(.headerlink) { opacity: 0; margin-left: 8px; font-weight: 400; font-size: .85em; }
:deep(.md-heading:hover .headerlink) { opacity: 1; }
:deep(.md-body p) { margin: 12px 0; }
:deep(.md-body ul), :deep(.md-body ol) { padding-left: 26px; margin: 12px 0; }
:deep(.md-body li) { margin: 6px 0; }
:deep(.md-body hr) { border: 0; border-top: 1px solid var(--hd-border); margin: 28px 0; }
:deep(.md-body code:not([class^="language"])) { background: #ebeffd; border: 1px solid #c3cffb; border-radius: 2px;
  padding: 1px 4px; font-size: .93em; font-family: "Ubuntu Mono", Menlo, Consolas, monospace; }
:deep(.md-body blockquote) { background: #fef6eb; padding: 10px 14px; border-left: 3px solid #f6ad3d; margin: 18px 0; }
:deep(.md-body blockquote p) { margin: 0; }
:deep(.md-body table) { border-collapse: collapse; width: 100%; margin: 18px 0; font-size: 14.5px; display: block; overflow-x: auto; }
:deep(.md-body th), :deep(.md-body td) { border: 1px solid var(--hd-border); padding: 8px 12px; text-align: left; vertical-align: top; }
:deep(.md-body th) { background: #f5f7fa; font-weight: 700; white-space: nowrap; }
:deep(.md-body tr:nth-child(2n)) { background: #fbfcfd; }
:deep(.md-body tr:hover) { background: #edf5ff; }
:deep(.md-body pre) { background: #24292e; color: #e6edf3; padding: 16px 18px; overflow-x: auto;
  border-radius: 5px; margin: 0; font-size: 13.5px; line-height: 1.6; }
:deep(.md-body pre code) { background: transparent !important; border: 0 !important; color: inherit; padding: 0; }
:deep(.code-wrap) { position: relative; margin: 18px 0; }
:deep(.copy-btn) { position: absolute; top: 8px; right: 8px; background: rgba(255,255,255,.12); color: #d0d7de;
  border: 1px solid rgba(255,255,255,.18); border-radius: 4px; padding: 3px 9px; font-size: 12px; cursor: pointer; opacity: 0; }
:deep(.code-wrap:hover .copy-btn) { opacity: 1; }
:deep(.md-body img) { max-width: 100%; height: auto; }
@media (max-width: 1180px) { .hd-toc, .hd-toc-placeholder { display: none; } .hd-content { max-width: none; } }
@media (max-width: 860px) {
  .hd-menu { display: block; }
  .hd-sidebar { transform: translateX(-100%); transition: transform .25s; box-shadow: 4px 0 20px rgba(0,0,0,.12); }
  .hd-sidebar.open { transform: translateX(0); }
  .hd-overlay { display: block; position: fixed; inset: 60px 0 0; background: rgba(0,0,0,.4); z-index: 85; }
  .hd-main { margin-left: 0; }
  .hd-main__inner { padding: 0 0 60px; }
  .hd-content { padding: 22px 18px; }
  .hd-title { font-size: 1.1rem; }
  .hd-search { width: min(220px, 42vw); }
}
@media (max-width: 640px) {
  .hd-header { padding: 0 12px; gap: 6px; }
  .hd-title { display: none; }
  .hd-search { flex: 1; width: auto; }
  .hd-pager { flex-direction: column; }
  .hd-pager__link { max-width: none; }
}
</style>
