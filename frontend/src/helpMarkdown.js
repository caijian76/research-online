import { marked } from 'marked'
import DOMPurify from 'dompurify'

marked.setOptions({ gfm: true, breaks: false })

/**
 * 将管理员编辑的 Markdown 渲染为安全 HTML。
 * 仅平台管理员可编辑内容，仍做白名单消毒，防止存储型 XSS。
 */
export function renderHelpMarkdown(md) {
  const raw = marked.parse(md || '')
  return DOMPurify.sanitize(raw, {
    FORBID_TAGS: ['script', 'style', 'iframe', 'object', 'embed', 'form', 'input', 'button', 'textarea', 'select'],
    FORBID_ATTR: ['style', 'onerror', 'onload', 'onclick', 'onmouseover', 'srcdoc'],
    ALLOWED_URI_REGEXP: /^(?:(?:https?|mailto|tel):|\/api\/help\/assets\/[a-f0-9]{32}\.(png|jpg|webp|gif)|\/(?!\/)|#)/i
  })
}
