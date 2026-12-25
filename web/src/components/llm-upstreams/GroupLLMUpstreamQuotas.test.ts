import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { i18n } from '../../i18n'
import GroupLLMUpstreamQuotas from './GroupLLMUpstreamQuotas.vue'

const api = vi.hoisted(() => ({
  listGroupLlmUpstreamQuotas: vi.fn(),
  setLlmUpstreamGroupQuota: vi.fn(),
  deleteLlmUpstreamGroupQuota: vi.fn(),
}))
vi.mock('../../api/gen/sdk.gen', () => api)

vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useMessage: () => ({ success: vi.fn() }),
}))

type Quota = {
  unit: 'calls' | 'tokens' | null
  period: 'week' | 'month' | null
  limit: number | null
  input_tokens: number | null
  output_tokens: number | null
  cache_tokens: number | null
}

const ROOT = { telegram_id: 999, display_name: 'Root' }
const OPEN: Quota = { unit: null, period: null, limit: null, input_tokens: null, output_tokens: null, cache_tokens: null }
const ZERO: Quota = { ...OPEN, limit: 0 }
const calls = (period: 'week' | 'month', limit: number): Quota => ({ ...OPEN, unit: 'calls', period, limit })
const tokens = (period: 'week' | 'month', input_tokens: number, output_tokens: number, cache_tokens: number): Quota => ({
  ...OPEN,
  unit: 'tokens',
  period,
  input_tokens,
  output_tokens,
  cache_tokens,
})
const ex = (quota: Quota) => ({ group_id: 12, group_title: 'Example group', quota, updated_by: ROOT, updated_at: '2026-12-20T09:30:00Z' })
const item = (id: number, name: string, def: Quota, exception: ReturnType<typeof ex> | null = null) => ({
  llm_upstream_id: id,
  llm_upstream_name: name,
  default_quota: def,
  exception,
})

const ITEMS = [
  item(3, 'Platform GPT', tokens('month', 1000, -1, 0)),
  item(4, 'DeepSeek', calls('week', 500), ex(calls('week', 50))),
  item(5, 'Quiet', OPEN, ex(ZERO)),
  item(6, 'Token', calls('week', 3), ex(tokens('month', 200000, -1, 5000))),
]

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number, reason: string, errors: unknown[]) {
  return { data: undefined, error: { status, errors }, response: new Response(null, { status, headers: { 'X-Madoumaki-Reason': reason } }) }
}

async function mountPanel() {
  const w = mount(GroupLLMUpstreamQuotas, { props: { groupId: 12 }, global: { plugins: [i18n] } })
  await flushPromises()
  return w
}

const pressed = (w: Awaited<ReturnType<typeof mountPanel>>, id: number, k: string) =>
  w.get(`[data-testid="group-llm-quota-${id}-${k}"]`).attributes('aria-checked')

enableAutoUnmount(afterEach)

