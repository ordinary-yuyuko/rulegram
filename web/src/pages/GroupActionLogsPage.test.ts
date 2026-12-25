import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { h, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { groupKey } from '../composables/useGroup'
import type { ActionLogItem, GroupBody } from '../api/gen/types.gen'
import GroupActionLogsPage from './GroupActionLogsPage.vue'

const api = vi.hoisted(() => ({ listActionLogs: vi.fn(), getGroupRetention: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

function group(): GroupBody {
  return {
    id: 12,
    chat_id: -1001234567890,
    title: 'Example group',
    type: 'supergroup',
    bot_status: 'present',
    serving: true,
    joined_at: '2026-12-18T10:00:00Z',
    left_at: null,
    admins_synced_at: '2026-12-18T10:00:00Z',
    admins_stale: false,
    admin_type: 'owner',
    allowed_actions: ['group.view', 'group.actions.view'],
    admins: [],
    settings: { delete_service_messages: [], mute_channel_as_ban: false },
    record_exports: { available: false, delegation: false },
    not_serving_reason: null,
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
  }
}

function item(id: number, over: Partial<ActionLogItem> = {}): ActionLogItem {
  return {
    id,
    bot: { id: 1000000001, username: 'madoumaki_bot', is_instance: true },
    action: 'delete_message',
    blueprint_id: 5,
    blueprint_name: 'ad-check',
    created_at: '2026-12-19T10:00:00Z',
    delete_after: null,
    effective: null,
    merged: null,
    message_id: 42,
    node_id: 'n1',
    node_name: 'Delete it',
    permission: false,
    raw: null,
    reason: null,
    record_id: null,
    result: 'ok',
    seconds: null,
    service_kind: 'join',
    source: 'blueprint',
    target: { id: 777, name: 'Alice' },
    version: 3,
    ...over,
  }
}

function page(items: ActionLogItem[], total = items.length) {
  return { data: { items, total }, response: new Response(null, { status: 200 }) }
}

async function mountPage(path = '/groups/12/action-logs') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups/:groupId', component: { render: () => h('div', 'home') } },
      { path: '/groups/:groupId/action-logs', component: GroupActionLogsPage },
      { path: '/groups/:groupId/records/:recordId', component: { render: () => h('div', 'detail') } },
    ],
  })
  await router.push(path)
  const wrapper = mount(GroupActionLogsPage, {
    global: {
      plugins: [i18n, router],
      provide: { [groupKey as symbol]: { group: ref(group()), setGroup: vi.fn(), reload: vi.fn() } },
    },
  })
  await flushPromises()
  return { wrapper, router }
}

enableAutoUnmount(afterEach)

