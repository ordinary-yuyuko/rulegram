import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { i18n } from '../../i18n'
import type { GroupKvLimits } from '../../api/gen/types.gen'
import GroupKVLimits from './GroupKVLimits.vue'

const api = vi.hoisted(() => ({ getGroupKvLimits: vi.fn(), setGroupKvLimits: vi.fn() }))
vi.mock('../../api/gen/sdk.gen', () => api)

const toast = vi.hoisted(() => ({ success: vi.fn() }))
const dialog = vi.hoisted(() => ({ warning: vi.fn(() => ({})) }))
vi.mock('naive-ui', async (orig) => ({ ...(await orig<typeof import('naive-ui')>()), useMessage: () => toast, useDialog: () => dialog }))

function limits(extra: Partial<GroupKvLimits> = {}): GroupKvLimits {
  return {
    item_limit: { value: 2000, custom: false },
    rate: { value: 10, custom: false },
    burst: { value: 30, custom: false },
    disabled: false,
    used: 37,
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
  const w = mount(GroupKVLimits, { props: { groupId: 12 }, global: { plugins: [i18n] } })
  await flushPromises()
  return w
}

const pressed = (w: VueWrapper, id: string) => w.get(`[data-testid="${id}"]`).attributes('aria-checked')
const input = (w: VueWrapper, id: string) => w.get(`[data-testid="${id}"]`).element as HTMLInputElement
const submit = async (w: VueWrapper) => {
  await w.get('[data-testid="kv-limits-form"]').trigger('submit')
  await flushPromises()
}

enableAutoUnmount(afterEach)

describe('GroupKVLimits', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    api.getGroupKvLimits.mockReset().mockResolvedValue(res(limits()))
    api.setGroupKvLimits.mockReset().mockImplementation(() => Promise.resolve(res(limits())))
    toast.success.mockReset()
  })

  it('reads the limits of this group and shows the defaults it follows', async () => {
    const w = await mountBlock()
    expect(api.getGroupKvLimits).toHaveBeenCalledWith({ path: { group_id: 12 } })
    expect(w.get('h2').text()).toContain('Group KV store')
    expect(w.get('[data-testid="kv-used"]').text()).toContain('37 items used')
    expect(pressed(w, 'kv-item-default')).toBe('true')
    expect(pressed(w, 'kv-item-custom')).toBe('false')
    expect(pressed(w, 'kv-item-unlimited')).toBe('false')
    expect(w.get('[data-testid="kv-item-default"]').text()).toContain('(2000 items)')
    expect(pressed(w, 'kv-rate-default')).toBe('true')
    expect(w.get('[data-testid="kv-rate-default"]').text()).toContain('(10 per second, burst 30)')
    expect(w.find('[data-testid="kv-item-value"]').exists()).toBe(false)
    expect(w.find('[data-testid="kv-rate-value"]').exists()).toBe(false)
    expect(input(w, 'kv-disabled').checked).toBe(false)
    expect(w.find('[data-testid="kv-custom"]').exists()).toBe(false)
    expect(w.get('[data-testid="kv-limits-save"]').attributes('disabled')).toBeDefined()
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(w.get('h2').text()).toContain('群KV库')
    expect(w.get('[data-testid="kv-item-default"]').text()).toContain('跟随默认值')
    expect(w.get('[data-testid="kv-item-unlimited"]').text()).toContain('不限')
  })

  it('uses radio semantics with arrow keys, and only the chosen option is in the tab order', async () => {
    const w = await mountBlock()
    const def = w.get('[data-testid="kv-item-default"]')
    expect(def.attributes('aria-pressed')).toBeUndefined()
    expect(def.attributes('tabindex')).toBe('0')
    expect(w.get('[data-testid="kv-item-custom"]').attributes('tabindex')).toBe('-1')
    await def.trigger('keydown', { key: 'ArrowRight' })
    expect(pressed(w, 'kv-item-custom')).toBe('true')
    await w.get('[data-testid="kv-item-custom"]').trigger('keydown', { key: 'End' })
    expect(pressed(w, 'kv-item-unlimited')).toBe('true')
  })

  it('tells the page once the limits are saved', async () => {
    const w = await mountBlock()
    await w.get('[data-testid="kv-item-unlimited"]').trigger('click')
    await submit(w)
    expect(w.emitted('saved')).toHaveLength(1)
  })

  it('sets the item limit and the rate with its burst for this group', async () => {
    const w = await mountBlock()
    await w.get('[data-testid="kv-item-custom"]').trigger('click')
    expect(input(w, 'kv-item-value').value).toBe('2000')
    await w.get('[data-testid="kv-item-value"]').setValue('5000')
    await w.get('[data-testid="kv-rate-custom"]').trigger('click')
    expect(input(w, 'kv-rate-value').value).toBe('10')
    expect(input(w, 'kv-burst-value').value).toBe('30')
    await w.get('[data-testid="kv-rate-value"]').setValue('20')
    await w.get('[data-testid="kv-burst-value"]').setValue('40')
    await submit(w)
    expect(api.setGroupKvLimits).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { item_limit: 5000, rate: 20, burst: 40, disabled: false } })
    expect(toast.success).toHaveBeenCalled()
  })

  it('sends -1 for unlimited and warns that such a group is not queued', async () => {
    const w = await mountBlock()
    expect(w.find('[data-testid="kv-unlimited-warning"]').exists()).toBe(false)
    await w.get('[data-testid="kv-item-unlimited"]').trigger('click')
    expect(w.find('[data-testid="kv-unlimited-warning"]').exists()).toBe(false)
    await w.get('[data-testid="kv-rate-unlimited"]').trigger('click')
    const warn = w.get('[data-testid="kv-unlimited-warning"]')
    expect(warn.classes()).toContain('rg-fieldset-warn')
    expect(warn.text()).toContain('not queued')
    expect(warn.text()).toContain('one group cannot overwhelm the whole machine')
    await submit(w)
    expect(api.setGroupKvLimits).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { item_limit: -1, rate: -1, burst: -1, disabled: false } })
  })

  it('says how long the queue can get at 600 waiting for the rate in effect', async () => {
    const w = await mountBlock()
    const note = () => w.get('[data-testid="kv-queue-note"]').text()
    expect(note()).toContain('600')
    expect(note()).toContain('60 seconds')
    expect(note()).toContain('maximum wait')
    await w.get('[data-testid="kv-rate-custom"]').trigger('click')
    await w.get('[data-testid="kv-rate-value"]').setValue('20')
    expect(note()).toContain('30 seconds')
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(note()).toContain('600')
    expect(note()).toContain('30 秒')
    expect(note()).toContain('最长等待')
  })

  it('shows what is set for this group and goes back to the defaults with null', async () => {
    api.getGroupKvLimits.mockResolvedValue(
      res(limits({ item_limit: { value: 5000, custom: true }, rate: { value: -1, custom: true }, burst: { value: -1, custom: true } })),
    )
    const w = await mountBlock()
    expect(w.find('[data-testid="kv-custom"]').exists()).toBe(true)
    expect(pressed(w, 'kv-item-custom')).toBe('true')
    expect(input(w, 'kv-item-value').value).toBe('5000')
    expect(pressed(w, 'kv-rate-unlimited')).toBe('true')
    expect(w.find('[data-testid="kv-unlimited-warning"]').exists()).toBe(true)
    await w.get('[data-testid="kv-item-default"]').trigger('click')
    await w.get('[data-testid="kv-rate-default"]').trigger('click')
    await submit(w)
    expect(api.setGroupKvLimits).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { item_limit: null, rate: null, burst: null, disabled: false } })
  })

  it('turns the group KV store of this group off and keeps the other values', async () => {
    api.getGroupKvLimits.mockResolvedValue(res(limits({ item_limit: { value: 5000, custom: true } })))
    api.setGroupKvLimits.mockResolvedValue(res(limits({ item_limit: { value: 5000, custom: true }, disabled: true })))
    const w = await mountBlock()
    const label = w.get('[data-testid="kv-disabled"]').element.closest('label')!
    expect(label.textContent).toContain('Turn off the group KV store of this group')
    expect(label.textContent).toContain('KV nodes fail; the data is kept')
    await w.get('[data-testid="kv-disabled"]').setValue(true)
    await submit(w)
    expect(api.setGroupKvLimits).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { item_limit: 5000, rate: null, burst: null, disabled: true } })
    expect(input(w, 'kv-disabled').checked).toBe(true)
    expect(w.get('[data-testid="kv-limits-save"]').attributes('disabled')).toBeDefined()
  })

  it('checks the ranges before sending', async () => {
    const w = await mountBlock()
    await w.get('[data-testid="kv-item-custom"]').trigger('click')
    await w.get('[data-testid="kv-item-value"]').setValue('')
    await w.get('[data-testid="kv-rate-custom"]').trigger('click')
    await w.get('[data-testid="kv-rate-value"]').setValue('2000')
    await w.get('[data-testid="kv-burst-value"]').setValue('0')
    await submit(w)
    expect(api.setGroupKvLimits).not.toHaveBeenCalled()
    expect(w.find('[data-testid="kv-item-error"]').exists()).toBe(true)
    expect(w.get('[data-testid="kv-rate-error"]').text()).toContain('1000')
    expect(w.get('[data-testid="kv-burst-error"]').text()).toContain('10000')
  })

  it('shows a refused value on its own input and other failures above the form', async () => {
    api.setGroupKvLimits.mockResolvedValue(failed(422, [{ location: 'body.burst', message: 'rate_burst_mismatch' }]))
    const w = await mountBlock()
    await w.get('[data-testid="kv-rate-custom"]').trigger('click')
    await submit(w)
    expect(w.find('[data-testid="kv-burst-error"]').exists()).toBe(true)
    expect(w.find('[data-testid="kv-limits-error"]').exists()).toBe(false)

    api.setGroupKvLimits.mockResolvedValue(failed(500))
    await submit(w)
    expect(w.find('[data-testid="kv-limits-error"]').exists()).toBe(true)
    expect(pressed(w, 'kv-rate-custom')).toBe('true')
  })

  it('says so when the limits do not load and retries', async () => {
    api.getGroupKvLimits.mockResolvedValue(failed(500))
    const w = await mountBlock()
    expect(w.find('[data-testid="kv-limits-load-failed"]').exists()).toBe(true)
    api.getGroupKvLimits.mockResolvedValue(res(limits()))
    await w.get('[data-testid="kv-limits-retry"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="kv-limits-form"]').exists()).toBe(true)
  })
})
