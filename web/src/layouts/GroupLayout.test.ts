import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { h, inject } from 'vue'
import { groupKey } from '../composables/useGroup'
import { shellGroup } from '../composables/crumb'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { i18n } from '../i18n'
import GroupLayout from './GroupLayout.vue'

const api = vi.hoisted(() => ({ getGroup: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

function group(actions: string[]) {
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
    not_serving_reason: null,
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
  }
}

let reloadGroup: (() => Promise<void>) | undefined

async function mountAt(path: string) {
  const page = {
    setup() {
      reloadGroup = inject(groupKey)?.reload
      return () => h('div', { 'data-testid': 'child' })
    },
  }
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/groups/:groupId',
        component: GroupLayout,
        children: [
          { path: '', name: 'groupHome', component: page },
          { path: 'blueprints', name: 'groupBlueprints', component: page },
          { path: 'blueprints/import', name: 'blueprintImport', component: page },
          { path: 'blueprints/:blueprintId', name: 'blueprintEditor', component: page },
          { path: 'records', name: 'groupRecords', component: page },
          { path: 'records/by-trace/:traceId', name: 'recordByTrace', component: page },
          { path: 'records/:recordId', name: 'executionRecord', component: page },
          { path: 'action-logs', name: 'groupActionLogs', component: page },
          { path: 'llm-upstreams', name: 'groupLLMUpstreams', component: page },
          { path: 'usage', name: 'groupUsage', component: page },
          { path: 'kv', name: 'groupKV', component: page },
        ],
      },
    ],
  })
  await router.push(path)
  const wrapper = mount(RouterView, { global: { plugins: [i18n, router] } })
  await flushPromises()
  return Object.assign(wrapper, { router })
}

const ok = (actions: string[] = [], patch: object = {}) => ({ data: { ...group(actions), ...patch }, response: new Response(null, { status: 200 }) })

enableAutoUnmount(afterEach)