describe('GroupActionLogsPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    api.listActionLogs.mockReset().mockResolvedValue(page([item(1)]))
    api.getGroupRetention.mockReset().mockResolvedValue({
      data: { effective: { records: 10000, days: 30 } },
      response: new Response(null, { status: 200 }),
    })
  })

  it('shows the retention that actually applies instead of a fixed number', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.text()).not.toContain('90 days')
    expect(wrapper.get('[data-testid="logs-retention"]').text()).toContain('30')
  })

  it('opens the record with where it came from so the record page can link back', async () => {
    api.listActionLogs.mockResolvedValue(page([item(1, { record_id: 900 })]))
    const { wrapper, router } = await mountPage('/groups/12/action-logs?result=failed')
    expect(wrapper.get('[data-testid="open-1"]').attributes('href')).toBe('/groups/12/records/900?result=failed&from=actions')
    await wrapper.get('[data-testid="log-1"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ result: 'failed', from: 'actions' })
  })

  it('follows the address bar when it changes on the same page', async () => {
    const { router } = await mountPage('/groups/12/action-logs?result=failed')
    await router.push('/groups/12/action-logs')
    await flushPromises()
    expect(api.listActionLogs).toHaveBeenLastCalledWith({ path: { group_id: 12 }, query: { page: 1, limit: 50, action: undefined, result: undefined } })
  })

  it('drops the old rows when the new filter fails to load', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="log-1"]').exists()).toBe(true)
    api.listActionLogs.mockRejectedValue(new Error('boom'))
    await wrapper.get('[data-testid="filter-result"]').setValue('failed')
    await flushPromises()
    expect(wrapper.find('[data-testid="log-1"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="logs-load-error"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="logs-empty"]').exists()).toBe(false)
  })

  it('says the page is not open to you and links back to the group home', async () => {
    api.listActionLogs.mockResolvedValue({ error: {}, response: new Response(null, { status: 403 }) })
    const { wrapper } = await mountPage()
    const state = wrapper.get('[data-testid="logs-not-found"]')
    expect(state.text()).toContain(i18n.global.t('records.noAccessDesc'))
    expect(state.get('a').attributes('href')).toBe('/groups/12')
  })

  it('reads filters and page from the address bar', async () => {
    await mountPage('/groups/12/action-logs?action=kick&result=failed&page=2')
    expect(api.listActionLogs).toHaveBeenLastCalledWith({
      path: { group_id: 12 },
      query: { page: 2, limit: 50, action: 'kick', result: 'failed' },
    })
  })

  it('writes filters and page into the address bar', async () => {
    api.listActionLogs.mockResolvedValue(page(Array.from({ length: 50 }, (_, i) => item(100 - i)), 120))
    const { wrapper, router } = await mountPage()
    await wrapper.get('[data-testid="filter-result"]').setValue('failed')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ result: 'failed' })
    await wrapper.get('[data-testid="filter-action"]').setValue('delete_message')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ action: 'delete_message', result: 'failed' })
    expect(api.listActionLogs).toHaveBeenLastCalledWith({
      path: { group_id: 12 },
      query: { page: 1, limit: 50, action: 'delete_message', result: 'failed' },
    })
    const next = wrapper.findAll('button').find((b) => b.text() === '2')
    await next!.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ action: 'delete_message', result: 'failed', page: '2' })
  })

  it('opens the execution record only for rows that have one', async () => {
    api.listActionLogs.mockResolvedValue(page([item(1, { record_id: 900 }), item(2)]))
    const { wrapper, router } = await mountPage()
    await wrapper.get('[data-testid="log-2"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/groups/12/action-logs')
    await wrapper.get('[data-testid="log-1"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/groups/12/records/900')
  })

  it('expands the raw Telegram response', async () => {
    api.listActionLogs.mockResolvedValue(page([item(1, { result: 'failed', reason: 'other', raw: 'Bad Request: weird' })]))
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="raw-1"]').exists()).toBe(false)
    await wrapper.get('[data-testid="raw-toggle-1"]').trigger('click')
    expect(wrapper.get('[data-testid="raw-1"]').text()).toBe('Bad Request: weird')
  })

  it('shows the reason text, or the code itself when there is none', async () => {
    api.listActionLogs.mockResolvedValue(page([item(1, { result: 'failed', reason: 'no_delete_right' }), item(2, { result: 'failed', reason: 'brand_new_code' })]))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="reason-1"]').text()).toBe(i18n.global.t('failure.reason.no_delete_right'))
    expect(wrapper.get('[data-testid="reason-2"]').text()).toBe('brand_new_code')
  })

  it('says which bot did each action', async () => {
    api.listActionLogs.mockResolvedValue(
      page([
        item(1),
        item(2, { bot: { id: 7001, username: 'alice_guard_bot', is_instance: false, owner: { telegram_id: 111, display_name: 'Alice' } } }),
        item(3, { bot: { id: 7002, username: null, is_instance: false, owner: { telegram_id: 222, display_name: 'Bob' } } }),
      ]),
    )
    const { wrapper } = await mountPage()
    expect(wrapper.findAll('thead th').map((th) => th.text())).toContain('Run by bot')
    expect(wrapper.get('[data-testid="bot-1-instance"]').text()).toBe('Instance bot')
    expect(wrapper.get('[data-testid="bot-2-name"]').text()).toBe('@alice_guard_bot')
    expect(wrapper.get('[data-testid="bot-2-owner"]').text()).toBe('Registered by Alice')
    expect(wrapper.get('[data-testid="bot-3-name"]').text()).toBe('Bot ID 7002')
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(wrapper.get('[data-testid="bot-1-instance"]').text()).toBe('本实例 Bot')
    expect(wrapper.get('[data-testid="bot-2-owner"]').text()).toBe('登记人 Alice')
  })

  it('names the reasons that come from the group service bot', async () => {
    api.listActionLogs.mockResolvedValue(page([item(1, { result: 'failed', reason: 'token_invalid' })]))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="reason-1"]').text()).toBe('The token is no longer valid; register the bot again')
  })

  it('names the source of group-setting rows', async () => {
    api.listActionLogs.mockResolvedValue(page([item(1, { source: 'group_setting', action: 'delete_service_message', blueprint_id: null, blueprint_name: null, version: null, node_name: null, service_kind: 'join' })]))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="source-1"]').text()).toBe('Group settings · Member joined')
  })
})
