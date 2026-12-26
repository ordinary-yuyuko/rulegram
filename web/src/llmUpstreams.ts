import type { LlmUpstreamEffective, LlmUpstreamLimits, LlmUpstreamQuota, LlmUpstreamRetry, LlmUpstreamTemplate } from './api/gen/types.gen'
import { HttpError } from './api/result'

export type Protocol = LlmUpstreamTemplate['protocol']

export const PROTOCOLS: Protocol[] = ['jev', 'openai-compatible', 'anthropic-compatible', 'openrouter-llm', 'openrouter-decisions']

const PROTOCOL_KEY: Record<Protocol, 'jev' | 'openai' | 'anthropic' | 'openrouter' | 'openrouterDecisions'> = {
  jev: 'jev',
  'openai-compatible': 'openai',
  'anthropic-compatible': 'anthropic',
  'openrouter-llm': 'openrouter',
  'openrouter-decisions': 'openrouterDecisions',
}

export function protocolKey(p: Protocol) {
  return PROTOCOL_KEY[p]
}

export function isDecisionProtocol(p: Protocol) {
  return p === 'jev' || p === 'openrouter-decisions'
}

export function isOpenRouterProtocol(p: Protocol) {
  return p === 'openrouter-llm' || p === 'openrouter-decisions'
}

export const BASE_URL_EXAMPLES: Record<Protocol, string[]> = {
  jev: ['https://api.typesafe.ai'],
  'openai-compatible': ['https://api.openai.com/v1', 'https://api.deepseek.com'],
  'anthropic-compatible': ['https://api.anthropic.com', 'https://api.deepseek.com/anthropic'],
  'openrouter-llm': ['https://openrouter.ai/api/v1'],
  'openrouter-decisions': ['https://openrouter.ai/api/v1'],
}

export const EXTRA_PARAM_EXAMPLES: Record<Protocol, string[]> = {
  jev: [],
  'openai-compatible': ['{"temperature": 0}', '{"reasoning_effort": "low"}'],
  'anthropic-compatible': ['{"temperature": 0}', '{"max_tokens": 2048}'],
  'openrouter-llm': ['{"temperature": 0}', '{"reasoning_effort": "low"}'],
  'openrouter-decisions': [],
}

