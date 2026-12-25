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
  getGroupLookupBudget: vi.fn(),
  setGroupLookupBudget: vi.fn(),
  listGroupLlmUpstreamQuotas: vi.fn(),
  setLlmUpstreamGroupQuota: vi.fn(),
  deleteLlmUpstreamGroupQuota: vi.fn(),
  getGroupRetention: vi.fn(),
  setGroupRetention: vi.fn(),
  setGroupRetentionCap: vi.fn(),
  deleteGroupRetentionCap: vi.fn(),
  setRecordExportDelegation: vi.fn(),
  listGroupKvBusyFailures: vi.fn(),
  getGroupKv: vi.fn(),
  getGroupKvLimits: vi.fn(),
  setGroupKvLimits: vi.fn(),
  getGroupServiceBot: vi.fn(),
  setGroupServiceBot: vi.fn(),
  clearGroupServiceBot: vi.fn(),
  setServiceBotDelegation: vi.fn(),
  setSendNodesDelegation: vi.fn(),
  getInstanceBotGrant: vi.fn(),
  setInstanceBotGrant: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const messageSuccess = vi.hoisted(() => vi.fn())
const dialog = vi.hoisted(() => ({ warning: vi.fn(), error: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useMessage: () => ({ success: messageSuccess }),
  useDialog: () => dialog,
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
    not_serving_reason: null,
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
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

const KV_STATUS = { used: 37, limit: 2000, full: false, disabled: false }

const KV_LIMITS = {
  item_limit: { value: 2000, custom: false },
  rate: { value: 10, custom: false },
  burst: { value: 30, custom: false },
  disabled: false,
  used: 37,
}

const BUSY_FAILURE = { blueprint_id: 5, blueprint_name: 'ad-check', node_id: 'kvdb1', node_name: 'Count warnings', at: new Date(now - 3 * 3600_000).toISOString() }

const SERVICE_BOT = {
  current: {
    kind: 'instance',
    bot_id: null,
    username: 'madoumaki_bot',
    name: null,
    status: 'present',
    is_admin: true,
    reads_all_messages: true,
    dm_link: 'https://t.me/madoumaki_bot',
  },
  implicit: false,
  serving: true,
  not_serving_reason: null,
  unbound_reason: null,
  unbound_at: null,
  main_bot: { status: 'present' },
  candidates: [
    { kind: 'instance', bot_id: null, username: 'madoumaki_bot', name: null, selectable: true, why: null },
    { kind: 'user', bot_id: 7001, username: 'my_guard_bot', name: 'Guard', selectable: true, why: null },
    { kind: 'user', bot_id: 7002, username: 'other_bot', name: 'Other', selectable: false, why: 'not_allowed' },
  ],
}

const INSTANCE_GRANT = { exception: null, default: false, effective: false }

function ok(data: unknown) {
  return { data, response: new Response(null, { status: 200 }) }
}

function failed(status: number, reason?: string) {
  return { data: undefined, error: {}, response: new Response(null, { status, headers: reason ? { 'X-Madoumaki-Reason': reason } : {} }) }
}

async function mountPage(path = '/groups/12') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups', component: { template: '<div />' } },
      {
        path: '/groups/:groupId',
        component: GroupLayout,
        children: [
          { path: '', component: GroupHomePage },
          { path: 'kv', component: { template: '<div />' } },
          { path: 'blueprints/:blueprintId', component: { template: '<div />' } },
        ],
      },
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
    dialog.warning.mockReset().mockImplementation(() => ({}))
    dialog.error.mockReset().mockImplementation(() => ({}))
    api.getGroupServiceBot.mockReset().mockResolvedValue(ok(SERVICE_BOT))
    api.setGroupServiceBot.mockReset()
    api.clearGroupServiceBot.mockReset()
    api.setServiceBotDelegation.mockReset()
    api.setSendNodesDelegation.mockReset()
    api.getInstanceBotGrant.mockReset().mockResolvedValue(ok(INSTANCE_GRANT))
    api.setInstanceBotGrant.mockReset()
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
    api.listGroupKvBusyFailures.mockReset().mockResolvedValue(ok({ items: [] }))
    api.getGroupKv.mockReset().mockResolvedValue(ok(KV_STATUS))
    api.getGroupKvLimits.mockReset().mockResolvedValue(ok(KV_LIMITS))
    api.setGroupKvLimits.mockReset()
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
    const notice = wrapper.get('[data-testid="refresh-notice"]')
    expect(notice.attributes('role')).toBeUndefined()
    expect(notice.get('[role="alert"]').text()).toBe('Each group can be refreshed once a minute.')
    expect(notice.get('span[aria-hidden="true"]').text()).toContain('Wait 40s more')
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
    auth.me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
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

  it('confirms each instant save the same way and says changes save right away', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
    api.setGroupSettings.mockImplementation(({ body }) => Promise.resolve(ok(body)))
    api.setGroupGrants.mockResolvedValue(ok(GRANTS))
    const { wrapper } = await mountPage()
    expect(wrapper.get('[data-testid="group-settings"]').text()).toContain('Each change is saved right away')
    await wrapper.get('[data-testid="service-join"]').setValue(true)
    await flushPromises()
    expect(messageSuccess).toHaveBeenLastCalledWith('Saved')
    messageSuccess.mockReset()
    await wrapper.get('[data-testid="grant-images-deny"]').trigger('click')
    await flushPromises()
    expect(messageSuccess).toHaveBeenLastCalledWith('Saved')
  })

  it('moves between permission choices with the arrow keys', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
    api.setGroupGrants.mockResolvedValue(ok({ ...GRANTS, exceptions: { ...GRANTS.exceptions, images: true } }))
    const { wrapper } = await mountPage()
    const def = wrapper.get('[data-testid="grant-images-default"]')
    expect(def.attributes('aria-pressed')).toBeUndefined()
    expect(def.attributes('tabindex')).toBe('0')
    expect(wrapper.get('[data-testid="grant-images-allow"]').attributes('tabindex')).toBe('-1')
    await def.trigger('keydown', { key: 'ArrowRight' })
    await flushPromises()
    expect(api.setGroupGrants).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { ...GRANTS.exceptions, images: true } })
  })

  it('gives Root a table of contents for the panels', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
    const { wrapper } = await mountPage()
    const links = wrapper.get('[data-testid="home-toc"]').findAll('a').map((a) => a.attributes('href'))
    expect(links).toContain('#group-grants')
    expect(links).toContain('#group-kv-limits')
    for (const href of links) expect(wrapper.find(href!).exists()).toBe(true)
  })

  it('does not give the owner a table of contents', async () => {
    useAuthStore().me = { telegram_id: 111, display_name: 'Alice', is_root: false, scope: 'full' }
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="home-toc"]').exists()).toBe(false)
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
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
    const { wrapper } = await mountPage()
    expect(api.getGroupGrants).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const block = wrapper.get('[data-testid="group-grants"]')
    expect(block.text()).toContain('Material enrichment and image storage')
    expect(block.get('[data-testid="grants-custom"]').text()).toBe('Has exceptions')
    const checked = (item: string) => block.get(`[data-testid="grant-${item}"] [aria-checked="true"]`).attributes('data-testid')
    expect(checked('references')).toBe('grant-references-allow')
    expect(checked('images')).toBe('grant-images-default')
    expect(checked('personal_channel')).toBe('grant-personal_channel-deny')
    expect(block.get('[data-testid="grant-images-default"] .rg-seg-note').text()).toBe('(Allowed)')
    expect(block.get('[data-testid="grant-public_pages-default"] .rg-seg-note').text()).toBe('(Not allowed)')
    expect(block.get('[data-testid="grant-images-effective"]').text()).toBe('Allowed')
    expect(block.get('[data-testid="grant-public_pages-effective"]').text()).toBe('Not allowed')
    expect(api.getGroupLookupBudget).toHaveBeenCalledWith({ path: { group_id: 12 } })
    expect(block.find('[data-testid="group-lookup-budget"]').exists()).toBe(true)
  })

  it('saves all five on every choice and shows the new result', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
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
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
    api.setGroupGrants.mockResolvedValue(failed(500))
    const { wrapper } = await mountPage()
    await wrapper.get('[data-testid="grant-images-allow"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="grant-images-default"]').attributes('aria-checked')).toBe('true')
    expect(wrapper.find('[data-testid="grants-save-failed"]').exists()).toBe(true)
  })

  it('does not show the permissions to the owner or a group admin', async () => {
    useAuthStore().me = { telegram_id: 111, display_name: 'Alice', is_root: false, scope: 'full' }
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="group-grants"]').exists()).toBe(false)
    api.getGroup.mockResolvedValue(ok(group({ admin_type: 'admin', allowed_actions: ['group.view'] })))
    const admin = await mountPage()
    expect(admin.wrapper.find('[data-testid="group-grants"]').exists()).toBe(false)
    expect(api.getGroupGrants).not.toHaveBeenCalled()
    expect(api.getGroupLookupBudget).not.toHaveBeenCalled()
    expect(admin.wrapper.find('[data-testid="group-llm-quotas"]').exists()).toBe(false)
    expect(api.listGroupLlmUpstreamQuotas).not.toHaveBeenCalled()
  })

  it('shows Root the platform LLM upstream quotas of this group below the grants', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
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
    useAuthStore().me = { telegram_id: 111, display_name: 'Alice', is_root: false, scope: 'full' }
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
    useAuthStore().me = { telegram_id: 111, display_name: 'Alice', is_root: false, scope: 'full' }
    api.getGroup.mockResolvedValue(ok(group({ allowed_actions: ['group.view', 'group.retention.manage'] })))
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="retention-save"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="retention-readonly"]').exists()).toBe(false)
  })

  it('shows Root the exception block beside the other Root blocks and updates the owner block after revoking', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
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

  it('shows Root the group KV store panel last, reading and saving the limits of this group', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
    api.setGroupKvLimits.mockResolvedValue(ok({ ...KV_LIMITS, item_limit: { value: -1, custom: true } }))
    const { wrapper } = await mountPage()
    expect(api.getGroupKvLimits).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const panel = wrapper.get('[data-testid="group-kv-limits"]')
    const cap = wrapper.get('[data-testid="group-retention-cap"]')
    expect(cap.element.nextElementSibling).toBe(panel.element)
    await panel.get('[data-testid="kv-item-unlimited"]').trigger('click')
    await panel.get('[data-testid="kv-limits-form"]').trigger('submit')
    await flushPromises()
    expect(api.setGroupKvLimits).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { item_limit: -1, rate: null, burst: null, disabled: false } })
  })

  it('reads the group KV store status again after Root saves the limits', async () => {
    useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
    api.getGroup.mockResolvedValue(ok(group({ allowed_actions: ['group.view', 'group.kv.view'] })))
    api.getGroupKv.mockResolvedValueOnce(ok({ ...KV_STATUS, used: 2000, full: true }))
    api.setGroupKvLimits.mockResolvedValue(ok({ ...KV_LIMITS, item_limit: { value: -1, custom: true } }))
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="kv-full-notice"]').exists()).toBe(true)
    const panel = wrapper.get('[data-testid="group-kv-limits"]')
    await panel.get('[data-testid="kv-item-unlimited"]').trigger('click')
    await panel.get('[data-testid="kv-limits-form"]').trigger('submit')
    await flushPromises()
    expect(api.getGroupKv).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="kv-full-notice"]').exists()).toBe(false)
  })

  it('does not show the group KV store panel to the owner', async () => {
    useAuthStore().me = { telegram_id: 111, display_name: 'Alice', is_root: false, scope: 'full' }
    api.getGroup.mockResolvedValue(ok(group({ allowed_actions: ['group.view', 'group.kv.view', 'group.kv.manage'] })))
    const { wrapper } = await mountPage()
    expect(wrapper.find('[data-testid="group-kv-limits"]').exists()).toBe(false)
    expect(api.getGroupKvLimits).not.toHaveBeenCalled()
  })

  describe('group KV store notices', () => {
    const withActions = (...actions: string[]) => api.getGroup.mockResolvedValue(ok(group({ allowed_actions: ['group.view', ...actions] })))

    it('lists recent busy failures with the blueprint name linking to that blueprint and a link to the group KV page', async () => {
      withActions('group.blueprints.view')
      api.listGroupKvBusyFailures.mockResolvedValue(ok({ items: [BUSY_FAILURE, { ...BUSY_FAILURE, blueprint_id: 9, blueprint_name: 'welcome', node_name: '' }] }))
      const { wrapper } = await mountPage()
      expect(api.listGroupKvBusyFailures).toHaveBeenCalledWith({ path: { group_id: 12 } })
      const notice = wrapper.get('[data-testid="kv-busy-notice"]')
      expect(notice.classes()).toContain('rg-notice')
      expect(notice.classes()).toContain('tone-warning')
      expect(notice.text()).toContain('Recently failed because the group KV store was busy')
      const items = notice.findAll('[data-testid^="kv-busy-item-"]')
      expect(items).toHaveLength(2)
      expect(items[0].text()).toContain('“Count warnings” in blueprint “ad-check” failed 3 hours ago because the group KV store was busy')
      expect(items[1].text()).toContain('“kvdb1” in blueprint “welcome”')
      const blueprint = items[0].get('[data-testid="kv-busy-blueprint"]')
      expect(blueprint.text()).toBe('ad-check')
      expect(blueprint.classes()).toEqual(expect.arrayContaining(['rg-link', 'rg-link-inline']))
      expect(blueprint.attributes('href')).toBe('/groups/12/blueprints/5')
      expect(items[0].get('time').attributes('datetime')).toBe(BUSY_FAILURE.at)
      expect(notice.get('[data-testid="kv-busy-link"]').attributes('href')).toBe('/groups/12/kv')
    })

    it('shows nothing when there are no busy failures, or quietly when the request fails', async () => {
      withActions('group.blueprints.view')
      let { wrapper } = await mountPage()
      expect(wrapper.find('[data-testid="kv-busy-notice"]').exists()).toBe(false)
      wrapper.unmount()
      api.listGroupKvBusyFailures.mockResolvedValue(failed(500))
      ;({ wrapper } = await mountPage())
      expect(wrapper.find('[data-testid="kv-busy-notice"]').exists()).toBe(false)
      expect(wrapper.find('[role="alert"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="group-settings"]').exists()).toBe(true)
    })

    it('says the group KV store is full with the numbers and a link to the group KV page', async () => {
      withActions('group.kv.view')
      api.getGroupKv.mockResolvedValue(ok({ used: 2000, limit: 2000, full: true, disabled: false }))
      const { wrapper } = await mountPage()
      expect(api.getGroupKv).toHaveBeenCalledWith({ path: { group_id: 12 } })
      const notice = wrapper.get('[data-testid="kv-full-notice"]')
      expect(notice.classes()).toContain('rg-notice')
      expect(notice.classes()).toContain('tone-warning')
      expect(notice.text()).toContain('Group KV store full')
      expect(notice.text()).toContain('2000 of 2000 items')
      expect(notice.get('[data-testid="kv-full-link"]').attributes('href')).toBe('/groups/12/kv')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(notice.text()).toContain('群KV库已满')
    })

    it('shows no full notice when there is room or the request fails', async () => {
      withActions('group.kv.view')
      let { wrapper } = await mountPage()
      expect(wrapper.find('[data-testid="kv-full-notice"]').exists()).toBe(false)
      wrapper.unmount()
      api.getGroupKv.mockResolvedValue(failed(500))
      ;({ wrapper } = await mountPage())
      expect(wrapper.find('[data-testid="kv-full-notice"]').exists()).toBe(false)
      expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    })

    it('asks for neither without group.blueprints.view or group.kv.view', async () => {
      useAuthStore().me = { telegram_id: 111, display_name: 'Alice', is_root: false, scope: 'full' }
      api.listGroupKvBusyFailures.mockResolvedValue(ok({ items: [BUSY_FAILURE] }))
      api.getGroupKv.mockResolvedValue(ok({ used: 2000, limit: 2000, full: true, disabled: false }))
      const { wrapper } = await mountPage()
      expect(api.listGroupKvBusyFailures).not.toHaveBeenCalled()
      expect(api.getGroupKv).not.toHaveBeenCalled()
      expect(wrapper.find('[data-testid="kv-busy-notice"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="kv-full-notice"]').exists()).toBe(false)
    })

    it('asks for each with only its own action', async () => {
      withActions('group.kv.view')
      await mountPage()
      expect(api.getGroupKv).toHaveBeenCalledTimes(1)
      expect(api.listGroupKvBusyFailures).not.toHaveBeenCalled()
    })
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

  describe('group service bot', () => {
    const OWNER = ['group.view', 'group.service_bot.manage', 'group.service_bot.delegate']
    const ADMIN = ['group.view']
    type Wrapper = Awaited<ReturnType<typeof mountPage>>['wrapper']
    const select = (w: Wrapper) => {
      const el = w.get('[data-testid="service-bot-select"]').element as HTMLButtonElement
      return { value: el.dataset.value, disabled: el.disabled }
    }
    const option = (w: Wrapper, key: string) => {
      const el = w.get(`[data-testid="service-bot-option-${key}"]`).element
      return { disabled: el.getAttribute('aria-disabled') === 'true', text: el.textContent ?? '' }
    }
    const pick = async (w: Wrapper, key: string) => {
      await w.get('[data-testid="service-bot-select"]').trigger('click')
      await w.get(`[data-testid="service-bot-option-${key}"]`).trigger('click')
    }

    it('sits below the basic info and shows whether the main bot and the group service bot are in the group', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      const { wrapper } = await mountPage()
      expect(api.getGroupServiceBot).toHaveBeenCalledWith({ path: { group_id: 12 } })
      const panel = wrapper.get('[data-testid="service-bot"]')
      expect(panel.element.previousElementSibling?.querySelector('[data-testid="chat-id"]')).not.toBeNull()
      expect(panel.text()).toContain('Group service bot')
      expect(panel.find('[data-testid="service-bot-main"]').exists()).toBe(false)
      expect(panel.get('[data-testid="service-bot-current"]').text()).toContain('Instance bot')
      expect(panel.get('[data-testid="service-bot-current-status"]').text()).toBe('In group')
      expect(select(wrapper).value).toBe('instance')
    })

    it('shows the main bot as a strip at the bottom of the basic info instead of a field', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      const { wrapper } = await mountPage()
      const info = wrapper.get('[data-testid="chat-id"]').element.closest('section')!
      const strip = wrapper.get('[data-testid="main-bot"]')
      expect(info.lastElementChild).toBe(strip.element)
      expect(info.querySelector('dl')!.textContent).not.toContain('Main bot')
      expect(strip.get('[data-testid="main-bot-username"]').text()).toBe('@madoumaki_bot')
      expect(strip.get('[data-testid="main-bot-status"]').text()).toBe('In group')
      expect(strip.get('[data-testid="main-bot-serving"]').text()).toBe('Also the group service bot here')
      expect(strip.text()).toContain('Group admin')
      expect(strip.text()).toContain('Registers groups, refreshes group info, handles web login')
      expect(strip.find('button').exists()).toBe(false)
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(strip.text()).toContain('登记群、刷新群信息、网页登录')
      expect(strip.text()).not.toContain('serviceBot.')
    })

    it('shows only what is known about the main bot when a user bot serves the group', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER, bot_status: 'left' })))
      api.getGroupServiceBot.mockResolvedValue(
        ok({ ...SERVICE_BOT, main_bot: { status: 'left' }, current: { kind: 'user', bot_id: 7001, username: 'my_guard_bot', name: 'Guard', status: 'present', is_admin: false, reads_all_messages: false, dm_link: null } }),
      )
      const { wrapper } = await mountPage()
      const strip = wrapper.get('[data-testid="main-bot"]')
      expect(strip.get('[data-testid="main-bot-status"]').text()).toBe('Not in group')
      expect(strip.find('[data-testid="main-bot-serving"]').exists()).toBe(false)
      expect(strip.text()).not.toContain('admin')
      expect(strip.text()).not.toContain('Privacy mode')
    })

    it('greys out the candidates that cannot be chosen and says why', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.getGroupServiceBot.mockResolvedValue(
        ok({
          ...SERVICE_BOT,
          candidates: [{ ...SERVICE_BOT.candidates[0], selectable: false, why: 'instance_not_granted' }, SERVICE_BOT.candidates[1], SERVICE_BOT.candidates[2]],
        }),
      )
      const { wrapper } = await mountPage()
      expect(select(wrapper).disabled).toBe(false)
      expect(option(wrapper, 'instance').disabled).toBe(true)
      expect(option(wrapper, 'instance').text).toContain('Needs Root permission')
      expect(option(wrapper, 'user:7002').disabled).toBe(true)
      expect(option(wrapper, 'user:7002').text).toContain('@other_bot')
      expect(option(wrapper, 'user:7002').text).toContain('Not allowed by the registrant')
      expect(option(wrapper, 'user:7001').disabled).toBe(false)
      expect(option(wrapper, 'user:7001').text).not.toContain('—')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(option(wrapper, 'instance').text).toContain('需 Root 授权')
      expect(option(wrapper, 'user:7002').text).toContain('登记人未允许')
    })

    it('spans the panel as a listbox whose rows show the bot like the group admin list', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.getGroupServiceBot.mockResolvedValue(ok({ ...SERVICE_BOT, current: { ...SERVICE_BOT.current, is_admin: false, reads_all_messages: false } }))
      const { wrapper } = await mountPage()
      const trigger = wrapper.get('[data-testid="service-bot-select"]')
      expect(trigger.attributes('role')).toBe('combobox')
      expect(trigger.attributes('aria-expanded')).toBe('false')
      const current = wrapper.get('[data-testid="service-bot-current"]').text()
      expect(current).toContain('@madoumaki_bot')
      expect(current).toContain('Not a group admin')
      expect(current).toContain('Privacy mode on')
      await trigger.trigger('click')
      expect(trigger.attributes('aria-expanded')).toBe('true')
      expect(wrapper.get('[role="listbox"]').attributes('aria-labelledby')).toBe(trigger.attributes('aria-labelledby'))
      const row = wrapper.get('[data-testid="service-bot-option-user:7001"]')
      expect(row.attributes('role')).toBe('option')
      expect(row.text()).toContain('Guard')
      expect(row.text()).toContain('@my_guard_bot')
      expect(row.text()).toContain('7001')
      expect(row.text()).toContain('User bot')
      expect(wrapper.get('[data-testid="service-bot-option-instance"]').attributes('aria-selected')).toBe('true')
      expect(wrapper.text()).toContain('Only user bots in this group are listed')
    })

    it('shows the registrant and the bot ID of a chosen user bot', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.getGroupServiceBot.mockResolvedValue(
        ok({ ...SERVICE_BOT, current: { kind: 'user', bot_id: 7001, username: 'my_guard_bot', name: 'Guard', owner: { telegram_id: 42, display_name: 'Carol' }, status: 'present', is_admin: true, reads_all_messages: true, dm_link: null } }),
      )
      const { wrapper } = await mountPage()
      const current = wrapper.get('[data-testid="service-bot-current"]').text()
      expect(current).toContain('Guard')
      expect(current).toContain('7001')
      expect(current).toContain('Group admin')
      expect(current).not.toContain('Privacy mode on')
      expect(wrapper.get('[data-testid="service-bot-registrant"]').text()).toBe('Registered by Carol')
      expect(wrapper.get('[data-testid="service-bot-current-status"]').text()).toBe('In group')
    })

    it('moves with the arrow keys, does not pick a greyed-out bot, and closes on Escape', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.setGroupServiceBot.mockResolvedValue(ok({ ...SERVICE_BOT, current: { ...SERVICE_BOT.current, kind: 'user', bot_id: 7001, username: 'my_guard_bot', name: 'Guard' } }))
      const { wrapper } = await mountPage()
      const trigger = wrapper.get('[data-testid="service-bot-select"]')
      await trigger.trigger('keydown', { key: 'ArrowDown' })
      const list = wrapper.get('[role="listbox"]')
      const activeKey = () => wrapper.get(`#${list.attributes('aria-activedescendant')}`).attributes('data-testid')
      expect(activeKey()).toBe('service-bot-option-instance')
      await list.trigger('keydown', { key: 'End' })
      expect(activeKey()).toBe('service-bot-option-user:7002')
      await list.trigger('keydown', { key: 'Enter' })
      expect(api.setGroupServiceBot).not.toHaveBeenCalled()
      expect(trigger.attributes('aria-expanded')).toBe('true')
      await list.trigger('keydown', { key: 'Escape' })
      expect(trigger.attributes('aria-expanded')).toBe('false')
      await trigger.trigger('keydown', { key: 'Enter' })
      await list.trigger('keydown', { key: 'ArrowDown' })
      expect(activeKey()).toBe('service-bot-option-user:7001')
      await list.trigger('keydown', { key: 'Enter' })
      await flushPromises()
      expect(api.setGroupServiceBot).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { kind: 'user', bot_id: 7001 } })
      expect(select(wrapper).value).toBe('user:7001')
    })

    it('says plainly that none is chosen, and only opens for those who can change it', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: ADMIN })))
      api.getGroupServiceBot.mockResolvedValue(ok({ ...SERVICE_BOT, current: undefined, serving: false, not_serving_reason: 'none_selected' }))
      const { wrapper } = await mountPage()
      expect(select(wrapper).value).toBe('')
      expect(wrapper.get('[data-testid="service-bot-current"]').text()).toContain('No group service bot chosen')
      expect(wrapper.get('[data-testid="service-bot-current"]').text()).toContain('Nobody has chosen a group service bot yet')
      await wrapper.get('[data-testid="service-bot-select"]').trigger('click')
      expect(wrapper.get('[data-testid="service-bot-select"]').attributes('aria-expanded')).toBe('false')
    })

    it('chooses a candidate and updates the status at the top', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.setGroupServiceBot.mockResolvedValue(
        ok({
          ...SERVICE_BOT,
          current: { ...SERVICE_BOT.current, kind: 'user', bot_id: 7001, username: 'my_guard_bot', name: 'Guard', owner: { telegram_id: 42, display_name: 'Carol' }, status: 'present' },
          serving: false,
          not_serving_reason: 'token_invalid',
        }),
      )
      const { wrapper } = await mountPage()
      await pick(wrapper, 'user:7001')
      await flushPromises()
      expect(api.setGroupServiceBot).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { kind: 'user', bot_id: 7001 } })
      expect(select(wrapper).value).toBe('user:7001')
      expect(wrapper.get('[data-testid="service-bot-current"]').text()).toContain('@my_guard_bot')
      expect(wrapper.get('[data-testid="service-bot-registrant"]').text()).toBe('Registered by Carol')
      expect(wrapper.get('[data-testid="serving"]').text()).toBe('Not serving · Token no longer valid, register again')
      expect(wrapper.get('[data-testid="service-bot-not-serving"]').text()).toContain('Ask the registrant to register it again')
      expect(messageSuccess).toHaveBeenCalledWith('Group service bot changed to @my_guard_bot')
    })

    it('keeps the old choice and gives the reason when the server refuses', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.setGroupServiceBot.mockResolvedValue(failed(409, 'bot_absent'))
      const { wrapper } = await mountPage()
      await pick(wrapper, 'user:7001')
      await flushPromises()
      expect(select(wrapper).value).toBe('instance')
      expect(wrapper.get('[data-testid="service-bot-error"]').text()).toBe('The group service bot was not changed: Bot not in group.')
      api.setGroupServiceBot.mockResolvedValue(failed(503, 'bot_check_failed'))
      await pick(wrapper, 'user:7001')
      await flushPromises()
      expect(wrapper.get('[data-testid="service-bot-error"]').text()).toContain('Could not check whether this bot is in the group')
    })

    it('unbinds after confirming', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.clearGroupServiceBot.mockResolvedValue(
        ok({ ...SERVICE_BOT, current: undefined, serving: false, not_serving_reason: 'unbound', unbound_reason: 'manual', unbound_at: new Date(now - 120_000).toISOString() }),
      )
      const { wrapper } = await mountPage()
      await wrapper.get('[data-testid="service-bot-unbind"]').trigger('click')
      expect(api.clearGroupServiceBot).not.toHaveBeenCalled()
      expect(dialog.warning.mock.calls[0][0].positiveText).toBe('Unbind')
      await dialog.warning.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(api.clearGroupServiceBot).toHaveBeenCalledWith({ path: { group_id: 12 } })
      expect(wrapper.get('[data-testid="service-bot-current"]').text()).toContain('No group service bot chosen')
      expect(select(wrapper).value).toBe('')
      expect(wrapper.get('[data-testid="service-bot-unbound"]').text()).toContain('Unbound because: unbound on the group page')
      expect(wrapper.get('[data-testid="service-bot-unbound"]').text()).toContain('2 minutes ago')
      expect(wrapper.get('[data-testid="serving"]').text()).toBe('Not serving · Group service bot unbound')
      expect(wrapper.find('[data-testid="service-bot-unbind"]').exists()).toBe(false)
    })

    it('shows the reason beside “not serving” at the top', async () => {
      api.getGroup.mockResolvedValue(ok(group({ serving: false, not_serving_reason: 'none_selected', service_bot: { kind: null, bot_id: null, username: null, implicit: false, delegation: false } })))
      api.getGroupServiceBot.mockResolvedValue(ok({ ...SERVICE_BOT, current: undefined, serving: false, not_serving_reason: 'none_selected' }))
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="serving"]').text()).toBe('Not serving · No group service bot chosen')
      expect(wrapper.get('[data-testid="service-bot-not-serving"]').text()).toContain('Choose a group service bot below')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(wrapper.get('[data-testid="serving"]').text()).toBe('未服务 · 没选群服务 Bot')
    })

    it('is read-only without group.service_bot.manage', async () => {
      api.getGroup.mockResolvedValue(ok(group({ admin_type: 'admin', allowed_actions: ADMIN })))
      const { wrapper } = await mountPage()
      expect(select(wrapper).disabled).toBe(true)
      expect(wrapper.find('[data-testid="service-bot-unbind"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="service-bot-readonly"]').text()).toContain('Only the owner can choose, change or unbind the group service bot')
    })

    it('lets a group admin choose once the owner allows it, but not change the switch', async () => {
      api.getGroup.mockResolvedValue(
        ok(group({ admin_type: 'admin', allowed_actions: ['group.view', 'group.service_bot.manage'], service_bot: { ...group().service_bot, delegation: true } })),
      )
      const { wrapper } = await mountPage()
      expect(select(wrapper).disabled).toBe(false)
      expect(wrapper.find('[data-testid="service-bot-readonly"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="service-bot-delegation"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="service-bot-delegation-state"]').text()).toContain('The owner lets group admins change the group service bot')
      expect(wrapper.get('[data-testid="service-bot-delegation-state"]').text()).toContain('Only the owner can change this switch')
    })

    it('lets only the owner and Root turn on the delegation switch', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.setServiceBotDelegation.mockResolvedValue(ok({ enabled: true }))
      const { wrapper } = await mountPage()
      const box = () => wrapper.get('[data-testid="service-bot-delegation"]').element as HTMLInputElement
      expect(box().checked).toBe(false)
      expect(box().disabled).toBe(false)
      await wrapper.get('[data-testid="service-bot-delegation"]').setValue(true)
      await flushPromises()
      expect(api.setServiceBotDelegation).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { enabled: true } })
      expect(box().checked).toBe(true)
      expect(messageSuccess).toHaveBeenCalledWith('Group admins can now change the group service bot')

      api.setServiceBotDelegation.mockResolvedValue(failed(500))
      await wrapper.get('[data-testid="service-bot-delegation"]').setValue(false)
      await flushPromises()
      expect(box().checked).toBe(true)
      expect(wrapper.find('[data-testid="service-bot-delegation-failed"]').exists()).toBe(true)

      api.getGroup.mockResolvedValue(ok(group({ admin_type: 'admin', allowed_actions: ADMIN })))
      const admin = await mountPage()
      expect(admin.wrapper.find('[data-testid="service-bot-delegation"]').exists()).toBe(false)
      expect(admin.wrapper.get('[data-testid="service-bot-delegation-state"]').text()).toContain('Only the owner can change the group service bot')
    })

    it('lets only the owner and Root change who configures send nodes', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.setSendNodesDelegation.mockResolvedValue(ok({ enabled: true }))
      const { wrapper } = await mountPage()
      const row = wrapper.get('[data-testid="send-nodes-delegation-row"]')
      expect(row.text()).toContain('Let group admins configure send nodes')
      const box = () => wrapper.get('[data-testid="send-nodes-delegation"]').element as HTMLInputElement
      expect(box().checked).toBe(false)
      await wrapper.get('[data-testid="send-nodes-delegation"]').setValue(true)
      await flushPromises()
      expect(api.setSendNodesDelegation).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { enabled: true } })
      expect(api.setServiceBotDelegation).not.toHaveBeenCalled()
      expect(box().checked).toBe(true)
      expect((wrapper.get('[data-testid="service-bot-delegation"]').element as HTMLInputElement).checked).toBe(false)
      expect(messageSuccess).toHaveBeenCalledWith('Send nodes changed by group admins now take effect right away')

      api.setSendNodesDelegation.mockResolvedValue(failed(500))
      await wrapper.get('[data-testid="send-nodes-delegation"]').setValue(false)
      await flushPromises()
      expect(box().checked).toBe(true)
      expect(wrapper.find('[data-testid="send-nodes-delegation-failed"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="service-bot-delegation-failed"]').exists()).toBe(false)
    })

    it('shows a group admin the send node switch read-only', async () => {
      api.getGroup.mockResolvedValue(ok(group({ admin_type: 'admin', allowed_actions: ADMIN })))
      const off = await mountPage()
      expect(off.wrapper.find('[data-testid="send-nodes-delegation"]').exists()).toBe(false)
      expect(off.wrapper.get('[data-testid="send-nodes-delegation-state"]').text()).toContain('Send nodes that group admins add or change wait for the owner to enable them')
      expect(off.wrapper.get('[data-testid="send-nodes-delegation-state"]').text()).toContain('Only the owner can change this switch')

      api.getGroup.mockResolvedValue(ok(group({ admin_type: 'admin', allowed_actions: [...ADMIN, 'group.send_nodes.manage'], send_nodes: { delegation: true } })))
      const on = await mountPage()
      expect(on.wrapper.get('[data-testid="send-nodes-delegation-state"]').text()).toContain('The owner lets group admins configure send nodes')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(on.wrapper.get('[data-testid="send-nodes-delegation-row"]').text()).toContain('允许群管理员配置发送类节点')
      expect(on.wrapper.get('[data-testid="send-nodes-delegation-state"]').text()).toContain('群主允许群管理员配置发送类节点')
    })

    const USER_CURRENT = { kind: 'user', bot_id: 7001, username: 'my_guard_bot', name: 'Guard', owner: { telegram_id: 42, display_name: 'Carol' }, status: 'present', dm_link: 'https://t.me/my_guard_bot' }

    it('warns that action nodes will fail when the group service bot is not a group admin', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.getGroupServiceBot.mockResolvedValue(ok({ ...SERVICE_BOT, current: { ...USER_CURRENT, is_admin: false, reads_all_messages: true } }))
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="service-bot-not-admin"]').text()).toContain('@my_guard_bot is not a group admin')
      expect(wrapper.get('[data-testid="service-bot-not-admin"]').text()).toContain('Action nodes will fail for lack of permission')
      expect(wrapper.find('[data-testid="service-bot-privacy"]').exists()).toBe(false)
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(wrapper.get('[data-testid="service-bot-not-admin"]').text()).toContain('处理节点会因为没有权限失败')
    })

    it('asks to make it a group admin or turn privacy mode off when it is not an admin and privacy mode is on', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: ADMIN })))
      api.getGroupServiceBot.mockResolvedValue(ok({ ...SERVICE_BOT, current: { ...USER_CURRENT, is_admin: false, reads_all_messages: false } }))
      const { wrapper } = await mountPage()
      expect(wrapper.find('[data-testid="service-bot-not-admin"]').exists()).toBe(true)
      expect(wrapper.get('[data-testid="service-bot-privacy"]').text()).toContain('turn privacy mode off in BotFather and add it to the group again')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(wrapper.get('[data-testid="service-bot-privacy"]').text()).toContain('设为群管理员，或去 BotFather 关掉隐私模式后重新拉进群')
    })

    it('does not warn about privacy mode for a group admin, nor when admin status is unknown', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.getGroupServiceBot.mockResolvedValue(ok({ ...SERVICE_BOT, current: { ...USER_CURRENT, is_admin: true, reads_all_messages: false } }))
      const { wrapper } = await mountPage()
      expect(wrapper.find('[data-testid="service-bot-not-admin"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="service-bot-privacy"]').exists()).toBe(false)
      api.getGroupServiceBot.mockResolvedValue(ok({ ...SERVICE_BOT, current: { ...SERVICE_BOT.current, is_admin: null, reads_all_messages: null, dm_link: null } }))
      const again = await mountPage()
      expect(again.wrapper.find('[data-testid="service-bot-not-admin"]').exists()).toBe(false)
      expect(again.wrapper.find('[data-testid="service-bot-privacy"]').exists()).toBe(false)
      expect(again.wrapper.find('[data-testid="service-bot-dm"]').exists()).toBe(false)
    })

    it('does not warn about a group service bot that has left, whose reason is already at the top', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      api.getGroupServiceBot.mockResolvedValue(
        ok({ ...SERVICE_BOT, serving: false, not_serving_reason: 'bot_absent', current: { ...USER_CURRENT, status: 'left', is_admin: false, reads_all_messages: false } }),
      )
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="service-bot-not-serving"]').text()).toContain('Bot not in group')
      expect(wrapper.find('[data-testid="service-bot-not-admin"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="service-bot-dm"]').exists()).toBe(false)
    })

    it('links to a private chat with the group service bot and says admins must message it first', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: ADMIN })))
      api.getGroupServiceBot.mockResolvedValue(ok({ ...SERVICE_BOT, current: { ...USER_CURRENT, is_admin: true, reads_all_messages: true } }))
      const { wrapper } = await mountPage()
      const link = wrapper.get('[data-testid="service-bot-dm-link"]')
      expect(link.attributes('href')).toBe('https://t.me/my_guard_bot')
      expect(link.attributes('target')).toBe('_blank')
      expect(link.text()).toContain('@my_guard_bot')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(wrapper.get('[data-testid="service-bot-dm"]').text()).toContain('群管理员要先给它发一条消息才收得到通知')
    })

    it('reloads the candidates after the server refuses a choice', async () => {
      api.getGroup.mockResolvedValue(ok(group({ allowed_actions: OWNER })))
      const { wrapper } = await mountPage()
      expect(api.getGroupServiceBot).toHaveBeenCalledTimes(1)
      api.getGroupServiceBot.mockResolvedValue(
        ok({ ...SERVICE_BOT, candidates: [SERVICE_BOT.candidates[0], { ...SERVICE_BOT.candidates[1], selectable: false, why: 'bot_absent' }, SERVICE_BOT.candidates[2]] }),
      )
      api.setGroupServiceBot.mockResolvedValue(failed(409, 'bot_absent'))
      await pick(wrapper, 'user:7001')
      await flushPromises()
      expect(api.getGroupServiceBot).toHaveBeenCalledTimes(2)
      expect(select(wrapper).value).toBe('instance')
      expect(option(wrapper, 'user:7001').disabled).toBe(true)
      expect(option(wrapper, 'user:7001').text).toContain('Bot not in group')
      expect(wrapper.get('[data-testid="service-bot-error"]').text()).toBe('The group service bot was not changed: Bot not in group.')
    })

    it('says so when an allowlisted group that never chose one uses the instance bot', async () => {
      api.getGroupServiceBot.mockResolvedValue(ok({ ...SERVICE_BOT, current: undefined, implicit: true }))
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="service-bot-implicit"]').text()).toContain('the instance bot runs its blueprints')
      expect(wrapper.get('[data-testid="service-bot-current"]').text()).toContain('Instance bot')
      expect(select(wrapper).value).toBe('')
    })

    it('says so and retries when it does not load', async () => {
      api.getGroupServiceBot.mockResolvedValue(failed(500))
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="service-bot-load-failed"]').text()).toContain('The group service bot did not load')
      expect(wrapper.find('[data-testid="group-settings"]').exists()).toBe(true)
      api.getGroupServiceBot.mockResolvedValue(ok(SERVICE_BOT))
      await wrapper.get('[data-testid="service-bot-retry"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="service-bot-select"]').exists()).toBe(true)
    })
  })

  describe('instance bot grant', () => {
    it('shows Root the three choices with the default and the value in effect, inside the Root permissions panel', async () => {
      useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
      const { wrapper } = await mountPage()
      expect(api.getInstanceBotGrant).toHaveBeenCalledWith({ path: { group_id: 12 } })
      const block = wrapper.get('[data-testid="group-grants"] [data-testid="instance-bot-grant"]')
      expect(block.text()).toContain('Instance bot')
      expect(block.get('[aria-checked="true"]').attributes('data-testid')).toBe('instance-bot-grant-default')
      expect(block.get('[data-testid="instance-bot-grant-default"] .rg-seg-note').text()).toBe('(Not allowed)')
      expect(block.get('[data-testid="instance-bot-grant-effective"]').text()).toBe('Not allowed')
    })

    it('saves the exception and reloads the group service bot', async () => {
      useAuthStore().me = { telegram_id: 999, display_name: 'root', is_root: true, scope: 'full' }
      api.setInstanceBotGrant.mockResolvedValue(ok({ exception: true, default: false, effective: true }))
      const { wrapper } = await mountPage()
      expect(api.getGroupServiceBot).toHaveBeenCalledTimes(1)
      await wrapper.get('[data-testid="instance-bot-grant-allow"]').trigger('click')
      await flushPromises()
      expect(api.setInstanceBotGrant).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { exception: true } })
      expect(wrapper.get('[data-testid="instance-bot-grant-allow"]').attributes('aria-checked')).toBe('true')
      expect(wrapper.get('[data-testid="instance-bot-grant-effective"]').text()).toBe('Allowed')
      expect(api.getGroupServiceBot).toHaveBeenCalledTimes(2)

      api.setInstanceBotGrant.mockResolvedValue(failed(500))
      await wrapper.get('[data-testid="instance-bot-grant-default"]').trigger('click')
      await flushPromises()
      expect(api.setInstanceBotGrant).toHaveBeenLastCalledWith({ path: { group_id: 12 }, body: { exception: null } })
      expect(wrapper.get('[data-testid="instance-bot-grant-allow"]').attributes('aria-checked')).toBe('true')
      expect(wrapper.find('[data-testid="instance-bot-grant-save-failed"]').exists()).toBe(true)
    })

    it('is not shown to the owner', async () => {
      useAuthStore().me = { telegram_id: 111, display_name: 'Alice', is_root: false, scope: 'full' }
      const { wrapper } = await mountPage()
      expect(wrapper.find('[data-testid="instance-bot-grant"]').exists()).toBe(false)
      expect(api.getInstanceBotGrant).not.toHaveBeenCalled()
    })
  })
})
