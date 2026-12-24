import { describe, expect, it } from 'vitest'
import zhCN from './zh-CN'
import en from './en'

const sources = {
  ...import.meta.glob<string>(['../**/*.vue'], { query: '?raw', import: 'default', eager: true }),
  ...import.meta.glob<string>(['../**/*.ts', '!../**/*.test.ts', '!../api/gen/**', '!./**'], { query: '?raw', import: 'default', eager: true }),
}

const LITERAL = /(?<![\w.])\$?t\(\s*'([A-Za-z]\w*(?:\.\w+)+)'/g

function lookup(messages: object, key: string): unknown {
  return key.split('.').reduce<unknown>((at, part) => (at && typeof at === 'object' ? (at as Record<string, unknown>)[part] : undefined), messages)
}

describe('i18n keys used in the code', () => {
  const used = new Map<string, string>()
  for (const [file, text] of Object.entries(sources)) {
    for (const m of text.matchAll(LITERAL)) if (!used.has(m[1])) used.set(m[1], file)
  }

  it('finds the keys written as literals', () => {
    expect(used.size).toBeGreaterThan(500)
    expect(used.get('serviceBot.pickHint')).toContain('ServiceBotPicker.vue')
    expect(used.get('serviceBot.mainBotNote')).toContain('MainBotStrip.vue')
  })

  it('has every literal key as text in both locales', () => {
    const missing = [...used].filter(([key]) => typeof lookup(zhCN, key) !== 'string' || typeof lookup(en, key) !== 'string').map(([key, file]) => `${key} (${file})`)
    expect(missing).toEqual([])
  })
})
