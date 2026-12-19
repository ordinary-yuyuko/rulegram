import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

const getMe = vi.hoisted(() => vi.fn())
vi.mock('./api/gen/sdk.gen', async (orig) => ({ ...(await orig<typeof import('./api/gen/sdk.gen')>()), getMe }))

function mockMe(loggedIn: boolean) {
  getMe.mockResolvedValue(
    loggedIn ? { data: { telegram_id: 1, display_name: 'root', is_root: true } } : { data: undefined, error: {} },
  )
}

describe('router guard', () => {
  // 每个用例用新的 router 实例，否则上一个用例停在同一地址时 push 会被当成重复导航而跳过守卫
  let router: typeof import('./router').router
  beforeEach(async () => {
    setActivePinia(createPinia())
    vi.resetModules()
    ;({ router } = await import('./router'))
  })

  it('redirects anonymous /devices to /login?next=/devices', async () => {
    mockMe(false)
    await router.push('/devices')
    expect(router.currentRoute.value.path).toBe('/login')
    expect(router.currentRoute.value.query.next).toBe('/devices')
  })

  it('sends logged-in /login to next', async () => {
    mockMe(true)
    await router.push('/login?next=/devices')
    expect(router.currentRoute.value.fullPath).toBe('/devices')
  })

  it('records the reason from a 401 on /api/me and lands on the login page', async () => {
    // beforeEach 重置了模块，要拿和 router 同一份 client 实例，只能在这里动态导入
    const { client } = await import('./api/gen/client.gen')
    const { setupApiClient } = await import('./api/client')
    const { useAuthStore } = await import('./stores/auth')
    const actual = await vi.importActual<typeof import('./api/gen/sdk.gen')>('./api/gen/sdk.gen')
    getMe.mockImplementation((opts) => actual.getMe(opts))
    setupApiClient(() => {})
    client.setConfig({
      baseUrl: 'http://localhost',
      fetch: () =>
        Promise.resolve(new Response('{}', { status: 401, headers: { 'X-Rulegram-Reason': 'not_eligible', 'Content-Type': 'application/json' } })),
    })
    await router.push('/devices')
    expect(router.currentRoute.value.path).toBe('/login')
    expect(useAuthStore().takeLogoutReason()).toBe('not_eligible')
  })
})
