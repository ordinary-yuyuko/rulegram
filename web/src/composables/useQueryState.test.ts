import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { useQueryState, queryInt, queryList, queryString } from './useQueryState'

enableAutoUnmount(afterEach)

let state!: ReturnType<typeof setupState>

function setupState() {
  return useQueryState({
    prefix: queryString(''),
    page: queryInt(1),
    label: queryList(),
  })
}

const List = defineComponent({
  setup() {
    state = setupState()
    return () => h('div')
  },
})

async function setup(start: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/list', name: 'list', component: List },
      { path: '/other', name: 'other', component: { render: () => h('div') } },
    ],
  })
  await router.push(start)
  mount(defineComponent({ render: () => h(RouterView) }), { global: { plugins: [router] } })
  await router.isReady()
  return router
}

describe('useQueryState', () => {
  it('reads the values from the address and falls back to defaults', async () => {
    await setup('/list?prefix=ab&page=3&label=x&label=y')
    expect(state.values).toEqual({ prefix: 'ab', page: 3, label: ['x', 'y'] })
    await setup('/list?page=nope')
    expect(state.values).toEqual({ prefix: '', page: 1, label: [] })
  })

  it('writes with replace, leaves defaults out and keeps unrelated keys', async () => {
    const router = await setup('/list?tab=a')
    const before = router.options.history.state.position
    state.set({ prefix: 'k', page: 2 })
    expect(state.values.prefix).toBe('k')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ tab: 'a', prefix: 'k', page: '2' })
    expect(router.options.history.state.position).toBe(before)
    state.set({ page: 1, label: ['z'] })
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ tab: 'a', prefix: 'k', label: ['z'] })
  })

  it('follows the address when it changes, including when it is cleared', async () => {
    const router = await setup('/list?prefix=k&page=4')
    await router.push('/list?prefix=q')
    expect(state.values).toEqual({ prefix: 'q', page: 1, label: [] })
    await router.push('/list')
    expect(state.values.prefix).toBe('')
  })

  it('does not reset the values while leaving the page', async () => {
    const router = await setup('/list?prefix=k')
    const seen: string[] = []
    router.beforeEach(() => {
      seen.push(state.values.prefix)
    })
    await router.push('/other')
    expect(seen).toEqual(['k'])
    expect(state.values.prefix).toBe('k')
  })
})
