import { computed, ref, watch } from 'vue'
import { defineStore } from 'pinia'
import { useOsTheme } from 'naive-ui'
import { detectLocale, setLocale, type Locale } from '../i18n'

export type ThemePref = 'light' | 'dark' | 'system'

const LOCALE_KEY = 'rg.locale'
const THEME_KEY = 'rg.theme'

function readThemePref(): ThemePref {
  const v = localStorage.getItem(THEME_KEY)
  return v === 'light' || v === 'dark' ? v : 'system'
}

export const usePrefsStore = defineStore('prefs', () => {
  const locale = ref<Locale>(detectLocale())
  const themePref = ref<ThemePref>(readThemePref())
  const osTheme = useOsTheme()

  const effectiveTheme = computed<'light' | 'dark'>(() => {
    if (themePref.value !== 'system') return themePref.value
    return osTheme.value === 'dark' ? 'dark' : 'light'
  })

  setLocale(locale.value)
  watch(locale, (l) => { setLocale(l); })

  function setLocalePref(l: Locale) {
    locale.value = l
    localStorage.setItem(LOCALE_KEY, l)
  }

  function setThemePref(p: ThemePref) {
    themePref.value = p
    localStorage.setItem(THEME_KEY, p)
  }

  return { locale, themePref, effectiveTheme, setLocale: setLocalePref, setThemePref }
})
