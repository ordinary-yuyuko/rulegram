import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { useAuthStore } from '../stores/auth'
import GroupLayout from '../layouts/GroupLayout.vue'
import GroupHomePage from './GroupHomePage.vue'

const api = vi.hoisted(() => ({
  getGroup: vi.fn(),
  refreshGroupInfo: vi.fn(),
  getMe: vi.fn(),
  setGroupSettings: vi.fn(),
  getGroupGrants: vi.fn(),
  setGroupGrants: vi.fn(),
  listGroupLlmUpstreamQuotas: vi.fn(),
  setLlmUpstreamGroupQuota: vi.fn(),
  deleteLlmUpstreamGroupQuota: vi.fn(),
  getGroupRetention: vi.fn(),
  setGroupRetention: vi.fn(),
  setGroupRetentionCap: vi.fn(),
  deleteGroupRetentionCap: vi.fn(),
  setRecordExportDelegation: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const messageSuccess = vi.hoisted(() => vi.fn())
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useMessage: () => ({ success: messageSuccess }),
}))

const now = Date.now()

function group(extra: Record<string, unknown> = {}) {
  return {
    id: 12,
    chat_id: -1001234567890,
    title: 'Example group',
    type: 'supergroup',
    bot_status: 'present',
    serving: true,
    added_by: { telegram_id: 111, display_name: 'Alice' },
    joined_at: '2026-12-18T10:00:00Z',
    left_at: null,
    admins_synced_at: new Date(now - 60_000).toISOString(),
    admins_stale: false,
    admin_type: 'owner',
    allowed_actions: ['group.view', 'group.info.refresh', 'group.settings.manage'],
    admins: [
      { telegram_id: 222, display_name: 'Bob', admin_type: 'admin' },
      { telegram_id: 111, display_name: 'Alice', admin_type: 'owner' },
    ],
    settings: { delete_service_messages: ['pin'], mute_channel_as_ban: false },
    record_exports: { available: true, delegation: false },
    ...extra,
  }
}

const GRANTS = {
  exceptions: { references: true, public_pages: null, images: null, personal_channel: false, image_storage: null },
  defaults: { references: false, public_pages: false, images: true, personal_channel: false, image_storage: false },
  effective: { references: true, public_pages: false, images: true, personal_channel: false, image_storage: false },
  custom: true,
}

const RETENTION = {
  cap: { records: 500, days: null },
  cap_custom: true,
  own: { records: null, days: null },
  effective: { records: 500, days: null },
  capped: { records: false, days: false },
}

function ok(data: unknown) {
  return { data, response: new Response(null, { status: 200 }) }
}

function failed(status: number) {
  return { data: undefined, error: {}, response: new Response(null, { status }) }
}

async function mountPage(path = '/groups/12') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups', component: { template: '<div />' } },
      { path: '/groups/:groupId', component: GroupLayout, children: [{ path: '', component: GroupHomePage }] },
    ],
  })
  await router.push(path)
  await router.isReady()
  const wrapper = mount({ template: '<RouterView />' }, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return { wrapper, router }
}

enableAutoUnmount(afterEach)

