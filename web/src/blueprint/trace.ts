import { useI18n } from 'vue-i18n'
import type { Answer, Graph, RecordHit, Step, StepError, Trace } from '../api/gen/types.gen'
import { kindPorts, type NodePorts, type PortSpec, type PortTable } from './ports'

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
  const out = new Map<string, NodePorts>()
  const entry = (kind: string) => {
    let e = out.get(kind)
    if (!e) {
      const b = kindPorts(base, kind, event)
      e = { inputs: [...b.inputs], outputs: [...b.outputs] }
      out.set(kind, e)
    }
    return e
  }
  const add = (list: PortSpec[], name: string, kind: PortSpec['kind']) => {
    if (!list.some((p) => p.name === name)) list.push({ name, kind })
  }
  for (const k of base.kinds.keys()) entry(k)
  const kindOf = new Map((graph?.nodes ?? []).map((n) => [n.id ?? '', n.kind as string]))
  for (const e of graph?.edges ?? []) {
    const from = kindOf.get(e.from.node)
    const to = kindOf.get(e.to.node)
    if (from) add(entry(from).outputs, e.from.port, 'exec_out')
    if (to) add(entry(to).inputs, e.to.port, 'exec_in')
  }
  for (const s of trace.steps ?? []) if (s.port) add(entry(s.kind).outputs, s.port, 'exec_out')
  return out
}

export function lastRecord(trace: Trace): RecordHit | undefined {
  const r = trace.records ?? []
  return r[r.length - 1]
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

export function failedStep(trace: Trace): Step | undefined {
  return (trace.steps ?? []).find((s) => s.status === 'failed')
}

export function useTraceText() {
  const { t, te } = useI18n()
  const pick = (base: string, key: string | null | undefined, fallback?: string) =>
    key && te(`${base}.${key}`) ? t(`${base}.${key}`) : (fallback ?? key ?? t('common.unknown'))

  return {
    category: (c: string) => pick('failure.category', c, t('failure.category.internal')),
    reason: (r: string) => pick('failure.reason', r, r),
    failure: (e: StepError | null | undefined) =>
      e ? `${pick('failure.category', e.category, t('failure.category.internal'))} · ${pick('failure.reason', e.reason, e.reason)}` : '',
    outcome: (o: string) => pick('trace.outcome', o),
    keptFor: (k: string) => pick('trace.keptFor', k),
    trigger: (k: string) => pick('trace.trigger', k),
    keyType: (k: string) => pick('trace.keyType', k),
    profileKind: (k: string) => pick('trace.profileKind', k),
    profileSource: (k: string) => pick('trace.profileSource', k),
    profileStatus: (k: string) => pick('trace.profileStatus', k),
    event: (e: string) => pick('blueprintTerms.event', e),
    kind: (k: string) => pick('blueprintTerms.kind', k),
    answer: (a: Answer) => {
      if (a.uncertain) return t('trace.answer.uncertain')
      if (a.yes !== undefined) return a.yes ? t('trace.answer.yes') : t('trace.answer.no')
      if (a.choice !== undefined) return a.choice
      return t('common.unknown')
    },
    summaryAnswer: (answer: string) => {
      if (answer === 'yes' || answer === 'no' || answer === 'uncertain') return t(`trace.answer.${answer}`)
      return answer
    },
  }
}

export const OUTCOME_TONE: Record<string, string> = {
  recorded: 'tone-good',
  ended: '',
  failed: 'tone-red',
}
