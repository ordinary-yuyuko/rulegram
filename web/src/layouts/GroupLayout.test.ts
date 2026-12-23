import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { h } from 'vue'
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
    service_bot: { kind: 'instance', bot_id: null, username: 'rulegram_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
  }
}

async function mountAt(path: string) {
  const page = { render: () => h('div') }
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/groups/:groupId',
        component: GroupLayout,
        children: [
          { path: '', name: 'groupHome', component: page },
          { path: 'blueprints', name: 'groupBlueprints', component: page },
          { path: 'blueprints/:blueprintId', name: 'blueprintEditor', component: page },
          { path: 'records', name: 'groupRecords', component: page },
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
  return wrapper
}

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

  it('shows usage together with the LLM upstreams page', async () => {
    for (const actions of [[], ['group.llm_upstreams.view', 'group.blueprints.view']]) {
      api.getGroup.mockResolvedValue({ data: group(actions), response: new Response(null, { status: 200 }) })
      const wrapper = await mountAt('/groups/12/usage')
      const upstreams = wrapper.find('[data-testid="subnav-llm-upstreams"]')
      const usage = wrapper.find('[data-testid="subnav-usage"]')
      expect(usage.exists()).toBe(upstreams.exists())
      expect(upstreams.attributes('href')).toBe('/groups/12/llm-upstreams')
      expect(usage.attributes('href')).toBe('/groups/12/usage')
      expect(usage.text()).toBe('Usage')
      expect(usage.classes()).toContain('is-current')
      wrapper.unmount()
    }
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
})
