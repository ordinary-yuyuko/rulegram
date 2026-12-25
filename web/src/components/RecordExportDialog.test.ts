import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { i18n } from '../i18n'
import type { BlueprintItem, RecordExportBody, RecordExportListBody } from '../api/gen/types.gen'
import { dateTime } from '../format'
import { emptyFilters, filterOf, type Filters } from '../recordFilter'
import RecordExportDialog from './RecordExportDialog.vue'

const api = vi.hoisted(() => ({ previewRecordExport: vi.fn(), createRecordExport: vi.fn(), listRecordExports: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

const toast = vi.hoisted(() => ({ success: vi.fn(), info: vi.fn(), error: vi.fn() }))
const dialog = vi.hoisted(() => ({ warning: vi.fn(), error: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({ ...(await orig<typeof import('naive-ui')>()), useMessage: () => toast, useDialog: () => dialog }))

const Show = defineComponent({
  props: { show: Boolean },
  setup(props, { slots }) {
    return () => (props.show ? h('div', slots.default?.()) : null)
  },
})

const NOW = new Date('2026-12-22T08:00:00Z')
const RESETS = '2026-12-23T00:00:00Z'

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function fail(status: number, reason: string | null, headers: Record<string, string> = {}) {
  const h: Record<string, string> = { ...headers }
  if (reason) h['X-Madoumaki-Reason'] = reason
  return { data: undefined, error: { status }, response: new Response(null, { status, headers: h }) }
}

function list(quota: Partial<RecordExportListBody['quota']> = {}, maxBytes = 2147483648): RecordExportListBody {
  return {
    items: [],
    total: 0,
    page: 1,
    limit: 1,
    quota: { limit: 1, period: 'day', used: 0, resets_at: RESETS, ...quota },
    window: { start: '03:00', end: '06:00', timezone: 'UTC', open: false, next_open_at: null },
    max_bytes: maxBytes,
  }
}

function created(): RecordExportBody {
  return {
    id: 31,
    submitted_at: NOW.toISOString(),
    submitted_by: { id: 123, name: 'Alice' },
    filter: {},
    limit: { mode: 'all', n: 0 },
    with_images: false,
    redaction: ['group'],
    status: 'queued',
    fail_reason: 'system',
    counts_toward_limit: true,
    ahead: 0,
    matched: 10,
    progress: 0,
    records: null,
    skipped_records: null,
    images: null,
    skipped_images: null,
    size_bytes: null,
    expires_at: null,
  }
}

const BLUEPRINTS = [
  { id: 5, name: 'ad-check' },
  { id: 6, name: 'welcome' },
] as BlueprintItem[]

function mountDialog(filters: Filters = emptyFilters()) {
  return mount(RecordExportDialog, {
    props: { show: true, groupId: 12, filters, blueprints: BLUEPRINTS },
    global: { plugins: [i18n], stubs: { NModal: Show, Modal: Show } },
  })
}

async function settle() {
  await vi.advanceTimersByTimeAsync(300)
  await flushPromises()
}

async function opened(filters?: Filters) {
  const w = mountDialog(filters)
  await settle()
  return w
}

function submitButton(w: ReturnType<typeof mountDialog>) {
  return w.get('[data-testid="export-submit"]').element as HTMLButtonElement
}

function lastBody() {
  const calls = api.createRecordExport.mock.calls
  return calls[calls.length - 1][0].body
}

enableAutoUnmount(afterEach)

describe('RecordExportDialog', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] })
    vi.setSystemTime(NOW)
    api.previewRecordExport.mockReset()
    api.createRecordExport.mockReset()
    api.listRecordExports.mockReset()
    toast.success.mockReset()
    dialog.warning.mockReset().mockReturnValue({})
    api.previewRecordExport.mockResolvedValue(res({ matched: 5230, will_export: 5230 }))
    api.listRecordExports.mockResolvedValue(res(list()))
    api.createRecordExport.mockResolvedValue(res(created(), 201))
  })
  afterEach(() => vi.useRealTimers())

  it('starts with redaction on, the six options open, and only group info checked', async () => {
    const w = await opened()
    const redact = w.get('[data-testid="export-redact"]').element as HTMLInputElement
    expect(redact.checked).toBe(true)
    const options = ['group', 'user_ids', 'names', 'profiles', 'contacts', 'links']
    for (const o of options) {
      const box = w.get(`[data-testid="export-redact-${o}"]`).element as HTMLInputElement
      expect(box.checked).toBe(o === 'group')
      const kept = w.find(`[data-testid="export-kept-${o}"]`)
      expect(kept.exists()).toBe(o !== 'group')
      if (o !== 'group') expect(kept.text()).toBe('exported as is')
    }
    await w.get('[data-testid="export-redact-names"]').setValue(true)
    expect(w.find('[data-testid="export-kept-names"]').exists()).toBe(false)
  })

  it('sends redaction null once redaction is unchecked, and hides the six options', async () => {
    const w = await opened()
    await w.get('[data-testid="export-redact"]').setValue(false)
    expect(w.find('[data-testid="export-redact-group"]').exists()).toBe(false)
    await w.get('[data-testid="export-submit"]').trigger('click')
    await flushPromises()
    expect(lastBody()).toEqual({ filter: {}, limit: { mode: 'all' }, with_images: false, redaction: null })
  })

  it('sends the checked options in their fixed order', async () => {
    const w = await opened()
    await w.get('[data-testid="export-redact-links"]').setValue(true)
    await w.get('[data-testid="export-redact-user_ids"]').setValue(true)
    await w.get('[data-testid="export-redact-group"]').setValue(false)
    await w.get('[data-testid="export-submit"]').trigger('click')
    await flushPromises()
    expect(lastBody().redaction).toEqual(['user_ids', 'links'])
    w.unmount()
    const again = await opened()
    await again.get('[data-testid="export-redact-group"]').setValue(false)
    await again.get('[data-testid="export-submit"]').trigger('click')
    await flushPromises()
    expect(lastBody().redaction).toEqual([])
  })

  it('says what redaction cannot do, and warns that only group info leaves senders in', async () => {
    const w = await opened()
    const notes = w.get('[data-testid="export-notes"]').text()
    expect(notes).toContain('Recognize names and addresses written out in text')
    expect(notes).toContain('Redacted is not anonymous')
    expect(notes).toContain('deleted between submitting and packing')
    expect(notes).toContain('the system no longer controls that file')
    expect(w.find('[data-testid="export-only-group"]').exists()).toBe(true)
    await w.get('[data-testid="export-redact-names"]').setValue(true)
    expect(w.find('[data-testid="export-only-group"]').exists()).toBe(false)
  })

  it('carries in the filters from the records page and previews them', async () => {
    const filters: Filters = { blueprint: '5', event: 'message', labels: ['广告'], since: '2026-12-01T00:00', until: '' }
    const w = await opened(filters)
    expect((w.get('[data-testid="export-filter-blueprint"]').element as HTMLSelectElement).value).toBe('5')
    expect(w.get('[data-testid="export-filter-event-message"]').attributes('aria-pressed')).toBe('true')
    expect(w.get('[data-testid="export-filter-label-tag-0"]').text()).toContain('广告')
    expect((w.get('[data-testid="export-filter-since"]').element as HTMLInputElement).value).toBe('2026-12-01T00:00')
    expect(api.listRecordExports).toHaveBeenCalledWith(expect.objectContaining({ path: { group_id: 12 } }))
    expect(api.previewRecordExport).toHaveBeenCalledTimes(1)
    expect(api.previewRecordExport).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { filter: filterOf(filters), limit: { mode: 'all' } } })
    expect(w.get('[data-testid="export-preview"]').text()).toBe('5230 match, exporting all')

    await w.get('[data-testid="export-filter-event-member_join"]').trigger('click')
    await settle()
    expect(api.previewRecordExport).toHaveBeenLastCalledWith({
      path: { group_id: 12 },
      body: { filter: filterOf({ ...filters, event: 'member_join' }), limit: { mode: 'all' } },
    })
    await w.get('[data-testid="export-submit"]').trigger('click')
    await flushPromises()
    expect(lastBody().filter).toEqual(filterOf({ ...filters, event: 'member_join' }))
  })

  it('does not change the page filters it was handed', async () => {
    const filters: Filters = { blueprint: '', event: '', labels: ['a'], since: '', until: '' }
    const w = await opened(filters)
    await w.get('[data-testid="export-filter-event-message"]').trigger('click')
    expect(filters).toEqual({ blueprint: '', event: '', labels: ['a'], since: '', until: '' })
    expect(w.emitted('update:filters')).toBeUndefined()
  })

  it('cannot submit when the preview matches nothing', async () => {
    api.previewRecordExport.mockResolvedValue(res({ matched: 0, will_export: 0 }))
    const w = await opened()
    expect(w.get('[data-testid="export-preview"]').text()).toBe('No execution records match')
    expect(submitButton(w).disabled).toBe(true)
  })

  it('cannot submit when the quota is used up, and says when it comes back', async () => {
    api.listRecordExports.mockResolvedValue(res(list({ limit: 1, used: 1 })))
    const w = await opened()
    expect(w.get('[data-testid="export-quota"]').text()).toBe(`No exports left this period; available again at ${dateTime(RESETS)}`)
    expect(submitButton(w).disabled).toBe(true)
  })

  it('shows how many exports are left, or that there is no limit', async () => {
    api.listRecordExports.mockResolvedValue(res(list({ limit: 3, used: 1 })))
    let w = await opened()
    expect(w.get('[data-testid="export-quota"]').text()).toBe('2 exports left this period')
    expect(submitButton(w).disabled).toBe(false)
    w.unmount()
    api.listRecordExports.mockResolvedValue(res(list({ limit: -1, used: 9 })))
    w = await opened()
    expect(w.get('[data-testid="export-quota"]').text()).toBe('No limit this period')
    expect(submitButton(w).disabled).toBe(false)
  })

  it('shows the image hint with the size limit, and the image sentence only with redaction', async () => {
    const w = await opened()
    expect(w.find('[data-testid="export-images-hint"]').exists()).toBe(false)
    expect(w.find('[data-testid="export-images-not-redacted"]').exists()).toBe(false)
    await w.get('[data-testid="export-images"]').setValue(true)
    expect(w.get('[data-testid="export-images-hint"]').text()).toBe('The file may be large; it fails if it grows past 2 GB')
    expect(w.get('[data-testid="export-images-not-redacted"]').text()).toBe('The content of images is not processed.')
    await w.get('[data-testid="export-redact"]').setValue(false)
    expect(w.find('[data-testid="export-images-not-redacted"]').exists()).toBe(false)
    await w.get('[data-testid="export-redact"]').setValue(true)
    await w.get('[data-testid="export-images"]').setValue(false)
    expect(w.find('[data-testid="export-images-not-redacted"]').exists()).toBe(false)
  })

  it('debounces the preview and drops a response that arrives after a newer one', async () => {
    const w = await opened()
    expect(api.previewRecordExport).toHaveBeenCalledTimes(1)

    await w.get('[data-testid="export-filter-event-message"]').trigger('click')
    await vi.advanceTimersByTimeAsync(100)
    await w.get('[data-testid="export-filter-event-join_request"]').trigger('click')
    await vi.advanceTimersByTimeAsync(299)
    expect(api.previewRecordExport).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1)
    expect(api.previewRecordExport).toHaveBeenCalledTimes(2)
    expect(api.previewRecordExport.mock.calls[1][0].body.filter).toEqual({ event: 'join_request' })

    let slow: (v: unknown) => void = () => {}
    api.previewRecordExport.mockReturnValueOnce(new Promise((r) => (slow = r)))
    api.previewRecordExport.mockResolvedValueOnce(res({ matched: 7, will_export: 7 }))
    await w.get('[data-testid="export-filter-event-message"]').trigger('click')
    await settle()
    await w.get('[data-testid="export-filter-event-member_join"]').trigger('click')
    await settle()
    expect(w.get('[data-testid="export-preview"]').text()).toBe('7 match, exporting all')
    slow(res({ matched: 999, will_export: 999 }))
    await flushPromises()
    expect(w.get('[data-testid="export-preview"]').text()).toBe('7 match, exporting all')
  })

  it('shows the recovery time on 429', async () => {
    api.createRecordExport.mockResolvedValue(fail(429, 'rate_limited', { 'Retry-After': '3600' }))
    const w = await opened()
    await w.get('[data-testid="export-submit"]').trigger('click')
    await flushPromises()
    const back = new Date(NOW.getTime() + 3600_000).toISOString()
    expect(w.get('[data-testid="export-error"]').text()).toBe(`No exports left this period; available again at ${dateTime(back)}`)
    expect(w.emitted('submitted')).toBeUndefined()
  })

  it('says exports are not turned on on 409 exports_disabled', async () => {
    api.createRecordExport.mockResolvedValue(fail(409, 'exports_disabled'))
    const w = await opened()
    await w.get('[data-testid="export-submit"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="export-error"]').text()).toBe('Exports are not turned on')
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(w.get('[data-testid="export-error"]').text()).toBe('导出没有开启')
  })

  it('says nothing was submitted on 422 nothing_to_export', async () => {
    api.createRecordExport.mockResolvedValue(fail(422, 'nothing_to_export'))
    const w = await opened()
    await w.get('[data-testid="export-submit"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="export-error"]').text()).toBe('No execution records match, so nothing was submitted.')
  })

  it('cannot submit newest or oldest N without a whole N of at least 1', async () => {
    const w = await opened()
    await w.get('[data-testid="export-limit-newest"]').trigger('click')
    const n = w.get('[data-testid="export-limit-n"]')
    for (const bad of ['', '0', '-3', '1.5', 'abc']) {
      await n.setValue(bad)
      await settle()
      expect(submitButton(w).disabled).toBe(true)
      expect(w.get('[data-testid="export-limit-n-error"]').text()).toBe('Enter a whole number of at least 1')
      expect(n.attributes('aria-invalid')).toBe('true')
    }
    const calls = api.previewRecordExport.mock.calls.length
    api.previewRecordExport.mockResolvedValue(res({ matched: 5230, will_export: 1000 }))
    await n.setValue('1000')
    await settle()
    expect(api.previewRecordExport).toHaveBeenCalledTimes(calls + 1)
    expect(api.previewRecordExport).toHaveBeenLastCalledWith({ path: { group_id: 12 }, body: { filter: {}, limit: { mode: 'newest', n: 1000 } } })
    expect(w.find('[data-testid="export-limit-n-error"]').exists()).toBe(false)
    expect(w.get('[data-testid="export-preview"]').text()).toBe('5230 match, exporting the newest 1000')
    expect(submitButton(w).disabled).toBe(false)

    await w.get('[data-testid="export-limit-oldest"]').trigger('click')
    await n.setValue('0')
    await settle()
    expect(submitButton(w).disabled).toBe(true)
    await n.setValue('20')
    await settle()
    expect(w.get('[data-testid="export-preview"]').text()).toBe('5230 match, exporting the oldest 1000')
    await w.get('[data-testid="export-submit"]').trigger('click')
    await flushPromises()
    expect(lastBody().limit).toEqual({ mode: 'oldest', n: 20 })
  })

  it('names its close button "Close" and asks before dropping changes', async () => {
    const w = await opened()
    const close = w.get('[data-testid="export-close"]')
    expect(close.attributes('aria-label')).toBe(i18n.global.t('common.close'))
    await close.trigger('click')
    expect(dialog.warning).not.toHaveBeenCalled()
    expect(w.emitted('update:show')?.[0]).toEqual([false])
    w.unmount()
    const d = await opened()
    await d.get('[data-testid="export-images"]').setValue(true)
    await d.get('[data-testid="export-close"]').trigger('click')
    expect(dialog.warning).toHaveBeenCalledTimes(1)
  })

  it('marks a from time later than the to time and does not preview or submit', async () => {
    const w = await opened()
    api.previewRecordExport.mockClear()
    await w.get('[data-testid="export-filter-since"]').setValue('2026-12-19T10:00')
    await w.get('[data-testid="export-filter-until"]').setValue('2026-12-19T09:00')
    await settle()
    expect(api.previewRecordExport).not.toHaveBeenCalled()
    expect(w.get('[data-testid="export-filter-until"]').attributes('aria-invalid')).toBe('true')
    expect(w.get('[data-testid="export-range-error"]').text()).toBe(i18n.global.t('records.badRange'))
    expect(submitButton(w).disabled).toBe(true)
  })

  it('does not preview or submit while the label draft is not valid', async () => {
    const w = await opened()
    api.previewRecordExport.mockClear()
    await w.get('[data-testid="export-filter-label-add"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="export-filter-label-input"]').setValue('x'.repeat(40))
    await w.get('[data-testid="export-filter-event-message"]').trigger('click')
    await settle()
    expect(w.find('[data-testid="export-filter-label-problem"]').exists()).toBe(true)
    expect(api.previewRecordExport).not.toHaveBeenCalled()
    expect(submitButton(w).disabled).toBe(true)
  })

  it('emits the created export and closes after submitting', async () => {
    const w = await opened()
    await w.get('[data-testid="export-images"]').setValue(true)
    await w.get('[data-testid="export-submit"]').trigger('click')
    await flushPromises()
    expect(api.createRecordExport).toHaveBeenCalledWith({
      path: { group_id: 12 },
      body: { filter: {}, limit: { mode: 'all' }, with_images: true, redaction: ['group'] },
    })
    expect(w.emitted('submitted')?.[0]).toEqual([created()])
    expect(w.emitted('update:show')?.[0]).toEqual([false])
  })
})
