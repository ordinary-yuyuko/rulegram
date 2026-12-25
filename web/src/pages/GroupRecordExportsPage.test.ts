import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { h, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { groupKey } from '../composables/useGroup'
import type { GroupBody, RecordExportBody, RecordExportListBody } from '../api/gen/types.gen'
import { dateTime } from '../format'
import GroupRecordExportsPage from './GroupRecordExportsPage.vue'

const api = vi.hoisted(() => ({
  listRecordExports: vi.fn(),
  cancelRecordExport: vi.fn(),
  deleteRecordExport: vi.fn(),
  downloadRecordExport: vi.fn(),
  listBlueprints: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const dialog = vi.hoisted(() => ({ error: vi.fn(), warning: vi.fn() }))
const toast = vi.hoisted(() => ({ success: vi.fn(), info: vi.fn(), error: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({ ...(await orig<typeof import('naive-ui')>()), useDialog: () => dialog, useMessage: () => toast }))

const EXPORT = 'group.records.export'

function group(actions: string[] = [EXPORT, 'group.blueprints.view'], available = true): GroupBody {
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
    allowed_actions: ['group.view', ...actions],
    admins: [],
    settings: { delete_service_messages: [], mute_channel_as_ban: false },
    record_exports: { available, delegation: false },
    not_serving_reason: null,
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
  }
}

function exp(id: number, over: Partial<RecordExportBody> = {}): RecordExportBody {
  return {
    id,
    submitted_at: '2026-12-21T08:00:00Z',
    submitted_by: { id: 123, name: 'Alice' },
    filter: {},
    limit: { mode: 'all', n: 0 },
    with_images: false,
    redaction: ['group'],
    status: 'ready',
    fail_reason: null,
    counts_toward_limit: true,
    ahead: null,
    matched: 1200,
    progress: 0,
    records: 1200,
    skipped_records: 0,
    images: 0,
    skipped_images: 0,
    size_bytes: 5 * 1024 * 1024,
    expires_at: '2026-12-28T08:00:00Z',
    ...over,
  }
}

function list(items: RecordExportBody[], over: Partial<RecordExportListBody> = {}): RecordExportListBody {
  return {
    items,
    total: items.length,
    page: 1,
    limit: 20,
    quota: { limit: 3, period: 'day', used: 1, resets_at: '2026-12-23T00:00:00Z' },
    window: { start: '03:00', end: '06:00', timezone: 'Asia/Shanghai', open: false, next_open_at: '2026-12-23T03:00:00+08:00' },
    max_bytes: 2147483648,
    ...over,
  }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function fail(status: number, reason = '') {
  return { data: undefined, error: {}, response: new Response(null, { status, headers: reason ? { 'X-Madoumaki-Reason': reason } : {} }) }
}

const SEVEN: RecordExportBody[] = [
  exp(7, { status: 'queued', ahead: 2, records: null, skipped_records: null, images: null, skipped_images: null, size_bytes: null, expires_at: null }),
  exp(6, { status: 'running', progress: 340, records: null, skipped_records: null, images: null, skipped_images: null, size_bytes: null, expires_at: null }),
  exp(5, { status: 'ready' }),
  exp(4, { status: 'expired' }),
  exp(3, { status: 'deleted' }),
  exp(2, { status: 'failed', fail_reason: 'too_large', records: null, size_bytes: null, expires_at: null }),
  exp(1, { status: 'canceled', counts_toward_limit: false, records: null, size_bytes: null, expires_at: null }),
]

async function mountPage(g: GroupBody = group(), path = '/groups/12/record-exports') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups/:groupId/record-exports', name: 'groupRecordExports', component: GroupRecordExportsPage },
      { path: '/groups/:groupId/records', name: 'groupRecords', component: { render: () => h('div', 'records') } },
      { path: '/groups/:groupId', component: { render: () => h('div', 'home') } },
    ],
  })
  await router.push(path)
  const wrapper = mount(GroupRecordExportsPage, {
    global: {
      plugins: [i18n, router],
      provide: { [groupKey as symbol]: { group: ref(g), setGroup: vi.fn(), reload: vi.fn() } },
    },
  })
  await flushPromises()
  return { wrapper, router }
}

function content(opts: { content: unknown }): string {
  const render = opts.content as () => unknown
  const root = mount({ render })
  const text = root.text()
  root.unmount()
  return text
}

let visibility: DocumentVisibilityState = 'visible'

enableAutoUnmount(afterEach)

describe('GroupRecordExportsPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    visibility = 'visible'
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility)
    for (const fn of Object.values(api)) fn.mockReset()
    for (const fn of [dialog.error, dialog.warning, toast.success, toast.info, toast.error]) fn.mockReset()
    dialog.error.mockReturnValue({})
    dialog.warning.mockReturnValue({})
    api.listRecordExports.mockResolvedValue(res(list([exp(5)])))
    api.listBlueprints.mockResolvedValue(res({ folders: [{ id: 1, name: 'Default', enabled: true, is_default: true, blueprints: [{ id: 7, name: 'ad-check' }] }] }))
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('asks for page 1 with 20 per page', async () => {
    await mountPage()
    expect(api.listRecordExports).toHaveBeenCalledWith({ path: { group_id: 12 }, query: { page: 1, limit: 20 } })
  })

  it('shows one row per status with only that status\'s actions', async () => {
    api.listRecordExports.mockResolvedValue(res(list(SEVEN)))
    const { wrapper } = await mountPage()
    expect(wrapper.findAll('[data-testid^="export-"]').map((r) => r.attributes('data-testid'))).toEqual(
      ['export-7', 'export-6', 'export-5', 'export-4', 'export-3', 'export-2', 'export-1'],
    )
    const statuses = SEVEN.map((e) => wrapper.get(`[data-testid="status-${e.id}"]`).text())
    expect(statuses[0]).toContain('Queued')
    expect(statuses[0]).toContain('2 ahead')
    expect(statuses[1]).toContain('Packing')
    expect(statuses[1]).toContain('340 written')
    expect(statuses[2]).toContain('Ready to download')
    expect(statuses[3]).toContain('Expired')
    expect(statuses[4]).toContain('Deleted')
    expect(statuses[5]).toContain('Failed')
    expect(statuses[5]).toContain('Over the size limit')
    expect(statuses[5]).toContain('Narrow the filters or leave out images, then submit again')
    expect(statuses[6]).toContain('Canceled')

    const actions = (id: number) => wrapper.get(`[data-testid="actions-${id}"]`)
    expect(actions(7).find('[data-testid="cancel-7"]').exists()).toBe(true)
    expect(actions(7).find('[data-testid="download-7"]').exists()).toBe(false)
    expect(actions(7).find('[data-testid="delete-7"]').exists()).toBe(false)

    expect(actions(6).find('[data-testid="cancel-6"]').exists()).toBe(false)
    expect(actions(6).findAll('button, a')).toHaveLength(0)

    expect(actions(5).find('[data-testid="download-5"]').exists()).toBe(true)
    expect(actions(5).find('[data-testid="delete-5"]').exists()).toBe(true)
    expect(actions(5).find('[data-testid="cancel-5"]').exists()).toBe(false)

    for (const id of [4, 3, 1]) expect(actions(id).findAll('button, a')).toHaveLength(0)

    expect(actions(2).find('button').exists()).toBe(false)
    const back = actions(2).get('[data-testid="resubmit-2"]')
    expect(back.text()).toBe('Submit again from execution records')
    expect(back.attributes('href')).toBe('/groups/12/records?export=1')
  })

  it('sends a failed export back to the records page with its filters and the dialog to open', async () => {
    api.listRecordExports.mockResolvedValue(res(list([exp(2, { status: 'failed', fail_reason: 'system', filter: { event: 'message', labels: ['spam'], blueprint_id: 7 } })])))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="resubmit-2"]').attributes('href')).toBe('/groups/12/records?blueprint=7&event=message&label=spam&export=1')
  })

  it('takes the records filters it came with back to the records page', async () => {
    const { wrapper } = await mountPage(group(), '/groups/12/record-exports?event=message&page=2')
    expect(wrapper.get('[data-testid="exports-back"]').attributes('href')).toBe('/groups/12/records?event=message')
  })

  it('refreshes on demand', async () => {
    const { wrapper } = await mountPage()
    api.listRecordExports.mockClear()
    await wrapper.get('[data-testid="exports-refresh"]').trigger('click')
    await flushPromises()
    expect(api.listRecordExports).toHaveBeenCalledTimes(1)
  })

  it('follows the page in the address', async () => {
    const { router } = await mountPage()
    await router.push('/groups/12/record-exports?page=3')
    await flushPromises()
    expect(api.listRecordExports).toHaveBeenLastCalledWith({ path: { group_id: 12 }, query: { page: 3, limit: 20 } })
  })

  it('lets the action error be dismissed', async () => {
    api.deleteRecordExport.mockResolvedValue(fail(500))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="delete-5"]').trigger('click')
    await dialog.error.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    await wrapper.get('[data-testid="exports-action-error"] button').trigger('click')
    expect(wrapper.find('[data-testid="exports-action-error"]').exists()).toBe(false)
  })

  it('writes the other failure reasons as text', async () => {
    api.listRecordExports.mockResolvedValue(
      res(list([exp(3, { status: 'failed', fail_reason: 'empty' }), exp(2, { status: 'failed', fail_reason: 'unreadable' }), exp(1, { status: 'failed', fail_reason: 'system' })])),
    )
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="status-3"]').text()).toContain('No execution records match')
    expect(wrapper.get('[data-testid="status-2"]').text()).toContain('None of the execution records could be read')
    expect(wrapper.get('[data-testid="status-1"]').text()).toContain('System error')
    expect(wrapper.get('[data-testid="status-1"]').text()).not.toContain('Narrow the filters')
  })

  it('shows the submitter, filter tags, limit, images and expiry of each row', async () => {
    api.listRecordExports.mockResolvedValue(
      res(
        list([
          exp(2, {
            submitted_by: undefined,
            filter: { blueprint_id: 7, event: 'message', labels: ['spam', 'ad'] },
            limit: { mode: 'newest', n: 1000 },
            with_images: true,
            images: 40,
            redaction: ['group', 'names'],
          }),
          exp(1),
        ]),
      ),
    )
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="submitter-2"]').text()).toBe('Unknown')
    expect(wrapper.get('[data-testid="submitter-1"]').text()).toBe('Alice')
    expect(wrapper.findAll('[data-testid="filter-2"] .badge').map((b) => b.text())).toEqual([
      'Blueprint: ad-check',
      'Event type: Message',
      'Label: spam',
      'Label: ad',
    ])
    expect(wrapper.get('[data-testid="filter-1"]').text()).toBe('All execution records')
    expect(wrapper.get('[data-testid="limit-2"]').text()).toBe('Newest 1000')
    expect(wrapper.get('[data-testid="limit-1"]').text()).toBe('All')
    expect(wrapper.get('[data-testid="images-2"]').text()).toBe('With images')
    expect(wrapper.get('[data-testid="images-1"]').text()).toBe('No images')
    expect(wrapper.findAll('[data-testid="redaction-2"] .badge').map((b) => b.text())).toEqual(['Group info', 'Names and usernames'])
    expect(wrapper.get('[data-testid="expires-1"]').text()).toBe(dateTime('2026-12-28T08:00:00Z'))
    expect(wrapper.get('[data-testid="submitted-1"]').text()).toBe(dateTime('2026-12-21T08:00:00Z'))
  })

  it('makes "Not redacted" stand out', async () => {
    api.listRecordExports.mockResolvedValue(res(list([exp(3, { redaction: null }), exp(2, { redaction: [] }), exp(1)])))
    const { wrapper } = await mountPage()
    const loud = wrapper.get('[data-testid="redaction-3"] .badge')
    expect(loud.text()).toBe('Not redacted')
    expect(loud.classes()).toContain('tone-warning')
    expect(wrapper.get('[data-testid="redaction-2"]').text()).toBe('Nothing checked')
    expect(wrapper.get('[data-testid="redaction-2"]').find('.tone-warning').exists()).toBe(false)
    expect(wrapper.get('[data-testid="redaction-1"]').text()).not.toContain('Not redacted')
  })

  it('shows both counts when the actual number differs from the matched one', async () => {
    api.listRecordExports.mockResolvedValue(
      res(list([exp(2, { matched: 1200, records: 1180, skipped_records: 3, with_images: true, images: 50, skipped_images: 2 }), exp(1, { matched: 1200, records: 1200 })])),
    )
    const { wrapper } = await mountPage()
    const differ = wrapper.get('[data-testid="records-2"]').text()
    expect(differ).toContain('1180 records (1200 matched when submitted)')
    expect(differ).toContain('3 records skipped')
    expect(differ).toContain('50 images')
    expect(differ).toContain('2 images skipped')
    const same = wrapper.get('[data-testid="records-1"]').text()
    expect(same).toBe('1200 records')
  })

  it('formats file sizes in 1024 steps', async () => {
    api.listRecordExports.mockResolvedValue(
      res(list([exp(3, { size_bytes: 3 * 1024 ** 3 + 512 * 1024 ** 2 }), exp(2, { size_bytes: 1536 * 1024 }), exp(1, { status: 'queued', size_bytes: null, ahead: 0 })])),
    )
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="size-3"]').text()).toBe('3.5 GB')
    expect(wrapper.get('[data-testid="size-2"]').text()).toBe('1.5 MB')
    expect(wrapper.get('[data-testid="size-1"]').text()).toBe('—')
  })

  it('makes download a plain link to the download endpoint', async () => {
    const { wrapper } = await mountPage()
    const link = wrapper.get('[data-testid="download-5"]')
    expect(link.element.tagName).toBe('A')
    expect(link.attributes('href')).toBe('/api/groups/12/record-exports/5/download')
    expect(link.attributes('target')).toBeUndefined()
    expect(api.downloadRecordExport).not.toHaveBeenCalled()
  })

  it('shows the quota and the processing window at the top', async () => {
    const { wrapper } = await mountPage()
    const head = wrapper.get('[data-testid="exports-quota"]').text()
    expect(head).toContain('Per day')
    expect(head).toContain('2 exports left this period')
    const win = wrapper.get('[data-testid="exports-window"]').text()
    expect(win).toContain('Processing window 03:00–06:00 (Asia/Shanghai)')
    expect(win).toContain(`Next processing starts at ${dateTime('2026-12-23T03:00:00+08:00')}`)
  })

  it('words the quota for unlimited, off and used up', async () => {
    api.listRecordExports.mockResolvedValueOnce(res(list([], { quota: { limit: -1, period: 'week', used: 9, resets_at: '2026-12-28T00:00:00Z' } })))
    let { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="exports-quota"]').text()).toContain('No limit this period')
    expect(wrapper.get('[data-testid="exports-quota"]').text()).toContain('Per week')
    wrapper.unmount()

    api.listRecordExports.mockResolvedValueOnce(res(list([], { quota: { limit: 0, period: 'day', used: 0, resets_at: '2026-12-23T00:00:00Z' } })))
    ;({ wrapper } = await mountPage())
    expect(wrapper.get('[data-testid="exports-quota"]').text()).toContain('Exports are not turned on')
    wrapper.unmount()

    api.listRecordExports.mockResolvedValueOnce(res(list([], { quota: { limit: 1, period: 'day', used: 1, resets_at: '2026-12-23T00:00:00Z' } })))
    ;({ wrapper } = await mountPage())
    expect(wrapper.get('[data-testid="exports-quota"]').text()).toContain(`No exports left this period; available again at ${dateTime('2026-12-23T00:00:00Z')}`)
  })

  it('words the window when it is open or all day', async () => {
    api.listRecordExports.mockResolvedValueOnce(
      res(list([], { window: { start: '00:00', end: '00:00', timezone: 'UTC', open: true, next_open_at: null } })),
    )
    const { wrapper } = await mountPage()
    const win = wrapper.get('[data-testid="exports-window"]').text()
    expect(win).toContain('Processed all day (UTC)')
    expect(win).toContain('Inside the processing window now')
    expect(win).not.toContain('Next processing')
  })

  it('shows an empty state', async () => {
    api.listRecordExports.mockResolvedValue(res(list([])))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="exports-empty"]').text()).toContain('No exports yet')
  })

  it('is "not found" without the permission', async () => {
    const { wrapper } = await mountPage(group([]))
    expect(wrapper.find('[data-testid="exports-not-found"]').exists()).toBe(true)
    expect(api.listRecordExports).not.toHaveBeenCalled()
    expect(wrapper.find('table').exists()).toBe(false)
  })

  it('is "not found" when exports are not available', async () => {
    const { wrapper } = await mountPage(group([EXPORT], false))
    expect(wrapper.find('[data-testid="exports-not-found"]').exists()).toBe(true)
    expect(api.listRecordExports).not.toHaveBeenCalled()
  })

  it('is "not found" when the list answers 403 or 404', async () => {
    api.listRecordExports.mockResolvedValue(fail(404))
    const { wrapper } = await mountPage()
    const state = wrapper.get('[data-testid="exports-not-found"]')
    expect(state.text()).toContain(i18n.global.t('records.noAccessDesc'))
    expect(state.get('a').attributes('href')).toBe('/groups/12')
  })

  it('shows a load error with retry', async () => {
    api.listRecordExports.mockResolvedValueOnce(fail(500))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="exports-load-error"]').text()).toContain('The export list did not load.')
    await wrapper.get('[data-testid="exports-load-error"] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="exports-load-error"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="export-5"]').exists()).toBe(true)
  })

  it('cancels a queued export after confirming', async () => {
    api.listRecordExports.mockResolvedValue(res(list([exp(7, { status: 'queued', ahead: 0 })])))
    api.cancelRecordExport.mockResolvedValue(res(undefined, 204))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="cancel-7"]').trigger('click')
    expect(api.cancelRecordExport).not.toHaveBeenCalled()
    const opts = dialog.warning.mock.calls[0][0]
    expect(opts.title).toBe('Cancel export')
    expect(content(opts)).toContain('Canceling it does not count toward the limit')
    expect(opts.positiveText).toBe('Cancel export')
    expect(opts.negativeText).toBe('Keep')
    api.listRecordExports.mockClear()
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.cancelRecordExport).toHaveBeenCalledWith({ path: { group_id: 12, export_id: 7 } })
    expect(toast.success).toHaveBeenCalledWith('Export canceled')
    expect(api.listRecordExports).toHaveBeenCalled()
  })

  it('says why a cancel was refused', async () => {
    api.listRecordExports.mockResolvedValue(res(list([exp(7, { status: 'queued', ahead: 0 })])))
    api.cancelRecordExport.mockResolvedValue(fail(409, 'not_queued'))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="cancel-7"]').trigger('click')
    await dialog.warning.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    expect(wrapper.get('[data-testid="exports-action-error"]').text()).toContain('This export has already started packing or has ended, so it cannot be canceled.')
  })

  it('deletes a ready export after a confirm that says it still counts', async () => {
    api.deleteRecordExport.mockResolvedValue(res(undefined, 204))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="delete-5"]').trigger('click')
    expect(api.deleteRecordExport).not.toHaveBeenCalled()
    const opts = dialog.error.mock.calls[0][0]
    expect(opts.title).toBe('Delete export')
    const text = content(opts)
    expect(text).toContain('It still counts toward the limit.')
    expect(text).toContain('A deleted archive cannot be restored.')
    expect(opts.positiveText).toBe('Delete')
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.deleteRecordExport).toHaveBeenCalledWith({ path: { group_id: 12, export_id: 5 } })
    expect(toast.success).toHaveBeenCalledWith('Archive deleted')
  })

  it('says why a delete failed', async () => {
    for (const [r, text] of [
      [fail(409, 'not_ready'), 'This export cannot be downloaded or deleted now.'],
      [fail(503, 'backend_unavailable'), 'The storage backend holding this export is unavailable. Try again later.'],
      [fail(500), 'The archive was not deleted.'],
    ] as const) {
      dialog.error.mockReset().mockReturnValue({})
      api.deleteRecordExport.mockResolvedValueOnce(r)
      const { wrapper } = await mountPage()
      await wrapper.get('[data-testid="delete-5"]').trigger('click')
      await dialog.error.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(wrapper.get('[data-testid="exports-action-error"]').text()).toContain(text)
      wrapper.unmount()
    }
  })

  describe('refresh', () => {
    beforeEach(() => {
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'setTimeout', 'clearTimeout', 'Date'] })
    })

    it('refreshes every 10 seconds while a row is unfinished and stops when all are done', async () => {
      api.listRecordExports
        .mockResolvedValueOnce(res(list([exp(2, { status: 'queued', ahead: 1 }), exp(1)])))
        .mockResolvedValueOnce(res(list([exp(2, { status: 'running', progress: 10 }), exp(1)])))
        .mockResolvedValue(res(list([exp(2), exp(1)])))
      const { wrapper } = await mountPage()
      expect(api.listRecordExports).toHaveBeenCalledTimes(1)

      await vi.advanceTimersByTimeAsync(9_000)
      expect(api.listRecordExports).toHaveBeenCalledTimes(1)
      await vi.advanceTimersByTimeAsync(1_000)
      await flushPromises()
      expect(api.listRecordExports).toHaveBeenCalledTimes(2)
      expect(wrapper.get('[data-testid="status-2"]').text()).toContain('10 written')

      await vi.advanceTimersByTimeAsync(10_000)
      await flushPromises()
      expect(api.listRecordExports).toHaveBeenCalledTimes(3)
      expect(wrapper.get('[data-testid="status-2"]').text()).toContain('Ready to download')

      await vi.advanceTimersByTimeAsync(60_000)
      await flushPromises()
      expect(api.listRecordExports).toHaveBeenCalledTimes(3)
    })

    it('does not refresh when nothing is unfinished', async () => {
      await mountPage()
      await vi.advanceTimersByTimeAsync(60_000)
      expect(api.listRecordExports).toHaveBeenCalledTimes(1)
    })

    it('does not refresh while the page is hidden and catches up when it shows again', async () => {
      api.listRecordExports.mockResolvedValue(res(list([exp(1, { status: 'queued', ahead: 0 })])))
      await mountPage()
      visibility = 'hidden'
      document.dispatchEvent(new Event('visibilitychange'))
      await vi.advanceTimersByTimeAsync(60_000)
      expect(api.listRecordExports).toHaveBeenCalledTimes(1)

      visibility = 'visible'
      document.dispatchEvent(new Event('visibilitychange'))
      await flushPromises()
      expect(api.listRecordExports).toHaveBeenCalledTimes(2)
      await vi.advanceTimersByTimeAsync(10_000)
      await flushPromises()
      expect(api.listRecordExports).toHaveBeenCalledTimes(3)
    })

    it('stops after leaving the page', async () => {
      api.listRecordExports.mockResolvedValue(res(list([exp(1, { status: 'running', progress: 1 })])))
      const { wrapper } = await mountPage()
      wrapper.unmount()
      await vi.advanceTimersByTimeAsync(60_000)
      document.dispatchEvent(new Event('visibilitychange'))
      await flushPromises()
      expect(api.listRecordExports).toHaveBeenCalledTimes(1)
    })
  })

  it('pages with ListPager, 20 per page', async () => {
    api.listRecordExports.mockResolvedValue(res(list(Array.from({ length: 20 }, (_, i) => exp(60 - i)), { total: 45 })))
    const { wrapper } = await mountPage()
    expect(wrapper.text()).toContain('45')
    const next = wrapper.findAll('button').find((b) => b.text() === '2')
    await next!.trigger('click')
    await flushPromises()
    expect(api.listRecordExports).toHaveBeenLastCalledWith({ path: { group_id: 12 }, query: { page: 2, limit: 20 } })
  })
})
