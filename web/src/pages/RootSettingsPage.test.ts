import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { h } from 'vue'
import { RouterView, createMemoryHistory, createRouter } from 'vue-router'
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
  getLookupBudgetDefaults: vi.fn(),
  setLookupBudgetDefaults: vi.fn(),
  getRetentionSettings: vi.fn(),
  setRetentionSettings: vi.fn(),
  getRecordExportSettings: vi.fn(),
  setRecordExportSettings: vi.fn(),
  getGroupKvSettings: vi.fn(),
  setGroupKvSettings: vi.fn(),
  getBotSettings: vi.fn(),
  setBotSettings: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const dialog = vi.hoisted(() => ({ warning: vi.fn(), error: vi.fn() }))
const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({ ...(await orig<typeof import('naive-ui')>()), useDialog: () => dialog, useMessage: () => toast }))

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number, reason = '', errors: unknown[] = []) {
  return { data: undefined, error: { status, errors }, response: new Response(null, { status, headers: reason ? { 'X-Madoumaki-Reason': reason } : undefined }) }
}

const GRANTS = { references: true, public_pages: false, images: false, personal_channel: false, image_storage: false }

const RETENTION = { records: 10000, days: 90, usage_days: 92 }

const EXPORTS = {
  window_start: '03:00',
  window_end: '06:00',
  concurrency: 1,
  batch_gap_minutes: 5,
  limit_count: 1,
  limit_period: 'day',
  ttl_days: 7,
  max_bytes: 2147483648,
  timezone: 'Asia/Shanghai',
  backend: { id: 'main', type: 'local' },
}

