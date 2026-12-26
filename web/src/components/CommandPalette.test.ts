import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { h, ref } from 'vue'
import { i18n } from '../i18n'
import { useAuthStore } from '../stores/auth'
import { shellGroup } from '../composables/crumb'
import CommandPalette from './CommandPalette.vue'

const api = vi.hoisted(() => ({ listMyGroups: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

const Page = { render: () => h('div') }

async function open(path = '/') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: Page },
      { path: '/groups/:groupId/:rest(.*)*', component: Page },
      { path: '/:rest(.*)*', component: Page },
    ],
  })
  await router.push(path)
  await router.isReady()
  const show = ref(false)
  const wrapper = mount(
    { render: () => h(CommandPalette, { show: show.value, 'onUpdate:show': (v: boolean) => (show.value = v) }) },
    { global: { plugins: [router, i18n] }, attachTo: document.body },
  )
  show.value = true
  await flushPromises()
  const input = document.querySelector<HTMLInputElement>('[data-testid="command-palette"] input')!
  return { wrapper, router, input }
}

const options = () => Array.from(document.querySelectorAll<HTMLElement>('[data-testid="command-palette"] [role="option"]'))
const paths = () => options().map((o) => o.querySelector('.path')?.textContent)

function key(input: HTMLInputElement, init: KeyboardEventInit) {
  input.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...init }))
}

enableAutoUnmount(afterEach)

describe('CommandPalette', () => {
  let scrollIntoView = vi.fn<(arg?: boolean | ScrollIntoViewOptions) => void>()
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    setActivePinia(createPinia())
    useAuthStore().me = { telegram_id: 1, display_name: 'alice', is_root: false, scope: 'full' }
    api.listMyGroups.mockReset().mockResolvedValue({
      data: {
        items: [
          { id: 12, chat_id: -1, title: 'Night Diner', type: 'supergroup', admin_type: 'owner', serving: true, bot_status: 'present', left_at: null },
          { id: 14, chat_id: -2, title: 'Gone', type: 'group', admin_type: 'admin', serving: false, bot_status: 'left', left_at: null },
        ],
      },
      response: new Response(null, { status: 200 }),
    })
    scrollIntoView = vi.fn<(arg?: boolean | ScrollIntoViewOptions) => void>()
    Element.prototype.scrollIntoView = scrollIntoView
    shellGroup.value = null
  })

  it('links the input to the active option and keeps it in view', async () => {
    const { input } = await open()
    expect(input.getAttribute('aria-activedescendant')).toBe(options()[0].id)
    expect(options()[0].getAttribute('tabindex')).toBe('-1')
    key(input, { key: 'ArrowDown' })
    await flushPromises()
    expect(input.getAttribute('aria-activedescendant')).toBe(options()[1].id)
    expect(scrollIntoView).toHaveBeenCalledWith({ block: 'nearest' })
  })

  it('ignores Enter while an input method is composing', async () => {
    const { input, router } = await open()
    key(input, { key: 'ArrowDown' })
    key(input, { key: 'Enter', isComposing: true })
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/')
  })

  it('lists my groups that can be opened', async () => {
    const { input, router } = await open()
    expect(paths()).toContain('/groups/12')
    expect(paths()).not.toContain('/groups/14')
    input.value = 'night'
    input.dispatchEvent(new Event('input'))
    await flushPromises()
    key(input, { key: 'Enter' })
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/groups/12')
  })

  it('lists the pages of the current group that the user may see', async () => {
    shellGroup.value = { id: 12, title: 'Night Diner', actions: ['group.view', 'group.kv.view'] }
    await open('/groups/12/usage')
    expect(paths()).toContain('/groups/12/kv')
    expect(paths()).toContain('/groups/12/llm-upstreams')
    expect(paths()).not.toContain('/groups/12/blueprints')
  })

  it('still lists the top pages when my groups cannot be loaded', async () => {
    api.listMyGroups.mockRejectedValue(new TypeError('offline'))
    await open()
    expect(paths()).toEqual(['/', '/groups', '/my/bots', '/devices'])
  })
})