describe('GroupLLMUpstreamQuotas', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    for (const fn of Object.values(api)) fn.mockReset()
    api.listGroupLlmUpstreamQuotas.mockResolvedValue(res({ items: ITEMS }))
    api.deleteLlmUpstreamGroupQuota.mockResolvedValue({ data: undefined, response: new Response(null, { status: 204 }) })
  })

  it('lists every platform LLM upstream with its default and this group’s choice', async () => {
    const w = await mountPanel()
    expect(api.listGroupLlmUpstreamQuotas).toHaveBeenCalledWith({ path: { group_id: 12 } })
    expect(w.get('[data-testid="group-llm-quota-default-3"]').text()).toBe('Default: Input 1,000 · Output Unlimited · Cache 0 / month')
    expect(pressed(w, 3, 'follow')).toBe('true')
    expect(pressed(w, 4, 'limited')).toBe('true')
    expect(w.get('[data-testid="group-llm-quota-value-4"]').text()).toBe('50 calls / week')
    expect(pressed(w, 5, 'zero')).toBe('true')
    expect(pressed(w, 6, 'limited')).toBe('true')
    expect(w.get('[data-testid="group-llm-quota-value-6"]').text()).toBe('Input 200,000 · Output Unlimited · Cache 5,000 / month')
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(w.get('[data-testid="group-llm-quota-default-3"]').text()).toBe('默认：输入 1,000 · 输出 不限 · 缓存 0 / 每月')
  })

  it('says so when there are no platform LLM upstreams, and offers a retry on failure', async () => {
    api.listGroupLlmUpstreamQuotas.mockResolvedValueOnce(res({ items: [] }))
    let w = await mountPanel()
    expect(w.find('[data-testid="group-llm-quotas-empty"]').exists()).toBe(true)
    w.unmount()
    api.listGroupLlmUpstreamQuotas.mockResolvedValueOnce(failed(503, 'x', []))
    w = await mountPanel()
    expect(w.find('[data-testid="group-llm-quotas-error"]').exists()).toBe(true)
  })

  it('sets unlimited and 0 only after Save, and goes back to the default by deleting the exception', async () => {
    api.setLlmUpstreamGroupQuota.mockResolvedValueOnce(res(ex(OPEN))).mockResolvedValueOnce(res(ex(ZERO)))
    const w = await mountPanel()
    const save = () => w.get('[data-testid="group-llm-quota-form-3"]').trigger('submit')
    await w.get('[data-testid="group-llm-quota-3-unlimited"]').trigger('click')
    await flushPromises()
    expect(api.setLlmUpstreamGroupQuota).not.toHaveBeenCalled()
    expect(pressed(w, 3, 'unlimited')).toBe('true')
    await save()
    await flushPromises()
    expect(api.setLlmUpstreamGroupQuota).toHaveBeenLastCalledWith({ path: { llm_upstream_id: 3, group_id: 12 }, body: OPEN })
    expect(w.find('[data-testid="group-llm-quota-form-3"]').exists()).toBe(false)
    expect(pressed(w, 3, 'unlimited')).toBe('true')
    await w.get('[data-testid="group-llm-quota-3-zero"]').trigger('click')
    expect(w.get('[data-testid="group-llm-quota-form-3"]').text()).toContain('unusable in this group')
    await save()
    await flushPromises()
    expect(api.setLlmUpstreamGroupQuota).toHaveBeenLastCalledWith({ path: { llm_upstream_id: 3, group_id: 12 }, body: ZERO })
    await w.get('[data-testid="group-llm-quota-3-follow"]').trigger('click')
    await flushPromises()
    expect(api.deleteLlmUpstreamGroupQuota).not.toHaveBeenCalled()
    await save()
    await flushPromises()
    expect(api.deleteLlmUpstreamGroupQuota).toHaveBeenCalledWith({ path: { llm_upstream_id: 3, group_id: 12 } })
    expect(pressed(w, 3, 'follow')).toBe('true')
  })

  it('cancels a picked choice and goes back to the saved one', async () => {
    const w = await mountPanel()
    await w.get('[data-testid="group-llm-quota-4-zero"]').trigger('click')
    expect(pressed(w, 4, 'zero')).toBe('true')
    await w.get('[data-testid="group-llm-quota-cancel-4"]').trigger('click')
    expect(pressed(w, 4, 'limited')).toBe('true')
    expect(w.find('[data-testid="group-llm-quota-form-4"]').exists()).toBe(false)
    await w.get('[data-testid="group-llm-quota-4-zero"]').trigger('click')
    await w.get('[data-testid="group-llm-quota-4-limited"]').trigger('click')
    expect(w.find('[data-testid="group-llm-quota-form-4"]').exists()).toBe(true)
    expect((w.get('[data-testid="group-quota-4-limit"]').element as HTMLInputElement).value).toBe('50')
  })

  it('opens a limited exception from the default unit and period and saves tokens', async () => {
    api.setLlmUpstreamGroupQuota.mockResolvedValue(res(ex(tokens('month', 10, -1, -1))))
    const w = await mountPanel()
    await w.get('[data-testid="group-llm-quota-3-limited"]').trigger('click')
    expect(api.setLlmUpstreamGroupQuota).not.toHaveBeenCalled()
    expect(w.get('[data-testid="group-quota-3-unit-tokens"]').attributes('aria-checked')).toBe('true')
    expect(w.get('[data-testid="group-quota-3-period-month"]').attributes('aria-checked')).toBe('true')
    expect((w.get('[data-testid="group-quota-3-cache_tokens"]').element as HTMLInputElement).value).toBe('-1')
    await w.get('[data-testid="group-quota-3-input_tokens"]').setValue('10')
    await w.get('[data-testid="group-quota-3-output_tokens"]').setValue('-1')
    await w.get('[data-testid="group-llm-quota-form-3"]').trigger('submit')
    await flushPromises()
    expect(api.setLlmUpstreamGroupQuota).toHaveBeenCalledWith({ path: { llm_upstream_id: 3, group_id: 12 }, body: tokens('month', 10, -1, -1) })
    expect(w.find('[data-testid="group-llm-quota-form-3"]').exists()).toBe(false)
    expect(w.get('[data-testid="group-llm-quota-value-3"]').text()).toBe('Input 10 · Output Unlimited · Cache Unlimited / month')
  })

  it('edits an existing exception starting from its own values', async () => {
    api.setLlmUpstreamGroupQuota.mockResolvedValue(res(ex(calls('month', 80))))
    const w = await mountPanel()
    await w.get('[data-testid="group-llm-quota-edit-4"]').trigger('click')
    expect((w.get('[data-testid="group-quota-4-limit"]').element as HTMLInputElement).value).toBe('50')
    await w.get('[data-testid="group-quota-4-limit"]').setValue('80')
    await w.get('[data-testid="group-quota-4-period-month"]').trigger('click')
    await w.get('[data-testid="group-llm-quota-form-4"]').trigger('submit')
    await flushPromises()
    expect(api.setLlmUpstreamGroupQuota).toHaveBeenCalledWith({ path: { llm_upstream_id: 4, group_id: 12 }, body: calls('month', 80) })
  })

  it('checks exception rules before sending: no 0 per kind, not all three unlimited', async () => {
    const w = await mountPanel()
    await w.get('[data-testid="group-llm-quota-edit-6"]').trigger('click')
    await w.get('[data-testid="group-quota-6-cache_tokens"]').setValue('0')
    await w.get('[data-testid="group-llm-quota-form-6"]').trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="group-quota-6-cache_tokens-error"]').text()).toBe('Enter -1, or a whole number from 1 to 10^15')
    for (const f of ['input_tokens', 'output_tokens', 'cache_tokens']) await w.get(`[data-testid="group-quota-6-${f}"]`).setValue('-1')
    await w.get('[data-testid="group-llm-quota-form-6"]').trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="group-quota-6-all-error"]').text()).toBe('If all three are unlimited, choose Unlimited instead')
    expect(api.setLlmUpstreamGroupQuota).not.toHaveBeenCalled()
  })

  it('shows server field errors under the inputs', async () => {
    api.setLlmUpstreamGroupQuota.mockResolvedValue(
      failed(422, 'invalid_input', [
        { location: 'body', message: 'all_unlimited' },
        { location: 'body.output_tokens', message: 'out_of_range' },
      ]),
    )
    const w = await mountPanel()
    await w.get('[data-testid="group-llm-quota-edit-6"]').trigger('click')
    await w.get('[data-testid="group-llm-quota-form-6"]').trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="group-quota-6-all-error"]').text()).toBe('If all three are unlimited, choose Unlimited instead')
    expect(w.get('[data-testid="group-quota-6-output_tokens-error"]').text()).toBe('Enter -1, or a whole number from 1 to 10^15')
    expect(w.get('[data-testid="group-llm-quota-error-6"]').text()).not.toContain('body')
  })
})
