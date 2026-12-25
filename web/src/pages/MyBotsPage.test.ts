import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createPinia, setActivePinia } from 'pinia'
import { useAuthStore } from '../stores/auth'
import { i18n } from '../i18n'
import type { MyBotItem, MyBotsBody } from '../api/gen/types.gen'
import MyBotsPage from './MyBotsPage.vue'

const api = vi.hoisted(() => ({ listMyBots: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

const now = Date.now()
const ago = (sec: number) => new Date(now - sec * 1000).toISOString()

const BOTS: MyBotItem[] = [
  { bot_id: 7001, username: 'guard_bot', name: 'Guard', state: 'ok', reads_all_messages: false, registered_at: ago(86400 * 9), groups_in_use: 2, idle_since: null },
  { bot_id: 7002, username: 'helper_bot', name: 'Helper', state: 'occupied', reads_all_messages: true, registered_at: ago(86400 * 4), groups_in_use: 0, idle_since: ago(86400 * 3) },
]

function body(over: Partial<MyBotsBody> = {}): MyBotsBody {
  return { items: BOTS, used: 2, limit: 3, can_register: true, cannot_register: null, add_link: 'https://t.me/madoumaki_bot', ...over }
}

function ok(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

async function mountPage() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/my/bots', component: MyBotsPage },
      { path: '/my/bots/:botId', component: { template: '<div />' } },
    ],
  })
  await router.push('/my/bots')
  await router.isReady()
  const wrapper = mount(MyBotsPage, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return { wrapper, router }
}

enableAutoUnmount(afterEach)

describe('MyBotsPage', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    setActivePinia(createPinia())
    api.listMyBots.mockReset().mockResolvedValue(ok(body()))
  })

  it('lists bots with state, groups in use and idle time', async () => {
    const { wrapper } = await mountPage()
    const first = wrapper.get('[data-testid="bot-7001"]')
    expect(first.text()).toContain('@guard_bot')
    expect(wrapper.get('[data-testid="state-7001"]').text()).toBe('OK')
    expect(wrapper.get('[data-testid="in-use-7001"]').text()).toBe('2')
    expect(wrapper.get('[data-testid="idle-7001"]').text()).toBe('In use')
    expect(wrapper.get('[data-testid="state-7002"]').text()).toBe('Occupied')
    expect(wrapper.get('[data-testid="idle-7002"]').text()).toContain('Idle since 3 days ago')
    expect(wrapper.get('[data-testid="bot-7001"] a').attributes('href')).toBe('/my/bots/7001')
  })

  it('shows used over limit, and no limit for -1', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="used"]').text()).toBe('02')
    expect(wrapper.get('[data-testid="limit"]').text()).toBe('03')

    api.listMyBots.mockResolvedValue(ok(body({ limit: -1 })))
    const again = (await mountPage()).wrapper
    expect(again.get('[data-testid="limit"]').text()).toBe('∞')
    expect(again.get('[data-testid="quota"]').text()).toContain('No limit')
  })

  it('opens the main bot in a new window to add a bot and has no token input', async () => {
    const { wrapper } = await mountPage()
    const add = wrapper.get('[data-testid="add-bot"]')
    expect(add.element.tagName).toBe('A')
    expect(add.attributes('href')).toBe('https://t.me/madoumaki_bot')
    expect(add.attributes('target')).toBe('_blank')
    expect(add.attributes('rel')).toContain('noopener')
    expect(wrapper.get('[data-testid="add-hint-forward"]').text()).toContain('Forward the token message BotFather sent you')
    expect(wrapper.get('[data-testid="add-hint-delete"]').text()).toContain('consider deleting the forwarded message')
    expect(wrapper.find('input:not([type="checkbox"])').exists()).toBe(false)
    expect(wrapper.find('textarea').exists()).toBe(false)
    expect(wrapper.html().toLowerCase()).not.toContain('paste')
    expect(wrapper.find('[data-testid="cannot-register"]').exists()).toBe(false)
  })

  it('disables adding at the limit and says why', async () => {
    api.listMyBots.mockResolvedValue(ok(body({ used: 3, can_register: false, cannot_register: 'at_limit' })))
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="add-bot"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="cannot-register"]').classes()).toContain('rg-fieldset-warn')
    expect(wrapper.get('[data-testid="cannot-register"]').text()).toBe('You have registered the maximum of 3. Delete one you no longer use to add another.')
  })

  it.each([
    ['bots_only', 'You can only manage bots you already registered'],
    ['banned', 'Root has banned you from registering bots.'],
    [null, 'You cannot register a new bot right now.'],
  ])('explains why registering is off (%s)', async (reason, text) => {
    api.listMyBots.mockResolvedValue(ok(body({ can_register: false, cannot_register: reason })))
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="add-bot"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="cannot-register"]').text()).toContain(text)
  })

  it('says a bots-only user cannot add a new bot even when the list allows it', async () => {
    useAuthStore().me = { telegram_id: 3, display_name: 'carol', is_root: false, scope: 'bots' }
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="add-bot"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="cannot-register"]').text()).toContain('Replacing the token of an existing bot still works.')
  })

  it('shows the empty state with the add steps still visible', async () => {
    api.listMyBots.mockResolvedValue(ok(body({ items: [], used: 0 })))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="empty"]').text()).toContain('No bots registered yet')
    expect(wrapper.find('[data-testid="add-bot"]').exists()).toBe(true)
    expect(wrapper.find('table').exists()).toBe(false)
  })

  it('shows a load error with retry instead of an empty list', async () => {
    api.listMyBots.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 500 }) })
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="load-error"]').text()).toContain('My bots did not load.')
    expect(wrapper.find('[data-testid="empty"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="used"]').text()).toBe('--')
    expect(wrapper.find('table').exists()).toBe(false)
  })

  it('keeps the list on screen when a reload fails', async () => {
    const { wrapper } = await mountPage()
    api.listMyBots.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 500 }) })
    await wrapper.get('[data-testid="refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="load-error"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="bot-7001"]').exists()).toBe(true)
  })

  it('reloads with the refresh button and when the page becomes visible again', async () => {
    const { wrapper } = await mountPage()
    expect(api.listMyBots).toHaveBeenCalledTimes(1)
    api.listMyBots.mockResolvedValue(ok(body({ items: [...BOTS, { ...BOTS[0], bot_id: 7003, username: 'new_bot' }], used: 3 })))
    await wrapper.get('[data-testid="refresh"]').trigger('click')
    await flushPromises()
    expect(api.listMyBots).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="bot-7003"]').exists()).toBe(true)

    const visibility = vi.spyOn(document, 'visibilityState', 'get')
    visibility.mockReturnValue('hidden')
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(api.listMyBots).toHaveBeenCalledTimes(2)
    visibility.mockReturnValue('visible')
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(api.listMyBots).toHaveBeenCalledTimes(3)
    visibility.mockRestore()
  })

  it('stops listening for visibility after leaving the page', async () => {
    const { wrapper } = await mountPage()
    wrapper.unmount()
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(api.listMyBots).toHaveBeenCalledTimes(1)
  })

  it('marks a disabled bot in red with the stop icon', async () => {
    api.listMyBots.mockResolvedValue(ok(body({ items: [{ ...BOTS[0], state: 'disabled' }] })))
    const { wrapper } = await mountPage()
    const badge = wrapper.get('[data-testid="state-7001"]')
    expect(badge.classes()).toContain('tone-red')
    expect(badge.find('svg, .icon').exists()).toBe(true)
  })

  it('uses the Chinese wording', async () => {
    i18n.global.locale.value = 'zh-CN'
    api.listMyBots.mockResolvedValue(ok(body({ can_register: false, cannot_register: 'at_limit', used: 3 })))
    const { wrapper } = await mountPage()
    expect(wrapper.text()).toContain('把 BotFather 发给你的 token 消息转发过来')
    expect(wrapper.text()).toContain('登记成功后建议删掉那条转发消息')
    expect(wrapper.get('[data-testid="cannot-register"]').text()).toContain('已经登记满 3 个')
    expect(wrapper.get('[data-testid="state-7002"]').text()).toBe('被占用')
  })
})
