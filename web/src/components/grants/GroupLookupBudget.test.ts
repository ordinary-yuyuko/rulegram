import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { i18n } from '../../i18n'
import type { GroupLookupBudget as Budget } from '../../api/gen/types.gen'
import GroupLookupBudget from './GroupLookupBudget.vue'

const api = vi.hoisted(() => ({ getGroupLookupBudget: vi.fn(), setGroupLookupBudget: vi.fn() }))
vi.mock('../../api/gen/sdk.gen', () => api)

const toast = vi.hoisted(() => ({ success: vi.fn() }))
const dialog = vi.hoisted(() => ({ warning: vi.fn(() => ({})) }))
vi.mock('naive-ui', async (orig) => ({ ...(await orig<typeof import('naive-ui')>()), useMessage: () => toast, useDialog: () => dialog }))

function budget(extra: Partial<Budget> = {}): Budget {
  return {
    override: { lookups: null, window_seconds: null },
    defaults: { lookups: 8, window_seconds: 10 },
    effective: { lookups: 8, window_seconds: 10 },
    custom: false,
    ...extra,
  }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number, errors: unknown[] = []) {
  return { data: undefined, error: { status, errors }, response: new Response(null, { status }) }
}

async function mountBlock() {
  const w = mount(GroupLookupBudget, { props: { groupId: 12 }, global: { plugins: [i18n] } })
  await flushPromises()
  return w
}

const pressed = (w: VueWrapper, id: string) => w.get(`[data-testid="${id}"]`).attributes('aria-checked')

enableAutoUnmount(afterEach)

describe('GroupLookupBudget', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    for (const fn of [...Object.values(api), toast.success]) fn.mockReset()
    api.getGroupLookupBudget.mockResolvedValue(res(budget()))
  })

  it('follows the default with the default beside it and the effective value at the end', async () => {
    const w = await mountBlock()
    expect(api.getGroupLookupBudget).toHaveBeenCalledWith({ path: { group_id: 12 } })
    expect(pressed(w, 'budget-lookups-default')).toBe('true')
    expect(w.get('[data-testid="budget-lookups-default"] .rg-seg-note').text()).toBe('(8)')
    expect(w.get('[data-testid="budget-window-default"] .rg-seg-note').text()).toBe('(10 s)')
    expect(w.get('[data-testid="budget-lookups-effective"]').text()).toBe('8')
    expect(w.get('[data-testid="budget-window-effective"]').text()).toBe('10 s')
    expect(w.find('[data-testid="budget-lookups-value"]').exists()).toBe(false)
  })

  it('saves a custom value and null for the one that follows the default', async () => {
    api.setGroupLookupBudget.mockResolvedValue(
      res(budget({ override: { lookups: 3, window_seconds: null }, effective: { lookups: 3, window_seconds: 10 }, custom: true })),
    )
    const w = await mountBlock()
    await w.get('[data-testid="budget-lookups-custom"]').trigger('click')
    await w.get('[data-testid="budget-lookups-value"]').setValue('3')
    await w.get('[data-testid="budget-form"]').trigger('submit')
    await flushPromises()
    expect(api.setGroupLookupBudget).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { lookups: 3, window_seconds: null } })
    expect(w.get('[data-testid="budget-lookups-effective"]').text()).toBe('3')
    expect(w.find('[data-testid="budget-custom"]').exists()).toBe(true)
    expect(toast.success).toHaveBeenCalled()
  })

  it('refuses out-of-range values before and after the server', async () => {
    const w = await mountBlock()
    await w.get('[data-testid="budget-window-custom"]').trigger('click')
    await w.get('[data-testid="budget-window-value"]').setValue('61')
    await w.get('[data-testid="budget-form"]').trigger('submit')
    await flushPromises()
    expect(api.setGroupLookupBudget).not.toHaveBeenCalled()
    expect(w.get('[data-testid="budget-window-error"]').text()).toBe('Enter a whole number from 1 to 60')

    api.setGroupLookupBudget.mockResolvedValue(failed(422, [{ location: 'body.window_seconds', message: 'out_of_range' }]))
    await w.get('[data-testid="budget-window-value"]').setValue('20')
    await w.get('[data-testid="budget-form"]').trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="budget-window-error"]').text()).toBe('Enter a whole number from 1 to 60')
  })
})
