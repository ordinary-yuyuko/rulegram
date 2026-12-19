import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, ref } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { i18n } from '../i18n'
import { useUnsavedGuard } from './unsaved'

const warning = vi.hoisted(() => vi.fn())
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => ({ warning }),
}))

const dirty = ref(false)

const Editor = defineComponent({
  setup() {
    useUnsavedGuard(dirty)
    return () => h('div', 'editor')
  },
})

async function setup() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/editor', component: Editor },
      { path: '/elsewhere', component: { render: () => h('div', 'elsewhere') } },
    ],
  })
  await router.push('/editor')
  mount(defineComponent({ render: () => h(RouterView) }), { global: { plugins: [router, i18n] } })
  await router.isReady()
  return router
}

enableAutoUnmount(afterEach)

describe('useUnsavedGuard', () => {
  beforeEach(() => {
    warning.mockReset()
    dirty.value = false
  })

  it('lets the user leave without asking when nothing changed', async () => {
    const router = await setup()
    await router.push('/elsewhere')
    expect(warning).not.toHaveBeenCalled()
    expect(router.currentRoute.value.path).toBe('/elsewhere')
  })

  it('asks before leaving with unsaved changes and stays when the user cancels', async () => {
    const router = await setup()
    dirty.value = true
    const nav = router.push('/elsewhere')
    await flushPromises()
    expect(warning).toHaveBeenCalledTimes(1)
    warning.mock.calls[0][0].onNegativeClick()
    await nav
    expect(router.currentRoute.value.path).toBe('/editor')
  })

  it('leaves when the user confirms', async () => {
    const router = await setup()
    dirty.value = true
    const nav = router.push('/elsewhere')
    await flushPromises()
    warning.mock.calls[0][0].onPositiveClick()
    await nav
    expect(router.currentRoute.value.path).toBe('/elsewhere')
  })

  it('stays when the dialog closes without an answer', async () => {
    const router = await setup()
    dirty.value = true
    const nav = router.push('/elsewhere')
    await flushPromises()
    warning.mock.calls[0][0].onAfterLeave()
    await nav
    expect(router.currentRoute.value.path).toBe('/editor')
  })

  it('blocks closing the tab only with unsaved changes', async () => {
    await setup()
    const clean = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(clean)
    expect(clean.defaultPrevented).toBe(false)

    dirty.value = true
    const blocked = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(blocked)
    expect(blocked.defaultPrevented).toBe(true)
  })
})
