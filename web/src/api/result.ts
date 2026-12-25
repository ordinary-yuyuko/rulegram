export const REASON_HEADER = 'X-Madoumaki-Reason'

export interface FieldError {
  location: string
  message: string
  value?: Record<string, unknown>
}

export class HttpError extends Error {
  constructor(
    readonly status: number,
    readonly reason: string | null = null,
    readonly errors: FieldError[] = [],
    readonly detail: string | null = null,
    readonly retryAfter: number | null = null,
  ) {
    super(`HTTP ${status}`)
  }
}

interface ApiResult<T> {
  data?: T
  error?: unknown
  response?: Response
}

function detailOf(body: unknown): string | null {
  if (typeof body !== 'object' || body === null) return null
  const detail = (body as { detail?: unknown }).detail
  return typeof detail === 'string' && detail ? detail : null
}

function fieldErrorsOf(body: unknown): FieldError[] {
  if (typeof body !== 'object' || body === null) return []
  const errors = (body as { errors?: unknown }).errors
  if (!Array.isArray(errors)) return []
  return errors
    .filter((e): e is Record<string, unknown> => typeof e === 'object' && e !== null)
    .map((e) => ({
      location: typeof e.location === 'string' ? e.location : '',
      message: typeof e.message === 'string' ? e.message : '',
      ...(typeof e.value === 'object' && e.value !== null && !Array.isArray(e.value) ? { value: e.value as Record<string, unknown> } : {}),
    }))
}

function retryAfterOf(response: Response | undefined): number | null {
  const v = response?.headers.get('Retry-After')
  if (!v || !/^\d+$/.test(v.trim())) return null
  return Number(v.trim())
}

export function unwrap<T>(result: ApiResult<T>): T {
  const response = result.response
  if (!response?.ok || result.data === undefined) {
    throw new HttpError(
      response?.status ?? 0,
      response?.headers.get(REASON_HEADER) ?? null,
      fieldErrorsOf(result.error),
      detailOf(result.error),
      retryAfterOf(response),
    )
  }
  return result.data
}

export function statusOf(err: unknown): number {
  return err instanceof HttpError ? err.status : 0
}
