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
  getRetentionSettings: vi.fn(),
  setRetentionSettings: vi.fn(),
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

const RETENTION = { records: 10000, days: 90, usage_days: 92 }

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
    api.getRetentionSettings.mockResolvedValue(res(RETENTION))
    api.setRetentionSettings.mockImplementation(({ body }) => Promise.resolve(res(body)))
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

  it('saves how many dry runs each group may start per minute, from 1 to 60', async () => {
    api.setBlueprintSettings.mockResolvedValue(res({ group_limit: 10, send_per_minute: 5, dry_run_per_minute: 30 }))
    const w = await mountPage()
    expect(w.get('[data-testid="limit-panel"]').text()).toContain('Dry runs per group per minute')
    expect((w.get('[data-testid="dry-run-input"]').element as HTMLInputElement).value).toBe('10')
    expect(w.get('[data-testid="limit-save"]').attributes('disabled')).toBeDefined()
    for (const bad of ['0', '61', 'x']) {
      await w.get('[data-testid="dry-run-input"]').setValue(bad)
      await w.get('[data-testid="limit-panel"] form').trigger('submit')
      expect(w.get('[data-testid="dry-run-error"]').text()).toContain('1 to 60')
    }
    expect(api.setBlueprintSettings).not.toHaveBeenCalled()

    await w.get('[data-testid="dry-run-input"]').setValue('30')
    await w.get('[data-testid="limit-panel"] form').trigger('submit')
    await flushPromises()
    expect(api.setBlueprintSettings).toHaveBeenCalledWith({ body: { group_limit: 10, send_per_minute: 5, dry_run_per_minute: 30 } })
    expect((w.get('[data-testid="dry-run-input"]').element as HTMLInputElement).value).toBe('30')
    expect(w.find('[data-testid="dry-run-error"]').exists()).toBe(false)
  })

  it('shows a refused dry run rate from the server on its own input', async () => {
    api.setBlueprintSettings.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.dry_run_per_minute', message: 'out_of_range' }]))
    const w = await mountPage()
    await w.get('[data-testid="dry-run-input"]').setValue('20')
    await w.get('[data-testid="limit-panel"] form').trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="dry-run-error"]').text()).toContain('1 to 60')
    expect(w.find('[data-testid="limit-error"]').exists()).toBe(false)
    expect(w.find('[data-testid="send-error"]').exists()).toBe(false)
  })

  it('names the dry run rate in Chinese', async () => {
    i18n.global.locale.value = 'zh-CN'
    const w = await mountPage()
    expect(w.get('[data-testid="limit-panel"]').text()).toContain('试跑每群每分钟次数')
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

  it('shows the sender, reference, public page and personal channel caches with their default and maximum, and saves their times', async () => {
    const all = [
      ...KINDS.kinds,
      { kind: 'reference', ttl_seconds: 300, default_seconds: 300, max_seconds: 3600 },
      { kind: 'public_page', ttl_seconds: 86400, default_seconds: 86400, max_seconds: 604800 },
      { kind: 'personal_channel', ttl_seconds: 3600, default_seconds: 3600, max_seconds: 86400 },
    ]
    const saved = (kind: string, ttl: number) => res({ kinds: all.map((k) => (k.kind === kind ? { ...k, ttl_seconds: ttl } : k)) })
    api.getProfileCache.mockResolvedValue(res({ kinds: all }))
    const w = await mountPage()
    expect(w.findAll('[data-testid^="kind-"]').map((k) => k.attributes('data-testid'))).toEqual(['kind-sender', 'kind-reference', 'kind-public_page', 'kind-personal_channel'])
    expect(w.get('[data-testid="ttl-hint-sender"]').text()).toBe('Now 5 min, default 5 min, at most 1 h.')
    expect(w.get('[data-testid="kind-reference"]').text()).toContain('Mentioned or linked profiles')
    expect(w.get('[data-testid="kind-public_page"]').text()).toContain('t.me public pages')
    expect(w.get('[data-testid="ttl-hint-public_page"]').text()).toBe('Now 1 d, default 1 d, at most 7 d.')
    expect(w.get('[data-testid="kind-personal_channel"]').text()).toContain('Personal channels')
    expect(w.get('[data-testid="ttl-hint-personal_channel"]').text()).toBe('Now 1 h, default 1 h, at most 1 d.')

    await w.get('[data-testid="ttl-sender"]').setValue('3601')
    await w.get('[data-testid="kind-sender"]').trigger('submit')
    expect(api.setProfileCache).not.toHaveBeenCalled()
    expect(w.get('[data-testid="ttl-error-sender"]').text()).toContain('0 to 3600')

    api.setProfileCache.mockResolvedValue(saved('sender', 60))
    await w.get('[data-testid="ttl-sender"]').setValue('60')
    await w.get('[data-testid="kind-sender"]').trigger('submit')
    await flushPromises()
    expect(api.setProfileCache).toHaveBeenCalledWith({ body: { kinds: [{ kind: 'sender', ttl_seconds: 60 }] } })
    expect(w.get('[data-testid="ttl-hint-sender"]').text()).toContain('Now 1 min')

    api.setProfileCache.mockResolvedValue(saved('reference', 600))
    await w.get('[data-testid="ttl-reference"]').setValue('600')
    await w.get('[data-testid="kind-reference"]').trigger('submit')
    await flushPromises()
    expect(api.setProfileCache).toHaveBeenLastCalledWith({ body: { kinds: [{ kind: 'reference', ttl_seconds: 600 }] } })
    expect(w.get('[data-testid="ttl-hint-reference"]').text()).toContain('Now 10 min')

    await w.get('[data-testid="ttl-public_page"]').setValue('604801')
    await w.get('[data-testid="kind-public_page"]').trigger('submit')
    expect(api.setProfileCache).toHaveBeenCalledTimes(2)
    expect(w.get('[data-testid="ttl-error-public_page"]').text()).toContain('0 to 604800')

    api.setProfileCache.mockResolvedValue(saved('public_page', 172800))
    await w.get('[data-testid="ttl-public_page"]').setValue('172800')
    await w.get('[data-testid="kind-public_page"]').trigger('submit')
    await flushPromises()
    expect(api.setProfileCache).toHaveBeenLastCalledWith({ body: { kinds: [{ kind: 'public_page', ttl_seconds: 172800 }] } })
    expect(w.get('[data-testid="ttl-hint-public_page"]').text()).toContain('Now 2 d')
  })

  it('describes every shown cache kind in both languages', () => {
    for (const locale of ['en', 'zh-CN'] as const) {
      i18n.global.locale.value = locale
      for (const kind of ['sender', 'reference', 'public_page', 'personal_channel']) {
        expect(i18n.global.te(`rootSettings.kind.${kind}`)).toBe(true)
        expect(i18n.global.te(`rootSettings.kindDesc.${kind}`)).toBe(true)
      }
    }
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

  describe('retention', () => {
    const value = (w: Awaited<ReturnType<typeof mountPage>>, id: string) => (w.get(`[data-testid="${id}"]`).element as HTMLInputElement).value
    const submit = (w: Awaited<ReturnType<typeof mountPage>>) => w.get('[data-testid="retention-panel"] form').trigger('submit')

    it('loads the three values and saves them together', async () => {
      const w = await mountPage()
      expect(api.getRetentionSettings).toHaveBeenCalledTimes(1)
      expect(value(w, 'rs-records')).toBe('10000')
      expect(value(w, 'rs-days')).toBe('90')
      expect(value(w, 'rs-usage-days')).toBe('92')
      expect(w.get('[data-testid="rs-save"]').attributes('disabled')).toBeDefined()
      await w.get('[data-testid="rs-days"]').setValue('30')
      await submit(w)
      await flushPromises()
      expect(api.setRetentionSettings).toHaveBeenCalledWith({ body: { records: 10000, days: 30, usage_days: 92 } })
      expect(dialog.warning).not.toHaveBeenCalled()
      expect(toast.success).toHaveBeenCalledWith('Retention saved')
    })

    it('sends null for unlimited', async () => {
      const w = await mountPage()
      await w.get('[data-testid="rs-records-unlimited"]').setValue(true)
      await submit(w)
      await flushPromises()
      expect(api.setRetentionSettings).toHaveBeenCalledWith({ body: { records: null, days: 90, usage_days: 92 } })
    })

    it('shows unlimited values as switched on', async () => {
      api.getRetentionSettings.mockResolvedValue(res({ records: null, days: null, usage_days: null }))
      const w = await mountPage()
      for (const id of ['rs-records', 'rs-days', 'rs-usage-days']) {
        expect((w.get(`[data-testid="${id}-unlimited"]`).element as HTMLInputElement).checked).toBe(true)
        expect((w.get(`[data-testid="${id}"]`).element as HTMLInputElement).disabled).toBe(true)
      }
    })

    it('stops fewer than 35 days of usage records before sending and says why at least 35', async () => {
      const w = await mountPage()
      const panel = w.get('[data-testid="retention-panel"]')
      expect(panel.text()).toContain('At least 35 days')
      expect(panel.text()).toContain('without worker')
      await w.get('[data-testid="rs-usage-days"]').setValue('30')
      await submit(w)
      await flushPromises()
      expect(api.setRetentionSettings).not.toHaveBeenCalled()
      expect(dialog.warning).not.toHaveBeenCalled()
      expect(w.get('[data-testid="rs-usage-days-error"]').text()).toContain('35')
      expect((w.get('[data-testid="rs-usage-days"]').element as HTMLInputElement).getAttribute('aria-invalid')).toBe('true')
    })

    it('shows a refused value from the server on its own input', async () => {
      api.setRetentionSettings.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.days', message: 'out_of_range' }]))
      const w = await mountPage()
      await w.get('[data-testid="rs-days"]').setValue('100')
      await submit(w)
      await flushPromises()
      expect(w.get('[data-testid="rs-days-error"]').text()).toContain('3650')
      expect(w.find('[data-testid="rs-records-error"]').exists()).toBe(false)
      expect(w.find('[data-testid="rs-usage-days-error"]').exists()).toBe(false)
    })

    it('asks first when usage records are kept for fewer days', async () => {
      const w = await mountPage()
      await w.get('[data-testid="rs-usage-days"]').setValue('60')
      await submit(w)
      await flushPromises()
      expect(api.setRetentionSettings).not.toHaveBeenCalled()
      const opts = dialog.warning.mock.calls[0][0]
      expect(content(opts)).toContain('cannot be restored')
      opts.onPositiveClick()
      await flushPromises()
      expect(api.setRetentionSettings).toHaveBeenCalledWith({ body: { records: 10000, days: 90, usage_days: 60 } })
    })

    it('asks first when unlimited usage records get a number of days', async () => {
      api.getRetentionSettings.mockResolvedValue(res({ ...RETENTION, usage_days: null }))
      const w = await mountPage()
      await w.get('[data-testid="rs-usage-days-unlimited"]').setValue(false)
      await w.get('[data-testid="rs-usage-days"]').setValue('400')
      await submit(w)
      await flushPromises()
      expect(dialog.warning).toHaveBeenCalledTimes(1)
      expect(api.setRetentionSettings).not.toHaveBeenCalled()
    })

    it('does not ask when usage records are kept longer or as long', async () => {
      const w = await mountPage()
      await w.get('[data-testid="rs-usage-days"]').setValue('120')
      await submit(w)
      await flushPromises()
      expect(dialog.warning).not.toHaveBeenCalled()
      expect(api.setRetentionSettings).toHaveBeenLastCalledWith({ body: { records: 10000, days: 90, usage_days: 120 } })

      await w.get('[data-testid="rs-usage-days-unlimited"]').setValue(true)
      await submit(w)
      await flushPromises()
      expect(dialog.warning).not.toHaveBeenCalled()
      expect(api.setRetentionSettings).toHaveBeenLastCalledWith({ body: { records: 10000, days: 90, usage_days: null } })

      await w.get('[data-testid="rs-records"]').setValue('5000')
      await submit(w)
      await flushPromises()
      expect(dialog.warning).not.toHaveBeenCalled()
      expect(api.setRetentionSettings).toHaveBeenLastCalledWith({ body: { records: 5000, days: 90, usage_days: null } })
    })
  })
})
