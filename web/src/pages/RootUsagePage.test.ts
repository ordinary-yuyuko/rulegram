import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { defineComponent, h } from 'vue'
import { i18n } from '../i18n'
import RootUsagePage from './RootUsagePage.vue'

const api = vi.hoisted(() => ({ getRootUsage: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

const BODY = {
  timezone: 'Asia/Shanghai',
  rows: [
    { day: '2026-12-20', group_id: 12, llm_upstream: { kind: 'platform', id: 4 }, quota_unit: null, source: 'blueprint', requests: 3, ok: 3, input_tokens: 10, output_tokens: 2, cache_tokens: 4, no_token_requests: 0 },
    { day: '2026-12-20', group_id: 13, llm_upstream: { kind: 'group', id: 7 }, quota_unit: null, source: 'dry_run', requests: 1, ok: 1, input_tokens: 5, output_tokens: 1, cache_tokens: 0, no_token_requests: 0 },
  ],
  groups: [
    { id: 12, title: 'Example group' },
    { id: 13, title: 'Other group' },
  ],
  llm_upstreams: [
    { kind: 'platform', id: 4, name: 'Platform GPT' },
    { kind: 'group', id: 7, name: 'Our DeepSeek' },
  ],
  retention_days: 92,
  retained_from: '2026-09-19',
}

async function mountPage(path = '/root/usage') {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/root/usage', name: 'rootUsage', component: defineComponent({ render: () => h('div') }) }] })
  await router.push(path)
  const wrapper = mount(RootUsagePage, { global: { plugins: [i18n, router] } })
  await flushPromises()
  return Object.assign(wrapper, { router })
}

enableAutoUnmount(afterEach)

describe('RootUsagePage', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    api.getRootUsage.mockReset()
    api.getRootUsage.mockResolvedValue(res(BODY))
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 11, 21, 12, 0, 0))
  })
  afterEach(() => vi.useRealTimers())

  it('asks for the last 7 days by default and shows the group column and the time zone', async () => {
    const w = await mountPage()
    expect(api.getRootUsage).toHaveBeenCalledWith({ query: { from: '2026-12-15', to: '2026-12-21' } })
    expect((w.get('[data-testid="usage-from"]').element as HTMLInputElement).value).toBe('2026-12-15')
    expect((w.get('[data-testid="usage-to"]').element as HTMLInputElement).value).toBe('2026-12-21')
    expect(w.find('[data-testid="usage-th-group"]').exists()).toBe(true)
    expect(w.get('[data-testid="usage-total-cache"]').text()).toBe('4')
    expect(w.get('[data-testid="usage-note"]').text()).toContain('Asia/Shanghai')
  })

  it('sends no request for more than 92 days and says why', async () => {
    const w = await mountPage()
    api.getRootUsage.mockClear()
    await w.get('[data-testid="usage-from"]').setValue('2026-09-20')
    await flushPromises()
    expect(api.getRootUsage).not.toHaveBeenCalled()
    expect(w.get('[data-testid="usage-range-error"]').text()).toContain('92 days')

    await w.get('[data-testid="usage-from"]').setValue('2026-09-21')
    await flushPromises()
    expect(api.getRootUsage).toHaveBeenCalledWith({ query: { from: '2026-09-21', to: '2026-12-21' } })
    expect(w.find('[data-testid="usage-range-error"]').exists()).toBe(false)
  })

  it('filters by group and by LLM upstream', async () => {
    const w = await mountPage()
    await w.get('[data-testid="usage-filter-group"]').setValue('12')
    await flushPromises()
    expect(api.getRootUsage).toHaveBeenLastCalledWith({ query: { from: '2026-12-15', to: '2026-12-21', group_id: 12 } })

    await w.get('[data-testid="usage-filter-upstream"]').setValue('group:7')
    await flushPromises()
    expect(api.getRootUsage).toHaveBeenLastCalledWith({
      query: { from: '2026-12-15', to: '2026-12-21', group_id: 12, llm_upstream_kind: 'group', llm_upstream_id: 7 },
    })
    const options = w.findAll('[data-testid="usage-filter-group"] option').map((o) => o.text())
    expect(options).toEqual(['All groups', 'Example group', 'Other group'])
    expect(w.router.currentRoute.value.query).toEqual({ group: '12', llm_upstream: 'group:7' })
  })

  it('starts from the filters in the address', async () => {
    await mountPage('/root/usage?group=13&llm_upstream=platform:4&from=2026-12-10')
    expect(api.getRootUsage).toHaveBeenLastCalledWith({
      query: { from: '2026-12-10', to: '2026-12-21', group_id: 13, llm_upstream_kind: 'platform', llm_upstream_id: 4 },
    })
  })

  it('shows a whole-page not-found state on 404', async () => {
    api.getRootUsage.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 404 }) })
    const w = await mountPage()
    expect(w.get('[data-testid="usage-not-found"]').text()).toContain(i18n.global.t('usage.rootOnly'))
  })
})
