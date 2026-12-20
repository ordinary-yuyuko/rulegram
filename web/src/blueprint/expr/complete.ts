import type { Shape } from '../../api/gen/types.gen'
import { tokenize, type Token } from './tokenize'
import { segmentAt } from './segments'

export type Scope = Record<string, Shape>

export interface Candidate {
  label: string
  kind: Shape['kind']
  nullable?: boolean
}

export interface Completion {
  from: number
  to: number
  options: Candidate[]
  quote?: string
}

const COMPARE = new Set(['==', '!='])
const OPERAND_END = new Set(['ident', 'number', 'string', 'hash'])
const CLOSERS = new Set([')', ']', '}'])
const VALUE_WORDS = new Set(['nil', 'true', 'false'])

function isWord(t: Token | undefined): boolean {
  return t?.type === 'ident' || t?.type === 'keyword'
}

function pathEndingAt(ts: Token[], end: number): string[] | null {
  const path: string[] = []
  for (let i = end; ; i -= 2) {
    const t = ts[i]
    const dot = ts[i - 1]
    const member = dot?.text === '.'
    if (!t || !(member ? isWord(t) : t.type === 'ident')) return null
    path.unshift(t.text)
    if (!member) return path
  }
}

function resolve(scope: Scope, path: string[]): Shape | undefined {
  let shape: Shape | undefined = Object.hasOwn(scope, path[0]) ? scope[path[0]] : undefined
  for (const seg of path.slice(1)) {
    if (shape?.kind !== 'struct' || !shape.fields || !Object.hasOwn(shape.fields, seg)) return undefined
    shape = shape.fields[seg]
  }
  return shape
}

function candidates(fields: Record<string, Shape> | undefined): Candidate[] {
  return Object.entries(fields ?? {}).map(([label, s]) => ({ label, kind: s.kind, ...(s.nullable ? { nullable: true } : {}) }))
}

function comparedPathEnd(ts: Token[], str: number): number | null {
  const before = ts[str - 1]
  if (before && COMPARE.has(before.text)) return str - 2
  let j = str - 1
  while (ts[j]?.text === ',' && ts[j - 1]?.type === 'string' && !ts[j - 1].open) j -= 2
  if (ts[j]?.text === '[' && ts[j - 1]?.type === 'keyword' && ts[j - 1].text === 'in') return j - 2
  return null
}

function allowedValues(ts: Token[], str: number, scope: Scope): string[] | null {
  const end = comparedPathEnd(ts, str)
  const path = end === null ? null : pathEndingAt(ts, end)
  const shape = path ? resolve(scope, path) : undefined
  return shape?.kind === 'string' && shape.values?.length ? shape.values : null
}

function endsOperand(t: Token | undefined): boolean {
  if (!t) return false
  if (t.type === 'keyword') return VALUE_WORDS.has(t.text)
  return OPERAND_END.has(t.type) || CLOSERS.has(t.text)
}

export function complete(text: string, cursor: number, scope: Scope): Completion | null {
  const ts = tokenize(text.slice(0, cursor))
  const last = ts.at(-1)
  const touching = last && last.to === cursor ? last : undefined

  if (touching?.type === 'string') {
    if (!touching.open) return null
    const values = allowedValues(ts, ts.length - 1, scope)
    if (!values) return null
    return { from: touching.from + 1, to: cursor, options: values.map((label) => ({ label, kind: 'string' })), quote: touching.text[0] }
  }

  let word = ts.length
  let from = cursor
  if (touching && isWord(touching)) {
    word = ts.length - 1
    from = touching.from
  } else if (touching && touching.type !== 'operator' && touching.type !== 'punct') {
    return null
  }

  const prev = ts[word - 1]
  if (prev?.text === '.') {
    const path = pathEndingAt(ts, word - 2)
    const shape = path ? resolve(scope, path) : undefined
    if (shape?.kind !== 'struct') return null
    return { from, to: cursor, options: candidates(shape.fields) }
  }
  if (prev?.text === '?.' || endsOperand(prev)) return null
  return { from, to: cursor, options: candidates(scope) }
}

export function completeTemplate(text: string, cursor: number, scope: Scope): Completion | null {
  const seg = segmentAt(text, cursor)
  if (!seg) return null
  const r = complete(text.slice(seg.from, cursor), cursor - seg.from, scope)
  return r && { ...r, from: r.from + seg.from, to: r.to + seg.from }
}
