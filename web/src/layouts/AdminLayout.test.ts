import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { defineComponent, h } from 'vue'
import { shellGroup, useCrumbTail } from '../composables/crumb'
import { staleBundle } from '../router'
import { i18n } from '../i18n'
import { useAuthStore } from '../stores/auth'
import AdminLayout from './AdminLayout.vue'

const api = vi.hoisted(() => ({ getMe: vi.fn(), logout: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

const Page = { template: '<div data-testid="page" />' }
const TitledPage = { template: '<div><h1 tabindex="-1">Title</h1></div>' }
const NamedPage = defineComponent({
  setup() {
    useCrumbTail(() => '深夜食堂')
    return () => h('div')
  },
})

async function mountLayout(path = '/devices') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/',
        component: AdminLayout,
        children: [
          { path: '', name: 'home', component: Page },
          { path: 'devices', name: 'devices', component: Page },
          { path: 'groups', name: 'groups', component: Page },
          { path: 'groups/:groupId', name: 'groupHome', component: Page, meta: { nav: 'groups' } },
          { path: 'groups/:groupId/named', name: 'groupNamed', component: NamedPage, meta: { nav: 'groups' } },
          { path: 'groups/:groupId/kv', name: 'groupKV', component: Page, meta: { nav: 'groups', title: 'groupNav.kv' } },
          { path: 'titled', name: 'titled', component: TitledPage },
          { path: 'my/bots', name: 'myBots', component: Page },
          { path: 'root/groups', name: 'rootGroups', component: Page },
        ],
      },
      { path: '/login', component: Page },
    ],
  })
  await router.push(path)
  await router.isReady()
  const wrapper = mount({ template: '<RouterView />' }, { global: { plugins: [router, i18n] }, attachTo: document.body })
  await flushPromises()
  return { wrapper, router }
}

function healthz(status: number, body: unknown) {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify(body), { status })))
}

enableAutoUnmount(afterEach)

