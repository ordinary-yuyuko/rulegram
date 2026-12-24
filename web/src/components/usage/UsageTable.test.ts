import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { defineComponent, h } from 'vue'
import { i18n } from '../../i18n'
import type { UsageBody, UsageRow } from '../../api/gen/types.gen'
import { HttpError } from '../../api/result'
import UsageTable from './UsageTable.vue'

function row(over: Partial<UsageRow> = {}): UsageRow {
  return {
    day: '2026-12-20',
    group_id: 12,
    llm_upstream: { kind: 'platform', id: 4 },
    quota_unit: null as unknown as UsageRow['quota_unit'],
    source: 'blueprint',
    requests: 31,
    ok: 29,
    input_tokens: 18234,
    output_tokens: 950,
    cache_tokens: 4096,
    no_token_requests: 0,
    ...over,
  }
}

function body(rows: UsageRow[], over: Partial<UsageBody> = {}): UsageBody {
  return {
    timezone: 'Asia/Shanghai',
    rows,
    groups: [{ id: 12, title: 'Example group' }, { id: 13, title: 'Other group' }],
    llm_upstreams: [
      { kind: 'platform', id: 4, name: 'Platform GPT' },
      { kind: 'group', id: 7, name: 'Our DeepSeek' },
    ],
    retention_days: 92,
    retained_from: '2026-09-19',
    ...over,
  }
}

async function mountTable(load: (range: { from: string; to: string }) => Promise<UsageBody>, showGroup = true, path = '/usage') {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/usage', name: 'usage', component: defineComponent({ render: () => h('div') }) }] })
  await router.push(path)
  const wrapper = mount(UsageTable, { props: { load, showGroup }, global: { plugins: [i18n, router] } })
  await flushPromises()
  return Object.assign(wrapper, { router })
}

enableAutoUnmount(afterEach)