const EXPORTS_BODY = {
  window_start: '03:00',
  window_end: '06:00',
  concurrency: 1,
  batch_gap_minutes: 5,
  limit_count: 1,
  limit_period: 'day',
  ttl_days: 7,
  max_bytes: 2147483648,
}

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
    for (const fn of [...Object.values(api), dialog.warning, dialog.error, toast.success, toast.error]) fn.mockReset()
    dialog.warning.mockReturnValue({})
    dialog.error.mockReturnValue({})
    api.getBlueprintSettings.mockResolvedValue(res({ group_limit: 10, send_per_minute: 5, dry_run_per_minute: 10 }))
    api.previewAllBlueprintGc.mockResolvedValue(res({ groups: 3, versions: 17 }))
    api.getProfileCache.mockResolvedValue(res(KINDS))
    api.getGrantDefaults.mockResolvedValue(res(GRANTS))
    api.getLookupBudgetDefaults.mockResolvedValue(res({ lookups: 8, window_seconds: 10 }))
    api.getRetentionSettings.mockResolvedValue(res(RETENTION))
    api.setRetentionSettings.mockImplementation(({ body }) => Promise.resolve(res(body)))
    api.getRecordExportSettings.mockResolvedValue(res(EXPORTS))
    api.setRecordExportSettings.mockImplementation(({ body }) => Promise.resolve(res({ ...EXPORTS, ...body })))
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

  it('saves the default lookup budget', async () => {
    api.setLookupBudgetDefaults.mockImplementation(({ body }) => Promise.resolve(res(body)))
    const w = await mountPage()
    const lookups = w.get('[data-testid="budget-lookups-input"]')
    expect((lookups.element as HTMLInputElement).value).toBe('8')
    expect((w.get('[data-testid="budget-window-input"]').element as HTMLInputElement).value).toBe('10')
    await lookups.setValue('20')
    await w.get('[data-testid="budget-window-input"]').setValue('30')
    await w.get('[data-testid="budget-form"]').trigger('submit')
    await flushPromises()
    expect(api.setLookupBudgetDefaults).toHaveBeenCalledWith({ body: { lookups: 20, window_seconds: 30 } })
    expect(toast.success).toHaveBeenCalledWith('Lookup budget saved')
  })

  it('refuses an out-of-range lookup budget before and after the server', async () => {
    const w = await mountPage()
    await w.get('[data-testid="budget-lookups-input"]').setValue('51')
    await w.get('[data-testid="budget-form"]').trigger('submit')
    await flushPromises()
    expect(api.setLookupBudgetDefaults).not.toHaveBeenCalled()
    expect(w.get('[data-testid="budget-lookups-error"]').text()).toBe('Enter a whole number from 1 to 50')

    api.setLookupBudgetDefaults.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.window_seconds', message: 'out_of_range' }]))
    await w.get('[data-testid="budget-lookups-input"]').setValue('5')
    await w.get('[data-testid="budget-form"]').trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="budget-window-error"]').text()).toBe('Enter a whole number from 1 to 60')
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
    expect(toast.success).toHaveBeenCalledWith('Blueprint defaults saved')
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
    expect(dialog.warning).not.toHaveBeenCalled()
    const opts = dialog.error.mock.calls[0][0]
    const text = content(opts)
    expect(text).toContain('3 groups and 17 versions')
    expect(text).toContain('Deleted versions cannot be restored')
    await opts.onPositiveClick()
    await flushPromises()
    expect(api.runAllBlueprintGc).toHaveBeenCalledTimes(1)
    expect(w.get('[data-testid="gc-summary"]').text()).toContain('5 versions deleted across 2 groups')
    expect(w.get('[data-testid="gc-summary"]').text()).toContain('1 group failed')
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

    expect((w.get('[data-testid="ttl-sender"]').element as HTMLInputElement).value).toBe('5')
    expect(w.get('[data-testid="ttl-unit-sender-m"]').attributes('aria-checked')).toBe('true')
    await w.get('[data-testid="ttl-sender"]').setValue('61')
    await w.get('[data-testid="kind-sender"]').trigger('submit')
    expect(api.setProfileCache).not.toHaveBeenCalled()
    expect(w.get('[data-testid="ttl-error-sender"]').text()).toContain('1 h')

    api.setProfileCache.mockResolvedValue(saved('sender', 60))
    await w.get('[data-testid="ttl-sender"]').setValue('1')
    await w.get('[data-testid="kind-sender"]').trigger('submit')
    await flushPromises()
    expect(api.setProfileCache).toHaveBeenCalledWith({ body: { kinds: [{ kind: 'sender', ttl_seconds: 60 }] } })
    expect(w.get('[data-testid="ttl-hint-sender"]').text()).toContain('Now 1 min')

    api.setProfileCache.mockResolvedValue(saved('reference', 600))
    await w.get('[data-testid="ttl-unit-reference-s"]').trigger('click')
    expect((w.get('[data-testid="ttl-reference"]').element as HTMLInputElement).value).toBe('300')
    await w.get('[data-testid="ttl-reference"]').setValue('600')
    await w.get('[data-testid="kind-reference"]').trigger('submit')
    await flushPromises()
    expect(api.setProfileCache).toHaveBeenLastCalledWith({ body: { kinds: [{ kind: 'reference', ttl_seconds: 600 }] } })
    expect(w.get('[data-testid="ttl-hint-reference"]').text()).toContain('Now 10 min')

    expect(w.get('[data-testid="ttl-unit-public_page-d"]').attributes('aria-checked')).toBe('true')
    await w.get('[data-testid="ttl-public_page"]').setValue('8')
    await w.get('[data-testid="kind-public_page"]').trigger('submit')
    expect(api.setProfileCache).toHaveBeenCalledTimes(2)
    expect(w.get('[data-testid="ttl-error-public_page"]').text()).toContain('7 d')

    api.setProfileCache.mockResolvedValue(saved('public_page', 172800))
    await w.get('[data-testid="ttl-public_page"]').setValue('2')
    await w.get('[data-testid="kind-public_page"]').trigger('submit')
    await flushPromises()
    expect(api.setProfileCache).toHaveBeenLastCalledWith({ body: { kinds: [{ kind: 'public_page', ttl_seconds: 172800 }] } })
    expect(w.get('[data-testid="ttl-hint-public_page"]').text()).toContain('Now 2 d')
  })

  it('describes every shown cache kind in both languages', () => {
    for (const locale of ['en', 'zh-CN'] as const) {
      i18n.global.locale.value = locale
      for (const kind of ['sender', 'reference', 'public_page', 'personal_channel', 'sticker_set', 'custom_emoji']) {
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
    expect(w.get('[data-testid="ttl-error-sender"]').text()).toContain('1 h')
  })

  it('clears one kind or every kind after confirming', async () => {
    api.clearProfileCache.mockResolvedValue({ data: undefined, response: new Response(null, { status: 204 }) })
    const w = await mountPage()
    await w.get('[data-testid="clear-sender"]').trigger('click')
    expect(api.clearProfileCache).not.toHaveBeenCalled()
    expect(dialog.warning.mock.calls[0][0].title).toBe('Clear the Sender profile cache')
    await dialog.warning.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    expect(api.clearProfileCache).toHaveBeenLastCalledWith({ body: { kind: 'sender' } })
    expect(toast.success).toHaveBeenLastCalledWith('Sender profile cache cleared')

    await w.get('[data-testid="clear-all"]').trigger('click')
    await dialog.warning.mock.calls[1][0].onPositiveClick()
    await flushPromises()
    expect(api.clearProfileCache).toHaveBeenLastCalledWith({ body: { kind: null } })
    expect(toast.success).toHaveBeenLastCalledWith('Profile cache cleared')
  })

  it('shows a save failure that is not about one value above the blueprint defaults, not under the first input', async () => {
    api.setBlueprintSettings.mockResolvedValue(failed(503))
    const w = await mountPage()
    await w.get('[data-testid="limit-input"]').setValue('30')
    await w.get('[data-testid="limit-panel"] form').trigger('submit')
    await flushPromises()
    expect(w.find('[data-testid="limit-error"]').exists()).toBe(false)
    expect(w.get('[data-testid="limit-form-error"]').text()).toBe('Service unavailable')
  })

  it('marks unsaved blueprint defaults and discards them', async () => {
    const w = await mountPage()
    const panel = () => w.get('[data-testid="limit-panel"]')
    expect(panel().find('[data-testid="unsaved"]').exists()).toBe(false)
    await w.get('[data-testid="limit-input"]').setValue('30')
    expect(panel().get('[data-testid="unsaved"]').text()).toBe('Unsaved')
    await panel().get('[data-testid="discard"]').trigger('click')
    expect((w.get('[data-testid="limit-input"]').element as HTMLInputElement).value).toBe('10')
    expect(w.get('[data-testid="limit-save"]').attributes('disabled')).toBeDefined()
  })

  it('ties the blueprint limit input to its hint and its error', async () => {
    const w = await mountPage()
    const el = w.get('[data-testid="limit-input"]').element as HTMLInputElement
    expect(w.get(`[id="${el.getAttribute('aria-describedby')}"]`).text()).toContain('cannot create')
    await w.get('[data-testid="limit-input"]').setValue('0')
    await w.get('[data-testid="limit-panel"] form').trigger('submit')
    expect(el.getAttribute('aria-describedby')).toBe(w.get('[data-testid="limit-error"]').attributes('id'))
  })

  it('names the blueprint defaults panel after all three limits', async () => {
    const w = await mountPage()
    expect(w.get('[data-testid="limit-panel"] h2').text()).toBe('Blueprint defaults')
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(w.get('[data-testid="limit-panel"] h2').text()).toBe('蓝图默认限制')
  })

  it('lists every panel at the top and says which panel takes effect at once', async () => {
    const w = await mountPage()
    const links = w.findAll('[data-testid="settings-toc"] a')
    expect(links.length).toBe(8)
    for (const a of links) expect(w.find(a.attributes('href')!).exists()).toBe(true)
    expect(w.get('[data-testid="grants-panel"] [data-testid="instant"]').text()).toBe('Takes effect at once')
  })

  it('asks before leaving with unsaved changes', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/root/settings', component: RootSettingsPage },
        { path: '/:p(.*)*', component: { render: () => h('div') } },
      ],
    })
    await router.push('/root/settings')
    const w = mount({ render: () => h(RouterView) }, { global: { plugins: [router, i18n] } })
    await flushPromises()
    await w.get('[data-testid="limit-input"]').setValue('30')
    void router.push('/elsewhere')
    await flushPromises()
    expect(dialog.warning).toHaveBeenCalledTimes(1)
    expect(router.currentRoute.value.path).toBe('/root/settings')
  })

  it('says in the cache panel when clearing fails', async () => {
    api.clearProfileCache.mockResolvedValue(failed(500))
    const w = await mountPage()
    await w.get('[data-testid="clear-sender"]').trigger('click')
    await dialog.warning.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    expect(toast.error).not.toHaveBeenCalled()
    expect(w.get('[data-testid="cache-panel"] [data-testid="cache-error"]').text()).toContain('did not finish')
  })

  it('moves between the size units with the arrow keys', async () => {
    api.getRecordExportSettings.mockResolvedValue(res(EXPORTS))
    const w = await mountPage()
    await w.get('[data-testid="re-unit-gb"]').trigger('keydown', { key: 'ArrowLeft' })
    expect(w.get('[data-testid="re-unit-mb"]').attributes('aria-checked')).toBe('true')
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
      expect(dialog.error).not.toHaveBeenCalled()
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
      expect(dialog.error).not.toHaveBeenCalled()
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
      const opts = dialog.error.mock.calls[0][0]
      expect(content(opts)).toContain('cannot be restored')
      await opts.onPositiveClick()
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
      expect(dialog.error).toHaveBeenCalledTimes(1)
      expect(api.setRetentionSettings).not.toHaveBeenCalled()
    })

    it('does not ask when usage records are kept longer or as long', async () => {
      const w = await mountPage()
      await w.get('[data-testid="rs-usage-days"]').setValue('120')
      await submit(w)
      await flushPromises()
      expect(dialog.error).not.toHaveBeenCalled()
      expect(api.setRetentionSettings).toHaveBeenLastCalledWith({ body: { records: 10000, days: 90, usage_days: 120 } })

      await w.get('[data-testid="rs-usage-days-unlimited"]').setValue(true)
      await submit(w)
      await flushPromises()
      expect(dialog.error).not.toHaveBeenCalled()
      expect(api.setRetentionSettings).toHaveBeenLastCalledWith({ body: { records: 10000, days: 90, usage_days: null } })

      await w.get('[data-testid="rs-records"]').setValue('5000')
      await submit(w)
      await flushPromises()
      expect(dialog.error).not.toHaveBeenCalled()
      expect(api.setRetentionSettings).toHaveBeenLastCalledWith({ body: { records: 5000, days: 90, usage_days: null } })
    })
  })

  describe('group KV store', () => {
    const input = (w: Awaited<ReturnType<typeof mountPage>>, id: string) => w.get(`[data-testid="${id}"]`).element as HTMLInputElement
    const submit = (w: Awaited<ReturnType<typeof mountPage>>) => w.get('[data-testid="kv-panel"] form').trigger('submit')

    beforeEach(() => {
      api.getGroupKvSettings.mockResolvedValue(res({ item_limit: 2000, rate: 10, burst: 30 }))
      api.setGroupKvSettings.mockImplementation(({ body }) => Promise.resolve(res(body)))
    })

    it('loads the three defaults after the record export panel and saves them together', async () => {
      const w = await mountPage()
      expect(api.getGroupKvSettings).toHaveBeenCalledTimes(1)
      const panel = w.get('[data-testid="kv-panel"]')
      expect(w.get('[data-testid="re-panel"]').element.nextElementSibling).toBe(panel.element)
      expect(panel.text()).toContain('Group KV store')
      expect(input(w, 'kv-item-limit').value).toBe('2000')
      expect(input(w, 'kv-rate').value).toBe('10')
      expect(input(w, 'kv-burst').value).toBe('30')
      expect(w.get('[data-testid="kv-save"]').attributes('disabled')).toBeDefined()
      await w.get('[data-testid="kv-item-limit"]').setValue('5000')
      await submit(w)
      await flushPromises()
      expect(api.setGroupKvSettings).toHaveBeenCalledWith({ body: { item_limit: 5000, rate: 10, burst: 30 } })
      expect(toast.success).toHaveBeenCalledWith('Group KV store defaults saved')
    })

    it('gives each of the three an unlimited switch and turns per second and burst unlimited together', async () => {
      const w = await mountPage()
      for (const id of ['kv-item-limit', 'kv-rate', 'kv-burst']) expect(w.find(`[data-testid="${id}-unlimited"]`).exists()).toBe(true)
      await w.get('[data-testid="kv-item-limit-unlimited"]').setValue(true)
      expect(input(w, 'kv-rate-unlimited').checked).toBe(false)
      await w.get('[data-testid="kv-rate-unlimited"]').setValue(true)
      expect(input(w, 'kv-burst-unlimited').checked).toBe(true)
      expect(input(w, 'kv-burst').disabled).toBe(true)
      await w.get('[data-testid="kv-burst-unlimited"]').setValue(false)
      expect(input(w, 'kv-rate-unlimited').checked).toBe(false)
      expect(input(w, 'kv-rate').value).toBe('10')
      await w.get('[data-testid="kv-burst-unlimited"]').setValue(true)
      expect(input(w, 'kv-rate-unlimited').checked).toBe(true)
      await submit(w)
      await flushPromises()
      expect(api.setGroupKvSettings).toHaveBeenCalledWith({ body: { item_limit: -1, rate: -1, burst: -1 } })
    })

    it('shows -1 as unlimited', async () => {
      api.getGroupKvSettings.mockResolvedValue(res({ item_limit: -1, rate: -1, burst: -1 }))
      const w = await mountPage()
      for (const id of ['kv-item-limit', 'kv-rate', 'kv-burst']) {
        expect(input(w, `${id}-unlimited`).checked).toBe(true)
        expect(input(w, id).disabled).toBe(true)
      }
    })

    it('warns when the rate is unlimited that such groups are not queued', async () => {
      const w = await mountPage()
      expect(w.find('[data-testid="kv-unlimited-warning"]').exists()).toBe(false)
      await w.get('[data-testid="kv-rate-unlimited"]').setValue(true)
      const warn = w.get('[data-testid="kv-unlimited-warning"]')
      expect(warn.classes()).toContain('rg-fieldset-warn')
      expect(warn.text()).toContain('not queued')
      expect(warn.text()).toContain('one group cannot overwhelm the whole machine')
    })

    it('says how long the queue can get at 600 waiting for the rate in the box', async () => {
      const w = await mountPage()
      const note = () => w.get('[data-testid="kv-queue-note"]').text()
      expect(note()).toContain('600')
      expect(note()).toContain('60 seconds')
      expect(note()).toContain('maximum wait')
      await w.get('[data-testid="kv-rate"]').setValue('20')
      expect(note()).toContain('30 seconds')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(note()).toContain('最多排 600 个')
      expect(note()).toContain('30 秒')
    })

    it('stops values out of range before sending', async () => {
      const w = await mountPage()
      await w.get('[data-testid="kv-rate"]').setValue('2000')
      await w.get('[data-testid="kv-burst"]').setValue('')
      await submit(w)
      await flushPromises()
      expect(api.setGroupKvSettings).not.toHaveBeenCalled()
      expect(w.get('[data-testid="kv-rate-error"]').text()).toContain('1000')
      expect(w.find('[data-testid="kv-burst-error"]').exists()).toBe(true)
    })

    it('shows a refused value from the server on its own input', async () => {
      api.setGroupKvSettings.mockResolvedValue(failed(422, '', [{ location: 'body.item_limit', message: 'out_of_range' }]))
      const w = await mountPage()
      await w.get('[data-testid="kv-item-limit"]').setValue('5000')
      await submit(w)
      await flushPromises()
      expect(w.get('[data-testid="kv-item-limit-error"]').text()).toContain('10000000')
      expect(w.find('[data-testid="kv-error"]').exists()).toBe(false)
    })

    it('says so and offers a retry when the defaults do not load', async () => {
      api.getGroupKvSettings.mockResolvedValue(failed(500))
      const w = await mountPage()
      expect(w.find('[data-testid="kv-load-failed"]').exists()).toBe(true)
      api.getGroupKvSettings.mockResolvedValue(res({ item_limit: 2000, rate: 10, burst: 30 }))
      await w.get('[data-testid="kv-retry"]').trigger('click')
      await flushPromises()
      expect(input(w, 'kv-item-limit').value).toBe('2000')
    })
  })

  describe('user bots', () => {
    type W = Awaited<ReturnType<typeof mountPage>>
    const BOTS = { register_per_minute: 2, register_per_day: 10, total_limit: 200, per_user_limit: 2, recycle_days: 30 }
    const input = (w: W, id: string) => w.get(`[data-testid="${id}"]`).element as HTMLInputElement
    const submit = (w: W) => w.get('[data-testid="bots-panel"] form').trigger('submit')

    beforeEach(() => {
      api.getBotSettings.mockResolvedValue(res(BOTS))
      api.setBotSettings.mockImplementation(({ body }) => Promise.resolve(res(body)))
    })

    it('shows the five settings after the group KV panel and saves all five together', async () => {
      const w = await mountPage()
      const panel = w.get('[data-testid="bots-panel"]')
      expect(w.get('[data-testid="kv-panel"]').element.nextElementSibling).toBe(panel.element)
      expect(panel.text()).toContain('User bots')
      expect(panel.get('a[href="/root/bots"]').text()).toContain('View all user bots')
      expect(['bs-per-minute', 'bs-per-day', 'bs-total', 'bs-per-user', 'bs-recycle'].map((id) => input(w, id).value)).toEqual(['2', '10', '200', '2', '30'])
      expect(input(w, 'bs-recycle-unlimited').checked).toBe(false)
      expect(w.find('[data-testid="bs-recycle-warning"]').exists()).toBe(false)
      expect(w.get('[data-testid="bs-save"]').attributes('disabled')).toBeDefined()

      await w.get('[data-testid="bs-total"]').setValue('300')
      expect(w.get('[data-testid="bs-save"]').attributes('disabled')).toBeUndefined()
      await submit(w)
      await flushPromises()
      expect(api.setBotSettings).toHaveBeenCalledWith({ body: { ...BOTS, total_limit: 300 } })
      expect(toast.success).toHaveBeenCalledWith('User bot settings saved')
      expect(w.get('[data-testid="bs-save"]').attributes('disabled')).toBeDefined()
    })

    it('stops each value outside its range before sending', async () => {
      const w = await mountPage()
      await w.get('[data-testid="bs-per-minute"]').setValue('61')
      await w.get('[data-testid="bs-per-day"]').setValue('0')
      await w.get('[data-testid="bs-total"]').setValue('501')
      await w.get('[data-testid="bs-per-user"]').setValue('101')
      await w.get('[data-testid="bs-recycle"]').setValue('6')
      await submit(w)
      await flushPromises()
      expect(api.setBotSettings).not.toHaveBeenCalled()
      expect(w.get('[data-testid="bs-per-minute-error"]').text()).toBe('Enter a whole number from 1 to 60')
      expect(w.get('[data-testid="bs-per-day-error"]').text()).toContain('1000')
      expect(w.get('[data-testid="bs-total-error"]').text()).toContain('500')
      expect(w.get('[data-testid="bs-per-user-error"]').text()).toContain('100')
      expect(w.get('[data-testid="bs-recycle-error"]').text()).toBe('Enter a whole number from 7 to 365')
      expect(input(w, 'bs-total').getAttribute('aria-invalid')).toBe('true')

      await w.get('[data-testid="bs-recycle"]').setValue('')
      await submit(w)
      expect(w.get('[data-testid="bs-recycle-error"]').text()).toContain('Never recycle')
    })

    it('warns about never recycling and sends 0 for it', async () => {
      const w = await mountPage()
      await w.get('[data-testid="bs-recycle-unlimited"]').setValue(true)
      expect(input(w, 'bs-recycle').disabled).toBe(true)
      expect(input(w, 'bs-recycle').placeholder).toBe('Never recycle')
      expect(w.get('[data-testid="bs-recycle-warning"]').text()).toBe(
        'Idle bots are kept forever, and people with bots can always sign in under allowlist mode.',
      )
      await submit(w)
      await flushPromises()
      expect(api.setBotSettings).toHaveBeenCalledWith({ body: { ...BOTS, recycle_days: 0 } })
      expect(input(w, 'bs-recycle-unlimited').checked).toBe(true)
      expect(w.find('[data-testid="bs-recycle-warning"]').exists()).toBe(true)
    })

    it('shows the warning in Chinese when recycling is already off', async () => {
      i18n.global.locale.value = 'zh-CN'
      api.getBotSettings.mockResolvedValue(res({ ...BOTS, recycle_days: 0 }))
      const w = await mountPage()
      expect(input(w, 'bs-recycle-unlimited').checked).toBe(true)
      expect(w.get('[data-testid="bs-recycle-warning"]').text()).toBe('闲置的 Bot 会一直保留，名下有 Bot 的人在白名单模式下一直能登录。')
      await w.get('[data-testid="bs-recycle-unlimited"]').setValue(false)
      expect(input(w, 'bs-recycle').value).toBe('')
      expect(w.find('[data-testid="bs-recycle-warning"]').exists()).toBe(false)
    })

    it('shows a value the server refuses on its own input', async () => {
      api.setBotSettings.mockResolvedValue(failed(422, '', [{ location: 'body.per_user_limit', message: 'out_of_range' }]))
      const w = await mountPage()
      await w.get('[data-testid="bs-per-user"]').setValue('5')
      await submit(w)
      await flushPromises()
      expect(w.get('[data-testid="bs-per-user-error"]').text()).toContain('100')
      expect(w.find('[data-testid="bs-error"]').exists()).toBe(false)
    })

    it('says so and offers a retry when the settings do not load', async () => {
      api.getBotSettings.mockResolvedValue(failed(500))
      const w = await mountPage()
      expect(w.find('[data-testid="bs-load-failed"]').exists()).toBe(true)
      api.getBotSettings.mockResolvedValue(res(BOTS))
      await w.get('[data-testid="bs-retry"]').trigger('click')
      await flushPromises()
      expect(input(w, 'bs-per-day').value).toBe('10')
    })
  })

  describe('record exports', () => {
    type W = Awaited<ReturnType<typeof mountPage>>
    const input = (w: W, id: string) => w.get(`[data-testid="${id}"]`).element as HTMLInputElement
    const submit = (w: W) => w.get('[data-testid="re-panel"] form').trigger('submit')

    it('loads every setting after the retention panel, saves all eight together and shows the timezone and backend', async () => {
      const w = await mountPage()
      expect(api.getRecordExportSettings).toHaveBeenCalledTimes(1)
      const panel = w.get('[data-testid="re-panel"]')
      expect(w.get('[data-testid="retention-panel"]').element.nextElementSibling).toBe(panel.element)
      expect(panel.text()).toContain('Execution record export')
      expect(input(w, 're-window-start').value).toBe('03:00')
      expect(input(w, 're-window-end').value).toBe('06:00')
      expect(w.get('[data-testid="re-timezone"]').text()).toBe('In Asia/Shanghai')
      expect(input(w, 're-concurrency').value).toBe('1')
      expect(input(w, 're-batch-gap').value).toBe('5')
      expect(input(w, 're-count').value).toBe('1')
      expect(input(w, 're-count-unlimited').checked).toBe(false)
      expect(w.get('[data-testid="re-period-day"]').attributes('aria-checked')).toBe('true')
      expect(input(w, 're-ttl').value).toBe('7')
      expect(input(w, 're-max-bytes').value).toBe('2')
      expect(w.get('[data-testid="re-unit-gb"]').attributes('aria-checked')).toBe('true')
      expect(w.get('[data-testid="re-backend"]').text()).toBe('main (Local directory)')
      expect(w.get('[data-testid="re-save"]').attributes('disabled')).toBeDefined()

      await w.get('[data-testid="re-window-start"]').setValue('22:30')
      await w.get('[data-testid="re-concurrency"]').setValue('3')
      await w.get('[data-testid="re-batch-gap"]').setValue('0')
      await w.get('[data-testid="re-count"]').setValue('4')
      await w.get('[data-testid="re-period-week"]').trigger('click')
      await w.get('[data-testid="re-ttl"]').setValue('30')
      expect(w.get('[data-testid="re-save"]').attributes('disabled')).toBeUndefined()
      await submit(w)
      await flushPromises()
      expect(api.setRecordExportSettings).toHaveBeenCalledWith({
        body: { ...EXPORTS_BODY, window_start: '22:30', concurrency: 3, batch_gap_minutes: 0, limit_count: 4, limit_period: 'week', ttl_days: 30 },
      })
      expect(Object.keys(api.setRecordExportSettings.mock.calls[0][0].body).sort()).toEqual(Object.keys(EXPORTS_BODY).sort())
      expect(toast.success).toHaveBeenCalledWith('Execution record export settings saved')
      expect(w.get('[data-testid="re-save"]').attributes('disabled')).toBeDefined()
    })

    it('sends -1 for unlimited and shows -1 as unlimited', async () => {
      const w = await mountPage()
      await w.get('[data-testid="re-count-unlimited"]').setValue(true)
      expect(input(w, 're-count').disabled).toBe(true)
      await submit(w)
      await flushPromises()
      expect(api.setRecordExportSettings).toHaveBeenCalledWith({ body: { ...EXPORTS_BODY, limit_count: -1 } })

      api.getRecordExportSettings.mockResolvedValue(res({ ...EXPORTS, limit_count: -1 }))
      const again = await mountPage()
      expect(input(again, 're-count-unlimited').checked).toBe(true)
      expect(input(again, 're-count').disabled).toBe(true)
    })

    it('shows a refused value from the server on its own input', async () => {
      api.setRecordExportSettings.mockResolvedValue(
        failed(422, 'invalid_input', [
          { location: 'body.window_end', message: 'invalid_format' },
          { location: 'body.ttl_days', message: 'out_of_range' },
        ]),
      )
      const w = await mountPage()
      await w.get('[data-testid="re-ttl"]').setValue('9')
      await submit(w)
      await flushPromises()
      expect(w.get('[data-testid="re-window-end-error"]').text()).toBe('Use HH:MM')
      expect(input(w, 're-window-end').getAttribute('aria-invalid')).toBe('true')
      expect(w.get('[data-testid="re-ttl-error"]').text()).toBe('Enter a whole number from 1 to 30')
      expect(input(w, 're-ttl').getAttribute('aria-invalid')).toBe('true')
      expect(w.find('[data-testid="re-window-start-error"]').exists()).toBe(false)
      expect(w.find('[data-testid="re-concurrency-error"]').exists()).toBe(false)
      expect(w.get('[data-testid="re-error"]').text()).toContain('Some settings are not valid')
      expect(toast.success).not.toHaveBeenCalled()
    })

    it('stops values out of range before sending', async () => {
      const w = await mountPage()
      await w.get('[data-testid="re-concurrency"]').setValue('9')
      await w.get('[data-testid="re-count"]').setValue('101')
      await w.get('[data-testid="re-unit-mb"]').trigger('click')
      await w.get('[data-testid="re-max-bytes"]').setValue('99')
      await submit(w)
      await flushPromises()
      expect(api.setRecordExportSettings).not.toHaveBeenCalled()
      expect(w.get('[data-testid="re-concurrency-error"]').text()).toBe('Enter a whole number from 1 to 8')
      expect(w.get('[data-testid="re-count-error"]').text()).toBe('Enter a whole number from 0 to 100')
      expect(w.get('[data-testid="re-max-bytes-error"]').text()).toBe('Enter a size from 100 MB to 10 GB')
    })

    it('says exports are unavailable when no backend is configured', async () => {
      api.getRecordExportSettings.mockResolvedValue(res({ ...EXPORTS, backend: null }))
      const w = await mountPage()
      expect(w.get('[data-testid="re-backend"]').text()).toBe('Not configured, exports are unavailable')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(w.get('[data-testid="re-backend"]').text()).toBe('没有配置，导出不可用')
    })

    it('converts the size limit between MB and GB without losing anything', async () => {
      const w = await mountPage()
      await w.get('[data-testid="re-unit-mb"]').trigger('click')
      expect(input(w, 're-max-bytes').value).toBe('2048')
      await w.get('[data-testid="re-max-bytes"]').setValue('1536')
      await w.get('[data-testid="re-unit-gb"]').trigger('click')
      expect(input(w, 're-max-bytes').value).toBe('1.5')
      await w.get('[data-testid="re-unit-mb"]').trigger('click')
      expect(input(w, 're-max-bytes').value).toBe('1536')
      await w.get('[data-testid="re-max-bytes"]').setValue('100')
      await w.get('[data-testid="re-unit-gb"]').trigger('click')
      await w.get('[data-testid="re-unit-mb"]').trigger('click')
      expect(input(w, 're-max-bytes').value).toBe('100')
      await w.get('[data-testid="re-unit-gb"]').trigger('click')
      await submit(w)
      await flushPromises()
      expect(api.setRecordExportSettings).toHaveBeenLastCalledWith({ body: { ...EXPORTS_BODY, max_bytes: 104857600 } })

      expect(w.get('[data-testid="re-unit-mb"]').attributes('aria-checked')).toBe('true')
      await w.get('[data-testid="re-unit-gb"]').trigger('click')
      await w.get('[data-testid="re-max-bytes"]').setValue('10')
      await submit(w)
      await flushPromises()
      expect(api.setRecordExportSettings).toHaveBeenLastCalledWith({ body: { ...EXPORTS_BODY, max_bytes: 10737418240 } })
    })

    it('shows a size that is not a whole number of GB in MB', async () => {
      api.getRecordExportSettings.mockResolvedValue(res({ ...EXPORTS, max_bytes: 104857600 }))
      const w = await mountPage()
      expect(input(w, 're-max-bytes').value).toBe('100')
      expect(w.get('[data-testid="re-unit-mb"]').attributes('aria-checked')).toBe('true')
    })

    it('says so and offers a retry when the settings do not load', async () => {
      api.getRecordExportSettings.mockResolvedValue(failed(500))
      const w = await mountPage()
      expect(w.get('[data-testid="re-load-failed"]').text()).toContain('did not load')
      api.getRecordExportSettings.mockResolvedValue(res(EXPORTS))
      await w.get('[data-testid="re-retry"]').trigger('click')
      await flushPromises()
      expect(input(w, 're-ttl').value).toBe('7')
    })
  })
})