const REASONS = new Set([
  'invalid_input',
  'name_taken',
  'key_will_be_cleared',
  'template_in_use',
  'limit_reached',
  'template_disabled',
  'custom_base_url_disabled',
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
  'custom_not_allowed',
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
    const f = (/^retry\.(\w+)$/.exec(e.location.replace(/^body\./, '')))?.[1] as RetryField | undefined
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
    const f = (/^limits\.(\w+)$/.exec(e.location.replace(/^body\./, '')))?.[1] as LimitField | undefined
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

export type QuotaUnit = NonNullable<LlmUpstreamQuota['unit']>
export type QuotaPeriod = NonNullable<LlmUpstreamQuota['period']>
export type Quota = LlmUpstreamQuota
export type TokenField = 'input_tokens' | 'output_tokens' | 'cache_tokens'
export type QuotaScope = 'default' | 'exception'

export const QUOTA_UNITS: QuotaUnit[] = ['calls', 'tokens']
export const QUOTA_PERIODS: QuotaPeriod[] = ['week', 'month']
export const TOKEN_FIELDS: TokenField[] = ['input_tokens', 'output_tokens', 'cache_tokens']
export const UNLIMITED_QUOTA: Quota = { unit: null, period: null, limit: null, input_tokens: null, output_tokens: null, cache_tokens: null }
export const ZERO_QUOTA: Quota = { ...UNLIMITED_QUOTA, limit: 0 }

const QUOTA_MAX = 1e15

export function asQuota(q?: Quota | null): Quota {
  if (!q) return UNLIMITED_QUOTA
  return {
    unit: q.unit ?? null,
    period: q.period ?? null,
    limit: q.limit ?? null,
    input_tokens: q.input_tokens ?? null,
    output_tokens: q.output_tokens ?? null,
    cache_tokens: q.cache_tokens ?? null,
  }
}

export interface QuotaDraft {
  limited: boolean
  limit: string
  unit: QuotaUnit
  period: QuotaPeriod
  input_tokens: string
  output_tokens: string
  cache_tokens: string
}

export function quotaLimited(q: Quota): q is Quota & { unit: QuotaUnit; period: QuotaPeriod } {
  if (q.unit === null || q.period === null) return false
  return q.unit === 'tokens' || q.limit !== null
}

export function emptyQuotaDraft(unit: QuotaUnit = 'calls', period: QuotaPeriod = 'week'): QuotaDraft {
  return { limited: false, limit: '', unit, period, input_tokens: '', output_tokens: '', cache_tokens: '-1' }
}

const shownNumber = (v: number | null) => (v === null ? '' : String(v))

export function quotaDraft(raw?: Quota | null): QuotaDraft {
  const q = asQuota(raw)
  if (!quotaLimited(q)) return emptyQuotaDraft()
  const d = { ...emptyQuotaDraft(q.unit, q.period), limited: true }
  if (q.unit === 'calls') return { ...d, limit: shownNumber(q.limit) }
  return { ...d, input_tokens: shownNumber(q.input_tokens), output_tokens: shownNumber(q.output_tokens), cache_tokens: shownNumber(q.cache_tokens) }
}

export function quotaChanged(d: QuotaDraft, raw?: Quota | null) {
  const saved = quotaDraft(raw)
  if (d.limited !== saved.limited) return true
  if (!d.limited) return false
  if (d.unit !== saved.unit || d.period !== saved.period) return true
  if (d.unit === 'calls') return d.limit.trim() !== saved.limit
  return TOKEN_FIELDS.some((f) => d[f].trim() !== saved[f])
}

export function parseQuotaLimit(t: T, raw: string): { limit: number; error: null } | { limit: null; error: string } {
  const v = raw.trim()
  if (/^\d+$/.test(v)) return { limit: Number(v), error: null }
  return { limit: null, error: t(/^\d+(\.\d+)?$/.test(v) ? 'llmUpstreams.quota.notInteger' : 'llmUpstreams.quota.notNumber') }
}

export function parseTokenLimit(t: T, raw: string, scope: QuotaScope): { limit: number; error: null } | { limit: null; error: string } {
  const v = raw.trim()
  if (!/^-?\d+$/.test(v)) return { limit: null, error: t(/^-?\d+(\.\d+)?$/.test(v) ? 'llmUpstreams.quota.notInteger' : 'llmUpstreams.quota.notNumber') }
  const n = Number(v)
  if (n === -1 || (n >= (scope === 'default' ? 0 : 1) && n <= QUOTA_MAX)) return { limit: n, error: null }
  return { limit: null, error: t(`llmUpstreams.quota.range.${scope === 'default' ? 'tokenDefault' : 'tokenException'}`) }
}

export function parseQuota(t: T, d: QuotaDraft, scope: QuotaScope = 'default'): { quota: Quota; errors: null } | { quota: null; errors: QuotaErrors } {
  if (!d.limited) return { quota: UNLIMITED_QUOTA, errors: null }
  if (d.unit === 'calls') {
    const r = parseQuotaLimit(t, d.limit)
    if (r.error !== null) return { quota: null, errors: { limit: r.error } }
    return { quota: { ...UNLIMITED_QUOTA, unit: 'calls', period: d.period, limit: r.limit }, errors: null }
  }
  const quota: Quota = { ...UNLIMITED_QUOTA, unit: 'tokens', period: d.period }
  const errors: QuotaErrors = {}
  for (const f of TOKEN_FIELDS) {
    const r = parseTokenLimit(t, d[f], scope)
    if (r.error !== null) errors[f] = r.error
    else quota[f] = r.limit
  }
  if (Object.keys(errors).length) return { quota: null, errors }
  if (TOKEN_FIELDS.every((f) => quota[f] === -1)) return { quota: null, errors: { all: t('llmUpstreams.quota.allUnlimited') } }
  return { quota, errors: null }
}

export type QuotaField = 'limit' | 'unit' | 'period' | TokenField | 'all'
export type QuotaErrors = Partial<Record<QuotaField, string>>

const QUOTA_FIELDS: QuotaField[] = ['limit', 'unit', 'period', ...TOKEN_FIELDS]

export function quotaErrors(t: T, err: unknown, prefix = 'quota'): QuotaErrors {
  const out: QuotaErrors = {}
  if (!(err instanceof HttpError)) return out
  const scope = prefix ? 'default' : 'exception'
  const re = prefix ? new RegExp(`^${prefix}(?:\\.(\\w+))?$`) : /^(\w+)?$/
  for (const e of err.errors) {
    const m = e.location.replace(/^body\.?/, '').match(re)
    if (!m) continue
    let f: QuotaField
    let text: string
    if (m[1] === undefined) {
      if (e.message !== 'all_unlimited') continue
      f = 'all'
      text = t('llmUpstreams.quota.allUnlimited')
    } else {
      f = m[1] as QuotaField
      if (!QUOTA_FIELDS.includes(f)) continue
      const tokens = (TOKEN_FIELDS as string[]).includes(f)
      text =
        e.message === 'out_of_range'
          ? t(`llmUpstreams.quota.range.${tokens ? (scope === 'default' ? 'tokenDefault' : 'tokenException') : scope}`)
          : FIELD_CODES.has(e.message)
            ? t(`llmUpstreams.field.${e.message}`)
            : t('llmUpstreams.field.invalid')
    }
    out[f] = out[f] ? `${out[f]} · ${text}` : text
  }
  return out
}

export function tokenLimitText(t: T, locale: string, v: number) {
  return v === -1 ? t('llmUpstreams.quota.unlimited') : v.toLocaleString(locale)
}

export function quotaText(t: T, locale: string, raw?: Quota | null): string {
  const q = asQuota(raw)
  if (q.unit === 'tokens' && q.period !== null) {
    const amount = TOKEN_FIELDS.map((f) =>
      t('llmUpstreams.quota.kindAmount', { kind: t(`llmUpstreams.quota.kinds.${f}`), n: tokenLimitText(t, locale, q[f] ?? -1) }),
    ).join(' · ')
    return t('llmUpstreams.quota.shown', { amount, period: t(`llmUpstreams.quota.per.${q.period}`) })
  }
  if (q.limit === null) return t('llmUpstreams.quota.unlimited')
  if (q.limit === 0) return t('llmUpstreams.quota.zero')
  if (!quotaLimited(q)) return String(q.limit)
  return t('llmUpstreams.quota.shown', {
    amount: t(`llmUpstreams.quota.amount.${q.unit}`, { n: q.limit.toLocaleString(locale), count: q.limit }),
    period: t(`llmUpstreams.quota.per.${q.period}`),
  })
}