describe('UsageTable', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 11, 21, 12, 0, 0))
  })
  afterEach(() => vi.useRealTimers())

  it('computes the failure rate with one decimal and does not divide by zero', async () => {
    const load = vi.fn().mockResolvedValue(body([row({ requests: 3, ok: 2 }), row({ day: '2026-12-19', requests: 0, ok: 0, input_tokens: 0, output_tokens: 0 })]))
    const w = await mountTable(load)
    expect(w.get('[data-testid="usage-rate-0"]').text()).toBe('33.3%')
    expect(w.get('[data-testid="usage-rate-1"]').text()).toBe('—')
  })

  it('tags dry-run rows and shows deleted groups and LLM upstreams as deleted', async () => {
    const load = vi.fn().mockResolvedValue(
      body([
        row({ source: 'dry_run' }),
        row({ day: '2026-12-19', group_id: 99, llm_upstream: { kind: 'group', id: 55 } }),
      ]),
    )
    const w = await mountTable(load)
    const first = w.get('[data-testid="usage-row-0"]')
    expect(first.text()).toContain('Platform GPT')
    expect(first.text()).toContain('Example group')
    const dry = first.get('[data-testid="usage-dry-0"]')
    expect(dry.classes()).toContain('tone-dry')
    expect(dry.text()).toBe('Dry run')
    expect(w.find('[data-testid="usage-dry-1"]').exists()).toBe(false)
    const deletedGroup = w.get('[data-testid="usage-group-1"]')
    expect(deletedGroup.text()).toBe('Deleted')
    expect(deletedGroup.classes()).toContain('muted')
    const deletedUpstream = w.get('[data-testid="usage-upstream-1"]')
    expect(deletedUpstream.text()).toBe('Deleted')
    expect(deletedUpstream.classes()).toContain('muted')
  })

  it('adds up a total row', async () => {
    const load = vi.fn().mockResolvedValue(
      body([row({ requests: 10, ok: 9, input_tokens: 1000, output_tokens: 100, cache_tokens: 3000 }), row({ day: '2026-12-19', requests: 10, ok: 7, input_tokens: 234, output_tokens: 50, cache_tokens: 7 })]),
    )
    const w = await mountTable(load)
    const total = w.get('[data-testid="usage-total"]')
    expect(total.get('[data-testid="usage-total-requests"]').text()).toBe('20')
    expect(total.get('[data-testid="usage-total-ok"]').text()).toBe('16')
    expect(total.get('[data-testid="usage-total-rate"]').text()).toBe('20.0%')
    expect(total.get('[data-testid="usage-total-input"]').text()).toBe('1.234k')
    expect(total.get('[data-testid="usage-total-input"]').attributes('title')).toBe('1,234')
    expect(total.get('[data-testid="usage-total-output"]').text()).toBe('150')
    expect(total.get('[data-testid="usage-total-output"]').attributes('title')).toBeUndefined()
    expect(total.get('[data-testid="usage-total-cache"]').text()).toBe('3.007k')
  })

  it('shortens token counts and keeps the exact count in the tooltip', async () => {
    const w = await mountTable(vi.fn().mockResolvedValue(body([row({ input_tokens: 14675 }), row({ day: '2026-12-19', input_tokens: 999 })])))
    expect(w.get('[data-testid="usage-input-0"]').text()).toBe('14.675k')
    expect(w.get('[data-testid="usage-input-0"]').attributes('title')).toBe('14,675')
    expect(w.get('[data-testid="usage-input-1"]').text()).toBe('999')
    expect(w.get('[data-testid="usage-input-1"]').attributes('title')).toBeUndefined()
  })

  it('shows input, output and cache tokens in their own columns', async () => {
    const w = await mountTable(vi.fn().mockResolvedValue(body([row()])))
    const heads = w.findAll('thead th').map((h) => h.text())
    expect(heads.slice(-3)).toEqual(['Input tokens', 'Output tokens', 'Cache tokens'])
    expect(w.get('[data-testid="usage-cache-0"]').text()).toBe('4.096k')
  })

  it('shows the no-token note only on rows whose quota unit is tokens', async () => {
    const load = vi.fn().mockResolvedValue(
      body([
        row({ group_id: 12, quota_unit: 'tokens', no_token_requests: 2 }),
        row({ group_id: 13, quota_unit: 'calls', no_token_requests: 2 }),
        row({ group_id: 13, day: '2026-12-19', no_token_requests: 2 }),
        row({ group_id: 12, day: '2026-12-19', quota_unit: 'tokens', no_token_requests: 0 }),
      ]),
    )
    const w = await mountTable(load)
    expect(w.get('[data-testid="usage-notoken-0"]').text()).toBe('2 requests had no token counts')
    expect(w.find('[data-testid="usage-notoken-1"]').exists()).toBe(false)
    expect(w.find('[data-testid="usage-notoken-2"]').exists()).toBe(false)
    expect(w.find('[data-testid="usage-notoken-3"]').exists()).toBe(false)
  })

  it('shows an empty state when there are no rows', async () => {
    const w = await mountTable(vi.fn().mockResolvedValue(body([])))
    expect(w.get('[data-testid="usage-empty"]').text()).toContain('No usage')
    expect(w.find('[data-testid="usage-total"]').exists()).toBe(false)
  })

  it('shows the error with a retry that loads again', async () => {
    const load = vi.fn().mockRejectedValueOnce(new HttpError(500)).mockResolvedValue(body([row()]))
    const w = await mountTable(load)
    expect(w.get('[data-testid="usage-error"]').text()).toContain('Usage did not load')
    expect(w.find('[data-testid="usage-row-0"]').exists()).toBe(false)
    await w.get('[data-testid="usage-retry"]').trigger('click')
    await flushPromises()
    expect(load).toHaveBeenCalledTimes(2)
    expect(w.find('[data-testid="usage-error"]').exists()).toBe(false)
    expect(w.find('[data-testid="usage-row-0"]').exists()).toBe(true)
  })

  it('reads the dates from the address and writes changes back', async () => {
    const load = vi.fn().mockResolvedValue(body([row()]))
    const w = await mountTable(load, true, '/usage?from=2026-12-01&to=2026-12-10')
    expect(load).toHaveBeenLastCalledWith({ from: '2026-12-01', to: '2026-12-10' })
    await w.get('[data-testid="usage-to"]').setValue('2026-12-12')
    await flushPromises()
    expect(w.router.currentRoute.value.query).toEqual({ from: '2026-12-01', to: '2026-12-12' })
    await w.router.push('/usage')
    await flushPromises()
    expect(load).toHaveBeenLastCalledWith({ from: '2026-12-15', to: '2026-12-21' })
  })

  it('asks for both dates when one is cleared', async () => {
    const w = await mountTable(vi.fn().mockResolvedValue(body([row()])))
    await w.get('[data-testid="usage-from"]').setValue('')
    await flushPromises()
    expect(w.get('[data-testid="usage-range-error"]').text()).toBe(i18n.global.t('usage.pickRange'))
  })

  it('replaces itself with a not-found state on 404', async () => {
    const w = await mountTable(vi.fn().mockRejectedValue(new HttpError(404)))
    expect(w.find('[data-testid="usage-not-found"]').exists()).toBe(true)
    expect(w.find('[data-testid="usage"]').exists()).toBe(false)
    expect(w.find('[data-testid="usage-retry"]').exists()).toBe(false)
  })

  it('has no group column when showGroup is off', async () => {
    const w = await mountTable(vi.fn().mockResolvedValue(body([row()])), false)
    expect(w.find('[data-testid="usage-th-group"]').exists()).toBe(false)
    expect(w.find('[data-testid="usage-group-0"]').exists()).toBe(false)
  })

  describe('deleted usage records', () => {
    it('says how many days of usage records are kept when the range starts before what is left', async () => {
      const load = vi.fn().mockResolvedValue(body([row()], { retention_days: 92, retained_from: '2026-12-18' }))
      const w = await mountTable(load)
      expect(w.get('[data-testid="usage-retained"]').text()).toContain('older than 92 days')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(w.get('[data-testid="usage-retained"]').text()).toContain('92 天前的用量记录已删除')
    })

    it('says nothing when the range starts on or after the first day left', async () => {
      const load = vi.fn().mockResolvedValue(body([row()], { retained_from: '2026-12-15' }))
      const w = await mountTable(load)
      expect(w.find('[data-testid="usage-retained"]').exists()).toBe(false)
      load.mockResolvedValue(body([row()], { retained_from: '2026-09-19' }))
      await w.get('[data-testid="usage-refresh"]').trigger('click')
      await flushPromises()
      expect(w.find('[data-testid="usage-retained"]').exists()).toBe(false)
    })

    it('says nothing when usage records are kept without a limit', async () => {
      const load = vi.fn().mockResolvedValue(body([row()], { retention_days: null, retained_from: null }))
      const w = await mountTable(load)
      expect(w.find('[data-testid="usage-retained"]').exists()).toBe(false)
    })

    it('follows the start date of the range that was loaded', async () => {
      const load = vi.fn().mockResolvedValue(body([row()], { retained_from: '2026-12-10' }))
      const w = await mountTable(load)
      expect(w.find('[data-testid="usage-retained"]').exists()).toBe(false)
      await w.get('[data-testid="usage-from"]').setValue('2026-12-01')
      await flushPromises()
      expect(load).toHaveBeenLastCalledWith({ from: '2026-12-01', to: '2026-12-21' })
      expect(w.find('[data-testid="usage-retained"]').exists()).toBe(true)
      expect(w.find('[data-testid="usage-range-error"]').exists()).toBe(false)
    })
  })
})
