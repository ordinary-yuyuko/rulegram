import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { groupKey } from '../composables/useGroup'
import type { GroupBody, GroupKvEntry, GroupKvEntryDetail, GroupKvMember, GroupKvStatus } from '../api/gen/types.gen'
import GroupKVPage from './GroupKVPage.vue'

const api = vi.hoisted(() => ({
  getGroupKv: vi.fn(),
  listGroupKvEntries: vi.fn(),
  getGroupKvEntry: vi.fn(),
  listGroupKvMembers: vi.fn(),
  editGroupKv: vi.fn(),
  clearGroupKv: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const dialog = vi.hoisted(() => ({ error: vi.fn(), warning: vi.fn() }))
const toast = vi.hoisted(() => ({ success: vi.fn(), info: vi.fn(), error: vi.fn(), warning: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({ ...(await orig<typeof import('naive-ui')>()), useDialog: () => dialog, useMessage: () => toast }))

const Show = defineComponent({
  props: { show: Boolean },
  setup(props, { slots }) {
    return () => (props.show ? h('div', { 'data-testid': 'modal' }, slots.default?.()) : null)
  },
})

const VIEW = 'group.kv.view'
const MANAGE = 'group.kv.manage'

function group(actions: string[] = [VIEW, MANAGE]): GroupBody {
  return {
    id: 12,
    chat_id: -1001234567890,
    title: 'Example group',
    type: 'supergroup',
    bot_status: 'present',
    serving: true,
    joined_at: '2026-12-18T10:00:00Z',
    left_at: null,
    admins_synced_at: '2026-12-18T10:00:00Z',
    admins_stale: false,
    admin_type: 'owner',
    allowed_actions: ['group.view', ...actions],
    admins: [],
    settings: { delete_service_messages: [], mute_channel_as_ban: false },
    record_exports: { available: false, delegation: false },
    not_serving_reason: null,
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
  }
}

function status(over: Partial<GroupKvStatus> = {}): GroupKvStatus {
  return { used: 37, limit: 2000, full: false, disabled: false, ...over }
}

function entry(name: string, over: Partial<GroupKvEntry> = {}): GroupKvEntry {
  return { name, type: 'string', items: 1, expires_at: null, ...over }
}

function page<T>(items: T[], total = items.length) {
  return { items, total }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function fail(status: number, reason = '', headers: Record<string, string> = {}, errors: unknown[] = []) {
  const all: Record<string, string> = { ...headers }
  if (reason) all['X-Madoumaki-Reason'] = reason
  return { data: undefined, error: { status, errors }, response: new Response(null, { status, headers: all }) }
}

async function mountPage(g: GroupBody = group(), path = '/groups/12/kv') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups/:groupId/kv', name: 'groupKV', component: GroupKVPage },
      { path: '/groups/:groupId', component: { render: () => h('div', 'home') } },
    ],
  })
  await router.push(path)
  const wrapper = mount(GroupKVPage, {
    global: {
      plugins: [i18n, router],
      stubs: { NModal: Show, Modal: Show },
      provide: { [groupKey as symbol]: { group: ref(g), setGroup: vi.fn(), reload: vi.fn() } },
    },
  })
  await flushPromises()
  return { wrapper, router }
}

function content(opts: { content: unknown }): string {
  const render = opts.content as () => unknown
  const root = mount({ render })
  const text = root.text()
  root.unmount()
  return text
}

function lastEdit() {
  const calls = api.editGroupKv.mock.calls
  return calls[calls.length - 1][0]
}

async function open(wrapper: VueWrapper, name: string) {
  await wrapper.get(`[data-testid="kv-open-${name}"]`).trigger('click')
  await flushPromises()
}

const FOUR = [entry('plain'), entry('seen:1'), entry('warn:1'), entry('warn:2')]

enableAutoUnmount(afterEach)

describe('GroupKVPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    for (const fn of Object.values(api)) fn.mockReset()
    for (const fn of [dialog.error, dialog.warning, toast.success, toast.info, toast.error, toast.warning]) fn.mockReset()
    dialog.error.mockReturnValue({})
    dialog.warning.mockReturnValue({})
    api.getGroupKv.mockResolvedValue(res(status()))
    api.listGroupKvEntries.mockResolvedValue(res(page(FOUR)))
    api.listGroupKvMembers.mockResolvedValue(res(page<GroupKvMember>([])))
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  describe('#18 who can open it', () => {
    it('is "not found" without group.kv.view and asks nothing', async () => {
      const { wrapper } = await mountPage(group([]))
      expect(wrapper.find('[data-testid="kv-not-found"]').exists()).toBe(true)
      expect(api.getGroupKv).not.toHaveBeenCalled()
      expect(api.listGroupKvEntries).not.toHaveBeenCalled()
      expect(wrapper.find('table').exists()).toBe(false)
    })

    it('is "not found" when the group answers 403 or 404', async () => {
      for (const code of [403, 404]) {
        api.getGroupKv.mockResolvedValueOnce(fail(code))
        api.listGroupKvEntries.mockResolvedValueOnce(fail(code))
        const { wrapper } = await mountPage()
        const state = wrapper.get('[data-testid="kv-not-found"]')
        expect(state.text()).toContain(i18n.global.t('records.noAccessDesc'))
        expect(state.get('a').attributes('href')).toBe('/groups/12')
        wrapper.unmount()
      }
    })
  })

  describe('#19 the top', () => {
    it('shows used and limit', async () => {
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="kv-usage"]').text()).toBe('37 items used / limit 2000 items')
      expect(wrapper.find('[data-testid="kv-full"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="kv-disabled"]').exists()).toBe(false)
    })

    it('says no limit', async () => {
      api.getGroupKv.mockResolvedValue(res(status({ limit: -1, used: 5000 })))
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="kv-usage"]').text()).toBe('5000 items used / no limit')
    })

    it('warns when it is full', async () => {
      api.getGroupKv.mockResolvedValue(res(status({ used: 2000, full: true })))
      const { wrapper } = await mountPage()
      const n = wrapper.get('[data-testid="kv-full"]')
      expect(n.classes()).toContain('tone-warning')
      expect(n.text()).toContain('Group KV store is full')
    })

    it('warns when it is not available', async () => {
      api.getGroupKv.mockResolvedValue(res(status({ disabled: true })))
      const { wrapper } = await mountPage()
      const n = wrapper.get('[data-testid="kv-disabled"]')
      expect(n.text()).toContain('Group KV store not available')
      expect(n.text()).toContain('KV nodes in blueprints will fail')
      expect(wrapper.find('[data-testid="kv-row-plain"]').exists()).toBe(true)
    })

    it('words the top in Chinese', async () => {
      i18n.global.locale.value = 'zh-CN'
      api.getGroupKv.mockResolvedValue(res(status({ disabled: true, full: true })))
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="kv-usage"]').text()).toBe('已用 37 项 / 上限 2000 项')
      expect(wrapper.get('[data-testid="kv-full"]').text()).toContain('群KV库已满')
      expect(wrapper.get('[data-testid="kv-disabled"]').text()).toContain('群KV库未开放，蓝图里的 KV 节点会失败')
    })

    it('never says database, storage, quota or timeout', async () => {
      for (const locale of ['zh-CN', 'en'] as const) {
        i18n.global.locale.value = locale
        api.getGroupKv.mockResolvedValue(res(status({ disabled: true, full: true })))
        const { wrapper } = await mountPage()
        const text = wrapper.text()
        for (const word of ['数据库', '存储', '配额', '超时']) expect(text).not.toContain(word)
        for (const word of [/database/i, /storage/i, /quota/i, /timeout/i]) expect(text).not.toMatch(word)
        wrapper.unmount()
      }
    })
  })

  describe('#20 the list', () => {
    it('groups keys by the part before the first colon, the rest under "Other"', async () => {
      const { wrapper } = await mountPage()
      expect(wrapper.findAll('[data-testid="kv-group"]').map((g) => g.text())).toEqual(['seen', 'warn', 'Other'])
      expect(wrapper.findAll('[data-testid^="kv-row-"]').map((r) => r.attributes('data-testid'))).toEqual([
        'kv-row-seen:1',
        'kv-row-warn:1',
        'kv-row-warn:2',
        'kv-row-plain',
      ])
    })

    it('shows type, items and the time left of each row', async () => {
      api.listGroupKvEntries.mockResolvedValue(
        res(page([entry('a:set', { type: 'set', items: 100 }), entry('a:hash', { type: 'hash', items: 3, expires_at: '2099-01-01T00:00:00Z' }), entry('a:str')])),
      )
      const { wrapper } = await mountPage()
      const row = (n: string) => wrapper.get(`[data-testid="kv-row-${n}"]`)
      expect(row('a:set').text()).toContain('Set')
      expect(row('a:set').get('[data-testid="kv-items"]').text()).toBe('100')
      expect(row('a:set').get('[data-testid="kv-expiry"]').text()).toBe('Never')
      expect(row('a:hash').text()).toContain('Hash')
      expect(row('a:hash').get('[data-testid="kv-expiry"]').text()).not.toBe('Never')
      expect(row('a:str').text()).toContain('String')
    })

    it('asks for page 1 with 50 per page and an empty prefix', async () => {
      await mountPage()
      expect(api.listGroupKvEntries).toHaveBeenCalledWith({ path: { group_id: 12 }, query: { prefix: '', page: 1, limit: 50 } })
      expect(api.getGroupKv).toHaveBeenCalledWith({ path: { group_id: 12 } })
    })

    it('reloads the list and usage on refresh', async () => {
      const { wrapper } = await mountPage()
      expect(api.listGroupKvEntries).toHaveBeenCalledTimes(1)
      expect(api.getGroupKv).toHaveBeenCalledTimes(1)
      api.getGroupKv.mockResolvedValue(res(status({ used: 7 })))
      await wrapper.get('[data-testid="kv-refresh"]').trigger('click')
      await flushPromises()
      expect(api.listGroupKvEntries).toHaveBeenCalledTimes(2)
      expect(api.getGroupKv).toHaveBeenCalledTimes(2)
      expect(wrapper.get('[data-testid="kv-usage"]').text()).toContain('7')
    })

    it('has a folded explanation', async () => {
      const { wrapper } = await mountPage()
      const notes = wrapper.get('[data-testid="kv-notes"]')
      expect(notes.element.tagName).toBe('DETAILS')
      expect(notes.text()).toContain('<purpose>:<object>:<ID>')
      expect(notes.text()).toContain('SET NX')
    })

    it('shows an empty state', async () => {
      api.listGroupKvEntries.mockResolvedValue(res(page([])))
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="kv-empty"]').text()).toContain('No keys yet')
    })

    it('drops the old rows when a new prefix fails to load', async () => {
      const { wrapper, router } = await mountPage()
      api.listGroupKvEntries.mockResolvedValue(fail(500))
      await router.push('/groups/12/kv?prefix=warn%3A')
      await flushPromises()
      expect(wrapper.find('[data-testid="kv-row-plain"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="kv-load-error"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="kv-empty"]').exists()).toBe(false)
    })

    it('follows the prefix in the address', async () => {
      const { wrapper, router } = await mountPage()
      await router.push('/groups/12/kv?prefix=seen%3A')
      await flushPromises()
      expect(api.listGroupKvEntries).toHaveBeenLastCalledWith({ path: { group_id: 12 }, query: { prefix: 'seen:', page: 1, limit: 50 } })
      expect((wrapper.get('[data-testid="kv-prefix"]').element as HTMLInputElement).value).toBe('seen:')
    })

    it('shows the folding mark on the explanation', async () => {
      const { wrapper } = await mountPage()
      expect(wrapper.find('[data-testid="kv-notes"] summary .kv-notes-chevron').exists()).toBe(true)
    })

    it('shows a load error with retry', async () => {
      api.listGroupKvEntries.mockResolvedValueOnce(fail(500))
      const { wrapper } = await mountPage()
      expect(wrapper.get('[data-testid="kv-load-error"]').text()).toContain('The group KV page did not load.')
      await wrapper.get('[data-testid="kv-load-error"] button').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="kv-load-error"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="kv-row-plain"]').exists()).toBe(true)
    })
  })

  describe('#21 prefix and pages', () => {
    beforeEach(() => {
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    })

    it('asks once, 300 ms after the last keystroke, from page 1', async () => {
      api.listGroupKvEntries.mockResolvedValue(res(page(FOUR, 120)))
      const { wrapper, router } = await mountPage()
      await wrapper.findAll('button').find((b) => b.text() === '2')!.trigger('click')
      await flushPromises()
      expect(api.listGroupKvEntries).toHaveBeenLastCalledWith({ path: { group_id: 12 }, query: { prefix: '', page: 2, limit: 50 } })
      expect(router.currentRoute.value.query.page).toBe('2')
      api.listGroupKvEntries.mockClear()

      const input = wrapper.get('[data-testid="kv-prefix"]')
      await input.setValue('w')
      await vi.advanceTimersByTimeAsync(200)
      await input.setValue('warn:')
      await vi.advanceTimersByTimeAsync(299)
      expect(api.listGroupKvEntries).not.toHaveBeenCalled()
      await vi.advanceTimersByTimeAsync(1)
      await flushPromises()
      expect(api.listGroupKvEntries).toHaveBeenCalledTimes(1)
      expect(api.listGroupKvEntries).toHaveBeenCalledWith({ path: { group_id: 12 }, query: { prefix: 'warn:', page: 1, limit: 50 } })
      expect(router.currentRoute.value.query.page).toBeUndefined()
      expect(router.currentRoute.value.query.prefix).toBe('warn:')
    })

    it('starts from the page and prefix in the address', async () => {
      const { wrapper } = await mountPage(group(), '/groups/12/kv?page=3&prefix=warn%3A')
      expect(api.listGroupKvEntries).toHaveBeenCalledWith({ path: { group_id: 12 }, query: { prefix: 'warn:', page: 3, limit: 50 } })
      expect((wrapper.get('[data-testid="kv-prefix"]').element as HTMLInputElement).value).toBe('warn:')
    })
  })

  describe('#22 looking at a key', () => {
    it('shows the value of a string key', async () => {
      api.getGroupKvEntry.mockResolvedValue(res({ ...entry('plain'), value: 'hello world' } satisfies GroupKvEntryDetail))
      const { wrapper } = await mountPage(group([VIEW]))
      await open(wrapper, 'plain')
      expect(api.getGroupKvEntry).toHaveBeenCalledWith({ path: { group_id: 12 }, query: { name: 'plain' } })
      expect(wrapper.get('[data-testid="kv-entry-name"]').text()).toBe('plain')
      expect(wrapper.get('[data-testid="kv-value"]').text()).toBe('hello world')
      expect(api.listGroupKvMembers).not.toHaveBeenCalled()
    })

    it('pages the members of a set', async () => {
      api.listGroupKvEntries.mockResolvedValue(res(page([entry('list:trusted', { type: 'set', items: 25 })])))
      api.getGroupKvEntry.mockResolvedValue(res(entry('list:trusted', { type: 'set', items: 25 })))
      api.listGroupKvMembers.mockResolvedValue(res(page(Array.from({ length: 20 }, (_, i) => ({ member: String(i), value: null })), 25)))
      const { wrapper } = await mountPage()
      await open(wrapper, 'list:trusted')
      expect(api.listGroupKvMembers).toHaveBeenCalledWith({ path: { group_id: 12 }, query: { name: 'list:trusted', page: 1, limit: 20 } })
      const members = wrapper.get('[data-testid="kv-members"]')
      expect(members.findAll('[data-testid="kv-member"]')).toHaveLength(20)
      expect(members.find('[data-testid="kv-member-value-head"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="kv-value"]').exists()).toBe(false)
      await members.findAll('button').find((b) => b.text() === '2')!.trigger('click')
      await flushPromises()
      expect(api.listGroupKvMembers).toHaveBeenLastCalledWith({ path: { group_id: 12 }, query: { name: 'list:trusted', page: 2, limit: 20 } })
    })

    it('shows the field values of a hash', async () => {
      api.listGroupKvEntries.mockResolvedValue(res(page([entry('cfg', { type: 'hash', items: 2 })])))
      api.getGroupKvEntry.mockResolvedValue(res(entry('cfg', { type: 'hash', items: 2 })))
      api.listGroupKvMembers.mockResolvedValue(res(page([{ member: 'lang', value: 'zh' }, { member: 'mode', value: 'strict' }])))
      const { wrapper } = await mountPage()
      await open(wrapper, 'cfg')
      const members = wrapper.get('[data-testid="kv-members"]')
      expect(members.find('[data-testid="kv-member-value-head"]').exists()).toBe(true)
      const rows = members.findAll('[data-testid="kv-member"]')
      expect(rows[0].text()).toContain('lang')
      expect(rows[0].text()).toContain('zh')
      expect(rows[1].text()).toContain('strict')
    })

    it('says so when the key is gone', async () => {
      api.getGroupKvEntry.mockResolvedValue(fail(404))
      const { wrapper } = await mountPage()
      await open(wrapper, 'plain')
      expect(wrapper.get('[data-testid="kv-entry-error"]').text()).toContain('This key does not exist or has expired.')
    })
  })

  describe('#23 deleting and clearing', () => {
    it('deletes one key after confirming, then refreshes the list and the top', async () => {
      api.editGroupKv.mockResolvedValue(res({ result: { full: false, number: 1 }, status: status({ used: 36 }) }))
      const { wrapper } = await mountPage()
      api.listGroupKvEntries.mockClear()
      await wrapper.get('[data-testid="kv-delete-warn:1"]').trigger('click')
      expect(api.editGroupKv).not.toHaveBeenCalled()
      const opts = dialog.error.mock.calls[0][0]
      expect(opts.title).toBe('Delete key')
      expect(content(opts)).toContain('warn:1')
      expect(opts.positiveText).toBe('Delete')
      await opts.onPositiveClick()
      await flushPromises()
      expect(lastEdit()).toEqual({ path: { group_id: 12 }, body: { op: 'delete', name: 'warn:1' } })
      expect(toast.success).toHaveBeenCalledWith('Key deleted')
      expect(api.listGroupKvEntries).toHaveBeenCalled()
      expect(wrapper.get('[data-testid="kv-usage"]').text()).toBe('36 items used / limit 2000 items')
    })

    it('clears after a confirm that says how many items go', async () => {
      api.clearGroupKv.mockResolvedValue(res({ deleted_items: 37, status: status({ used: 0 }) }))
      const { wrapper } = await mountPage()
      api.listGroupKvEntries.mockClear()
      api.listGroupKvEntries.mockResolvedValue(res(page([])))
      await wrapper.get('[data-testid="kv-clear"]').trigger('click')
      expect(api.clearGroupKv).not.toHaveBeenCalled()
      const opts = dialog.error.mock.calls[0][0]
      expect(opts.title).toBe('Clear group KV store')
      expect(content(opts)).toContain('This deletes 37 items')
      await opts.onPositiveClick()
      await flushPromises()
      expect(api.clearGroupKv).toHaveBeenCalledWith({ path: { group_id: 12 }, body: {} })
      expect(toast.success).toHaveBeenCalledWith('Deleted 37 items')
      expect(api.listGroupKvEntries).toHaveBeenCalled()
      expect(wrapper.get('[data-testid="kv-usage"]').text()).toBe('0 items used / limit 2000 items')
      expect(wrapper.find('[data-testid="kv-empty"]').exists()).toBe(true)
    })

    it('deletes from the opened key too', async () => {
      api.getGroupKvEntry.mockResolvedValue(res({ ...entry('plain'), value: 'x' }))
      api.editGroupKv.mockResolvedValue(res({ result: { full: false, number: 1 }, status: status({ used: 36 }) }))
      const { wrapper } = await mountPage()
      await open(wrapper, 'plain')
      await wrapper.get('[data-testid="kv-entry-delete"]').trigger('click')
      await dialog.error.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(lastEdit().body).toEqual({ op: 'delete', name: 'plain' })
      expect(wrapper.find('[data-testid="kv-entry-name"]').exists()).toBe(false)
    })

    it('says why a delete failed', async () => {
      api.editGroupKv.mockResolvedValue(fail(429, 'group_kv_rate_limited', { 'Retry-After': '12' }))
      const { wrapper } = await mountPage()
      await wrapper.get('[data-testid="kv-delete-plain"]').trigger('click')
      await dialog.error.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(wrapper.get('[data-testid="kv-action-error"]').text()).toContain('Too many requests. Try again in 12 seconds.')
      await wrapper.get('[data-testid="kv-action-error"] button').trigger('click')
      expect(wrapper.find('[data-testid="kv-action-error"]').exists()).toBe(false)
    })

    it('says inside the opened key why deleting it failed', async () => {
      api.getGroupKvEntry.mockResolvedValue(res({ ...entry('plain'), value: 'x' }))
      api.editGroupKv.mockResolvedValue(fail(500))
      const { wrapper } = await mountPage()
      await open(wrapper, 'plain')
      await wrapper.get('[data-testid="kv-entry-delete"]').trigger('click')
      await dialog.error.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(wrapper.get('[data-testid="kv-entry"] [data-testid="kv-entry-delete-error"]').text()).toContain('The key was not deleted.')
      expect(wrapper.find('[data-testid="kv-action-error"]').exists()).toBe(false)
    })
  })

  describe('#24 without group.kv.manage', () => {
    it('has no create, change, delete or clear buttons', async () => {
      api.getGroupKvEntry.mockResolvedValue(res({ ...entry('plain'), value: 'x' }))
      const { wrapper } = await mountPage(group([VIEW]))
      expect(wrapper.find('[data-testid="kv-create"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="kv-clear"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid^="kv-delete-"]').exists()).toBe(false)
      await open(wrapper, 'plain')
      expect(wrapper.get('[data-testid="kv-value"]').text()).toBe('x')
      expect(wrapper.find('[data-testid="kv-entry-delete"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid^="kv-edit-"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid^="kv-expiry-"]').exists()).toBe(false)
    })

    it('has them with it', async () => {
      const { wrapper } = await mountPage()
      expect(wrapper.find('[data-testid="kv-clear"]').exists()).toBe(true)
      expect(wrapper.findAll('[data-testid^="kv-delete-"]')).toHaveLength(4)
    })
  })

  describe('#25 creating and changing', () => {
    const edited = (result = {}) => res({ result: { full: false, ...result }, status: status({ used: 38 }) })

    beforeEach(() => {
      api.editGroupKv.mockResolvedValue(edited())
    })

    async function create(wrapper: VueWrapper, type: 'string' | 'set' | 'hash', fields: Record<string, string>) {
      await wrapper.get('[data-testid="kv-create"]').trigger('click')
      await wrapper.get(`[data-testid="kv-new-type-${type}"]`).trigger('click')
      for (const [k, v] of Object.entries(fields)) await wrapper.get(`[data-testid="kv-new-${k}"]`).setValue(v)
      await wrapper.get('[data-testid="kv-new-submit"]').trigger('click')
      await flushPromises()
    }

    it('creates a string key with if_absent and an optional expiry', async () => {
      const { wrapper } = await mountPage()
      api.listGroupKvEntries.mockClear()
      await create(wrapper, 'string', { name: 'list:note', value: 'hi', expires: '600' })
      expect(lastEdit()).toEqual({ path: { group_id: 12 }, body: { op: 'set_string', name: 'list:note', value: 'hi', if_absent: true, expires_in: 600 } })
      expect(toast.success).toHaveBeenCalledWith('Key created')
      expect(wrapper.find('[data-testid="kv-new"]').exists()).toBe(false)
      expect(api.listGroupKvEntries).toHaveBeenCalled()
      expect(wrapper.get('[data-testid="kv-usage"]').text()).toBe('38 items used / limit 2000 items')

      await create(wrapper, 'string', { name: 'plain2', value: '' })
      expect(lastEdit().body).toEqual({ op: 'set_string', name: 'plain2', value: '', if_absent: true })
    })

    it('keeps an unsaved value when another change reloads the key', async () => {
      api.listGroupKvEntries.mockResolvedValue(res(page([entry('note')])))
      api.getGroupKvEntry.mockResolvedValue(res({ ...entry('note'), value: 'hi' }))
      const { wrapper } = await mountPage()
      await open(wrapper, 'note')
      await wrapper.get('[data-testid="kv-edit-value"]').setValue('draft')
      await wrapper.get('[data-testid="kv-expiry-input"]').setValue('30')
      await wrapper.get('[data-testid="kv-expiry-set"]').trigger('click')
      await flushPromises()
      expect(lastEdit().body).toEqual({ op: 'set_expiry', name: 'note', expires_in: 30 })
      expect((wrapper.get('[data-testid="kv-edit-value"]').element as HTMLTextAreaElement).value).toBe('draft')
    })

    it('asks before throwing away a half-filled new key', async () => {
      const { wrapper } = await mountPage()
      await wrapper.get('[data-testid="kv-create"]').trigger('click')
      await wrapper.get('[data-testid="kv-new-name"]').setValue('x')
      await wrapper.get('[data-testid="kv-new"] .rg-dialog-close').trigger('click')
      await flushPromises()
      expect(dialog.warning).toHaveBeenCalledTimes(1)
      expect(wrapper.find('[data-testid="kv-new"]').exists()).toBe(true)
    })

    it('creates a set with its first member and a hash with its first field', async () => {
      const { wrapper } = await mountPage()
      await create(wrapper, 'set', { name: 'list:trusted', member: '42' })
      expect(lastEdit().body).toEqual({ op: 'add_member', name: 'list:trusted', member: '42' })
      expect(toast.success).toHaveBeenLastCalledWith(i18n.global.t('groupKV.createdMaybeExisting'))
      await create(wrapper, 'hash', { name: 'cfg', field: 'lang', value: 'zh' })
      expect(lastEdit().body).toEqual({ op: 'set_field', name: 'cfg', field: 'lang', value: 'zh' })
    })

    it('does not send a create without a key', async () => {
      const { wrapper } = await mountPage()
      await wrapper.get('[data-testid="kv-create"]').trigger('click')
      expect((wrapper.get('[data-testid="kv-new-submit"]').element as HTMLButtonElement).disabled).toBe(true)
    })

    it('changes a string value and keeps, drops or sets the expiry', async () => {
      api.listGroupKvEntries.mockResolvedValue(res(page([entry('note', { expires_at: '2099-01-01T00:00:00Z' })])))
      api.getGroupKvEntry.mockResolvedValue(res({ ...entry('note', { expires_at: '2099-01-01T00:00:00Z' }), value: 'hi' }))
      const { wrapper } = await mountPage()
      await open(wrapper, 'note')
      const value = wrapper.get('[data-testid="kv-edit-value"]')
      expect((value.element as HTMLTextAreaElement).value).toBe('hi')
      expect(wrapper.get('[data-testid="kv-edit-expiry-keep"]').attributes('aria-pressed')).toBe('true')

      await value.setValue('bye')
      await wrapper.get('[data-testid="kv-edit-save"]').trigger('click')
      await flushPromises()
      expect(lastEdit()).toEqual({ path: { group_id: 12 }, body: { op: 'set_string', name: 'note', value: 'bye', keep_expiry: true } })
      expect(toast.success).toHaveBeenCalledWith('Saved')

      await wrapper.get('[data-testid="kv-edit-expiry-none"]').trigger('click')
      await wrapper.get('[data-testid="kv-edit-save"]').trigger('click')
      await flushPromises()
      expect(lastEdit().body).toEqual({ op: 'set_string', name: 'note', value: 'hi' })

      await wrapper.get('[data-testid="kv-edit-expiry-in"]').trigger('click')
      await wrapper.get('[data-testid="kv-edit-expires"]').setValue('60')
      await wrapper.get('[data-testid="kv-edit-save"]').trigger('click')
      await flushPromises()
      expect(lastEdit().body).toEqual({ op: 'set_string', name: 'note', value: 'hi', expires_in: 60 })
    })

    it('adds and removes set members', async () => {
      api.listGroupKvEntries.mockResolvedValue(res(page([entry('list:trusted', { type: 'set', items: 1 })])))
      api.getGroupKvEntry.mockResolvedValue(res(entry('list:trusted', { type: 'set', items: 1 })))
      api.listGroupKvMembers.mockResolvedValue(res(page([{ member: '42', value: null }])))
      const { wrapper } = await mountPage()
      await open(wrapper, 'list:trusted')
      await wrapper.get('[data-testid="kv-member-input"]').setValue('7')
      await wrapper.get('[data-testid="kv-member-add"]').trigger('click')
      await flushPromises()
      expect(lastEdit().body).toEqual({ op: 'add_member', name: 'list:trusted', member: '7' })
      api.listGroupKvMembers.mockClear()
      const calls = api.editGroupKv.mock.calls.length
      await wrapper.get('[data-testid="kv-member-remove-0"]').trigger('click')
      await flushPromises()
      expect(api.editGroupKv).toHaveBeenCalledTimes(calls)
      expect(wrapper.get('[data-testid="kv-member-remove-0"]').text()).toBe(i18n.global.t('groupKV.form.removeSure'))
      await wrapper.get('[data-testid="kv-member-remove-0"]').trigger('click')
      await flushPromises()
      expect(lastEdit().body).toEqual({ op: 'remove_member', name: 'list:trusted', member: '42' })
      expect(api.listGroupKvMembers).toHaveBeenCalled()
    })

    it('sets, fills in and removes hash fields', async () => {
      api.listGroupKvEntries.mockResolvedValue(res(page([entry('cfg', { type: 'hash', items: 1 })])))
      api.getGroupKvEntry.mockResolvedValue(res(entry('cfg', { type: 'hash', items: 1 })))
      api.listGroupKvMembers.mockResolvedValue(res(page([{ member: 'lang', value: 'zh' }])))
      const { wrapper } = await mountPage()
      await open(wrapper, 'cfg')
      await wrapper.get('[data-testid="kv-field-edit-0"]').trigger('click')
      expect((wrapper.get('[data-testid="kv-field-input"]').element as HTMLInputElement).value).toBe('lang')
      expect((wrapper.get('[data-testid="kv-field-input"]').element as HTMLInputElement).readOnly).toBe(true)
      expect(wrapper.get('[data-testid="kv-member"] td').attributes('data-label')).toBe(i18n.global.t('groupKV.entry.field'))
      expect((wrapper.get('[data-testid="kv-field-value"]').element as HTMLInputElement).value).toBe('zh')
      await wrapper.get('[data-testid="kv-field-value"]').setValue('en')
      await wrapper.get('[data-testid="kv-field-save"]').trigger('click')
      await flushPromises()
      expect(lastEdit().body).toEqual({ op: 'set_field', name: 'cfg', field: 'lang', value: 'en' })
      expect((wrapper.get('[data-testid="kv-field-input"]').element as HTMLInputElement).readOnly).toBe(false)
      await wrapper.get('[data-testid="kv-field-remove-0"]').trigger('click')
      await wrapper.get('[data-testid="kv-field-remove-0"]').trigger('click')
      await flushPromises()
      expect(lastEdit().body).toEqual({ op: 'remove_field', name: 'cfg', field: 'lang' })
    })

    it('sets and removes the expiry of any key', async () => {
      api.listGroupKvEntries.mockResolvedValue(res(page([entry('list:trusted', { type: 'set', items: 1 })])))
      api.getGroupKvEntry.mockResolvedValueOnce(res(entry('list:trusted', { type: 'set', items: 1 })))
      api.getGroupKvEntry.mockResolvedValue(res(entry('list:trusted', { type: 'set', items: 1, expires_at: '2099-01-01T00:00:00Z' })))
      const { wrapper } = await mountPage()
      await open(wrapper, 'list:trusted')
      expect(wrapper.find('[data-testid="kv-expiry-clear"]').exists()).toBe(false)
      await wrapper.get('[data-testid="kv-expiry-input"]').setValue('300')
      await wrapper.get('[data-testid="kv-expiry-set"]').trigger('click')
      await flushPromises()
      expect(lastEdit().body).toEqual({ op: 'set_expiry', name: 'list:trusted', expires_in: 300 })
      await wrapper.get('[data-testid="kv-expiry-clear"]').trigger('click')
      await flushPromises()
      expect(lastEdit().body).toEqual({ op: 'clear_expiry', name: 'list:trusted' })
    })

    it('stops a bad number of seconds before sending', async () => {
      api.getGroupKvEntry.mockResolvedValue(res({ ...entry('plain'), value: 'x' }))
      const { wrapper } = await mountPage()
      await open(wrapper, 'plain')
      await wrapper.get('[data-testid="kv-expiry-input"]').setValue('1.5')
      await wrapper.get('[data-testid="kv-expiry-set"]').trigger('click')
      await flushPromises()
      expect(api.editGroupKv).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="kv-expiry-error"]').text()).toContain('whole number of seconds')
    })
  })

  describe('#26 errors from a change', () => {
    async function submitNew(wrapper: VueWrapper, fields: Record<string, string> = { name: 'k', value: 'v' }) {
      await wrapper.get('[data-testid="kv-create"]').trigger('click')
      for (const [k, v] of Object.entries(fields)) await wrapper.get(`[data-testid="kv-new-${k}"]`).setValue(v)
      await wrapper.get('[data-testid="kv-new-submit"]').trigger('click')
      await flushPromises()
    }

    it('says how long to wait after a 429', async () => {
      api.editGroupKv.mockResolvedValue(fail(429, 'group_kv_rate_limited', { 'Retry-After': '12' }))
      const { wrapper } = await mountPage()
      await submitNew(wrapper)
      expect(wrapper.get('[data-testid="kv-new-error"]').text()).toBe('Too many requests. Try again in 12 seconds.')
      expect(wrapper.find('[data-testid="kv-new"]').exists()).toBe(true)
    })

    it('says the store is full', async () => {
      api.editGroupKv.mockResolvedValue(fail(409, 'group_kv_full'))
      const { wrapper } = await mountPage()
      await submitNew(wrapper)
      expect(wrapper.get('[data-testid="kv-new-error"]').text()).toContain('Group KV store is full')
    })

    it('says the key already exists under the key box', async () => {
      api.editGroupKv.mockResolvedValue(fail(409, 'group_kv_exists'))
      const { wrapper } = await mountPage()
      await submitNew(wrapper)
      expect(wrapper.get('[data-testid="kv-new-name-error"]').text()).toContain('already exists')
      expect(wrapper.get('[data-testid="kv-new-name"]').attributes('aria-invalid')).toBe('true')
    })

    it('puts 422 field errors under their boxes', async () => {
      api.editGroupKv.mockResolvedValue(
        fail(422, 'invalid_input', {}, [
          { location: 'body.name', message: 'invalid_chars' },
          { location: 'body.value', message: 'too_large' },
        ]),
      )
      const { wrapper } = await mountPage()
      await submitNew(wrapper, { name: 'a b', value: 'x' })
      expect(wrapper.get('[data-testid="kv-new-name-error"]').text()).toContain('spaces or control characters')
      expect(wrapper.get('[data-testid="kv-new-value-error"]').text()).toContain('At most 4096 bytes')
      expect(wrapper.find('[data-testid="kv-new-error"]').exists()).toBe(false)
    })

    it('shows errors of a change inside the opened key', async () => {
      api.getGroupKvEntry.mockResolvedValue(res({ ...entry('plain'), value: 'x' }))
      api.editGroupKv.mockResolvedValueOnce(fail(422, 'invalid_input', {}, [{ location: 'body.value', message: 'too_large' }]))
      api.editGroupKv.mockResolvedValueOnce(fail(409, 'group_kv_full'))
      const { wrapper } = await mountPage()
      await open(wrapper, 'plain')
      await wrapper.get('[data-testid="kv-edit-save"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="kv-edit-value-error"]').text()).toContain('At most 4096 bytes')
      await wrapper.get('[data-testid="kv-edit-save"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="kv-edit-value-error"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="kv-edit-error"]').text()).toContain('Group KV store is full')
    })

    it('words them in Chinese', async () => {
      i18n.global.locale.value = 'zh-CN'
      api.editGroupKv.mockResolvedValueOnce(fail(429, 'group_kv_rate_limited', { 'Retry-After': '5' }))
      api.editGroupKv.mockResolvedValueOnce(fail(409, 'group_kv_full'))
      const { wrapper } = await mountPage()
      await submitNew(wrapper)
      expect(wrapper.get('[data-testid="kv-new-error"]').text()).toBe('操作太频繁，5 秒后再试')
      await wrapper.get('[data-testid="kv-new-submit"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="kv-new-error"]').text()).toContain('群KV库已满')
    })
  })
})
