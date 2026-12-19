import type { LlmUpstreamTemplate } from './api/gen/types.gen'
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
