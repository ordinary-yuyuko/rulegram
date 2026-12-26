import { useI18n } from 'vue-i18n'
import type { Answer, ExprIssue, Graph, KvResult, Read, Step, Trace } from '../api/gen/types.gen'
import { useIssueText } from './text'
import type { KVOp } from './config'
import { isKVOp, KV_OPS, type KVTextField } from './kvOps'
import { hasRefInput, isExec, kindPorts, type NodePorts, type PortSpec, type PortTable } from './ports'

export function formatMs(ms: number): string {
  if (ms < 1000) return `${Math.max(0, Math.round(ms))} ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(ms < 10_000 ? 2 : 1)} s`
  const s = Math.round(ms / 1000)
  return `${Math.floor(s / 60)} m ${s % 60} s`
}

export function percent(p: number): string {
  return `${Math.round(p * 100)}%`
}

export interface AnswerRow {
  key: string
  pct: number
  picked: boolean
}

// 是 / 否题只给 P(是)，否的那一行要用 100 减去取整后的是，两行加起来才是 100%
export function answerRows(a: Answer, declared: string[] = []): AnswerRow[] {
  if (a.probability !== undefined) {
    const yes = Math.round(a.probability * 100)
    return [
      { key: 'yes', pct: yes, picked: !a.uncertain && a.yes === true },
      { key: 'no', pct: 100 - yes, picked: !a.uncertain && a.yes === false },
    ]
  }
  const probs = a.probabilities
  if (!probs) return []
  const keys = Object.keys(probs)
  const byP = (x: string, y: string) => probs[y] - probs[x]
  const order = declared.length ? [...declared.filter((k) => keys.includes(k)), ...keys.filter((k) => !declared.includes(k)).sort(byP)] : [...keys].sort(byP)
  return order.map((k) => ({ key: k, pct: Math.round(probs[k] * 100), picked: !a.uncertain && k === a.choice }))
}

// 当时的图里可能有现在已经不存在的端口，所以端口表要把图里实际连过的线和走过的端口也算进去
export function tracePorts(base: PortTable, graph: Graph | null | undefined, trace: Trace): Map<string, NodePorts> {
  const source = graph?.nodes?.find((n) => n.kind === 'event_source')
  const event = (source?.config as { event?: string } | undefined)?.event ?? trace.event
  const kinds = new Map<string, NodePorts>()
  const entry = (kind: string) => {
    let e = kinds.get(kind)
    if (!e) {
      const b = kindPorts(base, kind, event)
      e = { inputs: [...b.inputs], outputs: [...b.outputs] }
      kinds.set(kind, e)
    }
    return e
  }
  const add = (list: PortSpec[], port: PortSpec) => {
    if (!list.some((p) => p.name === port.name)) list.push(port)
  }
  for (const k of base.kinds.keys()) entry(k)
  const nodes = graph?.nodes ?? []
  const kindOf = new Map(nodes.map((n) => [n.id ?? '', n.kind as string]))
  const own = new Map<string, PortSpec[]>()
  for (const e of graph?.edges ?? []) {
    const from = kindOf.get(e.from.node)
    const to = kindOf.get(e.to.node)
    if (from) add(entry(from).outputs, { name: e.from.port, kind: 'exec_out' })
    const out = from ? entry(from).outputs.find((p) => p.name === e.from.port) : undefined
    const data = !!out && !isExec(out)
    if (!to) continue
    const port: PortSpec = data ? { name: e.to.port, kind: 'data_in', type: out.type } : { name: e.to.port, kind: 'exec_in' }
    if (hasRefInput(to) && data) {
      const list = own.get(e.to.node) ?? []
      add(list, port)
      own.set(e.to.node, list)
    } else {
      add(entry(to).inputs, port)
    }
  }
  for (const s of trace.steps ?? []) if (s.port) add(entry(s.kind).outputs, { name: s.port, kind: 'exec_out' })
  const out = new Map<string, NodePorts>()
  for (const n of nodes) {
    const k = entry(n.kind)
    const extra = own.get(n.id ?? '')
    out.set(n.id ?? '', extra ? { inputs: [...k.inputs, ...extra], outputs: k.outputs } : k)
  }
  return out
}

export interface ExprPart {
  text: string
  mark: boolean
}

export function exprParts(expr: string, issue: Pick<ExprIssue, 'from' | 'to'> | null | undefined): ExprPart[] {
  if (!issue) return [{ text: expr, mark: false }]
  const from = Math.max(0, Math.min(issue.from, expr.length))
  const to = Math.max(from, Math.min(issue.to, expr.length))
  return [
    { text: expr.slice(0, from), mark: false },
    { text: expr.slice(from, to), mark: true },
    { text: expr.slice(to), mark: false },
  ].filter((p) => p.text !== '')
}

export interface ReadShown {
  kind: 'nil' | 'nilAt' | 'present' | 'value'
  text: string
}

export function readShown(r: Read): ReadShown {
  if (r.nil) return r.nil_at ? { kind: 'nilAt', text: r.nil_at } : { kind: 'nil', text: '' }
  if (r.value === undefined) return { kind: 'present', text: '' }
  return { kind: 'value', text: JSON.stringify(r.value) }
}

