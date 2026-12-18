import { beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { vi } from 'vitest'
import { i18n } from '../i18n'
import { useAuthStore } from '../stores/auth'
import HomePage from './HomePage.vue'

vi.mock('../api/gen/sdk.gen', () => ({ getMe: vi.fn() }))

function mountAs(isRoot: boolean) {
  const auth = useAuthStore()
  auth.me = { telegram_id: 1, display_name: 'alice', is_root: isRoot }
  auth.loaded = true
  return mount(HomePage, { global: { plugins: [i18n] } })
}

describe('HomePage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'zh-CN'
  })

  it('shows the Root text for Root users', () => {
    const w = mountAs(true)
    expect(w.get('[data-testid="welcome"]').text()).toContain('alice')
    expect(w.find('[data-testid="is-root"]').exists()).toBe(true)
    expect(w.text()).toContain('这里暂时还没有内容')
  })

  it('shows a neutral empty state without Root text for non-Root users', () => {
    const w = mountAs(false)
    expect(w.get('[data-testid="welcome"]').text()).toContain('alice')
    expect(w.find('[data-testid="is-root"]').exists()).toBe(false)
    expect(w.text()).not.toContain('Root')
    expect(w.text()).toContain('这里暂时还没有内容')
    expect(w.text()).not.toContain('没有权限')
  })
})
