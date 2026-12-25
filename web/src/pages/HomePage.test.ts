import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { useAuthStore } from '../stores/auth'
import HomePage from './HomePage.vue'

const api = vi.hoisted(() => ({ getMe: vi.fn(), getBotStatus: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

function botStatus(canRead: boolean) {
  return { data: { username: 'madoumaki_bot', can_read_all_group_messages: canRead }, response: new Response(null, { status: 200 }) }
}

async function mountAs(isRoot: boolean, scope: 'full' | 'bots' = 'full') {
  const auth = useAuthStore()
  auth.me = { telegram_id: 1, display_name: 'alice', is_root: isRoot, scope }
  auth.loaded = true
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<div />' } }] })
  await router.push('/')
  const w = mount(HomePage, { global: { plugins: [i18n, router] } })
  await flushPromises()
  return w
}

describe('HomePage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'zh-CN'
    api.getBotStatus.mockReset()
    api.getBotStatus.mockResolvedValue(botStatus(true))
  })

  it('shows the Root text for Root users', async () => {
    const w = await mountAs(true)
    expect(w.get('[data-testid="welcome"]').text()).toContain('alice')
    expect(w.find('[data-testid="is-root"]').exists()).toBe(true)
  })

  it('shows a neutral empty state without Root text for non-Root users', async () => {
    const w = await mountAs(false)
    expect(w.get('[data-testid="welcome"]').text()).toContain('alice')
    expect(w.find('[data-testid="is-root"]').exists()).toBe(false)
    expect(w.text()).not.toContain('Root')
    expect(w.text()).not.toContain('没有权限')
  })

  it('offers entries to the workspace pages', async () => {
    const w = await mountAs(false)
    expect(w.findAll('[data-testid="home-entries"] a').map((a) => a.attributes('href'))).toEqual(['/groups', '/my/bots', '/devices'])
    expect(w.get('[data-testid="home-entries"]').text()).toContain('我的群')
  })

  it('offers only the pages a bots-only user can open', async () => {
    const w = await mountAs(false, 'bots')
    expect(w.findAll('[data-testid="home-entries"] a').map((a) => a.attributes('href'))).toEqual(['/my/bots', '/devices'])
  })

  it('puts the privacy warning below the page title', async () => {
    api.getBotStatus.mockResolvedValue(botStatus(false))
    const w = await mountAs(true)
    const html = w.html()
    expect(html.indexOf('data-testid="privacy-mode"')).toBeGreaterThan(html.indexOf('<h1'))
  })

  it('warns Root when the bot has privacy mode on', async () => {
    api.getBotStatus.mockResolvedValue(botStatus(false))
    const w = await mountAs(true)
    const notice = w.get('[data-testid="privacy-mode"]').text()
    expect(notice).toContain('主 Bot @madoumaki_bot')
    expect(notice).toContain('用本实例 Bot 的群')
    expect(notice).toContain('去 BotFather 关掉隐私模式后重新拉进群')
    expect(notice).toContain('我的 Bot')
    expect(notice).not.toContain('把 Bot 设为群管理员')
  })

  it('shows no privacy warning when the bot can read group messages', async () => {
    const w = await mountAs(true)
    expect(api.getBotStatus).toHaveBeenCalledTimes(1)
    expect(w.find('[data-testid="privacy-mode"]').exists()).toBe(false)
  })

  it('does not ask for the bot status for non-Root users', async () => {
    api.getBotStatus.mockResolvedValue(botStatus(false))
    const w = await mountAs(false)
    expect(api.getBotStatus).not.toHaveBeenCalled()
    expect(w.find('[data-testid="privacy-mode"]').exists()).toBe(false)
  })
})
