import { describe, expect, it } from 'vitest'

const COLOR = /#[0-9a-fA-F]{3}(?:[0-9a-fA-F]{3})?\b|\b(?:rgba?|hsla?)\(/g
const ALLOWED: Record<string, string[]> = {
  './pages/LoginPage.vue': ['#000', '#fff'],
}

const sources = import.meta.glob<string>(['./**/*.vue', './**/*.ts', '!./**/*.test.ts'], {
  query: '?raw',
  import: 'default',
  eager: true,
})

describe('theme colors', () => {
  it('scans the source files', () => {
    expect(Object.keys(sources)).toContain('./pages/LoginPage.vue')
    expect(Object.keys(sources)).toContain('./App.vue')
  })

  it('uses only theme-provided colors in web/src', () => {
    const offenders: string[] = []
    for (const [file, text] of Object.entries(sources)) {
      const allowed = ALLOWED[file] ?? []
      for (const m of text.matchAll(COLOR)) {
        if (!allowed.includes(m[0])) offenders.push(`${file}: ${m[0]}`)
      }
    }
    expect(offenders).toEqual([])
  })
})
