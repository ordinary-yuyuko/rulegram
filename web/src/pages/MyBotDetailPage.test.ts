import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { h, type VNodeChild } from 'vue'
import { i18n } from '../i18n'
import type { MyBotChat, MyBotDetail } from '../api/gen/types.gen'
import MyBotDetailPage from './MyBotDetailPage.vue'

const api = vi.hoisted(() => ({
  getMyBot: vi.fn(),
  getMyBotImpact: vi.fn(),
  deleteMyBot: vi.fn(),
  setMyBotGrant: vi.fn(),
  unbindMyBot: vi.fn(),
  retryMyBot: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

interface DialogOptions {
  title: string
  content: () => VNodeChild
  onPositiveClick: () => unknown
}
const dialogWarning = vi.hoisted(() => vi.fn())
const dialogError = vi.hoisted(() => vi.fn())
const messageSuccess = vi.hoisted(() => vi.fn())
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => ({ warning: dialogWarning, error: dialogError }),
  useMessage: () => ({ success: messageSuccess }),
}))

const now = Date.now()
const ago = (sec: number) => new Date(now - sec * 1000).toISOString()

const IN_USE: MyBotChat = { chat_id: -100123, title: 'Alpha', group_id: 12, status: 'present', is_admin: true, my_admin_type: 'owner', in_use: true, allowed: true, auto_off_reason: null, unavailable: null }
const IDLE: MyBotChat = { chat_id: -100789, title: 'Gamma', group_id: 14, status: 'present', is_admin: false, my_admin_type: 'admin', in_use: false, allowed: true, auto_off_reason: null, unavailable: null }
const ABSENT: MyBotChat = { chat_id: -100456, title: 'Beta', group_id: null, status: 'present', is_admin: false, my_admin_type: null, in_use: false, allowed: false, auto_off_reason: null, unavailable: 'main_bot_absent' }
const AUTO_OFF: MyBotChat = { chat_id: -100999, title: 'Delta', group_id: 15, status: 'present', is_admin: false, my_admin_type: null, in_use: false, allowed: false, auto_off_reason: 'lost_admin', unavailable: null }
const UNSYNCED: MyBotChat = { chat_id: -100555, title: 'Epsilon', group_id: 16, status: 'present', is_admin: false, my_admin_type: null, in_use: false, allowed: false, auto_off_reason: null, unavailable: 'admins_unknown' }

function detail(over: Partial<MyBotDetail> = {}): MyBotDetail {
  return {
    bot_id: 7001,
    username: 'guard_bot',
    name: 'Guard',
    state: 'ok',
    reads_all_messages: false,
    registered_at: ago(86400 * 9),
    groups_in_use: 1,
    idle_since: null,
    chats: [IN_USE, IDLE, ABSENT, AUTO_OFF, UNSYNCED],
    ...over,
  }
}

function ok(data?: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function fail(status: number, reason?: string, headers: Record<string, string> = {}) {
  return { data: undefined, error: {}, response: new Response(null, { status, headers: { ...(reason ? { 'X-Madoumaki-Reason': reason } : {}), ...headers } }) }
}

function dialogText(o: DialogOptions) {
  return mount({ render: () => h('div', [o.content() as never]) }).text()
}

async function mountPage(id = 7001) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/my/bots', component: { template: '<div />' } },
      { path: '/my/bots/:botId', component: MyBotDetailPage },
    ],
  })
  await router.push(`/my/bots/${id}`)
  await router.isReady()
  const wrapper = mount(MyBotDetailPage, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return { wrapper, router }
}

async function flip(wrapper: VueWrapper, chatId: number, checked: boolean) {
  const input = wrapper.get(`[data-testid="grant-${chatId}"]`)
  ;(input.element as HTMLInputElement).checked = checked
  await input.trigger('change')
  await flushPromises()
}

enableAutoUnmount(afterEach)

