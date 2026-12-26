import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import RootBotsPage from './RootBotsPage.vue'

const api = vi.hoisted(() => ({
  listUserBots: vi.fn(),
  getBotLeader: vi.fn(),
  setUserBotDisabled: vi.fn(),
  getBotRegistrant: vi.fn(),
  setBotRegistrant: vi.fn(),
  getBotSettings: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const dialog = vi.hoisted(() => ({ warning: vi.fn(), error: vi.fn() }))
const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
vi.mock('naive-ui', async (orig) => {
  const naive = await orig<typeof import('naive-ui')>()
  const { defineComponent, h } = await import('vue')
  const NDrawer = defineComponent({
    props: { show: Boolean, width: [String, Number] },
    emits: ['update:show'],
    setup(props, { slots, emit }) {
      return () =>
        props.show
          ? h('div', { 'data-testid': 'drawer', 'data-width': String(props.width) }, [
              h('button', { type: 'button', 'data-testid': 'drawer-close', onClick: () => { emit('update:show', false); } }),
              slots.default?.(),
            ])
          : null
    },
  })
  const NDrawerContent = defineComponent({
    props: { title: String },
    setup(props, { slots }) {
      return () => h('div', [h('h2', props.title), slots.default?.()])
    },
  })
  return { ...naive, NDrawer, NDrawerContent, useDialog: () => dialog, useMessage: () => toast }
})

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number, reason = '', errors: unknown[] = []) {
  return { data: undefined, error: { status, errors }, response: new Response(null, { status, headers: reason ? { 'X-Madoumaki-Reason': reason } : undefined }) }
}

const ALICE = { telegram_id: 111, display_name: 'Alice' }

function bot(id: number, extra: Record<string, unknown> = {}) {
  return {
    bot_id: id,
    username: `b${id}_bot`,
    name: `Bot ${id}`,
    owner: ALICE,
    state: 'ok',
    disabled: false,
    reads_all_messages: false,
    registered_at: '2026-12-18T10:00:00Z',
    idle_since: null,
    last_update_at: new Date(Date.now() - 120_000).toISOString(),
    groups: [
      { group_id: 12, title: 'Alpha' },
      { group_id: 13, title: 'Beta' },
      { group_id: 14, title: 'Gamma' },
    ],
    ...extra,
  }
}

function list(items: unknown[], total = items.length, limit_total = 200) {
  return res({ items, total, limit_total })
}

const LEADER = { held: true, id: 'a1b2c3', host: 'madoumaki-1', since: new Date(Date.now() - 600_000).toISOString() }

const REGISTRANT = {
  telegram_id: 111,
  display_name: 'Alice',
  banned: false,
  bot_limit: null,
  registered_today: 3,
  bots: [
    { bot_id: 7001, username: 'b7001_bot', name: 'Bot 7001', state: 'ok', reads_all_messages: false, registered_at: '2026-12-18T10:00:00Z', groups_in_use: 3, idle_since: null },
    { bot_id: 7002, username: 'b7002_bot', name: 'Bot 7002', state: 'occupied', reads_all_messages: true, registered_at: '2026-12-18T10:00:00Z', groups_in_use: 0, idle_since: null },
  ],
}

type W = Awaited<ReturnType<typeof mountPage>>

async function mountPage(path = '/root/bots') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/root/bots', component: RootBotsPage },
      { path: '/:p(.*)*', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  const wrapper = mount(RootBotsPage, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return Object.assign(wrapper, { router })
}

function content(opts: { content: unknown }) {
  const c = opts.content
  if (typeof c === 'string') return c
  return mount({ render: c as () => unknown }, { global: { plugins: [i18n] } }).text()
}

function lastQuery() {
  return api.listUserBots.mock.calls.at(-1)![0].query
}

async function openDrawer(w: W, botId = 7001) {
  await w.get(`[data-testid="registrant-${botId}"]`).trigger('click')
  await flushPromises()
  return w.get('[data-testid="registrant-drawer"]')
}

enableAutoUnmount(afterEach)

describe('RootBotsPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    for (const fn of [...Object.values(api), dialog.warning, dialog.error, toast.success, toast.error]) fn.mockReset()
    dialog.warning.mockImplementation(() => ({}))
    dialog.error.mockImplementation(() => ({}))
    api.listUserBots.mockResolvedValue(list([bot(7001), bot(7002, { state: 'disabled', disabled: true, groups: [], last_update_at: null, idle_since: '2026-12-20T10:00:00Z' })]))
    api.getBotLeader.mockResolvedValue(res(LEADER))
    api.setUserBotDisabled.mockImplementation(({ body }) => Promise.resolve(res(body)))
    api.getBotRegistrant.mockResolvedValue(res(REGISTRANT))
    api.setBotRegistrant.mockImplementation(({ body }) => Promise.resolve(res({ ...REGISTRANT, ...body })))
    api.getBotSettings.mockResolvedValue(res({ register_per_minute: 2, register_per_day: 10, total_limit: 200, per_user_limit: 2, recycle_days: 30 }))
  })

  it('shows the process receiving updates at the top, then every bot with its registrant, groups, state and last update', async () => {
    const w = await mountPage()
    expect(api.listUserBots).toHaveBeenCalledWith({ query: { page: 1, limit: 50, q: undefined, state: undefined } })
    const leader = w.get('[data-testid="leader"]')
    expect(leader.text()).toContain('Process receiving updates')
    expect(w.get('[data-testid="leader-host"]').text()).toBe('madoumaki-1')
    expect(leader.text()).toContain('a1b2c3')
    expect(leader.text()).toContain('since 10 minutes ago')
    expect(w.get('[data-testid="used"]').text()).toBe('2 registered / instance limit 200')

    const row = w.get('[data-testid="bot-7001"]')
    expect(row.text()).toContain('@b7001_bot')
    expect(row.text()).toContain('Bot 7001')
    expect(w.get('[data-testid="registrant-7001"]').text()).toBe('Alice')
    expect(w.get('[data-testid="registrant-7001"]').attributes('aria-label')).toBe('View registrant Alice')
    expect(row.text()).toContain('111')
    const groups = w.get('[data-testid="groups-7001"]')
    expect(groups.findAll('a').map((a) => [a.text(), a.attributes('href')])).toEqual([
      ['Alpha', '/groups/12'],
      ['Beta', '/groups/13'],
    ])
    expect(groups.text()).toContain('1 more groups')
    expect(groups.text()).not.toContain('Gamma')
    const more = w.get('[data-testid="more-groups-7001"]')
    expect(more.attributes('aria-expanded')).toBe('false')
    await more.trigger('click')
    expect(more.attributes('aria-expanded')).toBe('true')
    expect(groups.findAll('a').map((a) => a.text())).toEqual(['Alpha', 'Beta', 'Gamma'])
    expect(w.get('[data-testid="state-badge-7001"]').text()).toBe('OK')
    expect(w.get('[data-testid="state-badge-7001"]').classes()).toContain('tone-good')
    expect(w.get('[data-testid="last-7001"]').text()).toBe('2 minutes ago')
    expect(w.find('[data-testid="disable-7001"]').exists()).toBe(true)

    expect(w.get('[data-testid="state-badge-7002"]').text()).toBe('Disabled')
    expect(w.get('[data-testid="last-7002"]').text()).toBe('Never received')
    expect(w.get('[data-testid="groups-7002"]').text()).toContain('No group uses it')
    expect(w.find('[data-testid="enable-7002"]').exists()).toBe(true)
    expect(w.find('[data-testid="disable-7002"]').exists()).toBe(false)
    expect(w.find('[data-testid="banned-7002"]').exists()).toBe(false)
  })

  it('warns when no process receives updates', async () => {
    api.getBotLeader.mockResolvedValue(res({ held: false, id: null, host: null, since: null }))
    const w = await mountPage()
    expect(w.get('[data-testid="leader"]').classes()).toContain('off')
    expect(w.get('[data-testid="leader-none"]').text()).toBe('No process is receiving updates right now, so no user bot gets any.')
    expect(w.find('[data-testid="leader-host"]').exists()).toBe(false)
  })

  it('says so when the process cannot be read, and still lists the bots', async () => {
    api.getBotLeader.mockResolvedValue(failed(503))
    const w = await mountPage()
    expect(w.get('[data-testid="leader"]').text()).toContain('Could not read which process is receiving updates.')
    expect(w.find('[data-testid="bot-7001"]').exists()).toBe(true)
  })

  it('filters by state, goes back to the first page and tells an empty filter from an empty list', async () => {
    api.listUserBots.mockResolvedValue(list([bot(7001)], 120))
    const w = await mountPage()
    await w.get('[aria-label="Page 2"]').trigger('click')
    await flushPromises()
    expect(lastQuery()).toMatchObject({ page: 2 })

    api.listUserBots.mockResolvedValue(list([]))
    await w.get('[data-testid="state-token_invalid"]').trigger('click')
    await flushPromises()
    expect(lastQuery()).toEqual({ page: 1, limit: 50, q: undefined, state: 'token_invalid' })
    expect(w.get('[data-testid="state-token_invalid"]').attributes('aria-pressed')).toBe('true')
    expect(w.get('[data-testid="empty"]').text()).toBe('No user bots match these filters')
    expect(w.find('[data-testid="used"]').exists()).toBe(false)

    await w.get('[data-testid="clear-filters"]').trigger('click')
    await flushPromises()
    expect(lastQuery()).toEqual({ page: 1, limit: 50, q: undefined, state: undefined })
    expect(w.get('[data-testid="empty"]').text()).toBe('Nobody has registered a user bot yet')
  })

  it('reads the search, state and page from the address and writes changes back', async () => {
    api.listUserBots.mockResolvedValue(list([bot(7001)], 120))
    const w = await mountPage('/root/bots?q=abc&state=occupied&page=2')
    expect(lastQuery()).toEqual({ page: 2, limit: 50, q: 'abc', state: 'occupied' })
    expect((w.get('[data-testid="search"]').element as HTMLInputElement).value).toBe('abc')
    await w.get('[data-testid="state-ok"]').trigger('click')
    await flushPromises()
    expect(w.router.currentRoute.value.query).toEqual({ q: 'abc', state: 'ok' })
    expect(lastQuery()).toEqual({ page: 1, limit: 50, q: 'abc', state: 'ok' })
    await w.get('[aria-label="Page 3"]').trigger('click')
    await flushPromises()
    expect(w.router.currentRoute.value.query).toEqual({ q: 'abc', state: 'ok', page: '3' })
  })

  it('ignores an unknown state in the address', async () => {
    await mountPage('/root/bots?state=nope')
    expect(lastQuery()).toEqual({ page: 1, limit: 50, q: undefined, state: undefined })
  })

  it('searches by the typed text', async () => {
    const w = await mountPage()
    await w.get('[data-testid="search"]').setValue(' @b7001 ')
    await w.get('[data-testid="search"]').trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(lastQuery()).toMatchObject({ page: 1, q: '@b7001' })
  })

  it('names the registrant ban on a bot that is disabled only because of it', async () => {
    api.listUserBots.mockResolvedValue(list([bot(7003, { state: 'disabled', disabled: false })]))
    const w = await mountPage()
    expect(w.get('[data-testid="banned-7003"]').text()).toBe('Registrant banned')
    expect(w.find('[data-testid="disable-7003"]').exists()).toBe(true)
  })

  it('asks before disabling, lists the groups that will be unbound and reloads after', async () => {
    const w = await mountPage()
    await w.get('[data-testid="disable-7001"]').trigger('click')
    expect(api.setUserBotDisabled).not.toHaveBeenCalled()
    const opts = dialog.warning.mock.calls[0][0]
    expect(opts.title).toBe('Disable @b7001_bot')
    const text = content(opts)
    expect(text).toContain('every group using it is unbound at once')
    expect(text).toContain('Groups that will be unbound:')
    for (const g of ['Alpha', 'Beta', 'Gamma']) expect(text).toContain(g)

    expect(opts.positiveText).toBe('Disable')
    const before = api.listUserBots.mock.calls.length
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.setUserBotDisabled).toHaveBeenCalledWith({ path: { bot_id: 7001 }, body: { disabled: true } })
    expect(toast.success).toHaveBeenCalledWith('@b7001_bot disabled')
    expect(api.listUserBots.mock.calls.length).toBe(before + 1)
  })

  it('re-enables a disabled bot without asking', async () => {
    const w = await mountPage()
    await w.get('[data-testid="enable-7002"]').trigger('click')
    await flushPromises()
    expect(dialog.warning).not.toHaveBeenCalled()
    expect(api.setUserBotDisabled).toHaveBeenCalledWith({ path: { bot_id: 7002 }, body: { disabled: false } })
    expect(toast.success).toHaveBeenCalledWith('@b7002_bot re-enabled')
  })

  it('keeps the state and says so when disabling fails', async () => {
    api.setUserBotDisabled.mockResolvedValue(failed(500))
    const w = await mountPage()
    await w.get('[data-testid="disable-7001"]').trigger('click')
    await dialog.warning.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    expect(toast.error).not.toHaveBeenCalled()
    expect(w.get('[data-testid="action-error"]').text()).toContain('Not changed. The bot keeps its previous state.')
    expect(w.find('[data-testid="disable-7001"]').exists()).toBe(true)
  })

  it('opens the registrant drawer with the ban, the limit, their bots and today’s registrations', async () => {
    const w = await mountPage()
    expect(w.find('[data-testid="drawer"]').exists()).toBe(false)
    const d = await openDrawer(w)
    expect(api.getBotRegistrant).toHaveBeenCalledWith({ path: { tg_id: 111 } })
    expect(w.get('[data-testid="drawer"]').text()).toContain('Registrant')
    expect(d.get('[data-testid="registrant-name"]').text()).toBe('Alice')
    expect(d.get('[data-testid="registered-today"]').text()).toBe('3 times')
    expect((d.get('[data-testid="reg-banned"]').element as HTMLInputElement).checked).toBe(false)
    expect(d.get('[data-testid="reg-limit-default"]').text()).toBe('Follow the default (2)')
    expect(d.get('[data-testid="reg-limit-default"]').attributes('aria-checked')).toBe('true')
    expect(d.find('[data-testid="reg-limit"]').exists()).toBe(false)
    const bots = d.get('[data-testid="registrant-bots"]').findAll('li')
    expect(bots.map((li) => li.text())).toEqual(['@b7001_botOKUsed by 3 groups', '@b7002_botOccupiedNo group uses it'])
    expect(d.get('[data-testid="reg-save"]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-testid="drawer"]').attributes('data-width')).toBe('min(440px, 100vw)')
  })

  it('closes the drawer at once when nothing changed', async () => {
    const w = await mountPage()
    await openDrawer(w)
    await w.get('[data-testid="drawer-close"]').trigger('click')
    expect(dialog.warning).not.toHaveBeenCalled()
    expect(w.find('[data-testid="drawer"]').exists()).toBe(false)
  })

  it('asks before closing the drawer with unsaved changes', async () => {
    const w = await mountPage()
    const d = await openDrawer(w)
    await d.get('[data-testid="reg-banned"]').setValue(true)
    await w.get('[data-testid="drawer-close"]').trigger('click')
    expect(w.find('[data-testid="drawer"]').exists()).toBe(true)
    const opts = dialog.warning.mock.calls[0][0]
    expect(opts.positiveText).toBe('Discard changes')
    await opts.onPositiveClick()
    await flushPromises()
    expect(w.find('[data-testid="drawer"]').exists()).toBe(false)
  })

  it('sets a custom limit for the registrant and refuses one outside 0–100 before sending', async () => {
    const w = await mountPage()
    const d = await openDrawer(w)
    await d.get('[data-testid="reg-limit-custom"]').trigger('click')
    await d.get('[data-testid="reg-limit"]').setValue('101')
    await d.get('[data-testid="registrant-form"]').trigger('submit')
    await flushPromises()
    expect(api.setBotRegistrant).not.toHaveBeenCalled()
    expect(d.get('[data-testid="reg-limit-error"]').text()).toBe('Enter a whole number from 0 to 100')

    await d.get('[data-testid="reg-limit"]').setValue('5')
    await d.get('[data-testid="registrant-form"]').trigger('submit')
    await flushPromises()
    expect(dialog.warning).not.toHaveBeenCalled()
    expect(api.setBotRegistrant).toHaveBeenCalledWith({ path: { tg_id: 111 }, body: { banned: false, bot_limit: 5 } })
    expect(toast.success).toHaveBeenCalledWith('Registrant settings saved')
  })

  it('explains that a person who never signed in cannot get a limit', async () => {
    api.setBotRegistrant.mockResolvedValue(failed(409, 'no_account'))
    const w = await mountPage()
    const d = await openDrawer(w)
    await d.get('[data-testid="reg-limit-custom"]').trigger('click')
    await d.get('[data-testid="reg-limit"]').setValue('1')
    await d.get('[data-testid="registrant-form"]').trigger('submit')
    await flushPromises()
    expect(d.get('[data-testid="reg-limit-error"]').text()).toContain('never signed in')
    expect(d.find('[data-testid="registrant-error"]').exists()).toBe(false)
  })

  it('asks before banning, sends the ban with the current limit and reloads the list', async () => {
    const w = await mountPage()
    const d = await openDrawer(w)
    await d.get('[data-testid="reg-banned"]').setValue(true)
    await d.get('[data-testid="registrant-form"]').trigger('submit')
    expect(api.setBotRegistrant).not.toHaveBeenCalled()
    const opts = dialog.warning.mock.calls[0][0]
    expect(opts.title).toBe('Ban registrant')
    expect(content(opts)).toBe('This disables the 2 bots registered by Alice, and every group using them is unbound at once.')
    const before = api.listUserBots.mock.calls.length
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.setBotRegistrant).toHaveBeenCalledWith({ path: { tg_id: 111 }, body: { banned: true, bot_limit: null } })
    expect(api.listUserBots.mock.calls.length).toBe(before + 1)
    expect(w.get('[data-testid="registrant-drawer"]').text()).toContain('Registrant banned')
  })

  it('offers a retry when the registrant does not load', async () => {
    api.getBotRegistrant.mockResolvedValue(failed(500))
    const w = await mountPage()
    const d = await openDrawer(w)
    expect(d.find('[data-testid="registrant-load-failed"]').exists()).toBe(true)
    api.getBotRegistrant.mockResolvedValue(res(REGISTRANT))
    await d.get('[data-testid="registrant-load-failed"] button').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="registered-today"]').text()).toBe('3 times')
  })

  it('offers a retry when the list does not load', async () => {
    api.listUserBots.mockResolvedValue(failed(500))
    const w = await mountPage()
    expect(w.get('[data-testid="load-error"]').text()).toContain('Could not load the user bots.')
    api.listUserBots.mockResolvedValue(list([bot(7001)]))
    await w.get('[data-testid="load-error"] button').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="bot-7001"]').exists()).toBe(true)
  })

  it('shows not found when the caller is not Root', async () => {
    api.listUserBots.mockResolvedValue(failed(404))
    const w = await mountPage()
    expect(w.find('[data-testid="not-found"]').exists()).toBe(true)
  })

  it('uses the agreed words in Chinese', async () => {
    i18n.global.locale.value = 'zh-CN'
    const w = await mountPage()
    await openDrawer(w)
    const text = w.text()
    expect(text).toContain('当前负责收更新的进程')
    expect(text).toContain('登记人')
    for (const banned of ['所有者', '绑定版本', '主租约']) expect(text).not.toContain(banned)
  })
})
