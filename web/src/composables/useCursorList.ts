import { onScopeDispose, ref, shallowRef, watch, type Ref } from 'vue'

export interface CursorPage<T> {
  items: T[] | null
  next_cursor: string | null
}

export type FetchPage<T> = (cursor: string | undefined) => Promise<CursorPage<T>>

export function useCursorList<T>(fetchPage: FetchPage<T>) {
  const items = ref([]) as Ref<T[]>
  const loading = ref(false)
  const done = ref(false)
  const error = shallowRef<unknown>(null)
  const sentinel = ref<HTMLElement | null>(null)

  let cursor: string | undefined
  let generation = 0
  let visible = false
  let observer: IntersectionObserver | undefined

  async function loadMore() {
    if (loading.value || done.value || error.value) return
    const gen = generation
    loading.value = true
    try {
      const page = await fetchPage(cursor)
      if (gen !== generation) return
      items.value = [...items.value, ...(page.items ?? [])]
      cursor = page.next_cursor ?? undefined
      done.value = !page.next_cursor
    } catch (err) {
      if (gen !== generation) return
      error.value = err
    } finally {
      if (gen === generation) loading.value = false
    }
    // IntersectionObserver 只在可见性变化时回调；一页没填满视口时哨兵一直可见，要自己接着加载
    if (gen === generation && visible) void loadMore()
  }

  function reset() {
    generation++
    items.value = []
    cursor = undefined
    done.value = false
    error.value = null
    loading.value = false
    return loadMore()
  }

  async function reload() {
    const gen = ++generation
    loading.value = true
    error.value = null
    try {
      const page = await fetchPage(undefined)
      if (gen !== generation) return
      items.value = page.items ?? []
      cursor = page.next_cursor ?? undefined
      done.value = !page.next_cursor
    } catch (err) {
      if (gen !== generation) return
      error.value = err
    } finally {
      if (gen === generation) loading.value = false
    }
    if (gen === generation && visible) void loadMore()
  }

  function removeWhere(match: (item: T) => boolean) {
    items.value = items.value.filter((item) => !match(item))
  }

  function patch(match: (item: T) => boolean, update: (item: T) => T) {
    items.value = items.value.map((item) => (match(item) ? update(item) : item))
  }

  function retry() {
    error.value = null
    return loadMore()
  }

  watch(sentinel, (el) => {
    observer?.disconnect()
    observer = undefined
    visible = false
    if (!el || typeof IntersectionObserver === 'undefined') return
    observer = new IntersectionObserver((entries) => {
      visible = entries.some((e) => e.isIntersecting)
      if (visible) void loadMore()
    })
    observer.observe(el)
  })

  onScopeDispose(() => {
    generation++
    observer?.disconnect()
  })

  return { items, loading, done, error, sentinel, reset, reload, retry, loadMore, removeWhere, patch }
}
