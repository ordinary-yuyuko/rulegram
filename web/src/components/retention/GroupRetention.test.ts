import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { i18n } from '../../i18n'
import type { GroupRetention as Retention } from '../../api/gen/types.gen'
import GroupRetention from './GroupRetention.vue'

const api = vi.hoisted(() => ({ setGroupRetention: vi.fn() }))
vi.mock('../../api/gen/sdk.gen', () => api)

const toast = vi.hoisted(() => ({ success: vi.fn() }))
type DialogOpts = { content: () => unknown; onPositiveClick: () => unknown; onNegativeClick: () => unknown }
const dialog = vi.hoisted(() => ({ warning: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({ ...(await orig<typeof import('naive-ui')>()), useMessage: () => toast, useDialog: () => dialog }))
const answer = (yes: boolean) =>
  dialog.warning.mockImplementation((o: DialogOpts) => {
    void Promise.resolve().then(() => (yes ? o.onPositiveClick() : o.onNegativeClick()))
    return {}
  })

type Pair = { records: number | null; days: number | null }

function retention(cap: Pair, own: Pair = { records: null, days: null }): Retention {
  const tighter = (c: number | null, o: number | null) => (o === null ? c : c === null ? o : Math.min(c, o))
  return {
    cap,
    cap_custom: false,
    own,
    effective: { records: tighter(cap.records, own.records), days: tighter(cap.days, own.days) },
    capped: {
      records: own.records !== null && cap.records !== null && own.records > cap.records,
      days: own.days !== null && cap.days !== null && own.days > cap.days,
    },
  }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number, errors: unknown[] = []) {
  return { data: undefined, error: { status, errors }, response: new Response(null, { status, headers: { 'X-Madoumaki-Reason': 'invalid_input' } }) }
}

function mountBlock(value: Retention, canManage = true) {
  return mount(GroupRetention, { props: { groupId: 12, retention: value, failed: false, canManage }, global: { plugins: [i18n] } })
}

function input(w: ReturnType<typeof mountBlock>, id: string) {
  return w.get(`[data-testid="${id}"]`).element as HTMLInputElement
}

enableAutoUnmount(afterEach)

describe('GroupRetention', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    api.setGroupRetention.mockReset()
    dialog.warning.mockReset()
    answer(true)
    toast.success.mockReset()
  })

  it('shows what Root allows in the empty inputs and what applies below', async () => {
    const w = mountBlock(retention({ records: 10000, days: null }))
    expect(input(w, 'retention-records').value).toBe('')
    expect(input(w, 'retention-records').placeholder).toContain('10000')
    expect(input(w, 'retention-days').placeholder).toContain('Unlimited')
    expect(w.get('[data-testid="retention-effective"]').text()).toContain('kept up to 10000 records; the number of days is unlimited')
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(input(w, 'retention-days').placeholder).toContain('不限')
  })

  it('saves both values together, an empty one as null, and hands back what the server returns', async () => {
    const saved = retention({ records: 10000, days: 90 }, { records: 200, days: null })
    api.setGroupRetention.mockResolvedValue(res(saved))
    const w = mountBlock(retention({ records: 10000, days: 90 }))
    expect(w.get('[data-testid="retention-save"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="retention-records"]').setValue('200')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(api.setGroupRetention).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { records: 200, days: null } })
    expect(w.emitted('update:retention')?.[0]).toEqual([saved])
    expect(toast.success).toHaveBeenCalled()
  })

  it('asks before shortening what is kept, and saves nothing when told not to', async () => {
    answer(false)
    const w = mountBlock(retention({ records: 10000, days: 90 }))
    await w.get('[data-testid="retention-records"]').setValue('200')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(dialog.warning).toHaveBeenCalledTimes(1)
    const body = mount({ render: dialog.warning.mock.calls[0][0].content }, { global: { plugins: [i18n] } }).text()
    expect(body).toContain('200 records, 90 days')
    expect(body).toContain('cannot be restored')
    expect(api.setGroupRetention).not.toHaveBeenCalled()
  })

  it('does not ask when what is kept only grows', async () => {
    api.setGroupRetention.mockResolvedValue(res(retention({ records: 10000, days: 90 }, { records: 300, days: null })))
    const w = mountBlock(retention({ records: 10000, days: 90 }, { records: 200, days: null }))
    await w.get('[data-testid="retention-records"]').setValue('300')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(dialog.warning).not.toHaveBeenCalled()
    expect(api.setGroupRetention).toHaveBeenCalled()
  })

  it('clears a value it had by sending null', async () => {
    api.setGroupRetention.mockResolvedValue(res(retention({ records: 10000, days: 90 })))
    const w = mountBlock(retention({ records: 10000, days: 90 }, { records: 200, days: 30 }))
    expect(input(w, 'retention-records').value).toBe('200')
    expect(input(w, 'retention-days').value).toBe('30')
    await w.get('[data-testid="retention-days"]').setValue('')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(api.setGroupRetention).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { records: 200, days: null } })
  })

  it('stops a value wider than Root allows before sending it', async () => {
    const w = mountBlock(retention({ records: 500, days: null }))
    await w.get('[data-testid="retention-records"]').setValue('1000')
    await w.get('form').trigger('submit')
    expect(api.setGroupRetention).not.toHaveBeenCalled()
    expect(w.get('[data-testid="retention-records-error"]').text()).toContain('500')
    expect(input(w, 'retention-records').getAttribute('aria-invalid')).toBe('true')
  })

  it('marks a refused value on its own input', async () => {
    api.setGroupRetention.mockResolvedValue(failed(422, [{ location: 'body.days', message: 'out_of_range' }]))
    const w = mountBlock(retention({ records: 10000, days: 90 }))
    await w.get('[data-testid="retention-days"]').setValue('60')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="retention-days-error"]').text()).toContain('90')
    expect(w.find('[data-testid="retention-records-error"]').exists()).toBe(false)
    expect(w.emitted('update:retention')).toBeUndefined()

    api.setGroupRetention.mockResolvedValue(failed(422, [{ location: 'body.records', message: 'out_of_range' }]))
    await w.get('[data-testid="retention-records"]').setValue('300')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="retention-records-error"]').text()).toContain('10000')
    expect(w.find('[data-testid="retention-days-error"]').exists()).toBe(false)
  })

  it('notes beside a value that Root now allows less, and what applies instead', () => {
    const w = mountBlock(retention({ records: 100, days: null }, { records: 200, days: null }))
    expect(w.get('[data-testid="retention-records-capped"]').text()).toContain('100')
    expect(w.find('[data-testid="retention-days-capped"]').exists()).toBe(false)
    expect(w.get('[data-testid="retention-effective"]').text()).toContain('100 records')
  })

  it('shows the values read-only to a group admin', () => {
    const w = mountBlock(retention({ records: 10000, days: 90 }, { records: 200, days: null }), false)
    expect(w.find('[data-testid="retention-save"]').exists()).toBe(false)
    expect(input(w, 'retention-records').readOnly).toBe(true)
    expect(input(w, 'retention-days').readOnly).toBe(true)
    expect(input(w, 'retention-records').value).toBe('200')
    expect(w.find('[data-testid="retention-readonly"]').exists()).toBe(true)
    expect(w.get('[data-testid="retention-effective"]').text()).toContain('200 records')
  })
})
