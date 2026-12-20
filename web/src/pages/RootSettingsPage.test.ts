import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import RootSettingsPage from './RootSettingsPage.vue'

const api = vi.hoisted(() => ({
  getBlueprintSettings: vi.fn(),
  setBlueprintSettings: vi.fn(),
  previewAllBlueprintGc: vi.fn(),
  runAllBlueprintGc: vi.fn(),
  getProfileCache: vi.fn(),
  setProfileCache: vi.fn(),
  clearProfileCache: vi.fn(),
  getGrantDefaults: vi.fn(),
  setGrantDefaults: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const dialog = vi.hoisted(() => ({ warning: vi.fn() }))
const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({ ...(await orig<typeof import('naive-ui')>()), useDialog: () => dialog, useMessage: () => toast }))

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number, reason = '', errors: unknown[] = []) {
  return { data: undefined, error: { status, errors }, response: new Response(null, { status, headers: reason ? { 'X-Rulegram-Reason': reason } : undefined }) }
}

const GRANTS = { references: true, public_pages: false, images: false, personal_channel: false, image_storage: false }

const KINDS = { kinds: [{ kind: 'sender', ttl_seconds: 300, default_seconds: 300, max_seconds: 3600 }] }

async function mountPage() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/root/settings', component: RootSettingsPage },
      { path: '/:p(.*)*', component: { template: '<div />' } },
    ],
  })
  await router.push('/root/settings')
  const wrapper = mount(RootSettingsPage, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return wrapper
}

function content(opts: { content: unknown }) {
  const c = opts.content
  if (typeof c === 'string') return c
  return mount({ render: c as () => unknown }, { global: { plugins: [i18n] } }).text()
}

enableAutoUnmount(afterEach)

