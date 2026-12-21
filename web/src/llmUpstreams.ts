import type { LlmUpstreamEffective, LlmUpstreamLimits, LlmUpstreamQuota, LlmUpstreamRetry, LlmUpstreamTemplate } from './api/gen/types.gen'
import { HttpError } from './api/result'

export type Protocol = LlmUpstreamTemplate['protocol']

export const PROTOCOLS: Protocol[] = ['jev', 'openai-compatible', 'anthropic-compatible']

const PROTOCOL_KEY: Record<Protocol, 'jev' | 'openai' | 'anthropic'> = {
  jev: 'jev',
  'openai-compatible': 'openai',
  'anthropic-compatible': 'anthropic',
}

export function protocolKey(p: Protocol) {
  return PROTOCOL_KEY[p]
}

export const BASE_URL_EXAMPLES: Record<Protocol, string[]> = {
  jev: ['https://api.typesafe.ai'],
  'openai-compatible': ['https://api.openai.com/v1', 'https://api.deepseek.com'],
  'anthropic-compatible': ['https://api.anthropic.com', 'https://api.deepseek.com/anthropic'],
}

export const EXTRA_PARAM_EXAMPLES: Record<Protocol, string[]> = {
  jev: [],
  'openai-compatible': ['{"temperature": 0}', '{"reasoning_effort": "low"}'],
  'anthropic-compatible': ['{"temperature": 0}', '{"max_tokens": 2048}'],
}

const REASONS = new Set([
  'invalid_input',
  'name_taken',
  'key_will_be_cleared',
  'template_in_use',
  'limit_reached',
  'template_disabled',
  'in_use',
])

const FIELD_CODES = new Set([
  'required',
  'too_long',
  'invalid_chars',
  'invalid_url',
  'not_object',
  'too_large',
  'protected_field',
  'not_supported',
  'template_unavailable',
  'out_of_range',
])

type T = (key: string, named?: Record<string, unknown>) => string

export interface ErrorText {
  status: number
  summary: string
  fields: Record<string, string>
  extra: string[]
}

export function describeError(t: T, err: unknown, formFields: string[] = []): ErrorText {
  const status = err instanceof HttpError ? err.status : 0
  const reason = err instanceof HttpError ? err.reason : null
  const fields: Record<string, string> = {}
  const extra: string[] = []
  for (const e of err instanceof HttpError ? err.errors : []) {
    if (reason === 'in_use') {
      extra.push(e.message)
      continue
    }
    const path = e.location.startsWith('body.') ? e.location.slice(5) : e.location
    const [field, ...rest] = path.split('.')
    let text: string
    if (e.message === 'protected_field') text = t('llmUpstreams.field.protected_field', { field: rest.join('.') || field })
    else if (FIELD_CODES.has(e.message)) text = t(`llmUpstreams.field.${e.message}`)
    else text = t('llmUpstreams.field.invalid')
    if (formFields.includes(field)) fields[field] = fields[field] ? `${fields[field]} · ${text}` : text
    else extra.push(`${field}: ${text}`)
  }
  let summary: string
  if (status === 404) summary = t('llmUpstreams.gone')
  else if (reason && REASONS.has(reason)) summary = t(`llmUpstreams.reason.${reason}`)
  else if (status === 422) summary = t('llmUpstreams.reason.invalid_input')
  else if (status === 503) summary = t('common.unavailable')
  else summary = t('common.actionFailed')
  return { status, summary, fields, extra }
}

export function jsonObjectHint(text: string): 'empty' | 'ok' | 'bad' {
  if (!text.trim()) return 'empty'
  try {
    const v: unknown = JSON.parse(text)
    return typeof v === 'object' && v !== null && !Array.isArray(v) ? 'ok' : 'bad'
  } catch {
    return 'bad'
  }
}

export type RetryField = keyof LlmUpstreamRetry
export type RetryDraft = Record<RetryField, string>
export type RetryErrors = Partial<Record<RetryField, string>>

export const RETRY_FIELDS: RetryField[] = ['timeout_ms', 'max_retries', 'retry_backoff_ms']

const RETRY_PATTERN: Record<RetryField, { re: RegExp; message: string }> = {
  timeout_ms: { re: /^\d+$/, message: 'notInteger' },
  max_retries: { re: /^\d+$/, message: 'notInteger' },
  retry_backoff_ms: { re: /^\d+(\.\d)?$/, message: 'oneDecimal' },
}

function retryShown(field: RetryField, v: number) {
  return String(field === 'max_retries' ? v : v / 1000)
}

