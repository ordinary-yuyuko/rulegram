import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { defineComponent, h } from 'vue'
import { useCrumbTail } from '../composables/crumb'
import { i18n } from '../i18n'
import { useAuthStore } from '../stores/auth'
import AdminLayout from './AdminLayout.vue'

const api = vi.hoisted(() => ({ getMe: vi.fn(), logout: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

const Page = { template: '<div data-testid="page" />' }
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
      vi.fn(async (url: string) =>
        url === '/healthz'
          ? new Response(JSON.stringify({ status: 'ok' }))
          : new Response('<html><head><script type="module" src="/assets/index-bbb.js"></script></head></html>'),
      ),
    )
    try {
      const { wrapper } = await mountLayout()
      expect(wrapper.get('[data-testid="build-label"]').text()).toBe('dev')
      expect(wrapper.get('[data-testid="project-link"]').attributes('href')).toBe('https://github.com/madousho-ai/rulegram')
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
    expect(wrapper.findAll('.nav-link').map((a) => a.attributes('href'))).toEqual(['/my/bots', '/devices'])
    expect(wrapper.get('.nav-link[aria-current="page"]').text()).toContain('我的 bot')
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
