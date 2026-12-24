import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useAuthStore } from './auth'

const getMe = vi.hoisted(() => vi.fn())
vi.mock('../api/gen/sdk.gen', () => ({ getMe }))

const ME = { telegram_id: 1, display_name: 'alice', is_root: false, scope: 'full' as const }

function reply(status: number, data?: unknown) {
  return { data, error: data ? undefined : {}, response: new Response(null, { status }) }
}

describe('auth store fetchMe', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    getMe.mockReset()
  })

  it('is authenticated on 200', async () => {
    getMe.mockResolvedValue(reply(200, ME))
    const auth = useAuthStore()
    expect(await auth.fetchMe()).toBe('authenticated')
    expect(auth.me).toEqual(ME)
    expect(auth.loaded).toBe(true)
  })

  it('is anonymous on 401 and forgets the user', async () => {
    const auth = useAuthStore()
    auth.me = ME
    getMe.mockResolvedValue(reply(401))
    expect(await auth.fetchMe()).toBe('anonymous')
    expect(auth.me).toBeNull()
  })

  it.each([503, 500])('is unavailable on %i and keeps the last known user', async (status) => {
    const auth = useAuthStore()
    auth.me = ME
    getMe.mockResolvedValue(reply(status))
    expect(await auth.fetchMe()).toBe('unavailable')
    expect(auth.status).toBe('unavailable')
    expect(auth.me).toEqual(ME)
  })

  it('does not invent a user when unavailable on a fresh load', async () => {
    getMe.mockResolvedValue(reply(503))
    const auth = useAuthStore()
    expect(await auth.fetchMe()).toBe('unavailable')
    expect(auth.me).toBeNull()
  })

  it('is unavailable when the request fails outright', async () => {
    getMe.mockRejectedValue(new TypeError('offline'))
    expect(await useAuthStore().fetchMe()).toBe('unavailable')
  })

  it('exposes the login scope of the user', async () => {
    const auth = useAuthStore()
    expect(auth.scope).toBe('full')
    getMe.mockResolvedValue(reply(200, { ...ME, scope: 'bots' }))
    await auth.fetchMe()
    expect(auth.scope).toBe('bots')
    getMe.mockResolvedValue(reply(200, ME))
    await auth.fetchMe()
    expect(auth.scope).toBe('full')
  })

  it('recovers after a retry', async () => {
    getMe.mockResolvedValueOnce(reply(503)).mockResolvedValueOnce(reply(200, ME))
    const auth = useAuthStore()
    await auth.fetchMe()
    expect(await auth.fetchMe()).toBe('authenticated')
    expect(auth.status).toBe('authenticated')
  })
})
