import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { client } from './gen/client.gen'
import { setupApiClient } from './client'
import { HttpError, unwrap } from './result'
import { useAuthStore } from '../stores/auth'

function respond(status: number, reason?: string, body: unknown = {}) {
  const headers: Record<string, string> = { 'Content-Type': 'application/problem+json' }
  if (reason) headers['X-Madoumaki-Reason'] = reason
  client.setConfig({
    baseUrl: 'http://localhost',
    fetch: () => Promise.resolve(new Response(JSON.stringify(body), { status, headers })),
  })
}

describe('api client response interceptor', () => {
  let onUnauthorized: ReturnType<typeof vi.fn<() => void>>
  let onBotsOnly: ReturnType<typeof vi.fn<() => void>>

  beforeEach(() => {
    setActivePinia(createPinia())
    client.interceptors.response.clear()
    onUnauthorized = vi.fn<() => void>()
    onBotsOnly = vi.fn<() => void>()
    setupApiClient(onUnauthorized, onBotsOnly)
  })

  it('does not record a logout reason for a 409 with a reason', async () => {
    respond(409, 'name_taken')
    const result = await client.get({ url: '/api/root/llm-upstreams' })
    expect(useAuthStore().takeLogoutReason()).toBeNull()
    expect(onUnauthorized).not.toHaveBeenCalled()
    let err: unknown
    try {
      unwrap(result)
    } catch (e) {
      err = e
    }
    expect(err).toBeInstanceOf(HttpError)
    expect((err as HttpError).reason).toBe('name_taken')
  })

  it('does not record a logout reason for a 422 and exposes field errors', async () => {
    respond(422, 'invalid_input', { errors: [{ location: 'body.base_url', message: 'invalid_url' }] })
    const result = await client.post({ url: '/api/root/llm-upstreams' })
    expect(useAuthStore().takeLogoutReason()).toBeNull()
    expect(() => unwrap(result)).toThrow(HttpError)
    try {
      unwrap(result)
    } catch (e) {
      expect((e as HttpError).errors).toEqual([{ location: 'body.base_url', message: 'invalid_url' }])
    }
  })

  it('records the reason of a 401 and redirects', async () => {
    respond(401, 'not_eligible')
    await client.get({ url: '/api/devices' })
    expect(useAuthStore().takeLogoutReason()).toBe('not_eligible')
    expect(onUnauthorized).toHaveBeenCalledOnce()
  })

  it('records the reason of a 401 on /api/me without redirecting', async () => {
    respond(401, 'not_eligible')
    await client.get({ url: '/api/me' })
    expect(useAuthStore().takeLogoutReason()).toBe('not_eligible')
    expect(onUnauthorized).not.toHaveBeenCalled()
  })

  it('rechecks the login scope on a 403 bots_only without logging out', async () => {
    respond(403, 'bots_only')
    const result = await client.get({ url: '/api/my/groups' })
    expect(onBotsOnly).toHaveBeenCalledOnce()
    expect(onUnauthorized).not.toHaveBeenCalled()
    expect(useAuthStore().takeLogoutReason()).toBeNull()
    expect(() => unwrap(result)).toThrow(HttpError)
  })

  it('leaves other 403s to the page', async () => {
    respond(403, 'forbidden')
    await client.get({ url: '/api/groups/12' })
    expect(onBotsOnly).not.toHaveBeenCalled()
    expect(onUnauthorized).not.toHaveBeenCalled()
  })
})
