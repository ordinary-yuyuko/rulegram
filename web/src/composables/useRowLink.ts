import { useRouter, type RouteLocationRaw } from 'vue-router'

const INTERACTIVE = 'a, button, input, select, textarea, label, [role="button"], [tabindex]'

export function useRowLink() {
  const router = useRouter()
  return (e: MouseEvent, to: RouteLocationRaw) => {
    if (e.button !== 0 || e.defaultPrevented) return
    const row = e.currentTarget as Element
    const hit = (e.target as Element | null)?.closest(INTERACTIVE)
    if (hit && row.contains(hit)) return
    // 拖选单元格里的文字（复制 chat ID、摘要）松开鼠标时也会触发 click，不能当成要进入详情
    if (window.getSelection()?.toString()) return
    if (e.metaKey || e.ctrlKey || e.shiftKey) {
      window.open(router.resolve(to).href, '_blank', 'noopener')
      return
    }
    void router.push(to)
  }
}
