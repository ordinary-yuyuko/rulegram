import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { i18n } from '../../i18n'
import GroupQuotaList from './GroupQuotaList.vue'

const api = vi.hoisted(() => ({
  listLlmUpstreamGroupQuotas: vi.fn(),
  setLlmUpstreamGroupQuota: vi.fn(),
  deleteLlmUpstreamGroupQuota: vi.fn(),
  listAllGroups: vi.fn(),
}))
vi.mock('../../api/gen/sdk.gen', () => api)

type DialogOptions = { title: string; content: () => unknown; positiveText: string; onPositiveClick: () => unknown }
const dialogError = vi.hoisted(() => vi.fn())
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => ({ warning: vi.fn(), error: dialogError }),
  useMessage: () => ({ success: vi.fn() }),
}))

type Quota = { unit: 'calls' | 'tokens' | null; period: 'week' | 'month' | null; limit: number | null }

const ROOT = { telegram_id: 999, display_name: 'Root' }
const UNLIMITED: Quota = { unit: null, period: null, limit: null }

const row = (group_id: number, group_title: string, quota: Quota) => ({ group_id, group_title, quota, updated_by: ROOT, updated_at: '2026-12-20T09:30:00Z' })

const ITEMS = [
  row(12, 'Example group', { unit: 'calls', period: 'week', limit: 500 }),
  row(13, 'Quiet group', { unit: null, period: null, limit: 0 }),
  row(14, 'Open group', UNLIMITED),
  row(15, 'Token group', { unit: 'tokens', period: 'month', limit: 200000 }),
]

const GROUPS = [
  { id: 12, chat_id: -1001, title: 'Example group' },
  { id: 20, chat_id: -1002, title: 'New group' },
]

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function mountList(defaultQuota: Quota = UNLIMITED) {
  return mount(GroupQuotaList, { props: { llmUpstreamId: 3, defaultQuota }, global: { plugins: [i18n] } })
}

enableAutoUnmount(afterEach)

