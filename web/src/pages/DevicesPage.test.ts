import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { defineComponent, h } from 'vue'
import { i18n } from '../i18n'
import DevicesPage from './DevicesPage.vue'

const api = vi.hoisted(() => ({
  listSessions: vi.fn(),
  deleteSession: vi.fn(),
  deleteAllSessions: vi.fn(),
  getMe: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const dialogWarning = vi.hoisted(() => vi.fn())
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => ({ warning: dialogWarning }),
}))

const PopconfirmStub = defineComponent({
  emits: ['positive-click'],
  setup(_, { slots, emit }) {
    return () => h('span', { onClick: () => emit('positive-click') }, slots.trigger?.())
  },
})

const now = Date.now()
const SESSIONS = [
  { id: 'cur', browser: 'Chrome · Windows', ip: '203.0.113.7', created_at: new Date(now).toISOString(), last_used_at: new Date(now - 60_000).toISOString(), current: true },
  { id: 'old', browser: 'Firefox · Linux', ip: '198.51.100.2', created_at: new Date(now).toISOString(), last_used_at: new Date(now - 3 * 3600_000).toISOString(), current: false },
]

function ok(data?: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

async function mountPage() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/devices', component: DevicesPage },
      { path: '/login', component: { template: '<div />' } },
    ],
  })
  await router.push('/devices')
  await router.isReady()
  const wrapper = mount(DevicesPage, {
    global: { plugins: [router, i18n], stubs: { Popconfirm: PopconfirmStub } },
  })
  await flushPromises()
  return { wrapper, router }
}

enableAutoUnmount(afterEach)

describe('DevicesPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    api.listSessions.mockReset().mockResolvedValue(ok({ sessions: SESSIONS }))
    api.deleteSession.mockReset().mockResolvedValue(ok(undefined, 204))
    api.deleteAllSessions.mockReset().mockResolvedValue(ok(undefined, 204))
    dialogWarning.mockReset().mockImplementation((o: { onPositiveClick: () => unknown }) => o.onPositiveClick())
  })

  it('renders the list with the current marker', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="session-cur"]').text()).toContain('Chrome · Windows')
    expect(wrapper.get('[data-testid="session-cur"]').text()).toContain('203.0.113.7')
    expect(wrapper.get('[data-testid="session-cur"]').text()).toContain('1 minute ago')
    expect(wrapper.get('[data-testid="session-old"]').text()).toContain('3 hours ago')
    expect(wrapper.find('[data-testid="session-cur"] [data-testid="current"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="session-old"] [data-testid="current"]').exists()).toBe(false)
  })

  it('refreshes the list after logging out another device', async () => {
    const { wrapper, router } = await mountPage()
    api.listSessions.mockResolvedValue(ok({ sessions: [SESSIONS[0]] }))
    await wrapper.get('[data-testid="logout-old"]').trigger('click')
    await flushPromises()
    expect(api.deleteSession).toHaveBeenCalledWith({ path: { id: 'old' } })
    expect(api.listSessions).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="session-old"]').exists()).toBe(false)
    expect(router.currentRoute.value.path).toBe('/devices')
  })

  it('refreshes the list on 404', async () => {
    api.deleteSession.mockResolvedValue(ok(undefined, 404))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="logout-old"]').trigger('click')
    await flushPromises()
    expect(api.listSessions).toHaveBeenCalledTimes(2)
  })

  it('goes to login after logging out the current device', async () => {
    const { wrapper, router } = await mountPage()
    await wrapper.get('[data-testid="logout-cur"]').trigger('click')
    await flushPromises()
    expect(api.deleteSession).toHaveBeenCalledWith({ path: { id: 'cur' } })
    expect(router.currentRoute.value.path).toBe('/login')
  })

  it('goes to login after logging out all devices', async () => {
    const { wrapper, router } = await mountPage()
    await wrapper.get('[data-testid="logout-all"]').trigger('click')
    await flushPromises()
    expect(dialogWarning).toHaveBeenCalled()
    expect(api.deleteAllSessions).toHaveBeenCalled()
    expect(router.currentRoute.value.path).toBe('/login')
  })
})
