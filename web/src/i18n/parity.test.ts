import { describe, expect, it } from 'vitest'
import zhCN from './zh-CN'
import en from './en'
import { i18n } from './index'

function flatten(obj: object, prefix = ''): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const [k, v] of Object.entries(obj)) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object') Object.assign(out, flatten(v, key))
    else out[key] = v
  }
  return out
}

describe('i18n parity', () => {
  const zh = flatten(zhCN)
  const e = flatten(en)

  it('zh-CN and en have the same keys', () => {
    expect(Object.keys(e).sort()).toEqual(Object.keys(zh).sort())
  })

  it('has no empty strings', () => {
    for (const [key, v] of [...Object.entries(zh), ...Object.entries(e)]) {
      expect(typeof v, key).toBe('string')
      expect((v as string).trim(), key).not.toBe('')
    }
  })

  it('has no text that vue-i18n reads as HTML', () => {
    const html = /<\/?[\w\s="/.':;#-/]+>/
    for (const [key, v] of [...Object.entries(zh), ...Object.entries(e)]) {
      expect(html.test(v as string), key).toBe(false)
    }
  })

  it('still shows the angle brackets written as literals', () => {
    expect(i18n.global.t('groupKV.notes.keyNames', {}, { locale: 'zh-CN' })).toContain('<用途>:<对象>:<ID>')
    expect(i18n.global.t('groupKV.notes.keyNames', {}, { locale: 'en' })).toContain('<purpose>:<object>:<ID>')
    expect(i18n.global.t('blueprintEditor.action.note.plain', {}, { locale: 'zh-CN' })).toContain('*、_、<b> 原样显示')
    expect(i18n.global.t('blueprintEditor.action.note.plain', {}, { locale: 'en' })).toContain('*, _ and <b> show')
  })
})
