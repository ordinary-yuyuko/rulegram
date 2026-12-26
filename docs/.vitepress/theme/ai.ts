import { onBeforeUnmount, ref } from 'vue'

export const origin = 'https://madoumaki-docs.madousho.ai'

export function chatgptURL(prompt: string): string {
  return 'https://chatgpt.com/?q=' + encodeURIComponent(prompt)
}

export function claudeURL(prompt: string): string {
  return 'https://claude.ai/new?q=' + encodeURIComponent(prompt)
}

function execCopy(text: string): boolean {
  const ta = document.createElement('textarea')
  ta.value = text
  ta.setAttribute('readonly', '')
  ta.style.position = 'fixed'
  ta.style.opacity = '0'
  document.body.appendChild(ta)
  ta.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  ta.remove()
  return ok
}

export async function copyText(text: string): Promise<boolean> {
  if (typeof window === 'undefined') return false
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // 非安全上下文或没有剪贴板权限时会拒绝，退回 execCommand
  }
  return execCopy(text)
}

export function selectContents(el: HTMLElement | null) {
  const sel = typeof window === 'undefined' ? null : window.getSelection()
  if (!el || !sel) return
  const range = document.createRange()
  range.selectNodeContents(el)
  sel.removeAllRanges()
  sel.addRange(range)
}

export function useFlash(ms = 2000) {
  const on = ref(false)
  let timer: ReturnType<typeof setTimeout> | undefined
  function flash() {
    on.value = true
    clearTimeout(timer)
    timer = setTimeout(() => (on.value = false), ms)
  }
  function reset() {
    clearTimeout(timer)
    on.value = false
  }
  onBeforeUnmount(() => clearTimeout(timer))
  return { on, flash, reset }
}
