import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { h, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { groupKey } from '../composables/useGroup'
import type { ExecutionRecordItem, GroupBody } from '../api/gen/types.gen'
import GroupRecordsPage from './GroupRecordsPage.vue'

const api = vi.hoisted(() => ({ listExecutionRecords: vi.fn(), listBlueprints: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

function group(actions: string[]): GroupBody {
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
  }
}

function item(id: number, over: Partial<ExecutionRecordItem> = {}): ExecutionRecordItem {
  return {
    id,
    created_at: '2026-12-19T10:00:00Z',
    blueprint_id: 5,
    blueprint_name: 'ad-check',
    version: 3,
    event: 'message',
    trigger: 'auto',
    edited: false,
    label: '疑似广告',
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

function page(items: ExecutionRecordItem[], next: string | null = null) {
  return res({ items, next_cursor: next })
}

async function mountPage(actions: string[] = [], path = '/groups/12/records') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups/:groupId/records', component: GroupRecordsPage },
      { path: '/groups/:groupId/records/:recordId', component: { render: () => h('div', 'detail') } },
    ],
  })
  await router.push(path)
  const wrapper = mount(GroupRecordsPage, {
    global: {
      plugins: [i18n, router],
      provide: { [groupKey as symbol]: { group: ref(group(actions)), setGroup: vi.fn(), reload: vi.fn() } },
    },
  })
  await flushPromises()
  return { wrapper, router }
}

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
    api.listExecutionRecords.mockResolvedValue(page([item(1002), item(1001, { event: 'member_join', label: null, edited: true, summary: { excerpt: 'Bob', subject: { name: 'Bob', username: null }, answers: null, link: null } })]))
    api.listBlueprints.mockResolvedValue(
      res({ folders: [{ id: 7, name: '默认', enabled: true, is_default: true, blueprints: [{ id: 5, name: 'ad-check' }, { id: 9, name: 'welcome' }] }] }),
    )
  })

  it('lists records newest first with their summary', async () => {
    const { wrapper } = await mountPage()
    expect(api.listExecutionRecords).toHaveBeenCalledWith({ path: { group_id: 12 }, query: { cursor: undefined } })
    const rows = wrapper.findAll('[data-testid^="record-"]').map((r) => r.attributes('data-testid'))
    expect(rows).toEqual(['record-1002', 'record-1001'])

    const headers = wrapper.findAll('thead th').map((th) => th.text())
    expect(headers).toEqual(['Time', 'Blueprint', 'Sender', 'Message', 'Label', 'Actions'])

    const first = wrapper.get('[data-testid="record-1002"]')
    const cells = first.findAll('td')
    expect(cells).toHaveLength(6)
    expect(cells[0].text()).toContain('Message')
    expect(cells[0].text()).not.toContain('ad-check')
    expect(cells[1].attributes('data-testid')).toBe('blueprint-1002')
    expect(cells[1].text()).toContain('ad-check')
    expect(cells[1].text()).toContain('v3')
    expect(cells[2].attributes('data-testid')).toBe('subject-1002')
    expect(cells[3].find('[data-testid="excerpt-1002"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="excerpt-1002"]').text()).toBe('看看 这个')
    expect(wrapper.get('[data-testid="subject-1002"]').text()).toContain('Alice')
    expect(wrapper.get('[data-testid="subject-1002"]').text()).toContain('@alice')
    expect(wrapper.get('[data-testid="label-1002"]').text()).toBe('疑似广告')
    expect(first.text()).not.toContain('93%')
    expect(wrapper.get('[data-testid="open-1002"]').attributes('href')).toBe('/groups/12/records/1002')

    const second = wrapper.get('[data-testid="record-1001"]')
    expect(second.text()).toContain('Member join')
    expect(second.text()).toContain('edited')
    expect(second.text()).toContain('None')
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

  it('pages with the cursor', async () => {
    api.listExecutionRecords.mockResolvedValueOnce(page([item(1002)], 'c1')).mockResolvedValueOnce(page([item(1001)]))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="load-more"]').trigger('click')
    await flushPromises()
    expect(lastQuery()).toEqual({ cursor: 'c1' })
    expect(wrapper.findAll('[data-testid^="record-"]')).toHaveLength(2)
    expect(wrapper.get('[data-testid="more"]').text()).toContain('2 loaded')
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

    await wrapper.get('[data-testid="filter-label"]').setValue(' 疑似广告 ')
    await wrapper.get('[data-testid="filters"]').trigger('submit')
    await flushPromises()
    expect(lastQuery()).toMatchObject({ label: '疑似广告' })

    await wrapper.get('[data-testid="filter-since"]').setValue('2026-12-19T08:00')
    await flushPromises()
    expect(lastQuery().since).toBe(new Date('2026-12-19T08:00').toISOString())
    expect(router.currentRoute.value.query).toEqual({ blueprint: '9', event: 'member_join', label: '疑似广告', since: '2026-12-19T08:00' })
    expect(wrapper.get('[data-testid="open-1002"]').attributes('href')).toContain('/groups/12/records/1002?')

    api.listExecutionRecords.mockResolvedValue(page([]))
    await wrapper.get('[data-testid="filter-until"]').setValue('2026-12-19T09:00')
    await flushPromises()
    expect(wrapper.get('[data-testid="records-empty"]').text()).toContain('No execution records match')

    await wrapper.get('[data-testid="clear-filters"]').trigger('click')
    await flushPromises()
    expect(lastQuery()).toEqual({ cursor: undefined })
    expect(router.currentRoute.value.query).toEqual({})
  })

  it('reads the filters from the address', async () => {
    await mountPage([], '/groups/12/records?event=message&label=spam&blueprint=x')
    expect(lastQuery()).toEqual({ cursor: undefined, event: 'message', label: 'spam' })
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
    expect(wrapper.find('[data-testid="records-not-found"]').exists()).toBe(true)
  })
})