describe('GroupHomePage', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    messageSuccess.mockReset()
    api.getGroup.mockReset().mockResolvedValue(ok(group()))
    api.refreshGroupInfo.mockReset()
    api.listGroupLlmUpstreamQuotas.mockReset().mockResolvedValue(ok({ items: [] }))
    api.setGroupSettings.mockReset()
    api.getGroupGrants.mockReset().mockResolvedValue(ok(GRANTS))
    api.setGroupGrants.mockReset()
    api.getGroupRetention.mockReset().mockResolvedValue(ok(RETENTION))
    api.setGroupRetention.mockReset()
    api.setGroupRetentionCap.mockReset()
    api.deleteGroupRetentionCap.mockReset()
    api.setRecordExportDelegation.mockReset()
  })
  afterEach(() => vi.useRealTimers())

  it('shows basic info and the group admin list with the owner first', async () => {
    const { wrapper } = await mountPage()
    expect(api.getGroup).toHaveBeenCalledWith({ path: { group_id: 12 } })
    expect(wrapper.get('h1').text()).toBe('Example group')
    expect(wrapper.get('[data-testid="chat-id"]').text()).toBe('-1001234567890')
    expect(wrapper.get('[data-testid="your-type"]').text()).toBe('Owner')
    const rows = wrapper.findAll('tbody tr').map((r) => r.text())
    expect(rows[0]).toContain('Alice')
    expect(rows[1]).toContain('Bob')
    expect(wrapper.get('[data-testid="synced-at"]').text()).toContain('1 minute ago')
    expect(wrapper.find('[data-testid="stale"]').exists()).toBe(false)
  })

  it('shows the refresh button only when allowed_actions has group.info.refresh', async () => {
    api.getGroup.mockResolvedValue(ok(group({ admin_type: 'admin', allowed_actions: ['group.view'] })))
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="refresh"]').exists()).toBe(false)
  })

  it('says how long ago the list was synced when admins_stale', async () => {
    api.getGroup.mockResolvedValue(ok(group({ admins_stale: true, admins_synced_at: new Date(now - 7 * 60_000).toISOString() })))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="stale"]').text()).toContain('synced 7 min ago')
  })

  it('updates the page after a refresh and waits out the cooldown', async () => {
    api.refreshGroupInfo.mockResolvedValue(ok({ result: 'refreshed', retry_after_seconds: 60, group: group({ title: 'Renamed' }) }))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="refresh"]').trigger('click')
    await flushPromises()
    expect(api.refreshGroupInfo).toHaveBeenCalledWith({ path: { group_id: 12 } })
    expect(wrapper.get('h1').text()).toBe('Renamed')
    expect(messageSuccess).toHaveBeenCalledWith('Group info refreshed')
    expect(wrapper.get('[data-testid="refresh"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="wait"]').text()).toContain('60s')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(wrapper.get('[data-testid="refresh"]').attributes('disabled')).toBeUndefined()
  })

  it('says how long to wait on cooldown', async () => {
    api.refreshGroupInfo.mockResolvedValue(ok({ result: 'cooldown', retry_after_seconds: 42, group: group() }))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="refresh-notice"]').text()).toContain('Wait 42s more')
    expect(messageSuccess).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(2000)
    expect(wrapper.get('[data-testid="refresh-notice"]').text()).toContain('Wait 40s more')
  })

  it('says the refresh failed', async () => {
    api.refreshGroupInfo.mockResolvedValue(ok({ result: 'failed', retry_after_seconds: 60, group: group() }))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="refresh-notice"]').text()).toContain('Refreshing group info from Telegram failed')
  })

  it('names Root when Root is not on the group admin list', async () => {
    const auth = useAuthStore()
    auth.me = { telegram_id: 999, display_name: 'root', is_root: true }
    api.getGroup.mockResolvedValue(ok(group({ admin_type: null, bot_status: 'left', serving: false })))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="your-type"]').text()).toBe('Root (not on the group admin list)')
    expect(wrapper.find('[data-testid="left-notice"]').exists()).toBe(true)
  })

  it('shows not found on 404', async () => {
    api.getGroup.mockResolvedValue(failed(404))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="not-found"]').text()).toContain('Not found')
    expect(wrapper.find('h1').exists()).toBe(false)
  })

  it('shows not found for a malformed group ID without calling the API', async () => {
    const { wrapper } = await mountPage('/groups/abc')
    expect(api.getGroup).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="not-found"]').exists()).toBe(true)
  })

  it('shows service unavailable on 503 and retries', async () => {
    api.getGroup.mockResolvedValueOnce(failed(503))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="unavailable"]').text()).toContain('Service unavailable')
    await wrapper.get('[data-testid="retry"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('h1').text()).toBe('Example group')
  })

  it('reloads the group when refreshing returns 404', async () => {
    api.refreshGroupInfo.mockResolvedValue(failed(404))
    const { wrapper } = await mountPage()
    api.getGroup.mockResolvedValue(failed(404))
    await wrapper.get('[data-testid="refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="not-found"]').exists()).toBe(true)
  })

  it('shows the group settings switches', async () => {
    const { wrapper } = await mountPage()
    const kinds = ['join', 'leave', 'pin', 'chat_info', 'video_chat', 'auto_delete_timer']
    for (const k of kinds) {
      const box = wrapper.get(`[data-testid="service-${k}"]`).element as HTMLInputElement
      expect(box.checked).toBe(k === 'pin')
      expect(box.disabled).toBe(false)
    }
    expect((wrapper.get('[data-testid="mute-channel-as-ban"]').element as HTMLInputElement).checked).toBe(false)
  })

  it('saves the whole group settings on every switch', async () => {
    api.setGroupSettings.mockImplementation(({ body }) => Promise.resolve(ok(body)))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="service-join"]').setValue(true)
    await flushPromises()
    expect(api.setGroupSettings).toHaveBeenLastCalledWith({
      path: { group_id: 12 },
      body: { delete_service_messages: ['join', 'pin'], mute_channel_as_ban: false },
    })
    await wrapper.get('[data-testid="mute-channel-as-ban"]').setValue(true)
    await flushPromises()
    expect(api.setGroupSettings).toHaveBeenLastCalledWith({
      path: { group_id: 12 },
      body: { delete_service_messages: ['join', 'pin'], mute_channel_as_ban: true },
    })
    expect((wrapper.get('[data-testid="service-join"]').element as HTMLInputElement).checked).toBe(true)
  })

  it('restores the switch and says so when saving fails', async () => {
    api.setGroupSettings.mockResolvedValue(failed(500))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="service-pin"]').setValue(false)
    await flushPromises()
    expect((wrapper.get('[data-testid="service-pin"]').element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.get('[data-testid="settings-failed"]').text()).toContain('Group settings were not saved')
  })

  it('shows group settings read-only without group.settings.manage', async () => {
    api.getGroup.mockResolvedValue(ok(group({ admin_type: 'admin', allowed_actions: ['group.view'] })))
    const { wrapper } = await mountPage()
    expect((wrapper.get('[data-testid="service-join"]').element as HTMLInputElement).disabled).toBe(true)
    expect((wrapper.get('[data-testid="mute-channel-as-ban"]').element as HTMLInputElement).disabled).toBe(true)
    expect(wrapper.find('[data-testid="settings-readonly"]').exists()).toBe(true)
  })

  it('shows Root the permissions of this group, with the default beside “follow the default” and the result at the end', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true }
    const { wrapper } = await mountPage()
    expect(api.getGroupGrants).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const block = wrapper.get('[data-testid="group-grants"]')
    expect(block.text()).toContain('Material enrichment and image storage')
    expect(block.get('[data-testid="grants-custom"]').text()).toBe('Has exceptions')
    const checked = (item: string) => block.get(`[data-testid="grant-${item}"] [aria-checked="true"]`).attributes('data-testid')
    expect(checked('references')).toBe('grant-references-allow')
    expect(checked('images')).toBe('grant-images-default')
    expect(checked('personal_channel')).toBe('grant-personal_channel-deny')
    expect(block.get('[data-testid="grant-images-default-value"]').text()).toBe('(Allowed)')
    expect(block.get('[data-testid="grant-public_pages-default-value"]').text()).toBe('(Not allowed)')
    expect(block.get('[data-testid="grant-images-effective"]').text()).toBe('Allowed')
    expect(block.get('[data-testid="grant-public_pages-effective"]').text()).toBe('Not allowed')
  })

  it('saves all five on every choice and shows the new result', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true }
    api.setGroupGrants.mockResolvedValue(
      ok({
        exceptions: { ...GRANTS.exceptions, images: false },
        defaults: GRANTS.defaults,
        effective: { ...GRANTS.effective, images: false },
        custom: true,
      }),
    )
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="grant-images-deny"]').trigger('click')
    await flushPromises()
    expect(api.setGroupGrants).toHaveBeenCalledWith({
      path: { group_id: 12 },
      body: { references: true, public_pages: null, images: false, personal_channel: false, image_storage: null },
    })
    expect(wrapper.get('[data-testid="grant-images-deny"]').attributes('aria-checked')).toBe('true')
    expect(wrapper.get('[data-testid="grant-images-effective"]').text()).toBe('Not allowed')

    api.setGroupGrants.mockResolvedValue(ok({ ...GRANTS, exceptions: { ...GRANTS.exceptions, references: null }, effective: { ...GRANTS.effective, references: false } }))
    await wrapper.get('[data-testid="grant-references-default"]').trigger('click')
    await flushPromises()
    expect(api.setGroupGrants).toHaveBeenLastCalledWith({
      path: { group_id: 12 },
      body: { references: null, public_pages: null, images: false, personal_channel: false, image_storage: null },
    })
    expect(wrapper.get('[data-testid="grant-references-effective"]').text()).toBe('Not allowed')
  })

  it('keeps the old choice and says so when saving a permission fails', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true }
    api.setGroupGrants.mockResolvedValue(failed(500))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="grant-images-allow"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="grant-images-default"]').attributes('aria-checked')).toBe('true')
    expect(wrapper.find('[data-testid="grants-save-failed"]').exists()).toBe(true)
  })

  it('does not show the permissions to the owner or a group admin', async () => {
    useAuthStore().me = { telegram_id: 111, display_name: 'Alice', is_root: false }
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="group-grants"]').exists()).toBe(false)
    api.getGroup.mockResolvedValue(ok(group({ admin_type: 'admin', allowed_actions: ['group.view'] })))
    const admin = await mountPage()
    expect(admin.wrapper.find('[data-testid="group-grants"]').exists()).toBe(false)
    expect(api.getGroupGrants).not.toHaveBeenCalled()
    expect(admin.wrapper.find('[data-testid="group-llm-quotas"]').exists()).toBe(false)
    expect(api.listGroupLlmUpstreamQuotas).not.toHaveBeenCalled()
  })

  it('shows Root the platform LLM upstream quotas of this group below the grants', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true }
    api.listGroupLlmUpstreamQuotas.mockResolvedValue(
      ok({
        items: [
          {
            llm_upstream_id: 3,
            llm_upstream_name: 'Platform GPT',
            default_quota: { unit: null, period: null, limit: null, input_tokens: null, output_tokens: null, cache_tokens: null },
            exception: null,
          },
        ],
      }),
    )
    const { wrapper } = await mountPage()
    expect(api.listGroupLlmUpstreamQuotas).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const block = wrapper.get('[data-testid="group-llm-quotas"]')
    expect(block.text()).toContain('Platform LLM upstream quotas')
    expect(block.get('[data-testid="group-llm-quota-default-3"]').text()).toBe('Default: Unlimited')
  })

  it('shows the retention block after the group settings and no exception block to a non-Root user', async () => {
    useAuthStore().me = { telegram_id: 111, display_name: 'Alice', is_root: false }
    const { wrapper } = await mountPage()
    expect(api.getGroupRetention).toHaveBeenCalledTimes(1)
    expect(api.getGroupRetention).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const block = wrapper.get('[data-testid="group-retention"]')
    const settings = wrapper.get('[data-testid="group-settings"]')
    expect(settings.element.compareDocumentPosition(block.element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(settings.element.nextElementSibling).toBe(block.element)
    expect(wrapper.find('[data-testid="group-retention-cap"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="retention-readonly"]').exists()).toBe(true)
  })

  it('lets the owner save with group.retention.manage', async () => {
    useAuthStore().me = { telegram_id: 111, display_name: 'Alice', is_root: false }
    api.getGroup.mockResolvedValue(ok(group({ allowed_actions: ['group.view', 'group.retention.manage'] })))
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="retention-save"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="retention-readonly"]').exists()).toBe(false)
  })

  it('shows Root the exception block beside the other Root blocks and updates the owner block after revoking', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true }
    api.deleteGroupRetentionCap.mockResolvedValue(ok({ ...RETENTION, cap: { records: 10000, days: 90 }, cap_custom: false, effective: { records: 10000, days: 90 } }))
    const { wrapper } = await mountPage()
    expect(api.getGroupRetention).toHaveBeenCalledTimes(1)
    const cap = wrapper.get('[data-testid="group-retention-cap"]')
    const quotas = wrapper.get('[data-testid="group-llm-quotas"]')
    expect(quotas.element.nextElementSibling).toBe(cap.element)
    expect((wrapper.get('[data-testid="retention-records"]').element as HTMLInputElement).placeholder).toContain('500')
    await wrapper.get('[data-testid="cap-revoke"]').trigger('click')
    await flushPromises()
    expect((wrapper.get('[data-testid="retention-records"]').element as HTMLInputElement).placeholder).toContain('10000')
    expect(wrapper.get('[data-testid="retention-effective"]').text()).toContain('90 days')
  })

  it('says so when the retention does not load', async () => {
    api.getGroupRetention.mockResolvedValue(failed(500))
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="retention-load-failed"]').exists()).toBe(true)
    api.getGroupRetention.mockResolvedValue(ok(RETENTION))
    await wrapper.get('[data-testid="retention-retry"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="retention-effective"]').exists()).toBe(true)
  })

  describe('record export delegation', () => {
    const OWNER = ['group.view', 'group.settings.manage', 'group.records.export', 'group.records.export.delegate']
    const ADMIN = ['group.view', 'group.settings.manage']
    const box = (w: Awaited<ReturnType<typeof mountPage>>['wrapper']) => w.get('[data-testid="record-export-delegation"]').element as HTMLInputElement

    it('lets the owner turn it on through its own endpoint, not the group settings', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.setRecordExportDelegation.mockResolvedValue(ok({ enabled: true }))
      const { wrapper } = await mountPage()
      const panel = wrapper.get('[data-testid="group-settings"]')
      expect(panel.text()).toContain('Let group admins export execution records')
      expect(panel.text()).toContain("pack up the group's messages and personal profiles")
      expect(box(wrapper).checked).toBe(false)
      expect(box(wrapper).disabled).toBe(false)
      expect(wrapper.find('[data-testid="record-export-delegation-state"]').exists()).toBe(false)

      await wrapper.get('[data-testid="record-export-delegation"]').setValue(true)
      await flushPromises()
      expect(api.setRecordExportDelegation).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { enabled: true } })
      expect(api.setGroupSettings).not.toHaveBeenCalled()
      expect(box(wrapper).checked).toBe(true)
      expect(messageSuccess).toHaveBeenCalledWith('Group admins can now export execution records')

      api.setRecordExportDelegation.mockResolvedValue(ok({ enabled: false }))
      await wrapper.get('[data-testid="record-export-delegation"]').setValue(false)
      await flushPromises()
      expect(api.setRecordExportDelegation).toHaveBeenLastCalledWith({ path: { group_id: 12 }, body: { enabled: false } })
      expect(box(wrapper).checked).toBe(false)
    })

    it('shows a group admin the current value read-only', async () => {
      api.getGroup.mockResolvedValue(ok(group({ admin_type: 'admin', allowed_actions: ADMIN, record_exports: { available: true, delegation: true } })))
      const { wrapper } = await mountPage()
      expect(wrapper.find('[data-testid="record-export-delegation"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="record-export-delegation-state"]').text()).toContain('The owner lets group admins export execution records')

      api.getGroup.mockResolvedValue(ok(group({ admin_type: 'admin', allowed_actions: ADMIN })))
      const off = await mountPage()
      expect(off.wrapper.get('[data-testid="record-export-delegation-state"]').text()).toContain('Only the owner can export execution records')
    })

    it('does not show the switch when the instance has no storage backend', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER, record_exports: { available: false, delegation: true } })))
      const { wrapper } = await mountPage()
      expect(wrapper.find('[data-testid="record-export-delegation"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="record-export-delegation-state"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="group-settings"]').text()).not.toContain('export execution records')
    })

    it('puts the switch back and says so when saving fails', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.setRecordExportDelegation.mockResolvedValue(failed(500))
      const { wrapper } = await mountPage()
      await wrapper.get('[data-testid="record-export-delegation"]').setValue(true)
      await flushPromises()
      expect(box(wrapper).checked).toBe(false)
      expect(wrapper.get('[data-testid="record-export-delegation-failed"]').text()).toContain('This setting was not saved and has been restored')
      expect(messageSuccess).not.toHaveBeenCalled()
    })
  })
})
