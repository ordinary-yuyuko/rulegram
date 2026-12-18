import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { i18n } from '../i18n'
import { usePrefsStore } from './prefs'

function stubMatchMedia(dark: boolean) {
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      matches: query.includes('dark') ? dark : !dark,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  )
}

function freshStore() {
  setActivePinia(createPinia())
  return usePrefsStore()
}

describe('prefs store', () => {
  beforeEach(() => {
    localStorage.clear()
    stubMatchMedia(false)
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it.each([
    [['zh-CN'], 'zh-CN'],
    [['zh-TW', 'en'], 'zh-CN'],
    [['fr', 'zh-CN'], 'en'],
    [['en-US'], 'en'],
  ])('picks locale from navigator.languages %j', (languages, expected) => {
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages)
    const prefs = freshStore()
    expect(prefs.locale).toBe(expected)
    expect(i18n.global.locale.value).toBe(expected)
  })

  it('persists locale across a reload', async () => {
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['fr'])
    const prefs = freshStore()
    prefs.setLocale('zh-CN')
    expect(localStorage.getItem('rg.locale')).toBe('zh-CN')
    const reloaded = freshStore()
    expect(reloaded.locale).toBe('zh-CN')
    expect(i18n.global.locale.value).toBe('zh-CN')
  })

  it('defaults theme to system and follows matchMedia', () => {
    stubMatchMedia(true)
    const prefs = freshStore()
    expect(prefs.themePref).toBe('system')
    expect(prefs.effectiveTheme).toBe('dark')

    stubMatchMedia(false)
    expect(freshStore().effectiveTheme).toBe('light')
  })

  it('writes rg.theme when switching to dark', () => {
    const prefs = freshStore()
    prefs.setThemePref('dark')
    expect(localStorage.getItem('rg.theme')).toBe('dark')
    expect(prefs.effectiveTheme).toBe('dark')
    expect(freshStore().themePref).toBe('dark')
  })
})
