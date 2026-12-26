import { describe, expect, it } from 'vitest'
import { HttpError, statusOf, unwrap } from './result'

function failure(status: number, error: unknown, headers: Record<string, string> = {}) {
  return { data: undefined, error, response: new Response(null, { status, headers }) }
}

function caught(fn: () => unknown): HttpError {
  try {
    fn()
  } catch (err) {
    if (err instanceof HttpError) return err
    throw err
  }
  throw new Error('expected HttpError')
}

describe('unwrap', () => {
  it('returns data on success', () => {
    expect(unwrap({ data: { a: 1 }, response: new Response(null, { status: 200 }) })).toEqual({ a: 1 })
  })

  it('reads the reason header on 409', () => {
    const err = caught(() => { unwrap(failure(409, { title: 'Conflict' }, { 'X-Madoumaki-Reason': 'name_taken' })); })
    expect(err.status).toBe(409)
    expect(err.reason).toBe('name_taken')
    expect(err.errors).toEqual([])
    expect(statusOf(err)).toBe(409)
  })

  it('reads field errors on 422', () => {
    const body = {
      errors: [
        { location: 'body.extra_params', message: 'protected_field', value: '{}' },
        { location: 'body.name', message: 'too_long' },
      ],
    }
    const err = caught(() => { unwrap(failure(422, body, { 'X-Madoumaki-Reason': 'invalid_input' })); })
    expect(err.reason).toBe('invalid_input')
    expect(err.errors).toEqual([
      { location: 'body.extra_params', message: 'protected_field' },
      { location: 'body.name', message: 'too_long' },
    ])
  })

  it('has no reason and no errors when the response carries none', () => {
    const err = caught(() => { unwrap(failure(404, undefined)); })
    expect(err.reason).toBeNull()
    expect(err.errors).toEqual([])
  })

  it('reports status 0 without a response', () => {
    const err = caught(() => unwrap({ error: new TypeError('network') }))
    expect(err.status).toBe(0)
    expect(err.reason).toBeNull()
  })
})
