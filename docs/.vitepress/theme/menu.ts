import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'

export function useMenu() {
  const open = ref(false)
  const root = ref<HTMLElement | null>(null)
  const trigger = ref<HTMLElement | null>(null)
  const menu = ref<HTMLElement | null>(null)

  function items(): HTMLElement[] {
    return Array.from(menu.value?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? [])
  }

  async function focusItem() {
    await nextTick()
    const list = items()
    ;(list.find((el) => el.getAttribute('aria-current')) ?? list[0])?.focus()
  }

  function toggle() {
    open.value = !open.value
  }

  // 默认主题在 window 的 keyup 上用 Escape 关手机侧栏；关掉侧栏里的菜单时吞掉这一次 keyup，侧栏才不会跟着关
  function swallowEscapeKeyup() {
    const h = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.stopPropagation()
      window.removeEventListener('keyup', h, true)
    }
    window.addEventListener('keyup', h, true)
  }

  function close(refocus = false) {
    if (!open.value) return
    open.value = false
    if (refocus) trigger.value?.focus()
  }

  function onTriggerKey(e: KeyboardEvent) {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp' && e.key !== 'Enter' && e.key !== ' ') return
    e.preventDefault()
    open.value = true
    focusItem()
  }

  function onMenuKey(e: KeyboardEvent) {
    const list = items()
    const n = list.length
    const i = list.indexOf(document.activeElement as HTMLElement)
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      swallowEscapeKeyup()
      close(true)
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      list[(i + (e.key === 'ArrowDown' ? 1 : n - 1) + n) % n]?.focus()
    } else if (e.key === 'Home' || e.key === 'End') {
      e.preventDefault()
      list[e.key === 'Home' ? 0 : n - 1]?.focus()
    } else if (e.key === 'Tab') {
      close()
    }
  }

  function onDocPointer(e: PointerEvent) {
    if (open.value && root.value && !root.value.contains(e.target as Node)) close()
  }
  function onDocKey(e: KeyboardEvent) {
    if (e.key !== 'Escape' || !open.value) return
    swallowEscapeKeyup()
    close(true)
  }

  onMounted(() => {
    document.addEventListener('pointerdown', onDocPointer)
    document.addEventListener('keydown', onDocKey)
  })
  onBeforeUnmount(() => {
    document.removeEventListener('pointerdown', onDocPointer)
    document.removeEventListener('keydown', onDocKey)
  })

  return { open, root, trigger, menu, toggle, close, onTriggerKey, onMenuKey }
}