export function walkedEdges(graph: Graph | null | undefined, steps: Step[]): Set<string> {
  const ids = new Set<string>()
  for (let i = 0; i + 1 < steps.length; i++) {
    const a = steps[i]
    const b = steps[i + 1]
    const e = (graph?.edges ?? []).find((x) => x.from.node === a.node_id && x.from.port === a.port && x.to.node === b.node_id)
    if (e) ids.add(e.id)
  }
  return ids
}

export function planned(s: Step): boolean {
  return s.status !== 'failed' && (s.action?.result === 'dry_run' || !!s.record?.would_record || s.stop === 'would_stop' || !!s.kv?.dry_run)
}

export function kvArg(a: string): string {
  return a === '' || /[\s"\\]/.test(a) ? `"${a.replace(/[\\"]/g, '\\$&')}"` : a
}

export interface KVStepLike {
  op?: unknown
  command?: unknown
  args?: unknown
}

export function kvOp(kv: KVStepLike): KVOp | null {
  return isKVOp(kv.op) ? kv.op : null
}

export function kvLine(kv: KVStepLike): string {
  if (Array.isArray(kv.args)) return [typeof kv.command === 'string' ? kv.command : '', ...kv.args.map((a) => kvArg(String(a)))].join(' ').trim()
  const args = (kv.args && typeof kv.args === 'object' ? kv.args : {}) as Record<string, unknown>
  const op = kvOp(kv)
  const fields: KVTextField[] = op ? [...KV_OPS[op].fields, ...(op === 'set' ? (['expires_in'] as const) : [])] : []
  return fields
    .map((f) => args[f])
    .filter((v): v is string => typeof v === 'string')
    .map(kvArg)
    .join(' ')
}

export function kvErrorField(error: ExprIssue | null | undefined): string {
   
  return error?.field || 'key'
}

export interface KVField {
  name: string
  text: string
}

const KV_FIELDS = ['value', 'exists', 'number', 'bool', 'ok'] as const

export function kvFields(r: KvResult | null | undefined): KVField[] {
  if (!r) return []
  return KV_FIELDS.filter((f) => r[f] !== undefined).map((f) => ({ name: f, text: JSON.stringify(r[f]) }))
}

export function failedStep(trace: Trace): Step | undefined {
  return (trace.steps ?? []).find((s) => s.status === 'failed')
}

export function useTraceText() {
  const i18n = useI18n()
  const { t } = i18n
  const te = (key: string) => i18n.te(key)
  const pick = (base: string, key: string | null | undefined, fallback?: string) =>
    key && te(`${base}.${key}`) ? t(`${base}.${key}`) : (fallback ?? key ?? t('common.unknown'))
  const category = (c: string) => pick('failure.category', c, t('failure.category.internal'))
  const reasonOf = (e: { category: string; reason: string }) => (e.category === 'expression' ? pick('graphError', e.reason, e.reason) : pick('failure.reason', e.reason, e.reason))
  const issueText = useIssueText()
  const exprIssue = (e: Pick<ExprIssue, 'code' | 'param' | 'detail'>) => (te(`graphError.${e.code}`) ? issueText.error(e) : e.detail || e.code)

  return {
    category,
    reason: reasonOf,
    failure: (e: { category: string; reason: string } | null | undefined) => (e ? `${category(e.category)} · ${reasonOf(e)}` : ''),
    stepFailure: (s: Step) => {
      if (!s.error) return ''
      const cond = s.error.category === 'expression' ? s.condition?.error : undefined
      return `${category(s.error.category)} · ${cond ? exprIssue(cond) : reasonOf(s.error)}`
    },
    exprIssue,
    attemptOutcome: (outcome: string, category: string) => (outcome === 'ok' ? t('trace.attempt.ok') : reasonOf({ category, reason: outcome })),
    attemptStop: (stop: string) => pick('trace.attempt.stop', stop),
    outcome: (o: string) => pick('trace.outcome', o),
    keptFor: (k: string) => pick('trace.keptFor', k),
    trigger: (k: string) => pick('trace.trigger', k),
    keyType: (k: string) => pick('trace.keyType', k),
    profileKind: (k: string) => pick('trace.profileKind', k),
    profileSource: (k: string) => pick('trace.profileSource', k),
    profileStatus: (status: string, kind?: string) =>
      status === 'not_found' && kind && te(`trace.profileNotFound.${kind}`) ? t(`trace.profileNotFound.${kind}`) : pick('trace.profileStatus', status),
    event: (e: string) => pick('blueprintTerms.event', e),
    kind: (k: string) => pick('blueprintTerms.kind', k),
    answer: (a: Answer) => {
      if (a.uncertain) return t('trace.answer.uncertain')
      if (a.yes !== undefined) return a.yes ? t('trace.answer.yes') : t('trace.answer.no')
      if (a.choice !== undefined) return a.choice
      return t('common.unknown')
    },
  }
}

export const RECORDED_TONE = 'tone-good'

export const LABELS_PER_RECORD = 10

export const PROFILE_TONE: Record<string, string> = {
  ok: 'tone-good',
  failed: 'tone-warning',
  over_budget: 'tone-warning',
  not_permitted: 'tone-warning',
}

export const KEPT_TONE: Record<string, string> = {
  failed: 'tone-red',
  debug: 'tone-warning',
  expired: '',
}

export const OUTCOME_TONE: Record<string, string> = {
  ended: '',
  failed: 'tone-red',
  expired: '',
}
