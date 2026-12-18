import { describe, expect, it } from 'vitest'
import { applyTokens, mix, themeOverrides, tokens } from './tokens'

describe('theme tokens', () => {
  it('defines the same variables for both themes', () => {
    expect(Object.keys(tokens.light).sort()).toEqual(Object.keys(tokens.dark).sort())
  })

  it('mixes like color-mix in srgb', () => {
    expect(mix('#ffffff', '#000000', 50)).toBe('#808080')
    expect(mix('#7d421d', '#fdf7e9', 100)).toBe('#7d421d')
  })

  it.each(['light', 'dark'] as const)('maps %s tokens onto Naive UI', (name) => {
    const t = tokens[name]
    const o = themeOverrides(name)
    expect(o.common?.primaryColor).toBe(t.accent)
    expect(o.common?.bodyColor).toBe(t.bg)
    expect(o.common?.cardColor).toBe(t.surface)
    expect(o.common?.textColor1).toBe(t.ink)
    expect(o.Button?.colorPrimary).toBe(t.fill)
    expect(o.Button?.textColorPrimary).toBe(t['on-accent'])
  })

  it('writes variables, data-theme and color-scheme on the root element', () => {
    applyTokens('light')
    const root = document.documentElement
    expect(root.dataset.theme).toBe('light')
    expect(root.style.colorScheme).toBe('light')
    expect(root.style.getPropertyValue('--bg')).toBe(tokens.light.bg)
    applyTokens('dark')
    expect(root.dataset.theme).toBe('dark')
    expect(root.style.getPropertyValue('--paper-grain')).toBe('none')
  })
})
