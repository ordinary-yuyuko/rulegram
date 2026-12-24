import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import MyGroupsPage from './MyGroupsPage.vue'

const api = vi.hoisted(() => ({ listMyGroups: vi.fn(), getMe: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

const GROUPS = [
  { id: 12, chat_id: -1001234567890, title: 'Example group', type: 'supergroup', admin_type: 'owner', serving: true, bot_status: 'present', left_at: null },
  { id: 13, chat_id: -555, title: 'Blocked group', type: 'group', admin_type: 'admin', serving: false, bot_status: 'present', left_at: null },
]
const LEFT = { id: 14, chat_id: -777, title: 'Kicked group', type: 'supergroup', admin_type: 'owner', serving: false, bot_status: 'left', left_at: '2026-12-22T18:13:00Z' }

function ok(data: unknown) {
  return { data, response: new Response(null, { status: 200 }) }
}

async function mountPage() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups', component: MyGroupsPage },
      { path: '/groups/:groupId', component: { template: '<div />' } },
    ],
  })
  await router.push('/groups')
  await router.isReady()
  const wrapper = mount(MyGroupsPage, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return { wrapper, router }
}

enableAutoUnmount(afterEach)

describe('MyGroupsPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    api.listMyGroups.mockReset().mockResolvedValue(ok({ items: GROUPS }))
  })

  it('lists groups with admin type and service status', async () => {
    const { wrapper } = await mountPage()
    const owner = wrapper.get('[data-testid="group-12"]').text()
    expect(owner).toContain('Example group')
    expect(owner).toContain('-1001234567890')
    expect(owner).toContain('Owner')
    expect(owner).toContain('Serving')
    const admin = wrapper.get('[data-testid="group-13"]').text()
    expect(admin).toContain('Admin')
    expect(admin).toContain('Not serving')
    expect(admin).toContain('Basic group')
  })

  it('says the list does not depend on being served', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.text()).toContain('They need not be served')
    expect(wrapper.find('[data-testid="left-hint"]').exists()).toBe(false)
  })

  it('greys out a group the main bot left, does not open it, and says how to restore it', async () => {
    api.listMyGroups.mockResolvedValue(ok({ items: [...GROUPS, LEFT] }))
    const { wrapper, router } = await mountPage()
    const row = wrapper.get('[data-testid="group-14"]')
    expect(row.classes()).toContain('is-left')
    expect(row.find('a').exists()).toBe(false)
    expect(row.get('[data-testid="bot-left"]').text()).toContain('Main bot not in group')
    expect(row.text()).not.toContain('Add the main bot back to restore')
    expect(row.text()).not.toContain('Not serving')
    await row.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/groups')
    expect(wrapper.get('[data-testid="left-hint"]').text()).toContain('Greyed-out groups are ones the main bot has left')
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(wrapper.get('[data-testid="left-hint"]').text()).toContain('置灰的群是主 bot 已离开的群')
  })

  it('marks each group with a group avatar', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="group-12"] .rg-avatar').classes()).toContain('is-group')
  })

  it('opens the group home by internal ID', async () => {
    const { wrapper, router } = await mountPage()
    await wrapper.get('[data-testid="group-12"] a').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/groups/12')
  })

  it('suggests adding the bot when there are no groups', async () => {
    api.listMyGroups.mockResolvedValue(ok({ items: [] }))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="empty"]').text()).toContain('Add the main bot to a group you manage')
    expect(wrapper.find('[data-testid="left-hint"]').exists()).toBe(false)
  })

  it('shows service unavailable on 503 with retry', async () => {
    api.listMyGroups.mockResolvedValueOnce({ data: undefined, error: {}, response: new Response(null, { status: 503 }) })
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="load-error"]').text()).toContain('Service unavailable')
    expect(wrapper.find('[data-testid="empty"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="left-hint"]').exists()).toBe(false)
    expect(wrapper.find('table').exists()).toBe(false)
    await wrapper.get('[data-testid="load-error"] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="group-12"]').exists()).toBe(true)
  })
})