describe('AdminLayout', () => {
  beforeEach(() => {
    localStorage.setItem('rg.locale', 'zh-CN')
    setActivePinia(createPinia())
    const auth = useAuthStore()
    auth.me = { telegram_id: 1, display_name: 'alice', is_root: true, scope: 'full' }
    auth.loaded = true
  })

  afterEach(() => {
    localStorage.clear()
    vi.unstubAllGlobals()
    shellGroup.value = null
    staleBundle.value = false
  })

  it('stays on the page and says so when logging out fails, and blocks a second click meanwhile', async () => {
    healthz(200, { status: 'ok' })
    let finish!: (v: unknown) => void
    api.logout.mockReturnValueOnce(new Promise((r) => (finish = r)))
    const { wrapper, router } = await mountLayout()
    const button = wrapper.get('[data-testid="logout"]')
    await button.trigger('click')
    expect(button.attributes('disabled')).toBeDefined()
    finish({ data: undefined, error: {}, response: new Response(null, { status: 500 }) })
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/devices')
    expect(wrapper.get('[data-testid="logout-error"]').text()).toContain('登出没有完成')
    expect(button.attributes('disabled')).toBeUndefined()
  })

  it('goes to the login page after logging out', async () => {
    healthz(200, { status: 'ok' })
    api.logout.mockResolvedValueOnce({ data: undefined, response: new Response(null, { status: 204 }) })
    const { wrapper, router } = await mountLayout()
    await wrapper.get('[data-testid="logout"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/login')
  })

  it('says the service cannot be reached once it had answered before', async () => {
    vi.useFakeTimers()
    try {
      healthz(200, { status: 'ok' })
      const { wrapper } = await mountLayout()
      vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('offline')))
      await vi.advanceTimersByTimeAsync(60_000)
      await flushPromises()
      expect(wrapper.get('[data-testid="health"]').text()).toContain('连不上服务')
    } finally {
      vi.useRealTimers()
    }
  })

  it('has no instance card, and ends the navigation with a docs group linking to the GitHub repository', async () => {
    const { wrapper } = await mountLayout()
    expect(wrapper.find('[data-testid="instance"]').exists()).toBe(false)
    const groups = wrapper.findAll('.sidebar .nav-group')
    const docs = groups[groups.length - 1]
    expect(docs.get('p').text()).toBe('文档')
    const link = docs.get('[data-testid="nav-github"]')
    expect(link.element.tagName).toBe('A')
    expect(link.text()).toBe('GitHub 仓库')
    expect(link.attributes('href')).toBe('https://github.com/madousho-ai/madoumaki')
    expect(link.attributes('target')).toBe('_blank')
    expect(link.attributes('rel')).toBe('noopener noreferrer')
  })

  it('offers a skip link that moves focus to the main content', async () => {
    healthz(200, { status: 'ok' })
    const { wrapper } = await mountLayout()
    await wrapper.get('[data-testid="skip-link"]').trigger('click')
    expect(document.activeElement?.id).toBe('main')
  })

  it('names the command button with its visible text', async () => {
    healthz(200, { status: 'ok' })
    const { wrapper } = await mountLayout()
    const button = wrapper.get('.command-button')
    expect(button.attributes('aria-label')).toContain(button.get('span').text().replace('…', ''))
  })

  it('asks to reload when page code could not be loaded', async () => {
    healthz(200, { status: 'ok' })
    const { wrapper } = await mountLayout()
    expect(wrapper.find('[data-testid="stale-bundle"]').exists()).toBe(false)
    staleBundle.value = true
    await flushPromises()
    expect(wrapper.get('[data-testid="stale-bundle"]').text()).toContain('服务已更新')
    expect(wrapper.find('[data-testid="stale-bundle"] button').exists()).toBe(true)
  })

  it('moves focus to the new page title after navigating', async () => {
    healthz(200, { status: 'ok' })
    const { router } = await mountLayout()
    await router.push('/titled')
    await flushPromises()
    expect(document.activeElement?.tagName).toBe('H1')
  })

  it('shows the group and the page inside it in the breadcrumb', async () => {
    healthz(200, { status: 'ok' })
    shellGroup.value = { id: 12, title: '深夜食堂', actions: [] }
    const { wrapper } = await mountLayout('/groups/12/kv')
    const links = wrapper.findAll('.crumb a')
    expect(links.map((a) => [a.text(), a.attributes('href')])).toEqual([
      ['我的群', '/groups'],
      ['深夜食堂', '/groups/12'],
    ])
    expect(wrapper.get('[data-testid="crumb-tail"]').text()).toBe('群KV库')
  })

  it('leads back to All groups when the group was opened from there', async () => {
    healthz(200, { status: 'ok' })
    const { wrapper, router } = await mountLayout('/root/groups')
    shellGroup.value = { id: 12, title: '深夜食堂', actions: [] }
    await router.push('/groups/12/kv')
    await flushPromises()
    expect(wrapper.get('.crumb a').attributes('href')).toBe('/root/groups')
    expect(wrapper.get('.nav-link[aria-current="page"]').text()).toContain('全部群')
  })

  it('marks the current page in the sidebar and breadcrumb', async () => {
    healthz(200, { status: 'ok' })
    const { wrapper } = await mountLayout()
    const current = wrapper.get('.nav-link[aria-current="page"]')
    expect(current.text()).toContain('用户设备')
    expect(wrapper.get('.crumb b').text()).toBe('用户设备')
    expect(wrapper.get('[data-testid="root-tag"]').text()).toBe('Root')
  })

  it('shows the real health status', async () => {
    healthz(200, { status: 'ok' })
    const { wrapper } = await mountLayout()
    expect(wrapper.get('[data-testid="health"]').text()).toContain('运行正常')
  })

  it('names the failed components when unhealthy', async () => {
    healthz(503, { status: 'unavailable', failed: ['valkey'] })
    const { wrapper } = await mountLayout()
    expect(wrapper.get('[data-testid="health"]').text()).toContain('valkey 不可用')
  })

  it('shows the build and the project link, and offers a reload once the served front end changes', async () => {
    const entry = document.createElement('script')
    entry.type = 'module'
    entry.setAttribute('src', '/assets/index-aaa.js')
    document.head.append(entry)
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url === '/healthz'
            ? new Response(JSON.stringify({ status: 'ok' }))
            : new Response('<html><head><script type="module" src="/assets/index-bbb.js"></script></head></html>'),
        ),
      ),
    )
    try {
      const { wrapper } = await mountLayout()
      expect(wrapper.get('[data-testid="build-label"]').text()).toBe('dev')
      expect(wrapper.get('[data-testid="project-link"]').attributes('href')).toBe('https://github.com/madousho-ai/madoumaki')
      expect(wrapper.get('[data-testid="outdated"]').text()).toContain('服务已更新')
    } finally {
      entry.remove()
    }
  })

  it('shows no status when health cannot be read', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('offline')))
    const { wrapper } = await mountLayout()
    expect(wrapper.find('[data-testid="health"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('运行正常')
  })

  it('opens the command palette with Ctrl+K and navigates with the keyboard', async () => {
    healthz(200, { status: 'ok' })
    const { router } = await mountLayout()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
    await flushPromises()
    const input = document.querySelector<HTMLInputElement>('[data-testid="command-palette"] input')
    expect(input).not.toBeNull()
    input!.value = '首页'
    input!.dispatchEvent(new Event('input'))
    await flushPromises()
    const rows = document.querySelectorAll('[data-testid="command-palette"] [role="option"]')
    expect(rows).toHaveLength(1)
    input!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }))
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/')
  })

  it('says so when no page matches', async () => {
    healthz(200, { status: 'ok' })
    await mountLayout()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
    await flushPromises()
    const input = document.querySelector<HTMLInputElement>('[data-testid="command-palette"] input')!
    input.value = 'zzz'
    input.dispatchEvent(new Event('input'))
    await flushPromises()
    expect(document.querySelector('[data-testid="command-palette"]')?.textContent).toContain('没有匹配的页面')
  })

  it('shows the Root navigation group only to Root', async () => {
    healthz(200, { status: 'ok' })
    const { wrapper } = await mountLayout()
    expect(wrapper.find('a[href="/root/groups"]').exists()).toBe(true)
    expect(wrapper.find('a[href="/root/access"]').exists()).toBe(true)
    wrapper.unmount()
    useAuthStore().me = { telegram_id: 2, display_name: 'bob', is_root: false, scope: 'full' }
    const { wrapper: plain } = await mountLayout()
    expect(plain.find('a[href="/root/groups"]').exists()).toBe(false)
    expect(plain.find('a[href="/root/access"]').exists()).toBe(false)
    expect(plain.find('a[href="/groups"]').exists()).toBe(true)
  })

  it('keeps only My bots and devices in the navigation and the command palette for a bots-only user', async () => {
    healthz(200, { status: 'ok' })
    useAuthStore().me = { telegram_id: 3, display_name: 'carol', is_root: false, scope: 'bots' }
    const { wrapper } = await mountLayout('/my/bots')
    expect(wrapper.findAll('.nav-link').map((a) => a.attributes('href'))).toEqual(['/my/bots', '/devices', 'https://github.com/madousho-ai/madoumaki'])
    expect(wrapper.get('.nav-link[aria-current="page"]').text()).toContain('我的 Bot')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
    await flushPromises()
    const rows = Array.from(document.querySelectorAll('[data-testid="command-palette"] [role="option"] .path')).map((r) => r.textContent)
    expect(rows).toEqual(['/my/bots', '/devices'])
  })

  it('marks My groups while inside a group', async () => {
    healthz(200, { status: 'ok' })
    const { wrapper } = await mountLayout('/groups/12')
    expect(wrapper.get('.nav-link[aria-current="page"]').text()).toContain('我的群')
    expect(wrapper.get('.crumb b').text()).toBe('我的群')
  })

  it('puts the name a page sets after the section in the breadcrumb, and drops it on leaving', async () => {
    healthz(200, { status: 'ok' })
    const { wrapper, router } = await mountLayout('/groups/12/named')
    expect(wrapper.get('.crumb a').attributes('href')).toBe('/groups')
    expect(wrapper.get('.crumb a').text()).toBe('我的群')
    expect(wrapper.get('[data-testid="crumb-tail"]').text()).toBe('深夜食堂')
    await router.push('/devices')
    await flushPromises()
    expect(wrapper.find('[data-testid="crumb-tail"]').exists()).toBe(false)
    expect(wrapper.get('.crumb b').text()).toBe('用户设备')
  })

  it('shows service unavailable with retry instead of the page when login status is unknown', async () => {
    healthz(200, { status: 'ok' })
    const auth = useAuthStore()
    auth.status = 'unavailable'
    const { wrapper } = await mountLayout()
    expect(wrapper.get('[data-testid="unavailable"]').text()).toContain('服务暂不可用')
    expect(wrapper.find('[data-testid="page"]').exists()).toBe(false)
    api.getMe.mockResolvedValueOnce({ data: auth.me, response: new Response(null, { status: 200 }) })
    await wrapper.get('[data-testid="retry"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="unavailable"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="page"]').exists()).toBe(true)
  })

  it('goes to the login page when the retry finds the session gone', async () => {
    healthz(200, { status: 'ok' })
    useAuthStore().status = 'unavailable'
    const { wrapper, router } = await mountLayout()
    api.getMe.mockResolvedValueOnce({ data: undefined, error: {}, response: new Response(null, { status: 401 }) })
    await wrapper.get('[data-testid="retry"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/login')
    expect(router.currentRoute.value.query.next).toBe('/devices')
  })
})
