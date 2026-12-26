import type { RetentionPair } from '../../api/gen/types.gen'
import { HttpError } from '../../api/result'

type T = (key: string, named?: Record<string, unknown>) => string

export type LimitDraft = { unlimited: boolean; value: string }

export const RECORDS_RANGE = { min: 1, max: 10_000_000 }
export const DAYS_RANGE = { min: 1, max: 3650 }
export const USAGE_DAYS_RANGE = { min: 35, max: 3650 }

export function limitText(t: T, n: number | null): string {
  return n === null ? t('retention.unlimited') : String(n)
}

export function toInput(n: number | null): string {
  return n === null ? '' : String(n)
}

export function fromInput(s: string): number | null {
  const v = s.trim()
  if (v === '') return null
  return /^\d+$/.test(v) ? Number(v) : NaN
}

export function draftOf(n: number | null): LimitDraft {
  return { unlimited: n === null, value: toInput(n) }
}

export function valueOf(d: LimitDraft): number | null {
  return d.unlimited ? null : fromInput(d.value)
}

export function inRange(n: number | null, range: { min: number; max: number }): n is number {
  return n !== null && Number.isInteger(n) && n >= range.min && n <= range.max
}

export function summaryText(t: T, p: RetentionPair): string {
  if (p.records === null && p.days === null) return t('retention.summary.none')
  if (p.records === null) return t('retention.summary.daysOnly', { days: p.days })
  if (p.days === null) return t('retention.summary.recordsOnly', { records: p.records })
  return t('retention.summary.both', { records: p.records, days: p.days })
}

export function pairText(t: T, p: RetentionPair): string {
  const records = p.records === null ? t('retention.recordsUnlimited') : t('retention.recordsN', { n: p.records })
  const days = p.days === null ? t('retention.daysUnlimited') : t('retention.daysN', { n: p.days })
  return t('retention.pair', { records, days })
}

export function fieldCode(err: unknown, field: string): string | null {
  if (!(err instanceof HttpError) || err.status !== 422) return null
   
  return err.errors.find((e) => e.location === `body.${field}`)?.message || null
}