export function retryDraft(r?: LlmUpstreamRetry | null): RetryDraft {
  const out = {} as RetryDraft
  for (const f of RETRY_FIELDS) {
    const v = r?.[f]
    out[f] = v === null || v === undefined ? '' : retryShown(f, v)
  }
  return out
}

export function retryPlaceholders(e?: LlmUpstreamEffective | null): RetryDraft {
  const out = {} as RetryDraft
  for (const f of RETRY_FIELDS) out[f] = e ? retryShown(f, e[f]) : ''
  return out
}

export function retryFilled(d: RetryDraft) {
  return RETRY_FIELDS.some((f) => d[f].trim() !== '')
}

export function retryChanged(d: RetryDraft, r?: LlmUpstreamRetry | null) {
  const saved = retryDraft(r)
  return RETRY_FIELDS.some((f) => d[f].trim() !== saved[f])
}

export function parseRetry(t: T, d: RetryDraft): { retry: LlmUpstreamRetry; errors: null } | { retry: null; errors: RetryErrors } {
  const retry = {} as LlmUpstreamRetry
  const errors: RetryErrors = {}
  for (const f of RETRY_FIELDS) {
    const raw = d[f].trim()
    if (raw === '') {
      retry[f] = null
      continue
    }
    const rule = RETRY_PATTERN[f]
    if (!rule.re.test(raw)) {
      errors[f] = t(/^\d+(\.\d+)?$/.test(raw) ? `llmUpstreams.retry.${rule.message}` : 'llmUpstreams.retry.notNumber')
      continue
    }
    retry[f] = f === 'max_retries' ? Number(raw) : Math.round(Number(raw) * 1000)
  }
  return Object.keys(errors).length ? { retry: null, errors } : { retry, errors: null }
}

export function retryErrors(t: T, err: unknown): RetryErrors {
  const out: RetryErrors = {}
  if (!(err instanceof HttpError)) return out
  for (const e of err.errors) {
    const f = e.location.replace(/^body\./, '').match(/^retry\.(\w+)$/)?.[1] as RetryField | undefined
    if (!f || !RETRY_FIELDS.includes(f)) continue
    const text =
      e.message === 'out_of_range'
        ? t(`llmUpstreams.retry.range.${f}`)
        : FIELD_CODES.has(e.message)
          ? t(`llmUpstreams.field.${e.message}`)
          : t('llmUpstreams.field.invalid')
    out[f] = out[f] ? `${out[f]} · ${text}` : text
  }
  return out
}

export type LimitField = keyof LlmUpstreamLimits
export type LimitDraft = Record<LimitField, string>
export type LimitErrors = Partial<Record<LimitField, string>>

export const LIMIT_FIELDS: LimitField[] = ['max_concurrency', 'per_minute']

export function limitsDraft(l?: LlmUpstreamLimits | null): LimitDraft {
  const out = {} as LimitDraft
  for (const f of LIMIT_FIELDS) {
    const v = l?.[f]
    out[f] = v === null || v === undefined ? '' : String(v)
  }
  return out
}

export function limitsFilled(d: LimitDraft) {
  return LIMIT_FIELDS.some((f) => d[f].trim() !== '')
}

export function limitsChanged(d: LimitDraft, l?: LlmUpstreamLimits | null) {
  const saved = limitsDraft(l)
  return LIMIT_FIELDS.some((f) => d[f].trim() !== saved[f])
}

export function parseLimits(t: T, d: LimitDraft): { limits: LlmUpstreamLimits; errors: null } | { limits: null; errors: LimitErrors } {
  const limits = {} as LlmUpstreamLimits
  const errors: LimitErrors = {}
  for (const f of LIMIT_FIELDS) {
    const raw = d[f].trim()
    if (raw === '') {
      limits[f] = null
      continue
    }
    if (!/^\d+$/.test(raw)) {
      errors[f] = t(/^\d+(\.\d+)?$/.test(raw) ? 'llmUpstreams.limits.notInteger' : 'llmUpstreams.limits.notNumber')
      continue
    }
    limits[f] = Number(raw)
  }
  return Object.keys(errors).length ? { limits: null, errors } : { limits, errors: null }
}

export function limitsErrors(t: T, err: unknown): LimitErrors {
  const out: LimitErrors = {}
  if (!(err instanceof HttpError)) return out
  for (const e of err.errors) {
    const f = e.location.replace(/^body\./, '').match(/^limits\.(\w+)$/)?.[1] as LimitField | undefined
    if (!f || !LIMIT_FIELDS.includes(f)) continue
    const text =
      e.message === 'out_of_range'
        ? t(`llmUpstreams.limits.range.${f}`)
        : FIELD_CODES.has(e.message)
          ? t(`llmUpstreams.field.${e.message}`)
          : t('llmUpstreams.field.invalid')
    out[f] = out[f] ? `${out[f]} · ${text}` : text
  }
  return out
}