describe('MyBotDetailPage', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    api.getMyBot.mockReset().mockResolvedValue(ok(detail()))
    api.getMyBotImpact.mockReset().mockResolvedValue(ok({ groups: [{ group_id: 12, title: 'Alpha' }] }))
    api.deleteMyBot.mockReset().mockResolvedValue(ok(undefined, 204))
    api.setMyBotGrant.mockReset().mockResolvedValue(ok(undefined, 204))
    api.unbindMyBot.mockReset().mockResolvedValue(ok(undefined, 204))
    api.retryMyBot.mockReset().mockResolvedValue(ok(undefined, 204))
    dialogWarning.mockReset().mockImplementation(() => ({}))
    dialogError.mockReset().mockImplementation(() => ({}))
    messageSuccess.mockReset()
  })

  it('loads the bot from the route', async () => {
    const { wrapper } = await mountPage()
    expect(api.getMyBot).toHaveBeenCalledWith({ path: { bot_id: 7001 } })
    expect(wrapper.find('h1').text()).toBe('@guard_bot')
  })

  it.each([
    ['ok', 'OK', 'is receiving updates'],
    ['token_invalid', 'Token invalid', 'register it again'],
    ['occupied', 'Occupied', 'must be used only by Madoumaki'],
    ['disabled', 'Disabled', 'Contact Root'],
  ] as const)('explains the %s state and how to recover', async (state, label, desc) => {
    api.getMyBot.mockResolvedValue(ok(detail({ state })))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="state"]').text()).toBe(label)
    expect(wrapper.get('[data-testid="state-desc"]').text()).toContain(desc)
    expect(wrapper.find('[data-testid="retry"]').exists()).toBe(state === 'occupied')
    expect(wrapper.find('[data-testid="occupied-hint"]').exists()).toBe(state === 'occupied')
  })

  it('retries an occupied bot and reloads', async () => {
    api.getMyBot.mockResolvedValue(ok(detail({ state: 'occupied' })))
    const { wrapper } = await mountPage()
    api.getMyBot.mockResolvedValue(ok(detail()))
    await wrapper.get('[data-testid="retry"]').trigger('click')
    await flushPromises()
    expect(api.retryMyBot).toHaveBeenCalledWith({ path: { bot_id: 7001 } })
    expect(messageSuccess).toHaveBeenCalledWith('The bot is receiving updates again')
    expect(wrapper.get('[data-testid="state"]').text()).toBe('OK')
  })

  it('says when retrying is rate limited', async () => {
    api.getMyBot.mockResolvedValue(ok(detail({ state: 'occupied' })))
    api.retryMyBot.mockResolvedValue(fail(429, 'bot_retry_rate_limited', { 'Retry-After': '42' }))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="retry"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="notice"]').text()).toBe('You can retry once a minute. Try again in 42 seconds.')
  })

  it('shows privacy mode', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="privacy"]').text()).toContain('On')
    api.getMyBot.mockResolvedValue(ok(detail({ reads_all_messages: true })))
    const again = (await mountPage()).wrapper
    expect(again.get('[data-testid="privacy"]').text()).toContain('It can read every group message.')
  })

  it('greys out a group the main bot never registered and says why', async () => {
    const { wrapper } = await mountPage()
    const row = wrapper.get(`[data-testid="chat-${ABSENT.chat_id}"]`)
    expect(row.classes()).toContain('off')
    expect(wrapper.get(`[data-testid="grant-${ABSENT.chat_id}"]`).attributes('disabled')).toBeDefined()
    expect(row.get('[data-testid="chat-note-locked"]').text()).toContain('never registered this group')
    expect(wrapper.get(`[data-testid="grant-${UNSYNCED.chat_id}"]`).attributes('disabled')).toBeUndefined()
    expect(wrapper.get(`[data-testid="chat-${UNSYNCED.chat_id}"] [data-testid="chat-note-admins"]`).text()).toContain('You can still switch it manually')
  })

  it('marks a switch that was turned off because the registrant lost admin', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get(`[data-testid="chat-${AUTO_OFF.chat_id}"] [data-testid="chat-note-auto"]`).text()).toBe(
      'Turned off automatically because you are no longer an admin of this group.',
    )
    expect(wrapper.find(`[data-testid="chat-${IN_USE.chat_id}"] [data-testid="chat-note-auto"]`).exists()).toBe(false)
  })

  it('shows the hint for missing groups', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="chats-hint"]').text()).toBe('Missing a group? Send a message in that group and it will show up.')
  })

  it('confirms before turning off a group that is using the bot', async () => {
    const { wrapper } = await mountPage()
    await flip(wrapper, IN_USE.chat_id, false)
    expect(dialogWarning).toHaveBeenCalledTimes(1)
    const o = dialogWarning.mock.calls[0][0] as DialogOptions
    expect(dialogText(o)).toContain('unbinds the group right away')
    expect(api.setMyBotGrant).not.toHaveBeenCalled()
    expect((wrapper.get(`[data-testid="grant-${IN_USE.chat_id}"]`).element as HTMLInputElement).checked).toBe(true)

    await o.onPositiveClick()
    await flushPromises()
    expect(api.setMyBotGrant).toHaveBeenCalledWith({ path: { bot_id: 7001 }, body: { group_id: 12, allowed: false } })
  })

  it('turns a group off without confirming when it is not using the bot', async () => {
    const { wrapper } = await mountPage()
    await flip(wrapper, IDLE.chat_id, false)
    expect(dialogWarning).not.toHaveBeenCalled()
    expect(api.setMyBotGrant).toHaveBeenCalledWith({ path: { bot_id: 7001 }, body: { group_id: 14, allowed: false } })
    expect(messageSuccess).toHaveBeenCalledWith('"Gamma" can no longer use it')
  })

  it('turns a group on and reports a main_bot_absent conflict', async () => {
    api.setMyBotGrant.mockResolvedValue(fail(409, 'main_bot_absent'))
    const { wrapper } = await mountPage()
    await flip(wrapper, AUTO_OFF.chat_id, true)
    expect(api.setMyBotGrant).toHaveBeenCalledWith({ path: { bot_id: 7001 }, body: { group_id: 15, allowed: true } })
    expect(wrapper.get('[data-testid="notice"]').text()).toContain('never registered this group')
  })

  it('unbinds a group after confirming', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.find(`[data-testid="unbind-${IDLE.chat_id}"]`).exists()).toBe(false)
    await wrapper.get(`[data-testid="unbind-${IN_USE.chat_id}"]`).trigger('click')
    expect(api.unbindMyBot).not.toHaveBeenCalled()
    await (dialogWarning.mock.calls[0][0] as DialogOptions).onPositiveClick()
    await flushPromises()
    expect(api.unbindMyBot).toHaveBeenCalledWith({ path: { bot_id: 7001 }, body: { group_id: 12 } })
  })

  it('lists the affected groups before deleting', async () => {
    const { wrapper, router } = await mountPage()
    await wrapper.get('[data-testid="delete"]').trigger('click')
    await flushPromises()
    expect(api.getMyBotImpact).toHaveBeenCalledWith({ path: { bot_id: 7001 } })
    expect(dialogError).toHaveBeenCalledTimes(1)
    const o = dialogError.mock.calls[0][0] as DialogOptions
    expect(o.title).toBe('Delete this bot')
    expect(dialogText(o)).toContain('These groups will be unbound right away:')
    expect(dialogText(o)).toContain('Alpha')
    expect(api.deleteMyBot).not.toHaveBeenCalled()

    await o.onPositiveClick()
    await flushPromises()
    expect(api.deleteMyBot).toHaveBeenCalledWith({ path: { bot_id: 7001 } })
    expect(messageSuccess).toHaveBeenCalledWith('Deleted @guard_bot')
    expect(router.currentRoute.value.path).toBe('/my/bots')
  })

  it('says no group is affected when none uses the bot', async () => {
    api.getMyBotImpact.mockResolvedValue(ok({ groups: [] }))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="delete"]').trigger('click')
    await flushPromises()
    expect(dialogText(dialogError.mock.calls[0][0] as DialogOptions)).toContain('No group is using it right now.')
  })

  it('does not offer deleting when the impact check fails', async () => {
    api.getMyBotImpact.mockResolvedValue(fail(500))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="delete"]').trigger('click')
    await flushPromises()
    expect(dialogError).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="notice"]').text()).toContain('so it was not deleted')
  })

  it('shows not found for a bot that is not mine', async () => {
    api.getMyBot.mockResolvedValue(fail(404))
    const { wrapper } = await mountPage(9999)
    expect(wrapper.get('[data-testid="not-found"]').text()).toContain('Bot not found')
    expect(wrapper.find('[data-testid="delete"]').exists()).toBe(false)
  })

  it('drops the old content when the bot is gone after an action', async () => {
    const { wrapper } = await mountPage()
    api.unbindMyBot.mockResolvedValue(fail(409, 'not_bound'))
    api.getMyBot.mockResolvedValue(fail(404))
    await wrapper.get(`[data-testid="unbind-${IN_USE.chat_id}"]`).trigger('click')
    await (dialogWarning.mock.calls[0][0] as DialogOptions).onPositiveClick()
    await flushPromises()
    expect(wrapper.find('[data-testid="not-found"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="status"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="delete"]').exists()).toBe(false)
  })

  it('reloads with the refresh button and when the page becomes visible again', async () => {
    const { wrapper } = await mountPage()
    expect(api.getMyBot).toHaveBeenCalledTimes(1)
    await wrapper.get('[data-testid="refresh"]').trigger('click')
    await flushPromises()
    expect(api.getMyBot).toHaveBeenCalledTimes(2)
    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(api.getMyBot).toHaveBeenCalledTimes(3)
    visibility.mockRestore()
    wrapper.unmount()
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(api.getMyBot).toHaveBeenCalledTimes(3)
  })
})
