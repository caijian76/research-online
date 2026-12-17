const PROXY_SCOPES_KEY = 'rp_proxy_scopes'
const PROXY_KINDS = ['vnc', 'coder', 'jupyter']
const MAX_PROXY_SCOPES = 50

export function readProxyScopes() {
  try {
    const list = JSON.parse(localStorage.getItem(PROXY_SCOPES_KEY) || '[]')
    if (!Array.isArray(list)) return []
    return list.filter((item) => (
      item && Number.isInteger(item.env_id) && item.env_id > 0 && PROXY_KINDS.includes(item.kind)
    ))
  } catch {
    return []
  }
}

export function rememberProxyScope(envId, kind) {
  const id = Number(envId)
  if (!Number.isInteger(id) || id <= 0 || !PROXY_KINDS.includes(kind)) return
  const list = readProxyScopes().filter((item) => !(item.env_id === id && item.kind === kind))
  list.push({ env_id: id, kind })
  localStorage.setItem(PROXY_SCOPES_KEY, JSON.stringify(list.slice(-MAX_PROXY_SCOPES)))
}

export function takeProxyScopes() {
  const list = readProxyScopes()
  localStorage.removeItem(PROXY_SCOPES_KEY)
  return list
}

export function clearProxyCookies(scopes = [], keepalive = false) {
  return fetch('/api/auth/logout', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ scopes: Array.isArray(scopes) ? scopes : [] }),
    credentials: 'same-origin',
    keepalive
  }).catch(() => {})
}
