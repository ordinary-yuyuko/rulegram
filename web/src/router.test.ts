import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

function mockMe(loggedIn: boolean) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () =>
      loggedIn
        ? new Response(JSON.stringify({ telegram_id: 1, display_name: 'root', is_root: true }), { status: 200 })
        : new Response(null, { status: 401 }),
    ),
  )
}

describe('router guard', () => {
  // 每个用例用新的 router 实例，否则上一个用例停在同一地址时 push 会被当成重复导航而跳过守卫
  let router: typeof import('./router').router
  beforeEach(async () => {
    setActivePinia(createPinia())
    vi.unstubAllGlobals()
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
})
