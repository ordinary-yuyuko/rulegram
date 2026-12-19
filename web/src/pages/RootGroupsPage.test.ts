import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { installObserver } from '../testing/observer'
import RootGroupsPage from './RootGroupsPage.vue'

const api = vi.hoisted(() => ({ listAllGroups: vi.fn(), getMe: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

function group(id: number, extra: Record<string, unknown> = {}) {
  return {
    id,
    chat_id: -1000000000000 - id,
    title: `Group ${id}`,
    type: 'supergroup',
    bot_status: 'present',
    serving: true,
    added_by: { telegram_id: 111, display_name: 'Alice' },
    joined_at: '2026-12-18T10:00:00Z',
    left_at: null,
    ...extra,
  }
}

function page(items: unknown[], next: string | null = null, status = 200) {
  return { data: { items, next_cursor: next }, response: new Response(null, { status }) }
}

function failed(status: number) {
  return { data: undefined, error: {}, response: new Response(null, { status }) }
}

async function mountPage() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/root/groups', component: RootGroupsPage },
      { path: '/groups/:groupId', component: { template: '<div />' } },
    ],
  })
  await router.push('/root/groups')
  await router.isReady()
  const wrapper = mount(RootGroupsPage, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return { wrapper, router }
}

enableAutoUnmount(afterEach)

describe('RootGroupsPage', () => {
  let observer: ReturnType<typeof installObserver>

  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    observer = installObserver()
    api.listAllGroups.mockReset().mockResolvedValue(page([group(2), group(1, { bot_status: 'left', serving: false, added_by: null })]))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('renders the list', async () => {
    const { wrapper } = await mountPage()
    const row = wrapper.get('[data-testid="group-2"]').text()
    expect(row).toContain('Group 2')
    expect(row).toContain('-1000000000002')
    expect(row).toContain('Bot in group')
    expect(row).toContain('Serving')
    expect(row).toContain('Alice')
    const left = wrapper.get('[data-testid="group-1"]').text()
    expect(left).toContain('Bot not in group')
    expect(left).toContain('Not serving')
    expect(left).toContain('Unknown')
  })

  it('links each row to its group home', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="open-2"]').attributes('href')).toBe('/groups/2')
  })

  it('reloads from the first page when a filter changes', async () => {
    const { wrapper } = await mountPage()
    api.listAllGroups.mockResolvedValue(page([group(1, { bot_status: 'left', serving: false })]))
    await wrapper.get('[data-testid="bot-left"]').trigger('click')
    await flushPromises()
    expect(api.listAllGroups).toHaveBeenLastCalledWith({ query: { cursor: undefined, q: undefined, bot_status: 'left', serving: undefined } })
    expect(wrapper.find('[data-testid="group-2"]').exists()).toBe(false)
    await wrapper.get('[data-testid="serving-false"]').trigger('click')
    await flushPromises()
    expect(api.listAllGroups).toHaveBeenLastCalledWith({ query: { cursor: undefined, q: undefined, bot_status: 'left', serving: 'false' } })
  })

  it('searches on Enter', async () => {
    const { wrapper } = await mountPage()
    api.listAllGroups.mockResolvedValue(page([]))
    const input = wrapper.get('[data-testid="search"]')
    await input.setValue(' -1000000000002 ')
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(api.listAllGroups).toHaveBeenLastCalledWith({ query: { cursor: undefined, q: '-1000000000002', bot_status: undefined, serving: undefined } })
    expect(wrapper.get('[data-testid="empty"]').text()).toBe('No matching groups')
  })

  it('loads the next page when scrolled to the bottom', async () => {
    api.listAllGroups.mockReset()
    api.listAllGroups.mockResolvedValueOnce(page([group(3)], 'c1')).mockResolvedValueOnce(page([group(2)]))
    const { wrapper } = await mountPage()
    observer.intersect(true)
    await flushPromises()
    expect(api.listAllGroups).toHaveBeenLastCalledWith({ query: { cursor: 'c1', q: undefined, bot_status: undefined, serving: undefined } })
    expect(wrapper.find('[data-testid="group-2"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="more"]').text()).toContain('All loaded')
  })

  it('shows not found on 404', async () => {
    api.listAllGroups.mockResolvedValue(failed(404))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="not-found"]').text()).toContain('Not found')
    expect(wrapper.find('table').exists()).toBe(false)
  })

  it('shows an error with retry for other failures', async () => {
    api.listAllGroups.mockResolvedValueOnce(failed(500))
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="load-error"]').exists()).toBe(true)
    await wrapper.get('[data-testid="load-error"] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="group-2"]').exists()).toBe(true)
  })
})
