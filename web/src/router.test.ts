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
      () => {
        checked = handleBotsOnly()
      },
    )
    mockMe(true)
    await router.push('/groups')
    expect(router.currentRoute.value.path).toBe('/groups')
    getMe.mockClear()
    getMe.mockResolvedValue({ data: { ...ME, is_root: false, scope: 'bots' }, response: new Response(null, { status: 200 }) })
    client.setConfig({
      baseUrl: 'http://localhost',
      fetch: () =>
        Promise.resolve(new Response('{}', { status: 403, headers: { 'X-Madoumaki-Reason': 'bots_only', 'Content-Type': 'application/json' } })),
    })
    await client.get({ url: '/api/my/groups' })
    await checked
    expect(getMe).toHaveBeenCalled()
    const { useAuthStore } = await import('./stores/auth')
    expect(useAuthStore().scope).toBe('bots')
    expect(router.currentRoute.value.path).toBe('/my/bots')
  })

  it('shows the not-found page inside the shell for an unknown address', async () => {
    mockMe(true)
    await router.push('/no/such/page')
    expect(router.currentRoute.value.name).toBe('notFound')
    expect(router.currentRoute.value.path).toBe('/no/such/page')
    expect(router.currentRoute.value.matched).toHaveLength(2)
  })

  it('shows the not-found page inside the group layout for an unknown address under a group', () => {
    const r = router.resolve('/groups/12/nope')
    expect(r.name).toBe('groupNotFound')
    expect(r.matched).toHaveLength(3)
  })

  it('shows the not-found page to a bots-only user instead of redirecting', async () => {
    getMe.mockResolvedValue({ data: { ...ME, is_root: false, scope: 'bots' }, response: new Response(null, { status: 200 }) })
    await router.push('/no/such/page')
    expect(router.currentRoute.value.name).toBe('notFound')
  })

  it('still sends an anonymous visitor of an unknown address to login', async () => {
    mockMe(false)
    await router.push('/no/such/page')
    expect(router.currentRoute.value.path).toBe('/login')
    expect(router.currentRoute.value.query.next).toBe('/no/such/page')
  })

  it('names the document after the page', async () => {
    const { i18n } = await import('./i18n')
    i18n.global.locale.value = 'en'
    mockMe(true)
    await router.push('/devices')
    expect(document.title).toBe(`${i18n.global.t('nav.devices')} · Madoumaki`)
    await router.push('/groups/12/kv')
    expect(document.title).toBe(`${i18n.global.t('groupNav.kv')} · Madoumaki`)
    await router.push('/no/such/page')
    expect(document.title).toBe(`${i18n.global.t('common.pageNotFound')} · Madoumaki`)
    mockMe(false)
    await router.push('/login')
    expect(document.title).toBe(`${i18n.global.t('login.tabTitle')} · Madoumaki`)
  })

  it('adds the group name to the title of a page inside that group', async () => {
    const { i18n } = await import('./i18n')
    const { shellGroup } = await import('./composables/crumb')
    const { pageTitle } = await import('./router')
    i18n.global.locale.value = 'en'
    mockMe(true)
    await router.push('/groups/12/kv')
    shellGroup.value = { id: 12, title: 'Night Diner', actions: [] }
    expect(pageTitle(router.currentRoute.value)).toBe(`${i18n.global.t('groupNav.kv')} · Night Diner · Madoumaki`)
    shellGroup.value = { id: 13, title: 'Other', actions: [] }
    expect(pageTitle(router.currentRoute.value)).toBe(`${i18n.global.t('groupNav.kv')} · Madoumaki`)
    shellGroup.value = null
  })

  it('shows the progress bar only for a navigation slower than 150ms', async () => {
    vi.useFakeTimers()
    try {
      const { navProgress } = await import('./router')
      let release!: () => void
      getMe.mockImplementation(() => new Promise((r) => (release = () => { r({ data: ME, response: new Response(null, { status: 200 }) }); })))
      const done = router.push('/devices')
      await vi.advanceTimersByTimeAsync(149)
      expect(navProgress.value).toBe(false)
      await vi.advanceTimersByTimeAsync(1)
      expect(navProgress.value).toBe(true)
      release()
      await done
      expect(navProgress.value).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })

  it('remembers that the session ended when a signed-in user is sent to login', async () => {
    const { useAuthStore } = await import('./stores/auth')
    const { handleUnauthorized } = await import('./router')
    mockMe(true)
    await router.push('/devices')
    mockMe(false)
    await handleUnauthorized()
    expect(router.currentRoute.value.path).toBe('/login')
    expect(useAuthStore().takeLogoutReason()).toBe('expired')
  })

  it('keeps a more specific logout reason', async () => {
    const { useAuthStore } = await import('./stores/auth')
    const { handleUnauthorized } = await import('./router')
    mockMe(true)
    await router.push('/devices')
    useAuthStore().setLogoutReason('not_eligible')
    await handleUnauthorized()
    expect(useAuthStore().takeLogoutReason()).toBe('not_eligible')
  })

  it('remembers that the session ended when /api/me turns 401 on a later navigation', async () => {
    const { useAuthStore } = await import('./stores/auth')
    mockMe(true)
    await router.push('/devices')
    mockMe(false)
    await router.push('/groups')
    expect(router.currentRoute.value.path).toBe('/login')
    expect(useAuthStore().takeLogoutReason()).toBe('expired')
  })

  it('records no reason for a visitor who was never signed in', async () => {
    const { useAuthStore } = await import('./stores/auth')
    mockMe(false)
    await router.push('/devices')
    expect(useAuthStore().takeLogoutReason()).toBeNull()
  })

  it('gives every named route a page title key that exists in both locales', async () => {
    const zh = (await import('./i18n/zh-CN')).default
    const en = (await import('./i18n/en')).default
    const lookup = (m: object, k: string) => k.split('.').reduce<unknown>((at, p) => (at as Record<string, unknown> | undefined)?.[p], m)
    for (const r of router.getRoutes().filter((r) => r.name)) {
      const key = r.meta.title
      expect(typeof key, String(r.name)).toBe('string')
      expect(typeof lookup(zh, key as string), key as string).toBe('string')
      expect(typeof lookup(en, key as string), key as string).toBe('string')
    }
  })

  it('restores the saved scroll position and otherwise goes to the top', async () => {
    // eslint-disable-next-line @typescript-eslint/no-deprecated -- the router deliberately uses the stable scrollBehavior API
    const scroll = router.options.scrollBehavior!
    const to = router.resolve('/devices') as unknown as Parameters<typeof scroll>[0]
    const from = router.resolve('/') as unknown as Parameters<typeof scroll>[1]
    expect(await scroll(to, from, { left: 0, top: 120 })).toEqual({ left: 0, top: 120 })
    expect(await scroll(to, from, null)).toEqual({ top: 0 })
  })

  it('flags a stale bundle when page code fails to load', async () => {
    const { staleBundle } = await import('./router')
    mockMe(true)
    router.addRoute({ path: '/broken', component: () => Promise.reject(new TypeError('Failed to fetch dynamically imported module: /assets/x.js')) })
    await router.push('/broken').catch(() => {})
    expect(staleBundle.value).toBe(true)
  })

  it('does not flag a stale bundle for other navigation errors', async () => {
    const { staleBundle } = await import('./router')
    mockMe(true)
    router.addRoute({ path: '/throws', component: () => Promise.reject(new Error('boom')) })
    await router.push('/throws').catch(() => {})
    expect(staleBundle.value).toBe(false)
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
        Promise.resolve(new Response('{}', { status: 401, headers: { 'X-Madoumaki-Reason': 'not_eligible', 'Content-Type': 'application/json' } })),
    })
    await router.push('/devices')
    expect(router.currentRoute.value.path).toBe('/login')
    expect(useAuthStore().takeLogoutReason()).toBe('not_eligible')
  })
})
