import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import DevicesPage from './DevicesPage.vue'

const api = vi.hoisted(() => ({
  listSessions: vi.fn(),
  deleteSession: vi.fn(),
  deleteAllSessions: vi.fn(),
  getMe: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const dialogError = vi.hoisted(() => vi.fn())
const messageSuccess = vi.hoisted(() => vi.fn())
const messageInfo = vi.hoisted(() => vi.fn())
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => ({ error: dialogError }),
  useMessage: () => ({ success: messageSuccess, info: messageInfo }),
}))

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
    global: { plugins: [router, i18n] },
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
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query }))
    messageSuccess.mockReset()
    messageInfo.mockReset()
    dialogError.mockReset().mockImplementation((o: { onPositiveClick: () => unknown }) => {
      queueMicrotask(() => void o.onPositiveClick())
      return {}
    })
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
    expect(messageSuccess).toHaveBeenCalledWith('Device logged out')
  })

  it('names the device in the confirmation and does nothing until confirmed', async () => {
    dialogError.mockImplementation(() => undefined)
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="logout-old"]').trigger('click')
    expect(dialogError).toHaveBeenCalledWith(
      expect.objectContaining({ title: 'Log out this device', positiveText: 'Log out', negativeText: 'Cancel' }),
    )
    expect(api.deleteSession).not.toHaveBeenCalled()
  })

  it('selects the current device and shows its session ID', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="session-cur"]').classes()).toContain('is-selected')
    expect(wrapper.get('[data-testid="detail"]').text()).toContain('cur')
    await wrapper.get('[data-testid="session-old"] button.device-select').trigger('click')
    expect(wrapper.get('[data-testid="session-old"]').classes()).toContain('is-selected')
    expect(wrapper.get('[data-testid="detail"]').text()).toContain('198.51.100.2')
  })

  it('filters by browser, client IP or session ID', async () => {
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="filter"]').setValue('198.51')
    expect(wrapper.find('[data-testid="session-cur"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="session-old"]').exists()).toBe(true)
    await wrapper.get('[data-testid="filter"]').setValue('nothing-matches')
    expect(wrapper.get('[data-testid="empty"]').text()).toBe('No matching devices')
  })

  it('shows counts in the summary', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="count-all"]').text()).toBe('02')
    expect(wrapper.get('[data-testid="count-others"]').text()).toBe('01')
  })

  it('shows a load error with retry instead of an empty list', async () => {
    api.listSessions.mockResolvedValueOnce({ data: undefined, error: {}, response: new Response(null, { status: 503 }) })
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="load-error"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="empty"]').exists()).toBe(false)
    await wrapper.get('[data-testid="load-error"] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="load-error"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="session-old"]').exists()).toBe(true)
  })

  it('stays on the page and reports when logging out all devices fails', async () => {
    api.deleteAllSessions.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 503 }) })
    const { wrapper, router } = await mountPage()
    await wrapper.get('[data-testid="logout-all"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/devices')
    expect(wrapper.find('[data-testid="action-error"]').exists()).toBe(true)
  })

  it('says the device was already logged out on 404 and refreshes', async () => {
    api.deleteSession.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 404 }) })
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="logout-old"]').trigger('click')
    await flushPromises()
    expect(api.listSessions).toHaveBeenCalledTimes(2)
    expect(messageInfo).toHaveBeenCalledWith('This device was already logged out')
    expect(wrapper.find('[data-testid="action-error"]').exists()).toBe(false)
  })

  it('reports a failed logout of one device', async () => {
    api.deleteSession.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 500 }) })
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="logout-old"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="action-error"]').exists()).toBe(true)
  })

  it('replaces the table with a retryable error when the first load fails', async () => {
    api.listSessions.mockResolvedValueOnce({ data: undefined, error: {}, response: new Response(null, { status: 500 }) })
    const { wrapper } = await mountPage()
    expect(wrapper.find('table').exists()).toBe(false)
    expect(wrapper.get('[data-testid="load-error"]').text()).toContain('The device list did not load.')
    expect(wrapper.get('[data-testid="logout-all"]').attributes('disabled')).toBeUndefined()
  })

  it('names the outage on 503', async () => {
    api.listSessions.mockResolvedValueOnce({ data: undefined, error: {}, response: new Response(null, { status: 503 }) })
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="load-error"]').text()).toContain('Service unavailable')
  })

  it('keeps the list and shows a notice when a reload fails', async () => {
    const { wrapper } = await mountPage()
    api.listSessions.mockResolvedValueOnce({ data: undefined, error: {}, response: new Response(null, { status: 500 }) })
    api.deleteSession.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 500 }) })
    await wrapper.get('[data-testid="logout-old"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="session-old"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="load-error"]').exists()).toBe(true)
  })

  it('uses a small danger button for logging out one device', async () => {
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="logout-old"]').classes()).toContain('rg-danger')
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
    expect(dialogError).toHaveBeenCalledWith(expect.objectContaining({ title: 'Log out all devices' }))
    expect(api.deleteAllSessions).toHaveBeenCalled()
    expect(router.currentRoute.value.path).toBe('/login')
  })
})