describe('RootSettingsPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    for (const fn of [...Object.values(api), dialog.warning, toast.success, toast.error]) fn.mockReset()
    api.getBlueprintSettings.mockResolvedValue(res({ group_limit: 10, send_per_minute: 5, dry_run_per_minute: 10 }))
    api.previewAllBlueprintGc.mockResolvedValue(res({ groups: 3, versions: 17 }))
    api.getProfileCache.mockResolvedValue(res(KINDS))
    api.getGrantDefaults.mockResolvedValue(res(GRANTS))
  })

  it('shows the default of each enrichment item and image storage, and saves all five when one changes', async () => {
    api.setGrantDefaults.mockImplementation(({ body }) => Promise.resolve(res(body)))
    const w = await mountPage()
    const panel = w.get('[data-testid="grants-panel"]')
    expect(panel.text()).toContain('Material enrichment and image storage')
    const checked = (item: string) => (w.get(`[data-testid="grant-${item}"]`).element as HTMLInputElement).checked
    expect(['references', 'public_pages', 'images', 'personal_channel', 'image_storage'].map(checked)).toEqual([true, false, false, false, false])
    expect(w.get('[data-testid="grant-state-references"]').text()).toBe('Allowed')
    expect(w.get('[data-testid="grant-state-images"]').text()).toBe('Not allowed')

    await w.get('[data-testid="grant-images"]').setValue(true)
    await flushPromises()
    expect(api.setGrantDefaults).toHaveBeenCalledWith({ body: { ...GRANTS, images: true } })
    expect(Object.keys(api.setGrantDefaults.mock.calls[0][0].body).sort()).toEqual(['image_storage', 'images', 'personal_channel', 'public_pages', 'references'])
    expect(checked('images')).toBe(true)
    expect(w.get('[data-testid="grant-state-images"]').text()).toBe('Allowed')
    expect(toast.success).toHaveBeenCalledWith('Defaults saved')
  })

  it('puts the switch back when saving the defaults fails', async () => {
    api.setGrantDefaults.mockResolvedValue(failed(500))
    const w = await mountPage()
    await w.get('[data-testid="grant-public_pages"]').setValue(true)
    await flushPromises()
    expect((w.get('[data-testid="grant-public_pages"]').element as HTMLInputElement).checked).toBe(false)
    expect(w.find('[data-testid="grants-error"]').exists()).toBe(true)
  })

  it('saves the default blueprint limit per group', async () => {
    api.setBlueprintSettings.mockResolvedValue(res({ group_limit: 30, send_per_minute: 5, dry_run_per_minute: 10 }))
    const w = await mountPage()
    expect((w.get('[data-testid="limit-input"]').element as HTMLInputElement).value).toBe('10')
    expect(w.get('[data-testid="limit-save"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="limit-input"]').setValue('1001')
    await w.get('[data-testid="limit-panel"] form').trigger('submit')
    expect(api.setBlueprintSettings).not.toHaveBeenCalled()
    expect(w.get('[data-testid="limit-error"]').text()).toContain('1 to 1000')

    await w.get('[data-testid="limit-input"]').setValue('30')
    await w.get('[data-testid="limit-panel"] form').trigger('submit')
    await flushPromises()
    expect(api.setBlueprintSettings).toHaveBeenCalledWith({ body: { group_limit: 30, send_per_minute: 5, dry_run_per_minute: 10 } })
    expect(toast.success).toHaveBeenCalledWith('Default blueprint limit saved')
  })

  it('saves how many messages each group may send per minute together with the limit', async () => {
    api.setBlueprintSettings.mockResolvedValue(res({ group_limit: 10, send_per_minute: 1, dry_run_per_minute: 10 }))
    const w = await mountPage()
    expect((w.get('[data-testid="send-input"]').element as HTMLInputElement).value).toBe('5')
    await w.get('[data-testid="send-input"]').setValue('21')
    expect(w.get('[data-testid="limit-save"]').attributes('disabled')).toBeUndefined()
    await w.get('[data-testid="limit-panel"] form').trigger('submit')
    expect(api.setBlueprintSettings).not.toHaveBeenCalled()
    expect(w.get('[data-testid="send-error"]').text()).toContain('1 to 20')

    await w.get('[data-testid="send-input"]').setValue('1')
    await w.get('[data-testid="limit-panel"] form').trigger('submit')
    await flushPromises()
    expect(api.setBlueprintSettings).toHaveBeenCalledWith({ body: { group_limit: 10, send_per_minute: 1, dry_run_per_minute: 10 } })
    expect((w.get('[data-testid="send-input"]').element as HTMLInputElement).value).toBe('1')
  })

  it('shows a refused rate from the server on its own input', async () => {
    api.setBlueprintSettings.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.send_per_minute', message: 'out_of_range' }]))
    const w = await mountPage()
    await w.get('[data-testid="send-input"]').setValue('3')
    await w.get('[data-testid="limit-panel"] form').trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="send-error"]').text()).toContain('1 to 20')
    expect(w.find('[data-testid="limit-error"]').exists()).toBe(false)
  })

  it('previews cleaning up every group, confirms that deleted versions cannot be restored, and lists the results', async () => {
    api.runAllBlueprintGc.mockResolvedValue(
      res({
        results: [
          { group_id: 12, title: 'Some Group', deleted: 5, error: null },
          { group_id: 13, title: 'Other', deleted: 0, error: 'internal' },
        ],
      }),
    )
    const w = await mountPage()
    expect(w.get('[data-testid="gc-preview"]').text()).toContain('3groups')
    expect(w.get('[data-testid="gc-preview"]').text()).toContain('17versions can be cleaned up')
    expect(api.runAllBlueprintGc).not.toHaveBeenCalled()

    await w.get('[data-testid="gc-run"]').trigger('click')
    const opts = dialog.warning.mock.calls[0][0]
    const text = content(opts)
    expect(text).toContain('3 groups and 17 versions')
    expect(text).toContain('Deleted versions cannot be restored')
    opts.onPositiveClick()
    await flushPromises()
    expect(api.runAllBlueprintGc).toHaveBeenCalledTimes(1)
    expect(w.get('[data-testid="gc-summary"]').text()).toContain('5 versions deleted across 2 groups')
    expect(w.get('[data-testid="gc-summary"]').text()).toContain('1 groups failed')
    expect(w.get('[data-testid="gc-result-12"]').text()).toContain('Some Group')
    expect(w.get('[data-testid="gc-result-12"]').text()).toContain('Done')
    expect(w.get('[data-testid="gc-result-13"]').text()).toContain('Failed')
  })

  it('does not offer to clean up when there is nothing to delete', async () => {
    api.previewAllBlueprintGc.mockResolvedValue(res({ groups: 0, versions: 0 }))
    const w = await mountPage()
    expect(w.get('[data-testid="gc-run"]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-testid="gc-preview"]').text()).toContain('There are no old versions to clean up')
  })

  it('shows only the sender profile cache with its default and maximum, and saves its time', async () => {
    api.getProfileCache.mockResolvedValue(res({ kinds: [...KINDS.kinds, { kind: 'reference', ttl_seconds: 60, default_seconds: 60, max_seconds: 600 }] }))
    api.setProfileCache.mockResolvedValue(res({ kinds: [{ ...KINDS.kinds[0], ttl_seconds: 60 }] }))
    const w = await mountPage()
    expect(w.findAll('[data-testid^="kind-"]').map((k) => k.attributes('data-testid'))).toEqual(['kind-sender'])
    expect(w.get('[data-testid="ttl-hint-sender"]').text()).toBe('Now 5 min, default 5 min, at most 1 h.')

    await w.get('[data-testid="ttl-sender"]').setValue('3601')
    await w.get('[data-testid="kind-sender"]').trigger('submit')
    expect(api.setProfileCache).not.toHaveBeenCalled()
    expect(w.get('[data-testid="ttl-error-sender"]').text()).toContain('0 to 3600')

    await w.get('[data-testid="ttl-sender"]').setValue('60')
    await w.get('[data-testid="kind-sender"]').trigger('submit')
    await flushPromises()
    expect(api.setProfileCache).toHaveBeenCalledWith({ body: { kinds: [{ kind: 'sender', ttl_seconds: 60 }] } })
    expect(w.get('[data-testid="ttl-hint-sender"]').text()).toContain('Now 1 min')
  })

  it('shows a refused cache time from the server', async () => {
    api.setProfileCache.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.kinds[0].ttl_seconds', message: 'out_of_range' }]))
    const w = await mountPage()
    await w.get('[data-testid="ttl-sender"]').setValue('0')
    await w.get('[data-testid="kind-sender"]').trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="ttl-error-sender"]').text()).toContain('0 to 3600')
  })

  it('clears one kind or every kind after confirming', async () => {
    api.clearProfileCache.mockResolvedValue({ data: undefined, response: new Response(null, { status: 204 }) })
    const w = await mountPage()
    await w.get('[data-testid="clear-sender"]').trigger('click')
    expect(api.clearProfileCache).not.toHaveBeenCalled()
    expect(dialog.warning.mock.calls[0][0].title).toBe('Clear the Sender profile cache')
    dialog.warning.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    expect(api.clearProfileCache).toHaveBeenLastCalledWith({ body: { kind: 'sender' } })
    expect(toast.success).toHaveBeenLastCalledWith('Sender profile cache cleared')

    await w.get('[data-testid="clear-all"]').trigger('click')
    dialog.warning.mock.calls[1][0].onPositiveClick()
    await flushPromises()
    expect(api.clearProfileCache).toHaveBeenLastCalledWith({ body: { kind: null } })
    expect(toast.success).toHaveBeenLastCalledWith('Profile cache cleared')
  })

  it('shows not found to a non-Root user', async () => {
    api.getBlueprintSettings.mockResolvedValue(failed(404))
    api.previewAllBlueprintGc.mockResolvedValue(failed(404))
    api.getProfileCache.mockResolvedValue(failed(404))
    api.getGrantDefaults.mockResolvedValue(failed(404))
    const w = await mountPage()
    expect(w.find('[data-testid="not-found"]').exists()).toBe(true)
    expect(w.find('[data-testid="limit-panel"]').exists()).toBe(false)
  })
})
