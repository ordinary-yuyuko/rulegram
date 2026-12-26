import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { useAuthStore } from '../stores/auth'
import LoginPage from './LoginPage.vue'

const api = vi.hoisted(() => ({
  createLoginRequest: vi.fn(),
  pollLoginRequest: vi.fn(),
  getMe: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const DEEP_LINK = 'https://t.me/madoumaki_bot?start=abc'

function created(ttlSeconds = 300) {
  return {
    data: { deep_link: DEEP_LINK, digits: 47, expires_at: new Date(Date.now() + ttlSeconds * 1000).toISOString() },
    response: new Response(null, { status: 201 }),
  }
}

function polled(status: string) {
  return { data: { status }, response: new Response(null, { status: 200 }) }
}

function failed(status: number, headers: Record<string, string> = {}) {
  return { data: undefined, error: {}, response: new Response(null, { status, headers }) }
}

async function mountPage(path = '/login') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/login', component: LoginPage },
      { path: '/', component: { template: '<div />' } },
      { path: '/devices', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  await router.isReady()
  const wrapper = mount(LoginPage, { global: { plugins: [router, i18n], stubs: { NQrCode: true, QrCode: true } } })
  return { wrapper, router }
}

async function clickStart(wrapper: Awaited<ReturnType<typeof mountPage>>['wrapper']) {
  await wrapper.get('[data-testid="start"]').trigger('click')
  await flushPromises()
}

async function advance(ms: number) {
  await vi.advanceTimersByTimeAsync(ms)
  await flushPromises()
}

enableAutoUnmount(afterEach)

describe('LoginPage', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    api.createLoginRequest.mockReset().mockResolvedValue(created())
    api.pollLoginRequest.mockReset().mockResolvedValue(polled('pending'))
    api.getMe.mockReset().mockResolvedValue({ data: { telegram_id: 1, display_name: 'root', is_root: true } })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('shows digits and qrcode after clicking', async () => {
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    expect(wrapper.get('[data-testid="digits"]').text()).toBe('47')
    expect(wrapper.find('[data-testid="qrcode"]').exists()).toBe(true)
    expect(wrapper.find(`a[href="${DEEP_LINK}"]`).exists()).toBe(true)
    expect(wrapper.get('[data-testid="countdown"]').text()).toContain('05:00')
  })

  it('shows the bot and start command for sending by hand', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { ...Object.fromEntries(Object.entries(navigator)), clipboard: { writeText } })
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    expect(wrapper.get('[data-testid="bot-name"]').text()).toBe('@madoumaki_bot')
    expect(wrapper.get('[data-testid="start-command"]').text()).toBe('/start abc')
    await wrapper.get('[data-testid="copy-command"]').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('/start abc')
    expect(wrapper.get('[data-testid="copy-command"]').text()).toBe('Copied')
    await wrapper.get('[data-testid="bot-name"]').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenLastCalledWith('@madoumaki_bot')
    expect(wrapper.get('[data-testid="copy-command"]').text()).toBe('Copy')
    vi.unstubAllGlobals()
  })

  it('polls every 4 seconds', async () => {
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    expect(api.pollLoginRequest).toHaveBeenCalledTimes(0)
    await advance(3999)
    expect(api.pollLoginRequest).toHaveBeenCalledTimes(0)
    await advance(1)
    expect(api.pollLoginRequest).toHaveBeenCalledTimes(1)
    await advance(4000)
    expect(api.pollLoginRequest).toHaveBeenCalledTimes(2)
  })

  it('polls immediately when the page becomes visible', async () => {
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(api.pollLoginRequest).toHaveBeenCalledTimes(1)
  })

  it('fetches me and navigates to next on confirmed', async () => {
    api.pollLoginRequest.mockResolvedValue(polled('confirmed'))
    const { wrapper, router } = await mountPage('/login?next=/devices')
    await clickStart(wrapper)
    await advance(4000)
    expect(api.getMe).toHaveBeenCalled()
    expect(router.currentRoute.value.fullPath).toBe('/devices')
  })

  it('stops polling after unmount', async () => {
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    wrapper.unmount()
    await advance(20000)
    expect(api.pollLoginRequest).not.toHaveBeenCalled()
  })

  it('shows cancelled with a restart button', async () => {
    api.pollLoginRequest.mockResolvedValue(polled('cancelled'))
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    await advance(4000)
    expect(wrapper.find('[data-testid="cancelled"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="start"]').text()).toBe('Start again')
    await advance(8000)
    expect(api.pollLoginRequest).toHaveBeenCalledTimes(1)
  })

  it('shows expired when poll returns expired', async () => {
    api.pollLoginRequest.mockResolvedValue(polled('expired'))
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    await advance(4000)
    expect(wrapper.find('[data-testid="expired"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="start"]').text()).toBe('Start again')
  })

  it('shows expired and stops polling when the countdown reaches zero', async () => {
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    api.pollLoginRequest.mockClear()
    await advance(300_000)
    expect(wrapper.find('[data-testid="expired"]').exists()).toBe(true)
    const calls = api.pollLoginRequest.mock.calls.length
    await advance(20000)
    expect(api.pollLoginRequest).toHaveBeenCalledTimes(calls)
  })

  it('disables the button during the 429 Retry-After countdown', async () => {
    api.createLoginRequest.mockResolvedValueOnce(failed(429, { 'Retry-After': '3' }))
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    expect(wrapper.get('[data-testid="rate-limited"]').text()).toContain('3')
    expect(wrapper.get('[data-testid="start"]').attributes('disabled')).toBeDefined()
    await advance(2000)
    expect(wrapper.get('[data-testid="start"]').attributes('disabled')).toBeDefined()
    await advance(1000)
    expect(wrapper.find('[data-testid="rate-limited"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="start"]').attributes('disabled')).toBeUndefined()
  })

  it('shows not eligible with a restart button and stops polling', async () => {
    api.pollLoginRequest.mockResolvedValue(polled('not_eligible'))
    const { wrapper, router } = await mountPage()
    await clickStart(wrapper)
    await advance(4000)
    expect(wrapper.get('[data-testid="not-eligible"]').text()).toContain('Login failed: no login permission')
    expect(wrapper.get('[data-testid="not-eligible"]').text()).toContain('allowlist mode')
    expect(wrapper.find('[data-testid="digits"]').exists()).toBe(false)
    expect(api.getMe).not.toHaveBeenCalled()
    expect(router.currentRoute.value.path).toBe('/login')
    expect(wrapper.get('[data-testid="start"]').text()).toBe('Start again')
    await advance(8000)
    expect(api.pollLoginRequest).toHaveBeenCalledTimes(1)
  })

  it('tells a logged-out user they lost login permission, once', async () => {
    useAuthStore().setLogoutReason('not_eligible')
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="lost-eligibility"]').text()).toContain('You no longer have login permission')
    expect(useAuthStore().logoutReason).toBeNull()
    await clickStart(wrapper)
    expect(wrapper.find('[data-testid="lost-eligibility"]').exists()).toBe(false)
  })

  it('shows no notice for other reasons', async () => {
    useAuthStore().setLogoutReason('something_else')
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="lost-eligibility"]').exists()).toBe(false)
  })

  it('keeps the code on screen and keeps polling through a failed poll', async () => {
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    api.pollLoginRequest.mockResolvedValueOnce(failed(502))
    await advance(4000)
    expect(wrapper.get('[data-testid="digits"]').text()).toBe('47')
    expect(wrapper.find('[data-testid="unstable"]').exists()).toBe(false)
    api.pollLoginRequest.mockRejectedValueOnce(new TypeError('offline'))
    await advance(4000)
    expect(wrapper.get('[data-testid="unstable"]').text()).toContain('Connection unstable, retrying')
    expect(wrapper.find('[data-testid="digits"]').exists()).toBe(true)
    await advance(4000)
    expect(api.pollLoginRequest).toHaveBeenCalledTimes(3)
    expect(wrapper.find('[data-testid="unstable"]').exists()).toBe(false)
  })

  it('keeps the ticking countdown out of the announced status', async () => {
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    expect(wrapper.find('[role="status"] [data-testid="countdown"]').exists()).toBe(false)
    expect(wrapper.get('.login-state').classes()).toContain('rg-notice')
  })

  it('retries only loading the account when login was confirmed but that failed', async () => {
    api.pollLoginRequest.mockResolvedValue(polled('confirmed'))
    api.getMe.mockResolvedValueOnce(failed(503))
    const { wrapper, router } = await mountPage('/login?next=/devices')
    await clickStart(wrapper)
    await advance(4000)
    expect(wrapper.get('[data-testid="confirmed-load-failed"]').text()).toContain('Login confirmed')
    expect(wrapper.find('[data-testid="start"]').exists()).toBe(false)
    api.createLoginRequest.mockClear()
    await wrapper.get('[data-testid="reload-account"]').trigger('click')
    await flushPromises()
    expect(api.createLoginRequest).not.toHaveBeenCalled()
    expect(router.currentRoute.value.fullPath).toBe('/devices')
  })

  it('says the session ended when sent back to log in', async () => {
    useAuthStore().setLogoutReason('expired')
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="session-expired"]').text()).toContain('Your session has ended')
  })

  it('says when copying failed', async () => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn().mockRejectedValue(new Error('denied')) }, configurable: true })
    // eslint-disable-next-line @typescript-eslint/no-deprecated -- the page falls back to execCommand('copy') on purpose
    document.execCommand = vi.fn().mockReturnValue(false)
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    await wrapper.get('[data-testid="copy-command"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="copy-command"]').text()).toBe('Copy failed')
  })

  it('shows unavailable on 503', async () => {
    api.createLoginRequest.mockResolvedValueOnce(failed(503))
    const { wrapper } = await mountPage()
    await clickStart(wrapper)
    expect(wrapper.find('[data-testid="unavailable"]').exists()).toBe(true)
  })
})
