import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { groupKey } from '../composables/useGroup'
import type { ExecutionRecordItem, GroupBody } from '../api/gen/types.gen'
import GroupRecordsPage from './GroupRecordsPage.vue'

const api = vi.hoisted(() => ({ listExecutionRecords: vi.fn(), listBlueprints: vi.fn(), getGroupRetention: vi.fn(), deleteExecutionRecords: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

const dialog = vi.hoisted(() => ({ error: vi.fn() }))
const toast = vi.hoisted(() => ({ success: vi.fn(), info: vi.fn(), error: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({ ...(await orig<typeof import('naive-ui')>()), useDialog: () => dialog, useMessage: () => toast }))

function group(actions: string[], available = false): GroupBody {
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
    allowed_actions: ['group.view', 'group.records.view', ...actions],
    admins: [],
    settings: { delete_service_messages: [], mute_channel_as_ban: false },
    record_exports: { available, delegation: false },
    not_serving_reason: null,
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
  }
}

function item(id: number, over: Partial<ExecutionRecordItem> = {}): ExecutionRecordItem {
  return {
    id,
    bot: { id: 1000000001, username: 'madoumaki_bot', is_instance: true },
    created_at: '2026-12-19T10:00:00Z',
    blueprint_id: 5,
    blueprint_name: 'ad-check',
    version: 3,
    event: 'message',
    trigger: 'auto',
    edited: false,
    labels: ['疑似广告'],
    summary: {
      excerpt: '看看 这个',
      subject: { name: 'Alice', username: 'alice' },
      answers: [{ node: '金钱', question: 'money', answer: 'yes', probability: 0.93 }],
      link: 'https://t.me/c/1234567890/42',
    },
    ...over,
  }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function page(items: ExecutionRecordItem[], total = items.length) {
  return res({ items, total })
}

function retention(records: number | null, days: number | null) {
  const pair = { records, days }
  return res({ effective: pair, cap: pair, cap_custom: false, own: { records: null, days: null }, capped: { records: false, days: false } })
}

function many(from: number, n: number) {
  return Array.from({ length: n }, (_, i) => item(from - i))
}

const DialogStub = defineComponent({
  name: 'RecordExportDialog',
  props: { show: Boolean, groupId: Number, filters: Object, blueprints: Array },
  // eslint-disable-next-line vue/no-unused-emit-declarations -- the stub mirrors the real dialog's emits so listeners do not fall through as attrs
  emits: ['update:show', 'submitted'],
  setup(props) {
    return () => (props.show ? h('div', { 'data-testid': 'export-dialog-stub' }) : null)
  },
})

async function mountPage(actions: string[] = [], path = '/groups/12/records', available = false) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups/:groupId', component: { render: () => h('div', 'home') } },
      { path: '/groups/:groupId/records', component: GroupRecordsPage },
      { path: '/groups/:groupId/records/:recordId', component: { render: () => h('div', 'detail') } },
      { path: '/groups/:groupId/record-exports', name: 'groupRecordExports', component: { render: () => h('div', 'exports') } },
    ],
  })
  await router.push(path)
  const wrapper = mount(GroupRecordsPage, {
    global: {
      plugins: [i18n, router],
      provide: { [groupKey as symbol]: { group: ref(group(actions, available)), setGroup: vi.fn(), reload: vi.fn() } },
      stubs: { RecordExportDialog: DialogStub },
    },
  })
  await flushPromises()
  return { wrapper, router }
}

async function addLabel(wrapper: ReturnType<typeof mount>, text: string) {
  await wrapper.get('[data-testid="filter-label-add"]').trigger('click')
  await flushPromises()
  const input = wrapper.get('[data-testid="filter-label-input"]')
  await input.setValue(text)
  await input.trigger('keydown', { key: 'Enter' })
  await flushPromises()
}

function content(opts: { content: unknown }) {
  const c = opts.content
  if (typeof c === 'string') return c
  return mount({ render: c as () => unknown }, { global: { plugins: [i18n] } }).text()
}

function deleted(n: number, remaining = 0) {
  return res({ deleted: n, remaining })
}

function deferred<T>() {
  let resolve!: (v: T) => void
  const promise = new Promise<T>((r) => (resolve = r))
  return { promise, resolve }
}

const DELETE = 'group.records.delete'
const EXPORT = 'group.records.export'
const EXPORTED = 'Packages already exported still contain these execution records until they expire.'

function lastQuery() {
  return api.listExecutionRecords.mock.calls.at(-1)![0].query
}

enableAutoUnmount(afterEach)

describe('GroupRecordsPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    api.listExecutionRecords.mockReset()
    api.listBlueprints.mockReset()
    api.getGroupRetention.mockReset()
    api.deleteExecutionRecords.mockReset()
    api.getGroupRetention.mockResolvedValue(retention(10000, 90))
    for (const fn of [dialog.error, toast.success, toast.info, toast.error]) fn.mockReset()
    dialog.error.mockReturnValue({})
    api.listExecutionRecords.mockResolvedValue(page([item(1002), item(1001, { event: 'member_join', labels: null, edited: true, summary: { excerpt: 'Bob', subject: { name: 'Bob', username: null }, answers: null, link: null } })]))
    api.listBlueprints.mockResolvedValue(
      res({ folders: [{ id: 7, name: '默认', enabled: true, is_default: true, blueprints: [{ id: 5, name: 'ad-check' }, { id: 9, name: 'welcome' }] }] }),
    )
  })

  it('lists records newest first with their summary', async () => {
    const { wrapper } = await mountPage()
    expect(api.listExecutionRecords).toHaveBeenCalledWith({ path: { group_id: 12 }, query: { page: 1, limit: 50 } })
    const rows = wrapper.findAll('[data-testid^="record-"]').map((r) => r.attributes('data-testid'))
    expect(rows).toEqual(['record-1002', 'record-1001'])

    const headers = wrapper.findAll('thead th').map((th) => th.text())
    expect(headers).toEqual(['Time', 'Blueprint', 'Run by bot', 'Sender', 'Message', 'Label'])

    const first = wrapper.get('[data-testid="record-1002"]')
    const cells = first.findAll('td')
    expect(cells).toHaveLength(6)
    expect(cells[0].text()).toContain('Message')
    expect(cells[0].text()).not.toContain('ad-check')
    expect(cells[1].attributes('data-testid')).toBe('blueprint-1002')
    expect(cells[1].text()).toContain('ad-check')
    expect(cells[1].text()).toContain('v3')
    expect(cells[2].find('[data-testid="bot-1002-instance"]').text()).toBe('Instance bot')
    expect(cells[3].attributes('data-testid')).toBe('subject-1002')
    expect(cells[4].find('[data-testid="excerpt-1002"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="excerpt-1002"]').text()).toBe('看看 这个')
    expect(wrapper.get('[data-testid="subject-1002"]').text()).toContain('Alice')
    expect(wrapper.get('[data-testid="subject-1002"]').text()).toContain('@alice')
    expect(wrapper.findAll('[data-testid^="label-1002-"]').map((l) => l.text())).toEqual(['疑似广告'])
    expect(wrapper.get('[data-testid="labels-1001"]').text()).toBe('None')
    expect(first.text()).not.toContain('93%')
    expect(wrapper.get('[data-testid="open-1002"]').attributes('href')).toBe('/groups/12/records/1002')

    const second = wrapper.get('[data-testid="record-1001"]')
    expect(second.text()).toContain('Member join')
    expect(second.text()).toContain('edited')
    expect(second.text()).toContain('None')
  })

  it('names the user bot that ran a record and its registrant, or its bot ID once deleted', async () => {
    api.listExecutionRecords.mockResolvedValue(
      page([
        item(1002, { bot: { id: 7001, username: 'alice_guard_bot', is_instance: false, owner: { telegram_id: 111, display_name: 'Alice' } } }),
        item(1001, { bot: { id: 7002, username: null, is_instance: false, owner: { telegram_id: 222, display_name: 'Bob' } } }),
      ]),
    )
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="bot-1002-name"]').text()).toBe('@alice_guard_bot')
    expect(wrapper.get('[data-testid="bot-1002-owner"]').text()).toBe('Registered by Alice')
    expect(wrapper.find('[data-testid="bot-1002-instance"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="bot-1001-name"]').text()).toBe('Bot ID 7002')
    expect(wrapper.get('[data-testid="bot-1001-owner"]').text()).toBe('Registered by Bob')
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(wrapper.get('[data-testid="bot-1002-owner"]').text()).toBe('登记人 Alice')
  })

  it('opens a record by clicking anywhere on its row, but not on its checkbox', async () => {
    const { wrapper, router } = await mountPage([DELETE])
    await wrapper.get('[data-testid="select-1002"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/groups/12/records')

    await wrapper.get('[data-testid="excerpt-1002"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/groups/12/records/1002')
  })

  it('tags a failed record and names the failing node and reason on hover', async () => {
    api.listExecutionRecords.mockResolvedValue(
      page([
        item(1002, { summary: { ...item(1002).summary, failed: { node: '金钱', category: 'upstream', reason: 'invalid_key' } } }),
        item(1001, { summary: { ...item(1001).summary, failed: null } as unknown as ExecutionRecordItem['summary'] }),
        item(1000),
      ]),
    )
    const { wrapper } = await mountPage()
    const tag = wrapper.get('[data-testid="failed-1002"]')
    expect(tag.text()).toBe('Failed')
    expect(tag.attributes('title')).toContain('金钱')
    expect(tag.attributes('title')).toContain(i18n.global.t('failure.reason.invalid_key'))
    expect(wrapper.find('[data-testid="failed-1001"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="failed-1000"]').exists()).toBe(false)
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(wrapper.get('[data-testid="failed-1002"]').text()).toBe('失败')
  })

  it('shows the total and turns to another page of 50, scrolling back to the top of the list', async () => {
    api.listExecutionRecords.mockResolvedValue(page(many(2000, 50), 120))
    const { wrapper, router } = await mountPage()
    expect(wrapper.get('[data-testid="pager-total"]').text()).toBe('120 in total')
    expect(wrapper.findAll('[data-testid^="pager-page-"]').map((b) => b.text())).toEqual(['1', '2', '3'])
    expect(wrapper.get('[data-testid="pager-page-1"]').attributes('aria-current')).toBe('page')
    expect(wrapper.get('[data-testid="pager-prev"]').attributes('disabled')).toBeDefined()

    const scroll = vi.fn()
    ;(wrapper.get('section.rg-panel').element as HTMLElement).scrollIntoView = scroll
    api.listExecutionRecords.mockResolvedValue(page(many(1950, 50), 120))
    await wrapper.get('[data-testid="pager-next"]').trigger('click')
    await flushPromises()
    expect(lastQuery()).toEqual({ page: 2, limit: 50 })
    expect(router.currentRoute.value.query).toEqual({ page: '2' })
    expect(wrapper.get('[data-testid="pager-page-2"]').attributes('aria-current')).toBe('page')
    expect(wrapper.find('[data-testid="record-1950"]').exists()).toBe(true)
    expect(scroll).toHaveBeenCalled()
    expect(wrapper.get('[data-testid="open-1950"]').attributes('href')).toBe('/groups/12/records/1950?page=2')
  })

  it('hides the page buttons when everything fits on one page but still shows the total', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="pager-total"]').text()).toBe('2 in total')
    expect(wrapper.find('[data-testid="pager-next"]').exists()).toBe(false)
  })

  it('goes back to the first page when a filter changes', async () => {
    api.listExecutionRecords.mockResolvedValue(page(many(2000, 50), 120))
    const { wrapper, router } = await mountPage([], '/groups/12/records?page=3')
    expect(lastQuery()).toEqual({ page: 3, limit: 50 })
    await wrapper.get('[data-testid="filter-event-message"]').trigger('click')
    await flushPromises()
    expect(lastQuery()).toEqual({ page: 1, limit: 50, event: 'message' })
    expect(router.currentRoute.value.query).toEqual({ event: 'message' })
    expect(api.listExecutionRecords).toHaveBeenCalledTimes(2)
  })

  it('refreshes the same page with the same filters', async () => {
    api.listExecutionRecords.mockResolvedValue(page(many(1950, 50), 120))
    const { wrapper } = await mountPage([], '/groups/12/records?page=2&label=spam')
    const calls = api.listExecutionRecords.mock.calls.length
    api.listExecutionRecords.mockResolvedValue(page([item(1999)], 121))
    await wrapper.get('[data-testid="records-refresh"]').trigger('click')
    await flushPromises()
    expect(api.listExecutionRecords).toHaveBeenCalledTimes(calls + 1)
    expect(lastQuery()).toEqual({ page: 2, limit: 50, label: ['spam'] })
    expect(wrapper.get('[data-testid="pager-total"]').text()).toBe('121 in total')
    expect(wrapper.findAll('[data-testid^="record-"]').map((r) => r.attributes('data-testid'))).toEqual(['record-1999'])
  })

  it('jumps to the last page when the current one no longer exists', async () => {
    api.listExecutionRecords.mockResolvedValueOnce(page([], 60)).mockResolvedValue(page(many(1010, 10), 60))
    const { wrapper, router } = await mountPage([], '/groups/12/records?page=4')
    await flushPromises()
    expect(api.listExecutionRecords.mock.calls.map((c) => c[0].query.page)).toEqual([4, 2])
    expect(router.currentRoute.value.query).toEqual({ page: '2' })
    expect(wrapper.findAll('[data-testid^="record-"]')).toHaveLength(10)
    expect(wrapper.find('[data-testid="records-empty"]').exists()).toBe(false)
  })

  it('filters by blueprint, event, label and time and keeps the filters in the address', async () => {
    const { wrapper, router } = await mountPage(['group.blueprints.view'])
    const options = wrapper.findAll('[data-testid="filter-blueprint"] option').map((o) => o.text())
    expect(options).toEqual(['All blueprints', 'ad-check', 'welcome'])

    await wrapper.get('[data-testid="filter-blueprint"]').setValue('9')
    await flushPromises()
    expect(lastQuery()).toMatchObject({ blueprint_id: 9 })

    await wrapper.get('[data-testid="filter-event-member_join"]').trigger('click')
    await flushPromises()
    expect(lastQuery()).toMatchObject({ blueprint_id: 9, event: 'member_join' })

    await addLabel(wrapper, ' 疑似广告 ')
    expect(lastQuery()).toMatchObject({ label: ['疑似广告'] })
    await addLabel(wrapper, 'spam')
    expect(lastQuery()).toMatchObject({ label: ['疑似广告', 'spam'] })

    await wrapper.get('[data-testid="filter-since"]').setValue('2026-12-19T08:00')
    await flushPromises()
    expect(lastQuery().since).toBe(new Date('2026-12-19T08:00').toISOString())
    expect(router.currentRoute.value.query).toEqual({ blueprint: '9', event: 'member_join', label: ['疑似广告', 'spam'], since: '2026-12-19T08:00' })
    expect(router.currentRoute.value.fullPath).toContain('label=%E7%96%91%E4%BC%BC%E5%B9%BF%E5%91%8A&label=spam')
    expect(wrapper.get('[data-testid="open-1002"]').attributes('href')).toContain('/groups/12/records/1002?')

    api.listExecutionRecords.mockResolvedValue(page([]))
    await wrapper.get('[data-testid="filter-until"]').setValue('2026-12-19T09:00')
    await flushPromises()
    expect(wrapper.get('[data-testid="records-empty"]').text()).toContain('No execution records match')

    await wrapper.get('[data-testid="clear-filters"]').trigger('click')
    await flushPromises()
    expect(lastQuery()).toEqual({ page: 1, limit: 50 })
    expect(router.currentRoute.value.query).toEqual({})
  })

  it('follows the address when it changes on the same page', async () => {
    const { wrapper, router } = await mountPage([], '/groups/12/records?event=message')
    await router.push('/groups/12/records?event=member_join&page=2')
    await flushPromises()
    expect(lastQuery()).toEqual({ page: 2, limit: 50, event: 'member_join' })
    expect(wrapper.get('[data-testid="filter-event-member_join"]').attributes('aria-pressed')).toBe('true')
  })

  it('drops the old rows when the new filters fail to load', async () => {
    const { wrapper } = await mountPage()
    api.listExecutionRecords.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 500 }) })
    await wrapper.get('[data-testid="filter-event-member_join"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="record-1002"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="records-load-error"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="records-empty"]').exists()).toBe(false)
  })

  it('marks a from time later than the to time and does not ask for it', async () => {
    const { wrapper } = await mountPage()
    const calls = api.listExecutionRecords.mock.calls.length
    await wrapper.get('[data-testid="filter-since"]').setValue('2026-12-19T10:00')
    await wrapper.get('[data-testid="filter-until"]').setValue('2026-12-19T09:00')
    await flushPromises()
    expect(api.listExecutionRecords).toHaveBeenCalledTimes(calls + 1)
    expect(wrapper.get('[data-testid="filter-until"]').attributes('aria-invalid')).toBe('true')
    expect(wrapper.get('[data-testid="filter-range-error"]').text()).toBe(i18n.global.t('records.badRange'))
  })

  it('carries the filters to the export list', async () => {
    const { wrapper } = await mountPage([EXPORT], '/groups/12/records?event=message', true)
    expect(wrapper.get('[data-testid="records-export-list"]').attributes('href')).toBe('/groups/12/record-exports?event=message')
  })

  it('opens the export dialog with the filters a failed export asked to resubmit', async () => {
    const { wrapper, router } = await mountPage([EXPORT], '/groups/12/records?event=message&export=1', true)
    expect(wrapper.getComponent(DialogStub).props('show')).toBe(true)
    expect(wrapper.getComponent(DialogStub).props('filters')).toMatchObject({ event: 'message' })
    expect(router.currentRoute.value.query).toEqual({ event: 'message' })
  })

  it('does not apply the filters while the label draft is not valid', async () => {
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="filter-label-add"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="filter-label-input"]').setValue('x'.repeat(40))
    await flushPromises()
    expect(wrapper.find('[data-testid="filter-label-problem"]').exists()).toBe(true)
    const calls = api.listExecutionRecords.mock.calls.length
    await wrapper.get('[data-testid="filter-event-member_join"]').trigger('click')
    await wrapper.get('[data-testid="records-refresh"]').trigger('click')
    await flushPromises()
    expect(api.listExecutionRecords).toHaveBeenCalledTimes(calls)
  })

  it('reads the filters from the address', async () => {
    const { wrapper } = await mountPage([], '/groups/12/records?event=message&label=spam&label=ad&label=spam&blueprint=x')
    expect(lastQuery()).toEqual({ page: 1, limit: 50, event: 'message', label: ['spam', 'ad'] })
    expect(wrapper.findAll('[data-testid^="filter-label-tag-"]').map((t) => t.text())).toEqual(['spam', 'ad'])
  })

  it('removes a label from the filter and the address', async () => {
    const { wrapper, router } = await mountPage([], '/groups/12/records?label=spam&label=ad')
    await wrapper.get('[data-testid="filter-label-remove-0"]').trigger('click')
    await flushPromises()
    expect(lastQuery()).toEqual({ page: 1, limit: 50, label: ['ad'] })
    expect(router.currentRoute.value.query).toEqual({ label: ['ad'] })
  })

  it('takes at most 10 labels in the filter and says it matches any of them', async () => {
    const ten = Array.from({ length: 12 }, (_, i) => `label=l${i}`).join('&')
    const { wrapper } = await mountPage([], `/groups/12/records?${ten}`)
    expect(lastQuery().label).toHaveLength(10)
    expect(wrapper.get('[data-testid="filter-label-add"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="filters"]').text()).toContain('Has any of them, up to 10')
  })

  it('shows every label of a record', async () => {
    api.listExecutionRecords.mockResolvedValue(page([item(1003, { labels: ['广告', 'Ab', 'ab'] })]))
    const { wrapper } = await mountPage()
    expect(wrapper.findAll('[data-testid^="label-1003-"]').map((l) => l.text())).toEqual(['广告', 'Ab', 'ab'])
  })

  it('does not offer the blueprint filter without group.blueprints.view', async () => {
    const { wrapper } = await mountPage()
    expect(api.listBlueprints).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="filter-blueprint"]').exists()).toBe(false)
  })

  it('explains an empty list', async () => {
    api.listExecutionRecords.mockResolvedValue(page([]))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="records-empty"]').text()).toContain('No execution records yet')
  })

  it('shows not found when the user cannot see the records', async () => {
    api.listExecutionRecords.mockResolvedValue({ data: undefined, error: { status: 404 }, response: new Response(null, { status: 404 }) })
    const { wrapper } = await mountPage()
    const state = wrapper.get('[data-testid="records-not-found"]')
    expect(state.text()).toContain(i18n.global.t('records.noAccessDesc'))
    expect(state.get('a').attributes('href')).toBe('/groups/12')
  })

  describe('retention', () => {
    it('says above the filters how many records and days are kept', async () => {
      const { wrapper } = await mountPage()
      expect(api.getGroupRetention).toHaveBeenCalledWith({ path: { group_id: 12 } })
      const line = wrapper.get('[data-testid="records-retention"]')
      expect(line.text()).toContain('10000 records')
      expect(line.text()).toContain('90 days')
      expect(line.element.compareDocumentPosition(wrapper.get('[data-testid="filters"]').element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    })

    it('says unlimited for an item without a limit', async () => {
      api.getGroupRetention.mockResolvedValue(retention(null, 90))
      i18n.global.locale.value = 'zh-CN'
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="records-retention"]').text()).toContain('最多留 90 天，条数不限')
    })

    it('says nothing is deleted automatically when both are unlimited', async () => {
      api.getGroupRetention.mockResolvedValue(retention(null, null))
      i18n.global.locale.value = 'zh-CN'
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="records-retention"]').text()).toContain('不自动删除')
    })

    it('leaves the line out when it does not load and still lists the records', async () => {
      api.getGroupRetention.mockResolvedValue({ data: undefined, error: { status: 500 }, response: new Response(null, { status: 500 }) })
      const { wrapper } = await mountPage()
      expect(wrapper.find('[data-testid="records-retention"]').exists()).toBe(false)
      expect(wrapper.findAll('[data-testid^="record-"]')).toHaveLength(2)
      expect(wrapper.find('[data-testid="records-load-error"]').exists()).toBe(false)
    })
  })

  describe('deleting', () => {
    it('offers no check boxes and no delete buttons without group.records.delete', async () => {
      const { wrapper } = await mountPage()
      expect(wrapper.find('[data-testid="select-all"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="select-1002"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="delete-selected"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="delete-filtered"]').exists()).toBe(false)
    })

    it('deletes the checked records after confirming how many, then reloads the list', async () => {
      api.deleteExecutionRecords.mockResolvedValue(deleted(2))
      const { wrapper } = await mountPage([DELETE])
      expect(wrapper.find('[data-testid="delete-selected"]').exists()).toBe(false)
      expect(wrapper.findAll('thead th')).toHaveLength(7)
      await wrapper.get('[data-testid="select-1002"]').setValue(true)
      await wrapper.get('[data-testid="select-1001"]').setValue(true)
      expect(wrapper.get('[data-testid="delete-selected"]').text()).toContain('(2)')
      expect((wrapper.get('[data-testid="select-all"]').element as HTMLInputElement).checked).toBe(true)

      await wrapper.get('[data-testid="delete-selected"]').trigger('click')
      expect(api.deleteExecutionRecords).not.toHaveBeenCalled()
      const opts = dialog.error.mock.calls[0][0]
      expect(content(opts)).toContain('2 execution records')
      const calls = api.listExecutionRecords.mock.calls.length
      opts.onPositiveClick()
      await flushPromises()
      expect(api.deleteExecutionRecords).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { ids: [1002, 1001] } })
      expect(api.listExecutionRecords).toHaveBeenCalledTimes(calls + 1)
      expect(lastQuery()).toEqual({ page: 1, limit: 50 })
      expect(toast.success).toHaveBeenCalledWith('2 execution records deleted')
      expect((wrapper.get('[data-testid="select-1002"]').element as HTMLInputElement).checked).toBe(false)
    })

    it('checks and unchecks the whole page from the header', async () => {
      const { wrapper } = await mountPage([DELETE])
      await wrapper.get('[data-testid="select-all"]').setValue(true)
      expect(wrapper.get('[data-testid="delete-selected"]').text()).toContain('(2)')
      await wrapper.get('[data-testid="select-1001"]').setValue(false)
      expect((wrapper.get('[data-testid="select-all"]').element as HTMLInputElement).indeterminate).toBe(true)
      expect(wrapper.get('[data-testid="delete-selected"]').text()).toContain('(1)')
      await wrapper.get('[data-testid="select-all"]').setValue(true)
      expect(wrapper.get('[data-testid="delete-selected"]').text()).toContain('(2)')
      await wrapper.get('[data-testid="select-all"]').setValue(false)
      expect(wrapper.find('[data-testid="delete-selected"]').exists()).toBe(false)
    })

    it('clears the checks on another page, another filter and a refresh', async () => {
      api.listExecutionRecords.mockResolvedValue(page(many(2000, 50), 120))
      const { wrapper } = await mountPage([DELETE])
      const check = async () => {
        await wrapper.get('[data-testid="select-2000"]').setValue(true)
        expect(wrapper.find('[data-testid="delete-selected"]').exists()).toBe(true)
      }
      const cleared = () => {
        expect(wrapper.find('[data-testid="delete-selected"]').exists()).toBe(false)
        expect((wrapper.get('[data-testid="select-2000"]').element as HTMLInputElement).checked).toBe(false)
      }
      await check()
      await wrapper.get('[data-testid="pager-next"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="pager-prev"]').trigger('click')
      await flushPromises()
      cleared()

      await check()
      await wrapper.get('[data-testid="filter-event-message"]').trigger('click')
      await flushPromises()
      cleared()

      await check()
      await wrapper.get('[data-testid="records-refresh"]').trigger('click')
      await flushPromises()
      cleared()
    })

    it('deletes everything the filters match in rounds up to the newest id it counted', async () => {
      const { wrapper } = await mountPage([DELETE], '/groups/12/records?event=message&label=spam')
      api.listExecutionRecords.mockResolvedValueOnce(page([item(1500)], 1200))
      api.deleteExecutionRecords.mockResolvedValueOnce(deleted(500, 700)).mockResolvedValueOnce(deleted(500, 200)).mockResolvedValueOnce(deleted(200, 0))
      await wrapper.get('[data-testid="delete-filtered"]').trigger('click')
      await flushPromises()
      expect(api.listExecutionRecords).toHaveBeenLastCalledWith({ path: { group_id: 12 }, query: { page: 1, limit: 1, event: 'message', label: ['spam'] } })
      const opts = dialog.error.mock.calls[0][0]
      expect(content(opts)).toContain('1200 execution records')
      expect(content(opts)).not.toContain('No filters')
      const tag = (name: string, value: string) => i18n.global.t('records.filterTag', { name: i18n.global.t(name), value })
      expect(content(opts)).toContain(tag('records.filterEvent', i18n.global.t('blueprintTerms.event.message')))
      expect(content(opts)).toContain(tag('records.filterLabel', 'spam'))
      expect(api.deleteExecutionRecords).not.toHaveBeenCalled()

      const calls = api.listExecutionRecords.mock.calls.length
      opts.onPositiveClick()
      await flushPromises()
      expect(api.deleteExecutionRecords).toHaveBeenCalledTimes(3)
      for (const [arg] of api.deleteExecutionRecords.mock.calls) {
        expect(arg).toEqual({ path: { group_id: 12 }, body: { filter: { event: 'message', labels: ['spam'] }, max_id: 1500 } })
      }
      expect(api.listExecutionRecords).toHaveBeenCalledTimes(calls + 1)
      expect(lastQuery()).toEqual({ page: 1, limit: 50, event: 'message', label: ['spam'] })
      expect(toast.success).toHaveBeenCalledWith('1200 execution records deleted')
      expect(wrapper.find('[data-testid="delete-progress"]').exists()).toBe(false)
    })

    it('says so when no filters are set', async () => {
      const { wrapper } = await mountPage([DELETE])
      expect(wrapper.get('[data-testid="delete-filtered"]').text()).toBe(i18n.global.t('records.deleteAll'))
      api.listExecutionRecords.mockResolvedValueOnce(page([item(1500)], 1500))
      await wrapper.get('[data-testid="delete-filtered"]').trigger('click')
      await flushPromises()
      expect(content(dialog.error.mock.calls[0][0])).toContain('No filters are set; all 1500 execution records of this group will be deleted')
    })

    it('does not ask when nothing matches, and reports a failed count', async () => {
      const { wrapper } = await mountPage([DELETE], '/groups/12/records?event=join_request')
      api.listExecutionRecords.mockResolvedValueOnce(page([], 0))
      await wrapper.get('[data-testid="delete-filtered"]').trigger('click')
      await flushPromises()
      expect(dialog.error).not.toHaveBeenCalled()
      expect(toast.info).toHaveBeenCalledWith('No execution records to delete')

      api.listExecutionRecords.mockResolvedValueOnce({ data: undefined, error: { status: 500 }, response: new Response(null, { status: 500 }) })
      await wrapper.get('[data-testid="delete-filtered"]').trigger('click')
      await flushPromises()
      expect(dialog.error).not.toHaveBeenCalled()
      expect(wrapper.find('[data-testid="delete-error"]').exists()).toBe(true)
    })

    it('stops sending rounds when stopped and says how many were deleted', async () => {
      const { wrapper } = await mountPage([DELETE])
      api.listExecutionRecords.mockResolvedValueOnce(page([item(1500)], 1500))
      const second = deferred<ReturnType<typeof deleted>>()
      api.deleteExecutionRecords.mockResolvedValueOnce(deleted(500, 1000)).mockReturnValueOnce(second.promise).mockResolvedValue(deleted(500, 0))
      await wrapper.get('[data-testid="delete-filtered"]').trigger('click')
      await flushPromises()
      dialog.error.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(wrapper.get('[data-testid="delete-progress"]').text()).toContain('500 / 1500')
      await wrapper.get('[data-testid="delete-stop"]').trigger('click')
      second.resolve(deleted(500, 500))
      await flushPromises()
      expect(api.deleteExecutionRecords).toHaveBeenCalledTimes(2)
      expect(wrapper.find('[data-testid="delete-progress"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="delete-result"]').text()).toContain('1000')
      expect(lastQuery()).toEqual({ page: 1, limit: 50 })
    })

    it('stops on a failed round and says how many were deleted before it', async () => {
      const { wrapper } = await mountPage([DELETE])
      api.listExecutionRecords.mockResolvedValueOnce(page([item(1500)], 1500))
      api.deleteExecutionRecords.mockResolvedValueOnce(deleted(300, 1200)).mockResolvedValueOnce({ data: undefined, error: { status: 500 }, response: new Response(null, { status: 500 }) })
      await wrapper.get('[data-testid="delete-filtered"]').trigger('click')
      await flushPromises()
      dialog.error.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(api.deleteExecutionRecords).toHaveBeenCalledTimes(2)
      const result = wrapper.get('[data-testid="delete-result"]')
      expect(result.classes()).toContain('tone-red')
      expect(result.text()).toContain('300')
    })

    it('sends no more rounds after leaving the page', async () => {
      const { wrapper } = await mountPage([DELETE])
      api.listExecutionRecords.mockResolvedValueOnce(page([item(1500)], 1500))
      const first = deferred<ReturnType<typeof deleted>>()
      api.deleteExecutionRecords.mockReturnValueOnce(first.promise).mockResolvedValue(deleted(500, 0))
      await wrapper.get('[data-testid="delete-filtered"]').trigger('click')
      await flushPromises()
      dialog.error.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      wrapper.unmount()
      first.resolve(deleted(500, 1000))
      await flushPromises()
      expect(api.deleteExecutionRecords).toHaveBeenCalledTimes(1)
    })
  })

  describe('export', () => {
    it('shows neither button without group.records.export or when exports are not available', async () => {
      for (const [actions, available] of [
        [[], true],
        [[EXPORT], false],
        [[], false],
      ] as [string[], boolean][]) {
        const { wrapper } = await mountPage(actions, '/groups/12/records', available)
        expect(wrapper.find('[data-testid="records-export"]').exists()).toBe(false)
        expect(wrapper.find('[data-testid="records-export-list"]').exists()).toBe(false)
        expect(wrapper.findComponent(DialogStub).exists()).toBe(false)
        wrapper.unmount()
      }
    })

    it('shows both buttons with the permission when exports are available, the list one linking to the export list', async () => {
      const { wrapper } = await mountPage([EXPORT], '/groups/12/records', true)
      expect(wrapper.get('[data-testid="records-export"]').text()).toContain('Export')
      const link = wrapper.get('[data-testid="records-export-list"]')
      expect(link.text()).toContain('Export list')
      expect(link.attributes('href')).toBe('/groups/12/record-exports')
    })

    it('opens the dialog with the current filters and the loaded blueprints', async () => {
      const { wrapper } = await mountPage([EXPORT, 'group.blueprints.view'], '/groups/12/records?blueprint=5&event=message&label=spam&since=2026-12-01T00:00', true)
      const stub = wrapper.getComponent(DialogStub)
      expect(stub.props('show')).toBe(false)
      await wrapper.get('[data-testid="records-export"]').trigger('click')
      expect(stub.props('show')).toBe(true)
      expect(stub.props('groupId')).toBe(12)
      expect(stub.props('filters')).toEqual({ blueprint: '5', event: 'message', labels: ['spam'], since: '2026-12-01T00:00', until: '' })
      expect(stub.props('blueprints')).toEqual([
        { id: 5, name: 'ad-check' },
        { id: 9, name: 'welcome' },
      ])
    })

    it('goes to the export list after submitting without a toast of its own', async () => {
      const { wrapper, router } = await mountPage([EXPORT], '/groups/12/records', true)
      await wrapper.get('[data-testid="records-export"]').trigger('click')
      const stub = wrapper.getComponent(DialogStub)
      stub.vm.$emit('update:show', false)
      stub.vm.$emit('submitted', { id: 31 })
      await flushPromises()
      expect(router.currentRoute.value.path).toBe('/groups/12/record-exports')
      expect(toast.success).not.toHaveBeenCalled()
    })

    it('adds the exported sentence to both delete confirmations only when exports are available', async () => {
      for (const available of [true, false]) {
        dialog.error.mockReset().mockReturnValue({})
        const { wrapper } = await mountPage([DELETE], '/groups/12/records', available)
        await wrapper.get('[data-testid="select-1002"]').setValue(true)
        await wrapper.get('[data-testid="delete-selected"]').trigger('click')
        api.listExecutionRecords.mockResolvedValueOnce(page([item(1500)], 1500))
        await wrapper.get('[data-testid="delete-filtered"]').trigger('click')
        await flushPromises()
        expect(dialog.error).toHaveBeenCalledTimes(2)
        for (const [opts] of dialog.error.mock.calls) {
          if (available) expect(content(opts)).toContain(EXPORTED)
          else expect(content(opts)).not.toContain(EXPORTED)
        }
        wrapper.unmount()
      }
    })
  })
})
