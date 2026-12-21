import { describe, expect, it } from 'vitest'
import { tokenCountToString } from './format'

describe('tokenCountToString', () => {
  it.each([
    [0, '0'],
    [999, '999'],
    [1000, '1k'],
    [1500, '1.5k'],
    [14675, '14.675k'],
    [123_456, '123.456k'],
    [999_999, '999.999k'],
    [1_234_567, '1.234M'],
    [999_999_600, '999.999M'],
    [3_210_000_000, '3.21B'],
    [1_234_567_890_000, '1,234.567B'],
  ])('formats %d as %s', (count, text) => {
    expect(tokenCountToString(count, 'en')).toBe(text)
  })

  it('uses the locale for separators', () => {
    expect(tokenCountToString(14675, 'de')).toBe('14,675k')
  })
})
