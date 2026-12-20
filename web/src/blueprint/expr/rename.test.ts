import { describe, expect, it } from 'vitest'
import { renameRef } from './rename'

describe('renameRef', () => {
  it.each([
    ['d1.money.prob >= 0.5', 'jev.money.prob >= 0.5'],
    ['d1.d1.prob >= 0.5 and d1 != nil', 'jev.d1.prob >= 0.5 and jev != nil'],
    ['d2.kind.answer == "d1"', 'd2.kind.answer == "d1"'],
    ['d10.money.prob >= 0.5', 'd10.money.prob >= 0.5'],
  ])('renames d1 to jev in %s', (expr, want) => {
    expect(renameRef(expr, 'd1', 'jev')).toBe(want)
  })

  it('keeps field names that contain the old name and the spacing around it', () => {
    expect(renameRef('d1.d1x.prob>=0.5 &&  d1 . money.answer == "yes"', 'd1', 'jev')).toBe('jev.d1x.prob>=0.5 &&  jev . money.answer == "yes"')
  })

  it('counts positions in UTF-16 code units around characters outside the basic plane', () => {
    expect(renameRef('d1.𠀀.prob >= 0.5 or d1.广告.prob > 0', 'd1', 'jev')).toBe('jev.𠀀.prob >= 0.5 or jev.广告.prob > 0')
  })

  it('follows an intermediate name, empty or not valid', () => {
    expect(renameRef('d1.money.prob >= 0.5', 'd1', '')).toBe('.money.prob >= 0.5')
    expect(renameRef('d1.money.prob >= 0.5', 'd1', '1a')).toBe('1a.money.prob >= 0.5')
  })

  it('does not replace anything when the old name is empty', () => {
    expect(renameRef('d1.money.prob >= 0.5', '', 'jev')).toBe('d1.money.prob >= 0.5')
    expect(renameRef('', '', 'jev')).toBe('')
  })
})