describe('GroupLayout', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    api.getGroup.mockReset()
  })

  it('shows the blueprints page only with group.blueprints.view', async () => {
    api.getGroup.mockResolvedValue({ data: group([]), response: new Response(null, { status: 200 }) })
    let wrapper = await mountAt('/groups/12')
    expect(wrapper.find('[data-testid="subnav-blueprints"]').exists()).toBe(false)
    wrapper.unmount()

    api.getGroup.mockResolvedValue({ data: group(['group.blueprints.view']), response: new Response(null, { status: 200 }) })
    wrapper = await mountAt('/groups/12')
    expect(wrapper.get('[data-testid="subnav-blueprints"]').attributes('href')).toBe('/groups/12/blueprints')
  })

  it('marks the blueprints page current inside the editor too', async () => {
    api.getGroup.mockResolvedValue({ data: group(['group.blueprints.view']), response: new Response(null, { status: 200 }) })
    const wrapper = await mountAt('/groups/12/blueprints/5')
    const link = wrapper.get('[data-testid="subnav-blueprints"]')
    expect(link.classes()).toContain('is-current')
    expect(link.attributes('aria-current')).toBe('page')
  })

  it('shows the execution records page only with group.records.view', async () => {
    api.getGroup.mockResolvedValue({ data: group(['group.blueprints.view']), response: new Response(null, { status: 200 }) })
    let wrapper = await mountAt('/groups/12')
    expect(wrapper.find('[data-testid="subnav-records"]').exists()).toBe(false)
    wrapper.unmount()

    api.getGroup.mockResolvedValue({ data: group(['group.records.view']), response: new Response(null, { status: 200 }) })
    wrapper = await mountAt('/groups/12/records/1001')
    const link = wrapper.get('[data-testid="subnav-records"]')
    expect(link.attributes('href')).toBe('/groups/12/records')
    expect(link.classes()).toContain('is-current')
    expect(wrapper.find('[data-testid="subnav-blueprints"]').exists()).toBe(false)
  })

  it('has no usage tab and keeps LLM upstreams current on the usage page', async () => {
    api.getGroup.mockResolvedValue({ data: group(['group.blueprints.view', 'group.kv.view']), response: new Response(null, { status: 200 }) })
    const wrapper = await mountAt('/groups/12/usage')
    expect(wrapper.find('[data-testid="subnav-usage"]').exists()).toBe(false)
    const upstreams = wrapper.get('[data-testid="subnav-llm-upstreams"]')
    expect(upstreams.attributes('href')).toBe('/groups/12/llm-upstreams')
    expect(upstreams.classes()).toContain('is-current')
    expect(upstreams.attributes('aria-current')).toBe('page')
    const order = wrapper.findAll('.group-subnav-link').map((l) => l.attributes('href'))
    expect(order).toEqual(['/groups/12', '/groups/12/blueprints', '/groups/12/llm-upstreams', '/groups/12/kv'])
  })

  it('shows the action log page only with group.actions.view', async () => {
    api.getGroup.mockResolvedValue({ data: group([]), response: new Response(null, { status: 200 }) })
    let wrapper = await mountAt('/groups/12')
    expect(wrapper.find('[data-testid="subnav-action-logs"]').exists()).toBe(false)
    wrapper.unmount()

    api.getGroup.mockResolvedValue({ data: group(['group.actions.view']), response: new Response(null, { status: 200 }) })
    wrapper = await mountAt('/groups/12/action-logs')
    const link = wrapper.get('[data-testid="subnav-action-logs"]')
    expect(link.attributes('href')).toBe('/groups/12/action-logs')
    expect(link.classes()).toContain('is-current')
  })

  it('shows the group KV page only with group.kv.view', async () => {
    api.getGroup.mockResolvedValue({ data: group(['group.kv.manage']), response: new Response(null, { status: 200 }) })
    let wrapper = await mountAt('/groups/12')
    expect(wrapper.find('[data-testid="subnav-kv"]').exists()).toBe(false)
    wrapper.unmount()

    api.getGroup.mockResolvedValue({ data: group(['group.kv.view']), response: new Response(null, { status: 200 }) })
    wrapper = await mountAt('/groups/12/kv')
    const link = wrapper.get('[data-testid="subnav-kv"]')
    expect(link.attributes('href')).toBe('/groups/12/kv')
    expect(link.text()).toBe('Group KV store')
    expect(link.classes()).toContain('is-current')
    wrapper.unmount()

    i18n.global.locale.value = 'zh-CN'
    wrapper = await mountAt('/groups/12')
    expect(wrapper.get('[data-testid="subnav-kv"]').text()).toBe('群KV库')
  })

  it('marks the blueprints page current while importing a blueprint', async () => {
    api.getGroup.mockResolvedValue(ok(['group.blueprints.view']))
    const wrapper = await mountAt('/groups/12/blueprints/import')
    expect(wrapper.get('[data-testid="subnav-blueprints"]').attributes('aria-current')).toBe('page')
  })

  it('marks the execution records page current when opening one by execution ID', async () => {
    api.getGroup.mockResolvedValue(ok(['group.records.view']))
    const wrapper = await mountAt('/groups/12/records/by-trace/abc')
    expect(wrapper.get('[data-testid="subnav-records"]').attributes('aria-current')).toBe('page')
  })

  it('keeps the group on screen and says so when a refresh fails', async () => {
    api.getGroup.mockResolvedValue(ok())
    const wrapper = await mountAt('/groups/12')
    api.getGroup.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 500 }) })
    await reloadGroup!()
    await flushPromises()
    expect(wrapper.find('[data-testid="group-subnav"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="child"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="refresh-error"]').text()).toContain('did not refresh')
  })

  it('names the group in the load error, not the group home', async () => {
    api.getGroup.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 500 }) })
    const wrapper = await mountAt('/groups/12/kv')
    expect(wrapper.get('[data-testid="load-error"]').text()).toContain('This group did not load.')
  })

  it('does not show the previous group while the next one loads', async () => {
    api.getGroup.mockResolvedValue(ok())
    const wrapper = await mountAt('/groups/12')
    api.getGroup.mockReturnValue(new Promise(() => {}))
    await wrapper.router.push('/groups/13')
    await flushPromises()
    expect(wrapper.find('[data-testid="group-subnav"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="loading"]').exists()).toBe(true)
  })

  it('tells the shell which group is open and forgets it on leaving', async () => {
    api.getGroup.mockResolvedValue(ok(['group.kv.view']))
    const wrapper = await mountAt('/groups/12')
    expect(shellGroup.value).toEqual({ id: 12, title: 'Example group', actions: ['group.view', 'group.kv.view'] })
    wrapper.unmount()
    expect(shellGroup.value).toBeNull()
  })
})
