export type TokenType = 'ident' | 'keyword' | 'string' | 'number' | 'operator' | 'punct' | 'hash' | 'invalid'

export interface Token {
  type: TokenType
  text: string
  from: number
  to: number
  open?: boolean
}

export const KEYWORDS: ReadonlySet<string> = new Set(['and', 'or', 'not', 'in', 'nil', 'true', 'false', 'let'])

const OPERATORS = ['?.', '??', '..', '==', '!=', '<=', '>=', '&&', '||', '**', '+', '-', '*', '/', '%', '^', '!', '<', '>', '=', '.', '?', ':', '|']
const PUNCT = new Set(['(', ')', '[', ']', '{', '}', ',', ';'])
const IDENT_START = /[\p{L}_$]/u
const IDENT_PART = /[\p{L}\p{N}\p{M}_$]/u
const SPACE = /\s/u
const NUMBER = /^(?:0[xX][0-9a-fA-F_]+|0[bB][01_]+|0[oO][0-7_]+|\d[\d_]*(?:\.\d[\d_]*)?(?:[eE][+-]?\d+)?)/

function charAt(text: string, i: number): string {
  const cp = text.codePointAt(i)
  if (cp === undefined) throw new RangeError(`no character at ${i}`)
  return String.fromCodePoint(cp)
}

function readString(text: string, start: number): { end: number; open: boolean } {
  const quote = text[start]
  let i = start + 1
  while (i < text.length) {
    const c = text[i]
    if (c === '\\' && quote !== '`') {
      i += 2
      continue
    }
    if (c === quote) return { end: i + 1, open: false }
    i++
  }
  return { end: text.length, open: true }
}

export function tokenize(text: string): Token[] {
  const out: Token[] = []
  let i = 0
  while (i < text.length) {
    const c = charAt(text, i)
    if (SPACE.test(c)) {
      i += c.length
      continue
    }
    const start = i
    if (c === '"' || c === "'" || c === '`') {
      const { end, open } = readString(text, start)
      i = Math.min(end, text.length)
      out.push({ type: 'string', text: text.slice(start, i), from: start, to: i, ...(open ? { open } : {}) })
      continue
    }
    if (IDENT_START.test(c)) {
      i += c.length
      while (i < text.length) {
        const d = charAt(text, i)
        if (!IDENT_PART.test(d)) break
        i += d.length
      }
      const word = text.slice(start, i)
      out.push({ type: KEYWORDS.has(word) ? 'keyword' : 'ident', text: word, from: start, to: i })
      continue
    }
    if (c >= '0' && c <= '9') {
      const m = NUMBER.exec(text.slice(start))
      if (!m) throw new Error(`no number at ${start}`)
      i += m[0].length
      out.push({ type: 'number', text: m[0], from: start, to: i })
      continue
    }
    if (c === '#') {
      i++
      out.push({ type: 'hash', text: c, from: start, to: i })
      continue
    }
    if (PUNCT.has(c)) {
      i++
      out.push({ type: 'punct', text: c, from: start, to: i })
      continue
    }
    const op = OPERATORS.find((o) => text.startsWith(o, start))
    if (op) {
      i += op.length
      out.push({ type: 'operator', text: op, from: start, to: i })
      continue
    }
    i += c.length
    out.push({ type: 'invalid', text: c, from: start, to: i })
  }
  return out
}
