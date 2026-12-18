import { createI18n } from 'vue-i18n'
import zhCN from './zh-CN'
import en from './en'

export type Locale = 'zh-CN' | 'en'
export type MessageSchema = typeof en

const STORAGE_KEY = 'rg.locale'

export function detectLocale(): Locale {
  const stored = localStorage.getItem(STORAGE_KEY)
  if (stored === 'zh-CN' || stored === 'en') return stored
  const first = navigator.languages?.[0] ?? ''
  return first.toLowerCase().startsWith('zh') ? 'zh-CN' : 'en'
}

const initial = detectLocale()

export const i18n = createI18n<[MessageSchema], Locale, false>({
  legacy: false,
  locale: initial,
  fallbackLocale: 'en',
  messages: { 'zh-CN': zhCN, en },
})

document.documentElement.lang = initial

export function setLocale(l: Locale) {
  i18n.global.locale.value = l
  document.documentElement.lang = l
}
