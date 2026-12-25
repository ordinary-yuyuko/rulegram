import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { groupKey } from '../composables/useGroup'
import type { GroupBody } from '../api/gen/types.gen'
import GroupUsagePage from './GroupUsagePage.vue'

const api = vi.hoisted(() => ({ getGroupUsage: vi.fn() }))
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
    allowed_actions: ['group.view', 'group.llm_upstreams.view'],
    admins: [],
    settings: { delete_service_messages: [], mute_channel_as_ban: false },
    record_exports: { available: false, delegation: false },
    not_serving_reason: null,
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
  }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

const BODY = {
  timezone: 'Europe/Berlin',
  rows: [
    { day: '2026-12-20', group_id: 12, llm_upstream: { kind: 'platform', id: 4 }, quota_unit: 'tokens', source: 'blueprint', requests: 3, ok: 2, input_tokens: 10, output_tokens: 2, cache_tokens: 4, no_token_requests: 1 },
    { day: '2026-12-20', group_id: 12, llm_upstream: { kind: 'group', id: 7 }, quota_unit: null, source: 'blueprint', requests: 1, ok: 1, input_tokens: 5, output_tokens: 1, cache_tokens: 0, no_token_requests: 0 },
  ],
  groups: [{ id: 12, title: 'Example group' }],
  llm_upstreams: [
    { kind: 'platform', id: 4, name: 'Platform GPT' },
    { kind: 'group', id: 7, name: 'Our DeepSeek' },
  ],
  retention_days: 92,
  retained_from: '2026-09-19',
}

async function mountPage() {
  const blank = defineComponent({ render: () => h('div') })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups/:groupId/usage', name: 'groupUsage', component: blank },
      { path: '/groups/:groupId', component: blank },
    ],
  })
  await router.push('/groups/12/usage')
  const wrapper = mount(GroupUsagePage, {
    global: { plugins: [i18n, router], provide: { [groupKey as symbol]: { group: ref(group()), setGroup: vi.fn(), reload: vi.fn() } } },
  })
  await flushPromises()
  return wrapper
}

enableAutoUnmount(afterEach)

describe('GroupUsagePage', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    api.getGroupUsage.mockReset()
    api.getGroupUsage.mockResolvedValue(res(BODY))
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 11, 21, 12, 0, 0))
  })
  afterEach(() => vi.useRealTimers())

  it('asks for this group for the last 7 days, without a group column, and names the time zone', async () => {
    const w = await mountPage()
    expect(api.getGroupUsage).toHaveBeenCalledWith({ path: { group_id: 12 }, query: { from: '2026-12-15', to: '2026-12-21' } })
    expect(w.find('[data-testid="usage-th-group"]').exists()).toBe(false)
    expect(w.find('[data-testid="usage-filter-group"]').exists()).toBe(false)
    expect(w.get('[data-testid="usage-note"]').text()).toContain('Europe/Berlin')
    expect(w.get('[data-testid="usage-row-0"]').text()).toContain('Platform GPT')
    expect(w.get('[data-testid="usage-row-1"]').text()).toContain('Our DeepSeek')
    expect(w.get('[data-testid="usage-cache-0"]').text()).toBe('4')
  })

  it('sends no request for more than 92 days', async () => {
    const w = await mountPage()
    api.getGroupUsage.mockClear()
    await w.get('[data-testid="usage-to"]').setValue('2027-03-18')
    await flushPromises()
    expect(api.getGroupUsage).not.toHaveBeenCalled()
    expect(w.get('[data-testid="usage-range-error"]').text()).toContain('92 days')
  })

  it('sends no request when the end is before the start', async () => {
    const w = await mountPage()
    api.getGroupUsage.mockClear()
    await w.get('[data-testid="usage-to"]').setValue('2026-12-01')
    await flushPromises()
    expect(api.getGroupUsage).not.toHaveBeenCalled()
    expect(w.find('[data-testid="usage-range-error"]').exists()).toBe(true)
  })

  it('says the page is not open to you on 404, with a way back to the group home', async () => {
    api.getGroupUsage.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 404 }) })
    const w = await mountPage()
    const state = w.get('[data-testid="usage-not-found"]')
    expect(state.text()).toContain(i18n.global.t('records.noAccessDesc'))
    expect(state.get('a').attributes('href')).toBe('/groups/12')
  })
})
