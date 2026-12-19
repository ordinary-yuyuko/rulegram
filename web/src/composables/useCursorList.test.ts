import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { installObserver } from '../testing/observer'
import { useCursorList, type CursorPage } from './useCursorList'

function pages(...list: CursorPage<number>[]) {
  const fn = vi.fn<(cursor: string | undefined) => Promise<CursorPage<number>>>()
  for (const p of list) fn.mockResolvedValueOnce(p)
  return fn
}

describe('useCursorList', () => {
  let observer: ReturnType<typeof installObserver>
  let scope: ReturnType<typeof effectScope>

  beforeEach(() => {
    observer = installObserver()
    scope = effectScope()
  })
  afterEach(() => {
    scope.stop()
    vi.unstubAllGlobals()
  })

  async function setup(fetch: ReturnType<typeof pages>) {
    const list = scope.run(() => useCursorList(fetch))!
    list.sentinel.value = document.createElement('div')
    await nextTick()
    return list
  }

  it('loads the next page with the previous cursor when the sentinel shows', async () => {
    const fetch = pages({ items: [1, 2], next_cursor: 'c1' }, { items: [3], next_cursor: 'c2' })
    const list = await setup(fetch)
    await list.reset()
    expect(fetch).toHaveBeenLastCalledWith(undefined)
    expect(list.items.value).toEqual([1, 2])
    observer.intersect(true)
    observer.intersect(false)
    await flushPromises()
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(fetch).toHaveBeenLastCalledWith('c1')
    expect(list.items.value).toEqual([1, 2, 3])
  })

  it('keeps loading while the sentinel stays visible', async () => {
    const fetch = pages({ items: [1], next_cursor: 'c1' }, { items: [2], next_cursor: 'c2' }, { items: [3], next_cursor: null })
    const list = await setup(fetch)
    observer.intersect()
    await flushPromises()
    expect(list.items.value).toEqual([1, 2, 3])
    expect(list.done.value).toBe(true)
  })

  it('stops at the end', async () => {
    const fetch = pages({ items: [1], next_cursor: null })
    const list = await setup(fetch)
    await list.reset()
    expect(list.done.value).toBe(true)
    observer.intersect()
    await flushPromises()
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it('reset starts over and drops a stale page', async () => {
    let resolveStale: (p: CursorPage<number>) => void = () => {}
    const fetch = vi.fn<(cursor: string | undefined) => Promise<CursorPage<number>>>()
    fetch.mockReturnValueOnce(new Promise((r) => (resolveStale = r)))
    fetch.mockResolvedValueOnce({ items: [9], next_cursor: null })
    const list = await setup(fetch)
    void list.reset()
    const second = list.reset()
    resolveStale({ items: [1, 2], next_cursor: 'c1' })
    await second
    await flushPromises()
    expect(list.items.value).toEqual([9])
    expect(list.done.value).toBe(true)
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(fetch).toHaveBeenLastCalledWith(undefined)
  })

  it('does not load again on its own after an error', async () => {
    const fetch = vi.fn<(cursor: string | undefined) => Promise<CursorPage<number>>>()
    fetch.mockRejectedValueOnce(new Error('boom'))
    fetch.mockResolvedValueOnce({ items: [1], next_cursor: null })
    const list = await setup(fetch)
    await list.reset()
    expect(list.error.value).toBeInstanceOf(Error)
    observer.intersect()
    await flushPromises()
    expect(fetch).toHaveBeenCalledTimes(1)
    await list.retry()
    expect(list.error.value).toBeNull()
    expect(list.items.value).toEqual([1])
  })

  it('disconnects the observer when the scope stops', async () => {
    const list = await setup(pages())
    expect(list.sentinel.value).not.toBeNull()
    expect(observer.count()).toBe(1)
    scope.stop()
    expect(observer.count()).toBe(0)
  })
})
