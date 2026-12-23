import { HttpError, statusOf } from '../../api/result'

type Translate = (key: string, named?: Record<string, unknown>) => string

export type KVField = 'name' | 'value' | 'member' | 'field' | 'expires_in'

export interface KVEditError {
  summary: string | null
  fields: Partial<Record<KVField, string>>
}

const FIELDS: KVField[] = ['name', 'value', 'member', 'field', 'expires_in']

export function kvFailure(t: Translate, err: unknown, fallback: string): string {
  const status = statusOf(err)
  if (status === 429) {
    const n = err instanceof HttpError ? err.retryAfter : null
    return n !== null ? t('groupKV.rateLimited', { n }) : t('groupKV.rateLimitedSoon')
  }
  if (status === 503) return t('common.unavailable')
  return fallback
}

function fieldText(t: Translate, field: KVField, code: string): string {
  switch (code) {
    case 'required':
      return t('groupKV.form.fieldError.required')
    case 'invalid_chars':
      return t('groupKV.form.fieldError.invalidChars')
    case 'too_large':
      return field === 'name' ? t('groupKV.form.fieldError.tooLargeName') : t('groupKV.form.fieldError.tooLarge')
    case 'out_of_range':
      return t('groupKV.form.fieldError.seconds')
    default:
      return t('groupKV.form.fieldError.other')
  }
}

export function kvEditError(t: Translate, err: unknown): KVEditError {
  const reason = err instanceof HttpError ? err.reason : null
  const status = statusOf(err)
  if (status === 422 && err instanceof HttpError) {
    const fields: KVEditError['fields'] = {}
    for (const f of err.errors) {
      const key = f.location.replace(/^body\./, '') as KVField
      if (FIELDS.includes(key) && !fields[key]) fields[key] = fieldText(t, key, f.message)
    }
    return { summary: Object.keys(fields).length ? null : t('groupKV.form.invalid'), fields }
  }
  if (status === 409 && reason === 'group_kv_exists') return { summary: null, fields: { name: t('groupKV.form.exists') } }
  if (status === 409 && reason === 'group_kv_full') return { summary: t('groupKV.form.full'), fields: {} }
  if (status === 409 && reason === 'kv_wrong_type') return { summary: t('groupKV.form.wrongType'), fields: {} }
  if (status === 404) return { summary: t('groupKV.entry.gone'), fields: {} }
  return { summary: kvFailure(t, err, t('groupKV.form.failed')), fields: {} }
}

export function secondsOf(text: string): number | null {
  const s = text.trim()
  if (!/^\d+$/.test(s)) return null
  const n = Number(s)
  return Number.isSafeInteger(n) && n > 0 ? n : null
}
