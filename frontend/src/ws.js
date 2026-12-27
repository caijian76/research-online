// 全局 WebSocket 变更信号客户端。
// 后端只推送“某一类数据已变更”的信号（scopes），不推送业务数据；
// 各页面订阅自己关心的 scope，收到信号后调用已有的 REST 接口重新加载，
// 从而复用现有的按用户与角色鉴权逻辑。

let socket = null
let token = null
let closedByUser = false
let reconnectTimer = null
let reconnectDelay = 1000
const listeners = new Set() // { scopes:Set, handler:Function }
let everConnected = false
const FULL_REFRESH_SCOPES = ['environments', 'env', 'ports', 'snapshots', 'storages', 'unit', 'units', 'overview', 'templates', 'users', 'settings', 'images', 'audit', 'help', 'messages']

function wsURL() {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${proto}//${location.host}/api/events?token=${encodeURIComponent(token || '')}`
}

function scheduleReconnect() {
  if (closedByUser || reconnectTimer) return
  reconnectTimer = setTimeout(() => {
    reconnectTimer = null
    connect()
  }, reconnectDelay)
  reconnectDelay = Math.min(reconnectDelay * 2, 30000)
}

function connect() {
  if (closedByUser || !token) return
  if (socket && (socket.readyState === WebSocket.OPEN || socket.readyState === WebSocket.CONNECTING)) return
  try {
    socket = new WebSocket(wsURL())
  } catch {
    scheduleReconnect()
    return
  }
  socket.onopen = () => {
    reconnectDelay = 1000
    if (everConnected) {
      // 重连成功后广播一次全量刷新，兜底断线期间错过的信号。
      dispatch(FULL_REFRESH_SCOPES)
    }
    everConnected = true
  }
  socket.onmessage = (ev) => {
    let msg
    try { msg = JSON.parse(ev.data) } catch { return }
    if (msg && msg.type === 'change' && Array.isArray(msg.scopes)) {
      dispatch(msg.scopes)
    }
  }
  socket.onerror = () => {
    // onclose 会随后触发，重连逻辑统一放在 onclose。
  }
  socket.onclose = () => {
    socket = null
    scheduleReconnect()
  }
}

function dispatch(scopes) {
  const set = new Set(scopes)
  for (const l of listeners) {
    let hit = false
    for (const s of set) {
      if (l.scopes.has(s)) { hit = true; break }
    }
    if (hit) {
      try { l.handler() } catch (err) { console.error('[ws] handler error', err) }
    }
  }
}

// 页面不可见期间各页面会忽略变更信号，切回时补一次全量刷新。
if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') dispatch(FULL_REFRESH_SCOPES)
  })
}

/** 使用当前登录 token 建立连接（幂等）。应在登录后调用。 */
export function connectEvents() {
  const t = localStorage.getItem('rp_token')
  if (!t) return
  closedByUser = false
  if (token !== t) {
    token = t
    if (socket) {
      try { socket.close() } catch { /* ignore */ }
      socket = null
    }
  }
  connect()
}

/** 退出登录时调用，关闭连接并停止重连。 */
export function closeEvents() {
  closedByUser = true
  if (reconnectTimer) { clearTimeout(reconnectTimer); reconnectTimer = null }
  if (socket) {
    try { socket.close() } catch { /* ignore */ }
    socket = null
  }
  listeners.clear()
  everConnected = false
}

/**
 * 订阅一个或多个 scope 的变更信号。
 * @param {string|string[]} scopes 数据类别，如 'environments'、'snapshots'
 * @param {Function} handler 收到信号时调用（应做静默 load）
 * @returns {Function} 取消订阅函数
 */
export function onEvent(scopes, handler) {
  const arr = Array.isArray(scopes) ? scopes : [scopes]
  const sub = { scopes: new Set(arr), handler }
  listeners.add(sub)
  return () => listeners.delete(sub)
}
