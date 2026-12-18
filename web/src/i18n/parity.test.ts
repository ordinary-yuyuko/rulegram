import { describe, expect, it } from 'vitest'
import zhCN from './zh-CN'
import en from './en'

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
})
