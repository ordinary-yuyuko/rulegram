export class HttpError extends Error {
  constructor(readonly status: number) {
    super(`HTTP ${status}`)
  }
}

interface ApiResult<T> {
  data?: T
  response?: Response
}

export function unwrap<T>(result: ApiResult<T>): T {
  const status = result.response?.status ?? 0
  if (!result.response?.ok || result.data === undefined) throw new HttpError(status)
  return result.data
}

export function statusOf(err: unknown): number {
  return err instanceof HttpError ? err.status : 0
}
