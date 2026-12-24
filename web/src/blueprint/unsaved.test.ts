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
const text = ref<{ title: string; body: string } | null>(null)
const asGetter = ref(false)

const Editor = defineComponent({
  setup() {
    useUnsavedGuard(asGetter.value ? () => dirty.value : dirty, () => text.value ?? {})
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
    text.value = null
    asGetter.value = false
  })

  it('is the same guard as the shared composable', async () => {
    const shared = await import('../composables/useUnsavedGuard')
    expect(useUnsavedGuard).toBe(shared.useUnsavedGuard)
  })

  it('accepts a getter for dirty and lets the dialog put the first focus on stay', async () => {
    asGetter.value = true
    const router = await setup()
    await router.push('/elsewhere')
    expect(warning).not.toHaveBeenCalled()
    await router.push('/editor')
    dirty.value = true
    const nav = router.push('/elsewhere')
    await flushPromises()
    const opts = warning.mock.calls[0][0]
    expect(opts.autoFocus).not.toBe(false)
    expect(opts.closeFocusable).not.toBe(true)
    expect(opts.negativeText).toBe(i18n.global.t('unsaved.stay'))
    opts.onNegativeClick()
    await nav
    expect(router.currentRoute.value.path).toBe('/editor')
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

  it('says the usual thing unless the page gives its own words', async () => {
    const router = await setup()
    dirty.value = true
    void router.push('/elsewhere')
    await flushPromises()
    expect(warning.mock.calls[0][0]).toMatchObject({ title: i18n.global.t('unsaved.title'), content: i18n.global.t('unsaved.body') })
    warning.mock.calls[0][0].onNegativeClick()
    await flushPromises()

    text.value = { title: 'Leave the import?', body: 'Created blueprints stay.' }
    void router.push('/elsewhere')
    await flushPromises()
    expect(warning.mock.calls[1][0]).toMatchObject({ title: 'Leave the import?', content: 'Created blueprints stay.' })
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
