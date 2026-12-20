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
})
