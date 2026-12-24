import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

const getMe = vi.hoisted(() => vi.fn())
vi.mock('./api/gen/sdk.gen', async (orig) => ({ ...(await orig<typeof import('./api/gen/sdk.gen')>()), getMe }))

const ME = { telegram_id: 1, display_name: 'root', is_root: true }

function mockMe(loggedIn: boolean) {
  getMe.mockResolvedValue(
    loggedIn
      ? { data: ME, response: new Response(null, { status: 200 }) }
      : { data: undefined, error: {}, response: new Response(null, { status: 401 }) },
  )
}

function mockMeFailing(status: number) {
  getMe.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status }) })
}

describe('router guard', () => {
  // 每个用例用新的 router 实例，否则上一个用例停在同一地址时 push 会被当成重复导航而跳过守卫
  let router: typeof import('./router').router
  beforeEach(async () => {
    setActivePinia(createPinia())
    getMe.mockReset()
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

  it('stays on the page instead of going to /login when /api/me returns 503', async () => {
    mockMeFailing(503)
    await router.push('/devices')
    expect(router.currentRoute.value.path).toBe('/devices')
    const { useAuthStore } = await import('./stores/auth')
    expect(useAuthStore().status).toBe('unavailable')
    expect(useAuthStore().me).toBeNull()
  })

  it('treats a network error on /api/me as unavailable, not logged out', async () => {
    getMe.mockRejectedValue(new TypeError('offline'))
    await router.push('/groups')
    expect(router.currentRoute.value.path).toBe('/groups')
  })

  it('keeps the last known user when /api/me becomes unavailable mid-session', async () => {
    mockMe(true)
    await router.push('/devices')
    mockMeFailing(503)
    await router.push('/groups')
    expect(router.currentRoute.value.path).toBe('/groups')
    const { useAuthStore } = await import('./stores/auth')
    expect(useAuthStore().me).toEqual(ME)
  })

  it('leaves /login alone while /api/me is unavailable', async () => {
    mockMeFailing(503)
    await router.push('/login?next=/devices')
    expect(router.currentRoute.value.path).toBe('/login')
  })

  it('has the blueprints page and the editor inside a group', () => {
    const list = router.resolve('/groups/12/blueprints')
    expect(list.name).toBe('groupBlueprints')
    expect(list.meta.nav).toBe('groups')
    const editor = router.resolve('/groups/12/blueprints/5')
    expect(editor.name).toBe('blueprintEditor')
    expect(editor.params).toEqual({ groupId: '12', blueprintId: '5' })
    expect(editor.meta.wide).toBe(true)
    expect(editor.meta.requiresAuth).toBe(true)
  })

  it('has the execution records list and detail inside a group', () => {
    const list = router.resolve('/groups/12/records')
    expect(list.name).toBe('groupRecords')
    expect(list.meta.nav).toBe('groups')
    expect(list.meta.roomy).toBe(true)
    const detail = router.resolve('/groups/12/records/1001')
    expect(detail.name).toBe('executionRecord')
    expect(detail.params).toEqual({ groupId: '12', recordId: '1001' })
    expect(detail.meta.requiresAuth).toBe(true)
  })

  it('opens an execution record by execution ID before the record detail route', () => {
    const r = router.resolve('/groups/12/records/by-trace/abc-7')
    expect(r.name).toBe('recordByTrace')
    expect(r.params).toEqual({ groupId: '12', traceId: 'abc-7' })
    expect(r.meta.requiresAuth).toBe(true)
  })

  it('has the group KV page inside a group', () => {
    const r = router.resolve('/groups/12/kv')
    expect(r.name).toBe('groupKV')
    expect(r.params).toEqual({ groupId: '12' })
    expect(r.meta.nav).toBe('groups')
    expect(r.meta.roomy).toBe(true)
    expect(r.meta.requiresAuth).toBe(true)
  })

  it('has the Root system settings page', () => {
    const r = router.resolve('/root/settings')
    expect(r.name).toBe('rootSettings')
    expect(r.meta.requiresAuth).toBe(true)
  })

  it('has the Root usage page and the group usage page', () => {
    const root = router.resolve('/root/usage')
    expect(root.name).toBe('rootUsage')
    expect(root.meta.requiresAuth).toBe(true)
    const group = router.resolve('/groups/12/usage')
    expect(group.name).toBe('groupUsage')
    expect(group.params).toEqual({ groupId: '12' })
    expect(group.meta.nav).toBe('groups')
    expect(group.meta.requiresAuth).toBe(true)
  })

  it('lists the Root usage page in the Root navigation and so in the command palette', async () => {
    const { navGroups, visibleNavGroups } = await import('./nav')
    const root = navGroups.find((g) => g.label === 'nav.root')!
    expect(root.items.map((i) => i.name)).toContain('rootUsage')
    expect(root.items.find((i) => i.name === 'rootUsage')!.path).toBe('/root/usage')
    expect(visibleNavGroups(false, 'full').flatMap((g) => g.items).some((i) => i.name === 'rootUsage')).toBe(false)
  })

  it('sends a bots-only user from any other page to My bots', async () => {
    getMe.mockResolvedValue({ data: { ...ME, is_root: false, scope: 'bots' }, response: new Response(null, { status: 200 }) })
    for (const path of ['/', '/groups', '/groups/12/blueprints', '/root/groups']) {
      await router.push(path)
      expect(router.currentRoute.value.path).toBe('/my/bots')
    }
    await router.push('/my/bots/7001')
    expect(router.currentRoute.value.path).toBe('/my/bots/7001')
    await router.push('/devices')
    expect(router.currentRoute.value.path).toBe('/devices')
  })

  it('sends a bots-only user who just logged in to My bots', async () => {
    getMe.mockResolvedValue({ data: { ...ME, is_root: false, scope: 'bots' }, response: new Response(null, { status: 200 }) })
    await router.push('/login?next=/groups')
    expect(router.currentRoute.value.path).toBe('/my/bots')
  })

  it('rechecks the user and leaves the page on a 403 bots_only', async () => {
    const { client } = await import('./api/gen/client.gen')
    const { setupApiClient } = await import('./api/client')
    const { handleBotsOnly } = await import('./router')
    let checked: Promise<unknown> | undefined
    setupApiClient(
      () => {},
      () => (checked = handleBotsOnly()),
    )
    mockMe(true)
    await router.push('/groups')
    expect(router.currentRoute.value.path).toBe('/groups')
    getMe.mockClear()
    getMe.mockResolvedValue({ data: { ...ME, is_root: false, scope: 'bots' }, response: new Response(null, { status: 200 }) })
    client.setConfig({
      baseUrl: 'http://localhost',
      fetch: () =>
        Promise.resolve(new Response('{}', { status: 403, headers: { 'X-Rulegram-Reason': 'bots_only', 'Content-Type': 'application/json' } })),
    })
    await client.get({ url: '/api/my/groups' })
    await checked
    expect(getMe).toHaveBeenCalled()
    const { useAuthStore } = await import('./stores/auth')
    expect(useAuthStore().scope).toBe('bots')
    expect(router.currentRoute.value.path).toBe('/my/bots')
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
