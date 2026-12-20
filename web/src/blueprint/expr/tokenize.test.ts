import { describe, expect, it } from 'vitest'
import { tokenize, type Token } from './tokenize'

const brief = (ts: Token[]) => ts.map((t) => [t.type, t.text, t.from, t.to])

describe('tokenize', () => {
  it('splits identifiers, numbers and operators with their positions', () => {
    expect(brief(tokenize('d1.money.prob >= 0.5'))).toEqual([
      ['ident', 'd1', 0, 2],
      ['operator', '.', 2, 3],
      ['ident', 'money', 3, 8],
      ['operator', '.', 8, 9],
      ['ident', 'prob', 9, 13],
      ['operator', '>=', 14, 16],
      ['number', '0.5', 17, 20],
    ])
  })

  it('reads strings with escapes as one token and marks an unclosed one', () => {
    expect(brief(tokenize(String.raw`x == "a\"b" + 'c\'d'`))).toEqual([
      ['ident', 'x', 0, 1],
      ['operator', '==', 2, 4],
      ['string', String.raw`"a\"b"`, 5, 11],
      ['operator', '+', 12, 13],
      ['string', String.raw`'c\'d'`, 14, 20],
    ])
    const open = tokenize('d1.kind.answer == "ye')
    expect(open.at(-1)).toEqual({ type: 'string', text: '"ye', from: 18, to: 21, open: true })
    expect(tokenize('"d1"')[0].open).toBeUndefined()
  })

  it('reads integers, decimals, exponents and a range between numbers', () => {
    expect(brief(tokenize('1 0.25 1e3 1_000 0x1F 1..3'))).toEqual([
      ['number', '1', 0, 1],
      ['number', '0.25', 2, 6],
      ['number', '1e3', 7, 10],
      ['number', '1_000', 11, 16],
      ['number', '0x1F', 17, 21],
      ['number', '1', 22, 23],
      ['operator', '..', 23, 25],
      ['number', '3', 25, 26],
    ])
  })

  it('knows the eight keywords and nothing else as keywords', () => {
    const words = ['and', 'or', 'not', 'in', 'nil', 'true', 'false', 'let']
    expect(tokenize(words.join(' ')).map((t) => t.type)).toEqual(words.map(() => 'keyword'))
    expect(tokenize('count android lets').map((t) => t.type)).toEqual(['ident', 'ident', 'ident'])
  })

  it('tells operators, brackets and # apart', () => {
    expect(brief(tokenize('count([a, b], # > 0) && !c ?? d?.e || f != g'))).toEqual([
      ['ident', 'count', 0, 5],
      ['punct', '(', 5, 6],
      ['punct', '[', 6, 7],
      ['ident', 'a', 7, 8],
      ['punct', ',', 8, 9],
      ['ident', 'b', 10, 11],
      ['punct', ']', 11, 12],
      ['punct', ',', 12, 13],
      ['hash', '#', 14, 15],
      ['operator', '>', 16, 17],
      ['number', '0', 18, 19],
      ['punct', ')', 19, 20],
      ['operator', '&&', 21, 23],
      ['operator', '!', 24, 25],
      ['ident', 'c', 25, 26],
      ['operator', '??', 27, 29],
      ['ident', 'd', 30, 31],
      ['operator', '?.', 31, 33],
      ['ident', 'e', 33, 34],
      ['operator', '||', 35, 37],
      ['ident', 'f', 38, 39],
      ['operator', '!=', 40, 42],
      ['ident', 'g', 43, 44],
    ])
  })

  it('reads Chinese and characters outside the basic plane as identifiers, counting UTF-16 code units', () => {
    expect(brief(tokenize('d1.广告.prob'))).toEqual([
      ['ident', 'd1', 0, 2],
      ['operator', '.', 2, 3],
      ['ident', '广告', 3, 5],
      ['operator', '.', 5, 6],
      ['ident', 'prob', 6, 10],
    ])
    expect(brief(tokenize('d1.𠀀.prb >= 0.5'))).toEqual([
      ['ident', 'd1', 0, 2],
      ['operator', '.', 2, 3],
      ['ident', '𠀀', 3, 5],
      ['operator', '.', 5, 6],
      ['ident', 'prb', 6, 9],
      ['operator', '>=', 10, 12],
      ['number', '0.5', 13, 16],
    ])
    expect(brief(tokenize('a𠀀b'))).toEqual([['ident', 'a𠀀b', 0, 4]])
  })

  it('keeps going past a character it does not know', () => {
    expect(brief(tokenize('a @ b'))).toEqual([
      ['ident', 'a', 0, 1],
      ['invalid', '@', 2, 3],
      ['ident', 'b', 4, 5],
    ])
  })
})