export type QuotaUnit = LlmUpstreamQuota['unit']
export type QuotaPeriod = LlmUpstreamQuota['period']
export interface Quota {
  unit: QuotaUnit | null
  period: QuotaPeriod | null
  limit: number | null
}

export const QUOTA_UNITS: QuotaUnit[] = ['calls', 'tokens']
export const QUOTA_PERIODS: QuotaPeriod[] = ['week', 'month']
export const UNLIMITED_QUOTA: Quota = { unit: null, period: null, limit: null }

export function quotaBody(q: Quota): LlmUpstreamQuota {
  return q as LlmUpstreamQuota
}

export function asQuota(q?: LlmUpstreamQuota | Quota | null): Quota {
  return q ? { unit: q.unit ?? null, period: q.period ?? null, limit: q.limit ?? null } : UNLIMITED_QUOTA
}

export interface QuotaDraft {
  limited: boolean
  limit: string
  unit: QuotaUnit
  period: QuotaPeriod
}

export function quotaLimited(q: Quota): q is Quota & { unit: QuotaUnit; period: QuotaPeriod; limit: number } {
  return q.unit !== null && q.period !== null && q.limit !== null
}

export function quotaDraft(raw?: LlmUpstreamQuota | Quota | null): QuotaDraft {
  const q = asQuota(raw)
  return quotaLimited(q)
    ? { limited: true, limit: String(q.limit), unit: q.unit, period: q.period }
    : { limited: false, limit: '', unit: 'calls', period: 'week' }
}

export function quotaChanged(d: QuotaDraft, raw?: LlmUpstreamQuota | Quota | null) {
  const saved = quotaDraft(raw)
  if (d.limited !== saved.limited) return true
  return d.limited && (d.limit.trim() !== saved.limit || d.unit !== saved.unit || d.period !== saved.period)
}

export function parseQuotaLimit(t: T, raw: string): { limit: number; error: null } | { limit: null; error: string } {
  const v = raw.trim()
  if (/^\d+$/.test(v)) return { limit: Number(v), error: null }
  return { limit: null, error: t(/^\d+(\.\d+)?$/.test(v) ? 'llmUpstreams.quota.notInteger' : 'llmUpstreams.quota.notNumber') }
}

export function parseQuota(t: T, d: QuotaDraft): { quota: Quota; error: null } | { quota: null; error: string } {
  if (!d.limited) return { quota: UNLIMITED_QUOTA, error: null }
  const r = parseQuotaLimit(t, d.limit)
  return r.error === null ? { quota: { unit: d.unit, period: d.period, limit: r.limit }, error: null } : { quota: null, error: r.error }
}

export type QuotaField = 'limit' | 'unit' | 'period'
export type QuotaErrors = Partial<Record<QuotaField, string>>

export function quotaErrors(t: T, err: unknown, prefix = 'quota'): QuotaErrors {
  const out: QuotaErrors = {}
  if (!(err instanceof HttpError)) return out
  const re = prefix ? new RegExp(`^${prefix}\\.(\\w+)$`) : /^(\w+)$/
  for (const e of err.errors) {
    const f = e.location.replace(/^body\./, '').match(re)?.[1] as QuotaField | undefined
    if (f !== 'limit' && f !== 'unit' && f !== 'period') continue
    const text =
      e.message === 'out_of_range'
        ? t(`llmUpstreams.quota.range.${prefix ? 'default' : 'exception'}`)
        : FIELD_CODES.has(e.message)
          ? t(`llmUpstreams.field.${e.message}`)
          : t('llmUpstreams.field.invalid')
    out[f] = out[f] ? `${out[f]} · ${text}` : text
  }
  return out
}

export function quotaText(t: T, locale: string, raw?: LlmUpstreamQuota | Quota | null): string {
  const q = asQuota(raw)
  if (q.limit === null) return t('llmUpstreams.quota.unlimited')
  if (q.limit === 0) return t('llmUpstreams.quota.zero')
  if (!quotaLimited(q)) return String(q.limit)
  return t('llmUpstreams.quota.shown', {
    amount: t(`llmUpstreams.quota.amount.${q.unit}`, { n: q.limit.toLocaleString(locale) }),
    period: t(`llmUpstreams.quota.per.${q.period}`),
  })
}
