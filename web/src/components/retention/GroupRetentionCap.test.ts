import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { i18n } from '../../i18n'
import type { GroupRetention } from '../../api/gen/types.gen'
import GroupRetentionCap from './GroupRetentionCap.vue'

const api = vi.hoisted(() => ({ setGroupRetentionCap: vi.fn(), deleteGroupRetentionCap: vi.fn() }))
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

function retention(cap: Pair, custom: boolean): GroupRetention {
  return { cap, cap_custom: custom, own: { records: null, days: null }, effective: cap, capped: { records: false, days: false } }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function mountBlock(value: GroupRetention) {
  return mount(GroupRetentionCap, { props: { groupId: 12, retention: value, failed: false }, global: { plugins: [i18n] } })
}

enableAutoUnmount(afterEach)

describe('GroupRetentionCap', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    api.setGroupRetentionCap.mockReset()
    dialog.warning.mockReset()
    answer(true)
    api.deleteGroupRetentionCap.mockReset()
    toast.success.mockReset()
  })

  it('shows the instance default when the group has no exception', async () => {
    const w = mountBlock(retention({ records: 10000, days: 90 }, false))
    expect(w.get('[data-testid="cap-default"]').text()).toContain('Instance default: 10000 records, 90 days')
    expect(w.find('[data-testid="cap-custom"]').exists()).toBe(false)
    expect(w.find('[data-testid="cap-revoke"]').exists()).toBe(false)
    expect(w.find('[data-testid="cap-form"]').exists()).toBe(false)
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(w.get('[data-testid="cap-default"]').text()).toContain('按实例默认值：10000 条、90 天')
  })

  it('sets an exception with both values, sending null for an unlimited one', async () => {
    const saved = retention({ records: 500, days: null }, true)
    api.setGroupRetentionCap.mockResolvedValue(res(saved))
    const w = mountBlock(retention({ records: 10000, days: 90 }, false))
    await w.get('[data-testid="cap-set"]').trigger('click')
    expect((w.get('[data-testid="cap-records"]').element as HTMLInputElement).value).toBe('10000')
    await w.get('[data-testid="cap-records"]').setValue('500')
    await w.get('[data-testid="cap-days-unlimited"]').setValue(true)
    expect((w.get('[data-testid="cap-days"]').element as HTMLInputElement).disabled).toBe(true)
    await w.get('[data-testid="cap-form"]').trigger('submit')
    await flushPromises()
    expect(api.setGroupRetentionCap).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { records: 500, days: null } })
    expect(w.emitted('update:retention')?.[0]).toEqual([saved])
    expect(w.find('[data-testid="cap-form"]').exists()).toBe(false)
  })

  it('asks before shortening, including from unlimited to a number', async () => {
    answer(false)
    const w = mountBlock(retention({ records: 10000, days: null }, false))
    await w.get('[data-testid="cap-set"]').trigger('click')
    expect(w.get('[data-testid="cap-save"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="cap-days-unlimited"]').setValue(false)
    await w.get('[data-testid="cap-days"]').setValue('30')
    expect(w.get('[data-testid="cap-save"]').attributes('disabled')).toBeUndefined()
    await w.get('[data-testid="cap-form"]').trigger('submit')
    await flushPromises()
    expect(dialog.warning).toHaveBeenCalledTimes(1)
    expect(mount({ render: dialog.warning.mock.calls[0][0].content }, { global: { plugins: [i18n] } }).text()).toContain('30 days')
    expect(api.setGroupRetentionCap).not.toHaveBeenCalled()
    expect(w.find('[data-testid="cap-form"]').exists()).toBe(true)
  })

  it('does not send an empty number without the unlimited switch', async () => {
    const w = mountBlock(retention({ records: 10000, days: 90 }, false))
    await w.get('[data-testid="cap-set"]').trigger('click')
    await w.get('[data-testid="cap-records"]').setValue('')
    await w.get('[data-testid="cap-days"]').setValue('4000')
    await w.get('[data-testid="cap-form"]').trigger('submit')
    expect(api.setGroupRetentionCap).not.toHaveBeenCalled()
    expect(w.find('[data-testid="cap-records-error"]').exists()).toBe(true)
    expect(w.get('[data-testid="cap-days-error"]').text()).toContain('3650')
  })

  it('shows an exception and changes it', async () => {
    api.setGroupRetentionCap.mockResolvedValue(res(retention({ records: 300, days: 30 }, true)))
    const w = mountBlock(retention({ records: 500, days: null }, true))
    expect(w.find('[data-testid="cap-custom"]').exists()).toBe(true)
    expect(w.get('[data-testid="cap-value"]').text()).toContain('500 records, days unlimited')
    await w.get('[data-testid="cap-edit"]').trigger('click')
    expect((w.get('[data-testid="cap-days-unlimited"]').element as HTMLInputElement).checked).toBe(true)
    await w.get('[data-testid="cap-records"]').setValue('300')
    await w.get('[data-testid="cap-days-unlimited"]').setValue(false)
    await w.get('[data-testid="cap-days"]').setValue('30')
    await w.get('[data-testid="cap-form"]').trigger('submit')
    await flushPromises()
    expect(api.setGroupRetentionCap).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { records: 300, days: 30 } })
  })

  it('turns records unlimited with the switch', async () => {
    api.setGroupRetentionCap.mockResolvedValue(res(retention({ records: null, days: 90 }, true)))
    const w = mountBlock(retention({ records: 10000, days: 90 }, false))
    await w.get('[data-testid="cap-set"]').trigger('click')
    await w.get('[data-testid="cap-records-unlimited"]').setValue(true)
    await w.get('[data-testid="cap-form"]').trigger('submit')
    await flushPromises()
    expect(api.setGroupRetentionCap).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { records: null, days: 90 } })
  })

  it('revokes the exception and hands back the group with the default again', async () => {
    const back = retention({ records: 10000, days: 90 }, false)
    api.deleteGroupRetentionCap.mockResolvedValue(res(back))
    const w = mountBlock(retention({ records: 500, days: null }, true))
    await w.get('[data-testid="cap-revoke"]').trigger('click')
    await flushPromises()
    expect(api.deleteGroupRetentionCap).toHaveBeenCalledWith({ path: { group_id: 12 } })
    expect(w.emitted('update:retention')?.[0]).toEqual([back])
  })

  it('says so when saving fails and keeps the form', async () => {
    api.setGroupRetentionCap.mockResolvedValue({ data: undefined, error: { status: 500 }, response: new Response(null, { status: 500 }) })
    const w = mountBlock(retention({ records: 10000, days: 90 }, false))
    await w.get('[data-testid="cap-set"]').trigger('click')
    await w.get('[data-testid="cap-form"]').trigger('submit')
    await flushPromises()
    expect(w.find('[data-testid="cap-error"]').exists()).toBe(true)
    expect(w.find('[data-testid="cap-form"]').exists()).toBe(true)
    expect(w.emitted('update:retention')).toBeUndefined()
  })
})
