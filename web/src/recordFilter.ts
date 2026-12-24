import type { DeleteExecutionRecordsFilter } from './api/gen/types.gen'
import type { EventKind } from './blueprint/config'
import { dateTime } from './format'

type T = (key: string, named?: Record<string, unknown>) => string

export type Filters = { blueprint: string; event: '' | EventKind; labels: string[]; since: string; until: string }

export const MAX_LABELS = 10
export const LABEL_LENGTH = 32

export function emptyFilters(): Filters {
  return { blueprint: '', event: '', labels: [], since: '', until: '' }
}

// datetime-local 没有时区，按浏览器本地时间理解，再转成 RFC 3339 发给服务端
export function toIso(local: string): string | undefined {
  if (!local) return undefined
  const ms = Date.parse(local)
  return Number.isNaN(ms) ? undefined : new Date(ms).toISOString()
}

export function toLocal(iso: string): string {
  const ms = Date.parse(iso)
  if (Number.isNaN(ms)) return ''
  const d = new Date(ms)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function badRange(f: Pick<Filters, 'since' | 'until'>): boolean {
  const since = toIso(f.since)
  const until = toIso(f.until)
  return since !== undefined && until !== undefined && since > until
}

export function queryOfFilter(f: DeleteExecutionRecordsFilter): Record<string, string | string[]> {
  const out: Record<string, string | string[]> = {}
  if (f.blueprint_id !== undefined) out.blueprint = String(f.blueprint_id)
  if (f.event) out.event = f.event
  if (f.labels?.length) out.label = [...f.labels]
  if (f.since) out.since = toLocal(f.since)
  if (f.until) out.until = toLocal(f.until)
  return out
}

export function filterOf(f: Filters): DeleteExecutionRecordsFilter {
  const out: DeleteExecutionRecordsFilter = {}
  if (f.blueprint) out.blueprint_id = Number(f.blueprint)
  if (f.event) out.event = f.event
  if (f.labels.length) out.labels = [...f.labels]
  const since = toIso(f.since)
  const until = toIso(f.until)
  if (since) out.since = since
  if (until) out.until = until
  return out
}

export function filterTags(t: T, f: DeleteExecutionRecordsFilter, blueprintName?: (id: number) => string | undefined): string[] {
  const tag = (name: string, value: string) => t('records.filterTag', { name: t(name), value })
  const out: string[] = []
  if (f.blueprint_id !== undefined) out.push(tag('records.filterBlueprint', blueprintName?.(f.blueprint_id) ?? t('records.blueprintN', { id: f.blueprint_id })))
  if (f.event) out.push(tag('records.filterEvent', t(`blueprintTerms.event.${f.event}`)))
  for (const l of f.labels ?? []) out.push(tag('records.filterLabel', l))
  if (f.since) out.push(tag('records.since', dateTime(f.since)))
  if (f.until) out.push(tag('records.until', dateTime(f.until)))
  return out
}
