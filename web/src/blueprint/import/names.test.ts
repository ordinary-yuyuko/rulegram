import { describe, expect, it } from 'vitest'
import { freeName, NAME_MAX, suffixed } from './names'

describe('suffixed', () => {
  it('keeps the name as it is the first time and adds (n) after that', () => {
    expect(suffixed('later', 1)).toBe('later')
    expect(suffixed('later', 2)).toBe('later (2)')
    expect(suffixed('later', 13)).toBe('later (13)')
  })

  it('shortens the original name so the suffix fits in the limit, counting characters', () => {
    const long = '蓝'.repeat(NAME_MAX)
    expect(suffixed(long, 1)).toBe(long)
    expect(suffixed(long, 2)).toBe(`${'蓝'.repeat(NAME_MAX - 4)} (2)`)
    expect(Array.from(suffixed(long, 10)).length).toBe(NAME_MAX)
    expect(suffixed('a'.repeat(40), 1)).toBe('a'.repeat(NAME_MAX))
  })
})

describe('freeName', () => {
  it('finds the first name that is not taken', () => {
    expect(freeName('later', ['默认'])).toEqual({ name: 'later', n: 1 })
    expect(freeName('later', ['later'])).toEqual({ name: 'later (2)', n: 2 })
    expect(freeName('later', ['later', 'later (2)'])).toEqual({ name: 'later (3)', n: 3 })
  })

  it('starts from a later suffix when asked', () => {
    expect(freeName('later', ['later'], 3)).toEqual({ name: 'later (3)', n: 3 })
  })
})
