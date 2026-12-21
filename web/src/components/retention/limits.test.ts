import { beforeEach, describe, expect, it } from 'vitest'
import { i18n } from '../../i18n'
import { draftOf, fromInput, limitText, summaryText, toInput, valueOf } from './limits'

const t = (key: string, named?: Record<string, unknown>) => i18n.global.t(key, named ?? {})

describe('retention limits', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('shows null as unlimited and a number as itself', () => {
    expect(limitText(t, null)).toBe('Unlimited')
    expect(limitText(t, 10000)).toBe('10000')
    i18n.global.locale.value = 'zh-CN'
    expect(limitText(t, null)).toBe('不限')
  })

  it('turns an empty input into null and back', () => {
    expect(fromInput('')).toBeNull()
    expect(fromInput('   ')).toBeNull()
    expect(toInput(null)).toBe('')
  })

  it('keeps a number the same both ways', () => {
    for (const n of [1, 90, 10000, 10000000]) {
      expect(fromInput(toInput(n))).toBe(n)
    }
    expect(fromInput(' 35 ')).toBe(35)
  })

  it('does not take what is not a whole number', () => {
    for (const s of ['x', '1.5', '-1', '1e3']) expect(fromInput(s)).toBeNaN()
  })

  it('keeps the unlimited switch apart from the number', () => {
    expect(draftOf(null)).toEqual({ unlimited: true, value: '' })
    expect(draftOf(90)).toEqual({ unlimited: false, value: '90' })
    expect(valueOf({ unlimited: true, value: '90' })).toBeNull()
    expect(valueOf({ unlimited: false, value: '90' })).toBe(90)
    expect(valueOf(draftOf(10000))).toBe(10000)
  })

  it('says how long the records are kept', () => {
    expect(summaryText(t, { records: 10000, days: 90 })).toContain('10000')
    expect(summaryText(t, { records: 10000, days: 90 })).toContain('90 days')
    expect(summaryText(t, { records: null, days: 90 })).toContain('unlimited')
    expect(summaryText(t, { records: null, days: null })).toContain('not deleted automatically')
    i18n.global.locale.value = 'zh-CN'
    expect(summaryText(t, { records: 10000, days: 90 })).toBe('本群的执行记录和动作日志最多留 10000 条、90 天')
    expect(summaryText(t, { records: null, days: 90 })).toBe('本群的执行记录和动作日志最多留 90 天，条数不限')
    expect(summaryText(t, { records: 500, days: null })).toBe('本群的执行记录和动作日志最多留 500 条，天数不限')
    expect(summaryText(t, { records: null, days: null })).toBe('本群的执行记录和动作日志不自动删除')
  })
})