describe('GroupQuotaList', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    for (const fn of Object.values(api)) fn.mockReset()
    dialogError.mockReset()
    api.listLlmUpstreamGroupQuotas.mockResolvedValue(res({ items: ITEMS }))
    api.listAllGroups.mockResolvedValue(res({ items: GROUPS, next_cursor: null }))
    api.setLlmUpstreamGroupQuota.mockResolvedValue(res(row(20, 'New group', UNLIMITED)))
    api.deleteLlmUpstreamGroupQuota.mockResolvedValue({ data: undefined, response: new Response(null, { status: 204 }) })
  })

  it('lists the exceptions with the group, the quota, who changed it and when', async () => {
    const w = mountList()
    await flushPromises()
    expect(api.listLlmUpstreamGroupQuotas).toHaveBeenCalledWith({ path: { llm_upstream_id: 3 } })
    expect(w.get('[data-testid="group-quotas"]').text()).toContain('An exception replaces the default quota per group as a whole')
    expect(w.get('[data-testid="group-quota-12"]').text()).toContain('Example group')
    expect(w.get('[data-testid="group-quota-12"]').text()).toContain('Root')
    expect(w.get('[data-testid="group-quota-value-12"]').text()).toBe('500 calls / week')
    expect(w.get('[data-testid="group-quota-value-13"]').text()).toBe('0 (unusable)')
    expect(w.get('[data-testid="group-quota-value-14"]').text()).toBe('Unlimited')
    expect(w.get('[data-testid="group-quota-value-15"]').text()).toBe('200,000 tokens / month')
  })

  it('shows the amount with unit and period in Chinese', async () => {
    i18n.global.locale.value = 'zh-CN'
    const w = mountList()
    await flushPromises()
    expect(w.get('[data-testid="group-quota-value-12"]').text()).toBe('500 次 / 每周')
    expect(w.get('[data-testid="group-quota-value-13"]').text()).toBe('0（不可用）')
    expect(w.get('[data-testid="group-quota-value-14"]').text()).toBe('不限')
  })

  it('says when there are no exceptions', async () => {
    api.listLlmUpstreamGroupQuotas.mockResolvedValue(res({ items: null }))
    const w = mountList()
    await flushPromises()
    expect(w.find('[data-testid="group-quotas-empty"]').exists()).toBe(true)
  })

  it('adds a group with a limited quota, even when the default is unlimited', async () => {
    api.setLlmUpstreamGroupQuota.mockResolvedValue(res(row(20, 'New group', { unit: 'calls', period: 'week', limit: 50 })))
    const w = mountList(UNLIMITED)
    await flushPromises()
    await w.get('[data-testid="group-quota-add"]').trigger('click')
    await flushPromises()
    expect(api.listAllGroups).toHaveBeenCalled()
    await w.get('[data-testid="group-quota-group"]').setValue('20')
    await w.get('[data-testid="group-quota-kind-limited"]').trigger('click')
    expect((w.get('[data-testid="group-quota-unit"]').element as HTMLSelectElement).value).toBe('calls')
    expect((w.get('[data-testid="group-quota-period"]').element as HTMLSelectElement).value).toBe('week')
    await w.get('[data-testid="group-quota-limit"]').setValue('50')
    await w.get('[data-testid="group-quota-form"]').trigger('submit')
    await flushPromises()
    expect(api.setLlmUpstreamGroupQuota).toHaveBeenCalledTimes(1)
    expect(api.setLlmUpstreamGroupQuota).toHaveBeenCalledWith({
      path: { llm_upstream_id: 3, group_id: 20 },
      body: { unit: 'calls', period: 'week', limit: 50 },
    })
    expect(api.listLlmUpstreamGroupQuotas).toHaveBeenCalledTimes(2)
    expect(w.find('[data-testid="group-quota-form"]').exists()).toBe(false)
  })

  it('defaults a limited exception to the unit and period of the default quota', async () => {
    const w = mountList({ unit: 'tokens', period: 'month', limit: 1000 })
    await flushPromises()
    await w.get('[data-testid="group-quota-add"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="group-quota-kind-limited"]').trigger('click')
    expect((w.get('[data-testid="group-quota-unit"]').element as HTMLSelectElement).value).toBe('tokens')
    expect((w.get('[data-testid="group-quota-period"]').element as HTMLSelectElement).value).toBe('month')
  })

  it('sends null unit and period for unlimited and for 0', async () => {
    const w = mountList({ unit: 'calls', period: 'week', limit: 3 })
    await flushPromises()
    await w.get('[data-testid="group-quota-add"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="group-quota-group"]').setValue('20')
    await w.get('[data-testid="group-quota-kind-unlimited"]').trigger('click')
    expect(w.find('[data-testid="group-quota-limit"]').exists()).toBe(false)
    await w.get('[data-testid="group-quota-form"]').trigger('submit')
    await flushPromises()
    expect(api.setLlmUpstreamGroupQuota).toHaveBeenLastCalledWith({
      path: { llm_upstream_id: 3, group_id: 20 },
      body: { unit: null, period: null, limit: null },
    })

    await w.get('[data-testid="group-quota-edit-12"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="group-quota-kind-zero"]').trigger('click')
    await w.get('[data-testid="group-quota-form"]').trigger('submit')
    await flushPromises()
    expect(api.setLlmUpstreamGroupQuota).toHaveBeenLastCalledWith({
      path: { llm_upstream_id: 3, group_id: 12 },
      body: { unit: null, period: null, limit: 0 },
    })
  })

  it('edits an exception starting from its own unit and period', async () => {
    api.setLlmUpstreamGroupQuota.mockResolvedValue(res(row(15, 'Token group', { unit: 'tokens', period: 'week', limit: 300000 })))
    const w = mountList({ unit: 'calls', period: 'week', limit: 3 })
    await flushPromises()
    await w.get('[data-testid="group-quota-edit-15"]').trigger('click')
    await flushPromises()
    expect(api.listAllGroups).not.toHaveBeenCalled()
    expect(w.get('[data-testid="group-quota-form"]').text()).toContain('Token group')
    expect(w.get('[data-testid="group-quota-kind-limited"]').attributes('aria-pressed')).toBe('true')
    expect((w.get('[data-testid="group-quota-limit"]').element as HTMLInputElement).value).toBe('200000')
    expect((w.get('[data-testid="group-quota-unit"]').element as HTMLSelectElement).value).toBe('tokens')
    expect((w.get('[data-testid="group-quota-period"]').element as HTMLSelectElement).value).toBe('month')
    await w.get('[data-testid="group-quota-limit"]').setValue('300000')
    await w.get('[data-testid="group-quota-period"]').setValue('week')
    await w.get('[data-testid="group-quota-form"]').trigger('submit')
    await flushPromises()
    expect(api.setLlmUpstreamGroupQuota).toHaveBeenCalledWith({
      path: { llm_upstream_id: 3, group_id: 15 },
      body: { unit: 'tokens', period: 'week', limit: 300000 },
    })
  })

  it('searches the Root group list by title or chat ID', async () => {
    const w = mountList()
    await flushPromises()
    await w.get('[data-testid="group-quota-add"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="group-quota-search"]').setValue('New')
    await w.get('[data-testid="group-quota-search"]').trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(api.listAllGroups).toHaveBeenLastCalledWith({ query: { q: 'New', limit: 100 } })
    expect(api.setLlmUpstreamGroupQuota).not.toHaveBeenCalled()
  })

  it('does not send a limited exception without a whole number', async () => {
    const w = mountList()
    await flushPromises()
    await w.get('[data-testid="group-quota-add"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="group-quota-group"]').setValue('20')
    await w.get('[data-testid="group-quota-kind-limited"]').trigger('click')
    await w.get('[data-testid="group-quota-limit"]').setValue('2.5')
    await w.get('[data-testid="group-quota-form"]').trigger('submit')
    await flushPromises()
    expect(api.setLlmUpstreamGroupQuota).not.toHaveBeenCalled()
    expect(w.get('[data-testid="group-quota-limit-error"]').text()).toBe('Enter a whole number')
  })

  it('asks before removing an exception, then deletes it', async () => {
    const w = mountList()
    await flushPromises()
    await w.get('[data-testid="group-quota-delete-12"]').trigger('click')
    expect(api.deleteLlmUpstreamGroupQuota).not.toHaveBeenCalled()
    expect(dialogError).toHaveBeenCalledTimes(1)
    const opts = dialogError.mock.calls[0][0] as DialogOptions
    const body = mount({ render: opts.content as () => never })
    expect(body.text()).toContain('Example group')
    body.unmount()
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.deleteLlmUpstreamGroupQuota).toHaveBeenCalledWith({ path: { llm_upstream_id: 3, group_id: 12 } })
    expect(api.listLlmUpstreamGroupQuotas).toHaveBeenCalledTimes(2)
  })
})
