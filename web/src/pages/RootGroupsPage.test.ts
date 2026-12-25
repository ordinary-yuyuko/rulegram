import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { installObserver } from '../testing/observer'
import { dateTime } from '../format'
import RootGroupsPage from './RootGroupsPage.vue'

const api = vi.hoisted(() => ({ listAllGroups: vi.fn(), getMe: vi.fn(), setGroupLimits: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

const toast = vi.hoisted(() => ({ success: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({ ...(await orig<typeof import('naive-ui')>()), useMessage: () => toast }))

const ModalStub = defineComponent({
  props: { show: Boolean },
  setup(props, { slots }) {
    return () => (props.show ? h('div', { 'data-testid': 'modal' }, slots.default?.()) : null)
  },
})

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
    blueprints: { count: 4, limit: 10, custom: false },
    group_llm_upstreams: { count: 3, limit: 3, custom: true },
    grants_custom: false,
    kv: { used: 0, limit: 2000, busy_24h: 0, disabled: false },
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot' },
    instance_bot_granted: true,
    ...extra,
  }
}

function page(items: unknown[], next: string | null = null, status = 200) {
  return { data: { items, next_cursor: next }, response: new Response(null, { status }) }
}

function failed(status: number) {
  return { data: undefined, error: {}, response: new Response(null, { status }) }
}

async function mountPage({ realModal = false, path = '/root/groups' } = {}) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/root/groups', component: RootGroupsPage },
      { path: '/groups/:groupId', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  await router.isReady()
  const wrapper = mount(RootGroupsPage, {
    global: { plugins: [router, i18n], stubs: realModal ? { transition: false } : { NModal: ModalStub, Modal: ModalStub } },
    attachTo: realModal ? document.body : undefined,
  })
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

  it('shows the group KV store items used against the limit, unlimited, full and turned off', async () => {
    api.listAllGroups.mockResolvedValue(
      page([
        group(4, { kv: { used: 37, limit: 2000, busy_24h: 12, disabled: false } }),
        group(3, { kv: { used: 37, limit: -1, busy_24h: 0, disabled: false } }),
        group(2, { kv: { used: 2000, limit: 2000, busy_24h: 0, disabled: false } }),
        group(1, { kv: { used: 5, limit: 2000, busy_24h: 0, disabled: true } }),
      ]),
    )
    const { wrapper } = await mountPage()
    const heads = wrapper.findAll('thead th').map((th) => th.text())
    expect(heads).toContain('Group KV store used')
    expect(heads).toContain('Busy in 24 hours')
    expect(heads.indexOf('Group KV store used')).toBe(heads.indexOf('Limits') + 1)
    expect(heads.indexOf('Busy in 24 hours')).toBe(heads.indexOf('Limits') + 2)
    expect(wrapper.get('[data-testid="kv-used-4"]').text()).toBe('37 / 2000')
    expect(wrapper.get('[data-testid="kv-used-3"]').text()).toBe('37 / Unlimited')
    expect(wrapper.get('[data-testid="kv-used-2"] .usage-n').classes()).toContain('tone-warning')
    expect(wrapper.get('[data-testid="kv-used-4"] .usage-n').classes()).not.toContain('tone-warning')
    expect(wrapper.find('[data-testid="kv-disabled-4"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="kv-disabled-1"]').text()).toBe('Not available')
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(wrapper.get('[data-testid="kv-disabled-1"]').text()).toBe('未开放')
    expect(wrapper.get('[data-testid="kv-used-3"]').text()).toBe('37 / 不限')
    expect(wrapper.findAll('thead th').map((th) => th.text())).toContain('群KV库已用')
  })

  it('shows how many times each group KV store was busy in 24 hours, with 0 faded', async () => {
    api.listAllGroups.mockResolvedValue(page([group(2, { kv: { used: 0, limit: 2000, busy_24h: 12, disabled: false } }), group(1)]))
    const { wrapper } = await mountPage()
    const busy = wrapper.get('[data-testid="kv-busy-2"]')
    expect(busy.text()).toBe('12')
    expect(busy.classes()).not.toContain('muted')
    const none = wrapper.get('[data-testid="kv-busy-1"]')
    expect(none.text()).toBe('0')
    expect(none.classes()).toContain('muted')
  })

  it('spans the empty row over every column', async () => {
    api.listAllGroups.mockResolvedValue(page([]))
    const { wrapper } = await mountPage()
    const cols = wrapper.findAll('thead th').length
    expect(cols).toBe(8)
    expect(wrapper.get('[data-testid="empty"] td').attributes('colspan')).toBe(String(cols))
  })

  it('shows each group service bot: instance bot, user bot, none, and an instance bot the group may not use', async () => {
    api.listAllGroups.mockResolvedValue(
      page([
        group(1),
        group(2, { service_bot: { kind: 'user', bot_id: 7001, username: 'helper_bot' } }),
        group(3, { service_bot: { kind: 'user', bot_id: 7002, username: null } }),
        group(4, { service_bot: { kind: null, bot_id: null, username: null }, serving: false }),
        group(5, { instance_bot_granted: false, serving: false }),
      ]),
    )
    const { wrapper } = await mountPage()
    expect(wrapper.findAll('thead th').map((th) => th.text())).toContain('Group service bot')
    expect(wrapper.get('[data-testid="service-bot-1"]').text()).toBe('Instance bot')
    expect(wrapper.find('[data-testid="instance-not-granted-1"]').exists()).toBe(false)
    const user = wrapper.get('[data-testid="service-bot-2"]').text()
    expect(user).toContain('@helper_bot')
    expect(user).toContain('User bot')
    expect(wrapper.get('[data-testid="service-bot-3"]').text()).toContain('7002')
    expect(wrapper.get('[data-testid="service-bot-4"]').text()).toBe('Not chosen')
    expect(wrapper.get('[data-testid="instance-not-granted-5"]').text()).toBe('This group may not use the instance bot')
  })

  it('links each row to its group home', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="open-2"]').attributes('href')).toBe('/groups/2')
  })

  it('marks groups with permission exceptions next to their limits and links them to the group home', async () => {
    api.listAllGroups.mockResolvedValue(page([group(2, { grants_custom: true }), group(1)]))
    const { wrapper } = await mountPage()
    const mark = wrapper.get('[data-testid="limits-2"] [data-testid="grants-custom-2"]')
    expect(mark.text()).toBe('Permission exceptions')
    expect(mark.attributes('href')).toBe('/groups/2')
    expect(wrapper.find('[data-testid="grants-custom-1"]').exists()).toBe(false)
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

  it('keeps the chat ID, both statuses and who added the group in fewer columns', async () => {
    const { wrapper } = await mountPage()
    const heads = wrapper.findAll('thead th').map((th) => th.text())
    expect(heads).not.toContain('Group ID')
    expect(heads).not.toContain('Joined')
    expect(heads).toContain('Status')
    const row = wrapper.get('[data-testid="group-2"]')
    expect(row.get('td.lead').text()).toContain('-1000000000002')
    expect(row.text()).toContain(dateTime('2026-12-18T10:00:00Z'))
  })

  it('reads the filters from the address and writes changes back', async () => {
    const { wrapper, router } = await mountPage({ path: '/root/groups?q=abc&bot=left&serving=false' })
    expect(api.listAllGroups).toHaveBeenLastCalledWith({ query: { cursor: undefined, q: 'abc', bot_status: 'left', serving: 'false' } })
    expect((wrapper.get('[data-testid="search"]').element as HTMLInputElement).value).toBe('abc')
    expect(wrapper.get('[data-testid="bot-left"]').attributes('aria-pressed')).toBe('true')
    await wrapper.get('[data-testid="bot-all"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ q: 'abc', serving: 'false' })
    expect(api.listAllGroups).toHaveBeenLastCalledWith({ query: { cursor: undefined, q: 'abc', bot_status: undefined, serving: 'false' } })
  })

  it('ignores unknown filter values in the address', async () => {
    await mountPage({ path: '/root/groups?bot=nope&serving=maybe' })
    expect(api.listAllGroups).toHaveBeenLastCalledWith({ query: { cursor: undefined, q: undefined, bot_status: undefined, serving: undefined } })
  })

  it('clears every filter from the toolbar and from the empty row', async () => {
    api.listAllGroups.mockResolvedValue(page([]))
    const { wrapper, router } = await mountPage({ path: '/root/groups?q=abc&bot=left' })
    expect(wrapper.get('[data-testid="empty"]').text()).toContain('No matching groups')
    await wrapper.get('[data-testid="empty-clear-filters"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({})
    expect((wrapper.get('[data-testid="search"]').element as HTMLInputElement).value).toBe('')
    expect(api.listAllGroups).toHaveBeenLastCalledWith({ query: { cursor: undefined, q: undefined, bot_status: undefined, serving: undefined } })
    expect(wrapper.find('[data-testid="clear-filters"]').exists()).toBe(false)
    await router.replace('/root/groups?serving=true')
    await flushPromises()
    await wrapper.get('[data-testid="clear-filters"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({})
  })

  it('refreshes while keeping the rows on screen', async () => {
    const { wrapper } = await mountPage()
    let resolve: (v: unknown) => void = () => {}
    api.listAllGroups.mockReturnValueOnce(new Promise((r) => (resolve = r)))
    await wrapper.get('[data-testid="refresh"]').trigger('click')
    expect(wrapper.find('[data-testid="group-2"]').exists()).toBe(true)
    resolve(page([group(9)]))
    await flushPromises()
    expect(wrapper.find('[data-testid="group-2"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="group-9"]').exists()).toBe(true)
  })

  it('searches on Enter', async () => {
    const { wrapper } = await mountPage()
    api.listAllGroups.mockResolvedValue(page([]))
    const input = wrapper.get('[data-testid="search"]')
    await input.setValue(' -1000000000002 ')
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(api.listAllGroups).toHaveBeenLastCalledWith({ query: { cursor: undefined, q: '-1000000000002', bot_status: undefined, serving: undefined } })
    expect(wrapper.get('[data-testid="empty"]').text()).toContain('No matching groups')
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

  it('shows the blueprint and group LLM upstream usage with their effective limits', async () => {
    const { wrapper } = await mountPage()
    const bp = wrapper.get('[data-testid="usage-blueprints-2"]').text()
    expect(bp).toContain('4 / 10')
    expect(bp).not.toContain('Custom')
    const llm = wrapper.get('[data-testid="usage-group_llm_upstreams-2"]')
    expect(llm.text()).toContain('3 / 3')
    expect(llm.text()).toContain('Custom')
    expect(llm.get('.usage-n').classes()).toContain('tone-warning')
  })

  it('sets a custom blueprint limit and removes the custom LLM upstream limit in one request', async () => {
    api.setGroupLimits.mockResolvedValue({
      data: { blueprints: { count: 4, limit: 30, custom: true }, group_llm_upstreams: { count: 3, limit: 5, custom: false } },
      response: new Response(null, { status: 200 }),
    })
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="edit-limits-2"]').trigger('click')
    expect(wrapper.get('[data-testid="custom-llm_upstream_limit"]').attributes('aria-checked')).toBe('true')
    expect((wrapper.get('[data-testid="limit-llm_upstream_limit"]').element as HTMLInputElement).value).toBe('3')

    await wrapper.get('[data-testid="custom-blueprint_limit"]').trigger('click')
    await wrapper.get('[data-testid="limit-blueprint_limit"]').setValue('2')
    expect(wrapper.get('[data-testid="limits-form"]').text()).toContain('Lower than the 4 already created')
    await wrapper.get('[data-testid="limit-blueprint_limit"]').setValue('30')
    await wrapper.get('[data-testid="default-llm_upstream_limit"]').trigger('click')
    await wrapper.get('[data-testid="limits-form"]').trigger('submit')
    await flushPromises()
    expect(api.setGroupLimits).toHaveBeenCalledWith({ path: { group_id: 2 }, body: { blueprint_limit: 30, llm_upstream_limit: null } })
    expect(wrapper.find('[data-testid="limits-form"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="usage-blueprints-2"]').text()).toContain('4 / 30')
    expect(wrapper.get('[data-testid="usage-group_llm_upstreams-2"]').text()).not.toContain('Custom')
  })

  it('checks the range before saving limits', async () => {
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="edit-limits-2"]').trigger('click')
    await wrapper.get('[data-testid="custom-blueprint_limit"]').trigger('click')
    await wrapper.get('[data-testid="limit-blueprint_limit"]').setValue('1001')
    await wrapper.get('[data-testid="limits-form"]').trigger('submit')
    await flushPromises()
    expect(api.setGroupLimits).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="limit-error-blueprint_limit"]').text()).toContain('1 to 1000')
  })

  it('lets the limit field in the real modal take focus', async () => {
    const { wrapper } = await mountPage({ realModal: true })
    await wrapper.get('[data-testid="edit-limits-2"]').trigger('click')
    await flushPromises()
    document.querySelector<HTMLButtonElement>('[data-testid="custom-blueprint_limit"]')!.click()
    await flushPromises()
    const input = document.querySelector<HTMLInputElement>('[data-testid="limit-blueprint_limit"]')!
    input.focus()
    expect(document.activeElement).toBe(input)
  })

  it('says in the bot status when a left group’s data will be or was deleted', async () => {
    const future = new Date(Date.now() + 3 * 86_400_000).toISOString()
    const past = new Date(Date.now() - 60_000).toISOString()
    const left = { bot_status: 'left', serving: false, left_at: '2026-10-01T00:00:00Z' }
    api.listAllGroups.mockResolvedValue(
      page([
        group(4, { ...left, purged_at: '2026-12-20T03:00:00Z' }),
        group(3, { ...left, purge_at: future }),
        group(2, { ...left, purge_at: past }),
        group(1, left),
        group(5),
      ]),
    )
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="purge-4"]').text()).toBe('Data deleted')
    expect(wrapper.get('[data-testid="purge-3"]').text()).toBe(`To be deleted on ${dateTime(future)}`)
    expect(wrapper.get('[data-testid="purge-2"]').text()).toBe('Deleting soon')
    expect(wrapper.find('[data-testid="purge-1"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="purge-5"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="group-1"]').text()).toContain('Bot not in group')

    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(wrapper.get('[data-testid="purge-4"]').text()).toBe('数据已删除')
    expect(wrapper.get('[data-testid="purge-3"]').text()).toBe(`将于 ${dateTime(future)} 删除`)
    expect(wrapper.get('[data-testid="purge-2"]').text()).toBe('即将删除')
  })

  it('says the data was deleted even when a time to delete is also given', async () => {
    api.listAllGroups.mockResolvedValue(page([group(1, { bot_status: 'left', serving: false, purged_at: '2026-12-20T03:00:00Z', purge_at: '2026-12-19T03:00:00Z' })]))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="purge-1"]').text()).toBe('Data deleted')
  })
})
