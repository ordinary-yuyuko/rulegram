import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref, type PropType } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { groupKey } from '../composables/useGroup'
import type { BlueprintLayout, GroupBody } from '../api/gen/types.gen'
import GroupBlueprintsPage from './GroupBlueprintsPage.vue'
import { abandonImport, activeImport, finishImport, recordCreated, recordSkipped, startImport } from '../blueprint/import/session'
import { STATIC } from '../mock/static'

const api = vi.hoisted(() => ({
  listBlueprints: vi.fn(),
  listActionFailures: vi.fn(),
  listQuotaFailures: vi.fn(),
  listFailedTraces: vi.fn(),
  listGroupKvBusyFailures: vi.fn(),
  createBlueprint: vi.fn(),
  updateBlueprint: vi.fn(),
  deleteBlueprint: vi.fn(),
  createBlueprintFolder: vi.fn(),
  updateBlueprintFolder: vi.fn(),
  deleteBlueprintFolder: vi.fn(),
  setBlueprintLayout: vi.fn(),
  previewBlueprintGc: vi.fn(),
  runBlueprintGc: vi.fn(),
  exportBlueprintFolder: vi.fn(),
  getBlueprintOptions: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)
const download = vi.hoisted(() => ({ saveJson: vi.fn() }))
vi.mock('../blueprint/download', async (orig) => ({ ...(await orig<typeof import('../blueprint/download')>()), saveJson: download.saveJson }))

const dialog = vi.hoisted(() => ({ warning: vi.fn(), error: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => dialog,
  useMessage: () => toast,
}))

const toast = vi.hoisted(() => ({ success: vi.fn(), info: vi.fn() }))

type Opt = { key: string; label: string; disabled?: boolean; children?: Opt[]; type?: string }
const DropdownStub = defineComponent({
  props: { options: { type: Array as PropType<Opt[]>, default: () => [] }, disabled: Boolean },
  emits: ['select'],
  setup(props, { slots, emit }) {
    const flat = (o: Opt[]): Opt[] => o.flatMap((x) => (x.children ? [x, ...flat(x.children)] : [x]))
    return () =>
      h('span', [
        slots.default?.(),
        ...flat(props.options)
          .filter((o) => o.type !== 'divider' && !o.children)
          .map((o) => h('button', { 'data-testid': `opt-${o.key}`, disabled: o.disabled === true || props.disabled, onClick: () => { emit('select', o.key); } }, o.label)),
      ])
  },
})

const ModalStub = defineComponent({
  props: { show: Boolean },
  setup(props, { slots }) {
    return () => (props.show ? h('div', { 'data-testid': 'modal' }, slots.default?.()) : null)
  },
})

function group(actions: string[], view = true): GroupBody {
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
    allowed_actions: ['group.view', ...(view ? ['group.blueprints.view'] : []), ...actions],
    admins: [],
    settings: { delete_service_messages: [], mute_channel_as_ban: false },
    record_exports: { available: false, delegation: false },
    not_serving_reason: null,
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
  }
}

const NOW = Date.parse('2026-12-19T10:00:00Z')

function layout(): BlueprintLayout {
  return {
    blueprint_count: 3,
    blueprint_limit: 10,
    blueprint_limit_custom: false,
    folder_count: 2,
    folder_limit: 20,
    folders: [
      {
        id: 7,
        name: '默认',
        enabled: true,
        is_default: true,
        blueprints: [
          { id: 5, name: 'ad-check', description: 'Deletes ads that link to outside groups', event: 'message', enabled: true, debug_until: '2026-12-20T08:30:00Z', on_failure: 'continue', current_version: 3, updated_at: '2026-12-19T09:00:00Z' },
          { id: 9, name: 'welcome', description: '', event: 'member_join', enabled: false, debug_until: null, on_failure: 'stop', current_version: 1, updated_at: '2026-12-19T09:00:00Z' },
        ],
      },
      {
        id: 8,
        name: 'later',
        enabled: false,
        is_default: false,
        blueprints: [{ id: 11, name: 'spam', description: '', event: 'message', enabled: true, debug_until: null, on_failure: 'continue', current_version: 2, updated_at: '2026-12-19T09:00:00Z' }],
      },
    ],
  }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number, reason?: string, errors: unknown[] = []) {
  const headers = reason ? { 'X-Madoumaki-Reason': reason } : undefined
  return { data: undefined, error: { status, errors }, response: new Response(null, { status, headers }) }
}

async function mountPage(actions: string[], { realModal = false, view = true } = {}) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups/:groupId/blueprints', component: GroupBlueprintsPage },
      { path: '/groups/:groupId/blueprints/import', name: 'blueprintImport', component: { render: () => h('div', 'import') } },
      { path: '/groups/:groupId/blueprints/:blueprintId', component: { render: () => h('div', 'editor') } },
    ],
  })
  await router.push('/groups/12/blueprints')
  const wrapper = mount(GroupBlueprintsPage, {
    global: {
      plugins: [i18n, router],
      stubs: { ...(realModal ? { transition: false } : { NModal: ModalStub, Modal: ModalStub }), NDropdown: DropdownStub, Dropdown: DropdownStub },
      provide: { [groupKey as symbol]: { group: ref(group(actions, view)), setGroup: vi.fn(), reload: vi.fn() } },
    },
    attachTo: realModal ? document.body : undefined,
  })
  await flushPromises()
  return { wrapper, router }
}

enableAutoUnmount(afterEach)

describe('GroupBlueprintsPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    vi.useFakeTimers({ now: NOW, toFake: ['Date'] })
    for (const fn of [...Object.values(api), dialog.warning, dialog.error, toast.success, toast.info, download.saveJson]) fn.mockReset()
    dialog.warning.mockReturnValue({})
    dialog.error.mockReturnValue({})
    api.listBlueprints.mockResolvedValue(res(layout()))
  })
  afterEach(() => {
    vi.useRealTimers()
    abandonImport()
  })

  it('lists blueprint folders and their blueprints in order with each setting', async () => {
    const { wrapper } = await mountPage([])
    expect(api.listBlueprints).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const folders = wrapper.findAll('section[data-testid^="folder-"]').map((f) => f.attributes('data-testid'))
    expect(folders).toEqual(['folder-7', 'folder-8'])
    const rows = wrapper.get('[data-testid="folder-7"]').findAll('[data-testid^="blueprint-"]').map((r) => r.attributes('data-testid'))
    expect(rows).toEqual(['blueprint-5', 'blueprint-9'])

    const ad = wrapper.get('[data-testid="blueprint-5"]').text()
    expect(ad).toContain('ad-check')
    expect(ad).toContain('Message')
    expect(ad).toContain('v3')
    expect(wrapper.get('[data-testid="debug-5"]').text()).toBe('22h 30m left')
    expect(wrapper.get('[data-testid="on-failure-5"]').text()).toBe('Continue with later blueprints')
    expect((wrapper.get('[data-testid="toggle-5"]').element as HTMLInputElement).checked).toBe(true)

    expect(wrapper.get('[data-testid="blueprint-9"]').text()).toContain('Member join')
    expect(wrapper.get('[data-testid="debug-9"]').text()).toBe('Off')
    expect(wrapper.get('[data-testid="on-failure-9"]').text()).toBe('Stop this blueprint folder')
    expect(wrapper.get('[data-testid="folder-8"]').text()).toContain('Disabled')
    expect(wrapper.get('[data-testid="open-5"]').attributes('href')).toBe('/groups/12/blueprints/5')
  })

  it('shows the description under the name on one line, with the full text on hover', async () => {
    const { wrapper } = await mountPage([])
    const desc = wrapper.get('[data-testid="description-5"]')
    expect(desc.text()).toBe('Deletes ads that link to outside groups')
    expect(desc.attributes('title')).toBe('Deletes ads that link to outside groups')
    expect(desc.classes()).toContain('bp-summary')
    expect(wrapper.get('[data-testid="open-5"]').attributes('aria-describedby')).toBe(desc.attributes('id'))
    expect(wrapper.find('[data-testid="description-9"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="open-9"]').attributes('aria-describedby')).toBeUndefined()
  })

  it('shows the empty state when the group has no blueprints', async () => {
    api.listBlueprints.mockResolvedValue(res({ ...layout(), folders: [{ id: 7, name: '默认', enabled: true, is_default: true, blueprints: [] }] }))
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    expect(wrapper.find('[data-testid="blueprints-empty"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="create"]').exists()).toBe(true)
    expect(wrapper.find('.drag-hint').exists()).toBe(false)
    await wrapper.get('[data-testid="empty-create"]').trigger('click')
    expect(wrapper.find('[data-testid="create-form"]').exists()).toBe(true)
  })

  it('offers every event kind the editor knows when creating', async () => {
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="create"]').trigger('click')
    expect(wrapper.find('[data-testid="create-event-join_request"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="create-event-message"]').attributes('aria-checked')).toBe('true')
    expect(wrapper.get('[data-testid="create-event-message"]').attributes('aria-pressed')).toBeUndefined()
  })

  it('shows a taken name under the name field', async () => {
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="create"]').trigger('click')
    await wrapper.get('[data-testid="create-name"]').setValue('ad-check')
    api.createBlueprint.mockResolvedValueOnce(failed(409, 'name_taken'))
    await wrapper.get('[data-testid="create-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="create-name"]').attributes('aria-invalid')).toBe('true')
    expect(wrapper.get('[data-testid="create-name-error"]').text()).toContain('already has a blueprint with that name')
  })

  it('puts a failed switch back and lets the notice be dismissed', async () => {
    api.updateBlueprint.mockResolvedValue(failed(500))
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    const toggle = wrapper.get('[data-testid="toggle-5"]')
    ;(toggle.element as HTMLInputElement).checked = false
    await toggle.trigger('change')
    await flushPromises()
    expect((wrapper.get('[data-testid="toggle-5"]').element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.find('[data-testid="blueprints-notice"]').exists()).toBe(true)
    await wrapper.get('[data-testid="blueprints-notice-close"]').trigger('click')
    expect(wrapper.find('[data-testid="blueprints-notice"]').exists()).toBe(false)
  })

  it('offers no changes without group.blueprints.manage', async () => {
    const { wrapper } = await mountPage([])
    expect(wrapper.find('[data-testid="create"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="delete-5"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="toggle-5"]').attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-testid="readonly-notice"]').exists()).toBe(true)
  })

  it('creates a blueprint with the event source named in the interface language, then opens the editor', async () => {
    api.createBlueprint.mockResolvedValue(res({ id: 21, name: 'links' }, 201))
    const { wrapper, router } = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="create"]').trigger('click')
    await wrapper.get('[data-testid="create-name"]').setValue('links')
    await wrapper.get('[data-testid="create-event-member_join"]').trigger('click')
    await wrapper.get('[data-testid="create-form"]').trigger('submit')
    await flushPromises()
    expect(api.createBlueprint).toHaveBeenCalledWith({
      path: { group_id: 12 },
      body: { name: 'links', event: 'member_join', source_name: 'Event source' },
    })
    expect(router.currentRoute.value.path).toBe('/groups/12/blueprints/21')
  })

  it('names the event source 消息源 in Chinese', async () => {
    i18n.global.locale.value = 'zh-CN'
    api.createBlueprint.mockResolvedValue(res({ id: 21, name: 'links' }, 201))
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="create"]').trigger('click')
    await wrapper.get('[data-testid="create-name"]').setValue('links')
    await wrapper.get('[data-testid="create-form"]').trigger('submit')
    await flushPromises()
    expect(api.createBlueprint.mock.calls[0][0].body).toEqual({ name: 'links', event: 'message', source_name: '消息源' })
  })

  it('explains why a new blueprint was refused', async () => {
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="create"]').trigger('click')
    await wrapper.get('[data-testid="create-name"]').setValue('ad check')

    api.createBlueprint.mockResolvedValueOnce(failed(422, 'invalid_input', [{ location: 'body.name', message: 'invalid_chars' }]))
    await wrapper.get('[data-testid="create-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="create-error"]').text()).toContain('not valid')
    expect(wrapper.get('[data-testid="create-form"]').text()).toContain('No whitespace or control characters')

    api.createBlueprint.mockResolvedValueOnce(failed(409, 'name_taken'))
    await wrapper.get('[data-testid="create-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="create-name-error"]').text()).toContain('already has a blueprint with that name')

    api.createBlueprint.mockResolvedValueOnce(failed(409, 'limit_reached'))
    await wrapper.get('[data-testid="create-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="create-error"]').text()).toContain('blueprint limit')
  })

  it('turns a blueprint off without reloading the list', async () => {
    api.updateBlueprint.mockResolvedValue(res({ ...layout().folders![0].blueprints![0], enabled: false }))
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    const toggle = wrapper.get('[data-testid="toggle-5"]')
    ;(toggle.element as HTMLInputElement).checked = false
    await toggle.trigger('change')
    await flushPromises()
    expect(api.updateBlueprint).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 }, body: { enabled: false } })
    expect((wrapper.get('[data-testid="toggle-5"]').element as HTMLInputElement).checked).toBe(false)
    expect(api.listBlueprints).toHaveBeenCalledTimes(1)
  })

  it('deletes a blueprint after confirming', async () => {
    api.deleteBlueprint.mockResolvedValue({ data: undefined, response: new Response(null, { status: 204 }) })
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="delete-5"]').trigger('click')
    expect(dialog.error).toHaveBeenCalledTimes(1)
    expect(api.deleteBlueprint).not.toHaveBeenCalled()
    const opts = dialog.error.mock.calls[0][0]
    expect(mount({ render: opts.content }, { global: { plugins: [i18n] } }).find('.dialog-warn').text()).toBe('Deleting cannot be undone.')
    const done = opts.onPositiveClick()
    await wrapper.vm.$nextTick()
    expect(wrapper.get('[data-testid="blueprint-5"]').classes()).toContain('busy')
    expect(wrapper.get('[data-testid="delete-5"]').attributes('disabled')).toBeDefined()
    await done
    await flushPromises()
    expect(api.deleteBlueprint).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 } })
    expect(api.listBlueprints).toHaveBeenCalledTimes(2)
  })

  it('shows not found for a group the user cannot see', async () => {
    api.listBlueprints.mockResolvedValue(failed(404))
    const { wrapper } = await mountPage([])
    expect(wrapper.find('[data-testid="blueprints-not-found"]').exists()).toBe(true)
  })

  it('shows how many blueprints the group has against its limit', async () => {
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    expect(wrapper.get('[data-testid="quota"]').text()).toBe('3 created / limit 10')
    expect(wrapper.find('[data-testid="quota-custom"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="create"]').attributes('disabled')).toBeUndefined()
    expect(wrapper.find('[data-testid="at-limit"]').exists()).toBe(false)
  })

  it('disables creating at the limit and says how far to delete when over it', async () => {
    api.listBlueprints.mockResolvedValue(res({ ...layout(), blueprint_count: 3, blueprint_limit: 3, blueprint_limit_custom: true }))
    let { wrapper } = await mountPage(['group.blueprints.manage'])
    expect(wrapper.get('[data-testid="create"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="at-limit"]').text()).toContain('limit (3)')
    expect(wrapper.get('[data-testid="quota-custom"]').text()).toBe('Set by Root')
    wrapper.unmount()

    api.listBlueprints.mockResolvedValue(res({ ...layout(), blueprint_count: 3, blueprint_limit: 2, blueprint_limit_custom: true }))
    ;({ wrapper } = await mountPage(['group.blueprints.manage']))
    expect(wrapper.get('[data-testid="create"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="over-limit"]').text()).toContain('Delete down to 2 or fewer')
    expect((wrapper.get('[data-testid="toggle-5"]').element as HTMLInputElement).disabled).toBe(false)
  })

  it('offers cleaning up old versions only with group.blueprints.gc, previewing first', async () => {
    let { wrapper } = await mountPage(['group.blueprints.manage'])
    expect(wrapper.find('[data-testid="gc"]').exists()).toBe(false)
    wrapper.unmount()

    api.previewBlueprintGc.mockResolvedValue(res({ versions: 2 }))
    api.runBlueprintGc.mockResolvedValue(res({ deleted: 1 }))
    ;({ wrapper } = await mountPage(['group.blueprints.manage', 'group.blueprints.gc']))
    await wrapper.get('[data-testid="gc"]').trigger('click')
    await flushPromises()
    expect(api.previewBlueprintGc).toHaveBeenCalledWith({ path: { group_id: 12 } })
    expect(api.runBlueprintGc).not.toHaveBeenCalled()
    expect(dialog.warning).not.toHaveBeenCalled()
    const opts = dialog.error.mock.calls[0][0]
    const body = mount({ render: opts.content }, { global: { plugins: [i18n] } }).text()
    expect(body).toContain('2 old versions will be deleted')
    expect(body).toContain('Deleted versions cannot be restored')
    opts.onPositiveClick()
    await flushPromises()
    expect(api.runBlueprintGc).toHaveBeenCalledWith({ path: { group_id: 12 } })
    expect(toast.success).toHaveBeenCalledWith('Deleted 1 old version')
  })

  it('says so when there is nothing to clean up', async () => {
    api.previewBlueprintGc.mockResolvedValue(res({ versions: 0 }))
    const { wrapper } = await mountPage(['group.blueprints.gc'])
    await wrapper.get('[data-testid="gc"]').trigger('click')
    await flushPromises()
    expect(dialog.warning).not.toHaveBeenCalled()
    expect(dialog.error).not.toHaveBeenCalled()
    expect(toast.info).toHaveBeenCalledWith('There are no old versions to clean up.')
  })

  it('moves a blueprint with the menu and submits the whole layout', async () => {
    api.setBlueprintLayout.mockImplementation(({ body }: { body: { folders: { id: number; blueprint_ids: number[] }[] } }) => {
      const all = layout().folders!.flatMap((f) => f.blueprints!)
      return Promise.resolve(res({ ...layout(), folders: body.folders.map((f) => ({ ...layout().folders!.find((x) => x.id === f.id)!, blueprints: f.blueprint_ids.map((id) => all.find((b) => b.id === id)!) })) }))
    })
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    const row = () => wrapper.get('[data-testid="blueprint-5"]')
    expect(row().get('[data-testid="opt-up"]').attributes('disabled')).toBeDefined()
    await row().get('[data-testid="opt-down"]').trigger('click')
    await flushPromises()
    expect(api.setBlueprintLayout).toHaveBeenLastCalledWith({
      path: { group_id: 12 },
      body: { folders: [{ id: 7, blueprint_ids: [9, 5] }, { id: 8, blueprint_ids: [11] }] },
    })
    expect(wrapper.get('[data-testid="announce"]').text()).toBe('ad-check: moved to position 2 in “默认”')

    await row().get('[data-testid="opt-to:8"]').trigger('click')
    await flushPromises()
    expect(api.setBlueprintLayout).toHaveBeenLastCalledWith({
      path: { group_id: 12 },
      body: { folders: [{ id: 7, blueprint_ids: [9] }, { id: 8, blueprint_ids: [11, 5] }] },
    })
    const inLater = wrapper.get('section[data-testid="folder-8"]').findAll('[data-testid^="blueprint-"]').map((r) => r.attributes('data-testid'))
    expect(inLater).toEqual(['blueprint-11', 'blueprint-5'])
  })

  it('moves a blueprint folder with its menu', async () => {
    api.setBlueprintLayout.mockResolvedValue(res(layout()))
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    await wrapper.get('section[data-testid="folder-8"] .rg-panel-head [data-testid="opt-up"]').trigger('click')
    await flushPromises()
    expect(api.setBlueprintLayout.mock.calls[0][0].body.folders.map((f: { id: number }) => f.id)).toEqual([8, 7])
  })

  it('drags a blueprint into another folder and a folder above another', async () => {
    api.setBlueprintLayout.mockResolvedValue(res(layout()))
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    const dataTransfer = { setData: vi.fn(), types: [] as string[], effectAllowed: '', dropEffect: '' }
    await wrapper.get('[data-testid="blueprint-5"]').trigger('dragstart', { dataTransfer })
    expect(dataTransfer.setData).toHaveBeenCalledWith('application/x-madoumaki-blueprint', '5')
    await wrapper.get('section[data-testid="folder-8"]').trigger('dragover', { dataTransfer })
    await wrapper.get('section[data-testid="folder-8"]').trigger('drop', { dataTransfer })
    await flushPromises()
    expect(api.setBlueprintLayout.mock.calls[0][0].body.folders).toEqual([
      { id: 7, blueprint_ids: [9] },
      { id: 8, blueprint_ids: [11, 5] },
    ])

    api.listBlueprints.mockResolvedValue(res(layout()))
    await wrapper.get('[data-testid="folder-grip-8"]').trigger('dragstart', { dataTransfer })
    await wrapper.get('section[data-testid="folder-7"]').trigger('dragover', { dataTransfer, clientY: 0 })
    await wrapper.get('section[data-testid="folder-7"]').trigger('drop', { dataTransfer })
    await flushPromises()
    expect(api.setBlueprintLayout.mock.calls[1][0].body.folders.map((f: { id: number }) => f.id)).toEqual([8, 7])
  })

  it('reloads and asks to arrange again when the layout changed meanwhile', async () => {
    api.setBlueprintLayout.mockResolvedValue(failed(409, 'layout_changed'))
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="blueprint-5"] [data-testid="opt-down"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="blueprints-notice"]').text()).toContain('please arrange again')
    expect(api.listBlueprints).toHaveBeenCalledTimes(2)
    const rows = wrapper.get('section[data-testid="folder-7"]').findAll('[data-testid^="blueprint-"]').map((r) => r.attributes('data-testid'))
    expect(rows).toEqual(['blueprint-5', 'blueprint-9'])
  })

  it('creates a blueprint folder and explains a duplicate name', async () => {
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="create-folder"]').trigger('click')
    expect(wrapper.get('[data-testid="folder-dialog"]').text()).toContain('2 / 20')
    await wrapper.get('[data-testid="folder-name"]').setValue('广告')
    api.createBlueprintFolder.mockResolvedValueOnce(failed(409, 'name_taken'))
    await wrapper.get('[data-testid="folder-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="folder-name-error"]').text()).toContain('already has a blueprint folder with that name')
    expect(wrapper.get('[data-testid="folder-name"]').attributes('aria-invalid')).toBe('true')

    api.createBlueprintFolder.mockResolvedValueOnce(res({ id: 9, name: '广告', enabled: true, is_default: false, blueprints: [] }, 201))
    await wrapper.get('[data-testid="folder-form"]').trigger('submit')
    await flushPromises()
    expect(api.createBlueprintFolder).toHaveBeenLastCalledWith({ path: { group_id: 12 }, body: { name: '广告' } })
    expect(wrapper.find('[data-testid="folder-form"]').exists()).toBe(false)
    expect(api.listBlueprints).toHaveBeenCalledTimes(2)
  })

  it('cannot create a blueprint folder past the folder limit', async () => {
    api.listBlueprints.mockResolvedValue(res({ ...layout(), folder_count: 20, folder_limit: 20 }))
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    expect(wrapper.get('[data-testid="create-folder"]').attributes('disabled')).toBeDefined()
  })

  it('renames, disables and deletes a blueprint folder', async () => {
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    const later = () => wrapper.get('section[data-testid="folder-8"]')

    await later().get('[data-testid="opt-rename"]').trigger('click')
    await wrapper.get('[data-testid="rename-input-8"]').setValue('ads')
    api.updateBlueprintFolder.mockResolvedValueOnce(failed(409, 'name_taken'))
    await wrapper.get('[data-testid="rename-8"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="rename-error-8"]').text()).toContain('already has a blueprint folder')
    api.updateBlueprintFolder.mockResolvedValueOnce(res({ id: 8, name: 'ads', enabled: false, is_default: false, blueprints: [] }))
    await wrapper.get('[data-testid="rename-8"]').trigger('submit')
    await flushPromises()
    expect(api.updateBlueprintFolder).toHaveBeenLastCalledWith({ path: { group_id: 12, folder_id: 8 }, body: { name: 'ads' } })
    expect(later().get('.rg-panel-title').text()).toContain('ads')

    api.updateBlueprintFolder.mockResolvedValueOnce(res({ id: 7, name: '默认', enabled: false, is_default: true, blueprints: [] }))
    const toggle = wrapper.get('[data-testid="folder-toggle-7"]')
    ;(toggle.element as HTMLInputElement).checked = false
    await toggle.trigger('change')
    await flushPromises()
    expect(api.updateBlueprintFolder).toHaveBeenLastCalledWith({ path: { group_id: 12, folder_id: 7 }, body: { enabled: false } })
    expect(wrapper.get('section[data-testid="folder-7"]').classes()).toContain('off')

    expect(wrapper.get('section[data-testid="folder-7"] .rg-panel-head').find('[data-testid="opt-delete"]').exists()).toBe(false)
    expect(later().get('[data-testid="opt-delete"]').attributes('disabled')).toBeUndefined()
  })

  describe('delete a blueprint folder', () => {
    const EMPTY = { id: 8, name: 'later', enabled: true, is_default: false, blueprints: [] }
    const deleteOf = (w: Awaited<ReturnType<typeof mountPage>>['wrapper'], id: number) => w.get(`section[data-testid="folder-${id}"] .rg-panel-head [data-testid="opt-delete"]`)
    const body = (call: number) => mount({ render: dialog.error.mock.calls[call][0].content }, { global: { plugins: [i18n] } })
    const deleted = () => ({ data: undefined, response: new Response(null, { status: 204 }) })

    it('asks again for the layout and confirms an empty folder the way it always did', async () => {
      api.listBlueprints.mockResolvedValue(res({ ...layout(), folders: [layout().folders![0], EMPTY] }))
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      await deleteOf(wrapper, 8).trigger('click')
      await flushPromises()
      expect(api.listBlueprints).toHaveBeenCalledTimes(2)
      expect(dialog.error).toHaveBeenCalledTimes(1)
      const text = body(0).text()
      expect(text).toContain('This blueprint folder is empty. Deleting it cannot be undone.')
      expect(text).toContain('later')
      expect(body(0).find('[data-testid="folder-delete-list"]').exists()).toBe(false)
      expect(api.deleteBlueprintFolder).not.toHaveBeenCalled()

      api.deleteBlueprintFolder.mockResolvedValueOnce(deleted())
      dialog.error.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(api.deleteBlueprintFolder).toHaveBeenCalledWith({ path: { group_id: 12, folder_id: 8 } })
      expect(toast.success).toHaveBeenCalledWith('Blueprint folder deleted')
      expect(api.listBlueprints).toHaveBeenCalledTimes(3)
    })

    it('lists the blueprints that go with a non-empty folder, as the fresh layout has them', async () => {
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      const fresh = layout()
      fresh.folders![1].blueprints!.push({ id: 14, name: 'flood', description: '', event: 'message', enabled: true, debug_until: null, on_failure: 'continue', current_version: 1, updated_at: '2026-12-19T09:30:00Z' })
      api.listBlueprints.mockResolvedValueOnce(res(fresh))
      await deleteOf(wrapper, 8).trigger('click')
      await flushPromises()
      expect(api.listBlueprints).toHaveBeenCalledTimes(2)
      const b = body(0)
      expect(b.text()).toContain('Deleting this blueprint folder also deletes these blueprints')
      expect(b.get('[data-testid="folder-delete-list"]').findAll('li').map((li) => li.text())).toEqual(['spam', 'flood'])

      api.deleteBlueprintFolder.mockResolvedValueOnce(deleted())
      dialog.error.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(api.deleteBlueprintFolder).toHaveBeenCalledWith({ path: { group_id: 12, folder_id: 8 } })
      expect(api.listBlueprints).toHaveBeenCalledTimes(3)
    })

    it('reports a failed layout request without asking', async () => {
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      api.listBlueprints.mockResolvedValueOnce(failed(500))
      await deleteOf(wrapper, 8).trigger('click')
      await flushPromises()
      expect(dialog.error).not.toHaveBeenCalled()
      expect(api.deleteBlueprintFolder).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="blueprints-notice"]').text()).toBe(i18n.global.t('common.actionFailed'))
      expect(wrapper.find('section[data-testid="folder-8"]').exists()).toBe(true)
    })

    it('says so and refreshes when someone else already deleted the folder', async () => {
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      api.listBlueprints.mockResolvedValueOnce(res({ ...layout(), folder_count: 1, folders: [layout().folders![0]] }))
      await deleteOf(wrapper, 8).trigger('click')
      await flushPromises()
      expect(dialog.error).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="blueprints-notice"]').text()).toBe('This blueprint folder no longer exists. Someone may have deleted it.')
      expect(wrapper.find('section[data-testid="folder-8"]').exists()).toBe(false)
    })

    it('explains a refusal after confirming', async () => {
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      await deleteOf(wrapper, 8).trigger('click')
      await flushPromises()
      api.deleteBlueprintFolder.mockResolvedValueOnce(failed(409, 'folder_is_default'))
      dialog.error.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(wrapper.get('[data-testid="blueprints-notice"]').text()).toContain('cannot be deleted')
    })

    it('offers no delete for the default blueprint folder', async () => {
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      expect(wrapper.get('section[data-testid="folder-7"] .rg-panel-head').find('[data-testid="opt-delete"]').exists()).toBe(false)
      expect(deleteOf(wrapper, 8).text()).toBe('Delete blueprint folder')
    })
  })

  describe('download a blueprint folder', () => {
    const FILE = { format: 'madoumaki.blueprints', version: 1, folder: { name: 'later' }, blueprints: [{ name: 'spam', description: '', on_failure: 'continue', graph: { schema: 2, nodes: [], edges: [] } }] }
    const head = (w: Awaited<ReturnType<typeof mountPage>>['wrapper'], id: number) => w.get(`section[data-testid="folder-${id}"] .rg-panel-head`)

    it('saves the file named after the blueprint folder', async () => {
      api.exportBlueprintFolder.mockResolvedValue(res(FILE))
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      await head(wrapper, 8).get('[data-testid="opt-download"]').trigger('click')
      await flushPromises()
      expect(api.exportBlueprintFolder).toHaveBeenCalledWith({ path: { group_id: 12, folder_id: 8 } })
      expect(download.saveJson).toHaveBeenCalledWith('later', FILE)
    })

    it('is offered for the default blueprint folder and to users who can only view, but only the download', async () => {
      api.exportBlueprintFolder.mockResolvedValue(res({ ...FILE, folder: { name: '默认' } }))
      const { wrapper } = await mountPage([])
      const menu = head(wrapper, 7)
      expect(menu.findAll('[data-testid^="opt-"]').map((o) => o.attributes('data-testid'))).toEqual(['opt-download'])
      await menu.get('[data-testid="opt-download"]').trigger('click')
      await flushPromises()
      expect(api.exportBlueprintFolder).toHaveBeenCalledWith({ path: { group_id: 12, folder_id: 7 } })
      expect(download.saveJson).toHaveBeenCalledWith('默认', { ...FILE, folder: { name: '默认' } })
    })

    it('greys the download out for an empty blueprint folder', async () => {
      api.listBlueprints.mockResolvedValue(res({ ...layout(), folders: [layout().folders![0], { id: 8, name: 'later', enabled: true, is_default: false, blueprints: [] }] }))
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      expect(head(wrapper, 8).get('[data-testid="opt-download"]').attributes('disabled')).toBeDefined()
      expect(head(wrapper, 7).get('[data-testid="opt-download"]').attributes('disabled')).toBeUndefined()
    })

    it('explains folder_empty and other failures', async () => {
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      api.exportBlueprintFolder.mockResolvedValueOnce(failed(409, 'folder_empty'))
      await head(wrapper, 8).get('[data-testid="opt-download"]').trigger('click')
      await flushPromises()
      expect(download.saveJson).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="blueprints-notice"]').text()).toBe('This blueprint folder has no blueprints to download.')

      api.exportBlueprintFolder.mockResolvedValueOnce(failed(500))
      await head(wrapper, 8).get('[data-testid="opt-download"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="blueprints-notice"]').text()).toBe(i18n.global.t('common.actionFailed'))
    })
  })

  it('offers no moving to users who cannot manage', async () => {
    const { wrapper } = await mountPage([])
    expect(wrapper.find('[data-testid="menu-5"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="folder-grip-7"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="blueprint-5"]').attributes('draggable')).toBe('false')
    expect(wrapper.get('[data-testid="folder-toggle-7"]').attributes('disabled')).toBeDefined()
  })

  it('lets the name fields in the real modals take focus', async () => {
    const { wrapper } = await mountPage(['group.blueprints.manage'], { realModal: true })
    for (const [button, field] of [
      ['create', 'create-name'],
      ['create-folder', 'folder-name'],
    ]) {
      await wrapper.get(`[data-testid="${button}"]`).trigger('click')
      await flushPromises()
      const input = document.querySelector<HTMLInputElement>(`[data-testid="${field}"]`)!
      input.focus()
      expect(document.activeElement).toBe(input)
      document.dispatchEvent(new KeyboardEvent('keydown', { code: 'Escape', key: 'Escape' }))
      await flushPromises()
    }
  })

  it('shows recent permission failures with a link to failed action logs', async () => {
    api.listActionFailures.mockResolvedValue(
      res({
        items: [
          { source: 'blueprint', blueprint_id: 5, blueprint_name: 'ad-check', reason: 'no_delete_right', count: 12, last_at: '2026-12-19T10:42:00Z' },
          { source: 'group_setting', blueprint_id: null, blueprint_name: null, reason: 'no_delete_right', count: 3, last_at: '2026-12-19T10:42:00Z' },
        ],
      }),
    )
    const { wrapper } = await mountPage(['group.actions.view'])
    expect(api.listActionFailures).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const first = wrapper.get('[data-testid="failure-notice-0"]')
    expect(first.classes()).toContain('tone-warning')
    expect(first.text()).toContain('Blueprint “ad-check” failed 12 times in the last 24 hours because the bot lacks the “Delete messages” right')
    expect(wrapper.get('[data-testid="failure-notice-1"]').text()).toContain('Group settings (auto-delete service messages) failed 3 times')
    expect(first.get('[data-testid="failure-link"]').attributes('href')).toBe('/groups/12/action-logs?result=failed')
  })

  it('shows no failure notice when there are none or without group.actions.view', async () => {
    api.listActionFailures.mockResolvedValue(res({ items: [] }))
    let { wrapper } = await mountPage(['group.actions.view'])
    expect(wrapper.find('[data-testid="failure-notice-0"]').exists()).toBe(false)
    wrapper.unmount()
    api.listActionFailures.mockClear()
    ;({ wrapper } = await mountPage([]))
    expect(api.listActionFailures).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="failure-notice-0"]').exists()).toBe(false)
  })
  const QUOTA_FAILURE = {
    blueprint_id: 5,
    blueprint_name: 'ad-check',
    at: '2026-12-19T08:00:00Z',
    node_id: 'n3',
    node_name: 'Judge ads',
    llm_upstream: { id: 4, name: 'Platform GPT' },
    reset_at: '2026-12-21T00:00:00Z',
  }
  const PERMISSION_FAILURE = { source: 'blueprint', blueprint_id: 5, blueprint_name: 'ad-check', reason: 'no_delete_right', count: 12, last_at: '2026-12-19T09:42:00Z' }

  it('shows recent quota failures as warnings with relative times', async () => {
    api.listQuotaFailures.mockResolvedValue(res({ items: [QUOTA_FAILURE, { ...QUOTA_FAILURE, blueprint_id: 11, blueprint_name: 'spam', node_name: 'Judge spam' }] }))
    const { wrapper } = await mountPage([])
    expect(api.listQuotaFailures).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const first = wrapper.get('[data-testid="quota-failure-0"]')
    expect(first.classes()).toContain('rg-notice')
    expect(first.classes()).toContain('tone-warning')
    expect(first.text()).toContain('“Judge ads” in blueprint “ad-check” failed 2 hours ago because the quota of “Platform GPT” ran out; it resets in 2 days')
    const times = first.findAll('time')
    expect(times[0].attributes('datetime')).toBe(QUOTA_FAILURE.at)
    expect(times[0].attributes('title')).toMatch(/^2026-12-19 \d\d:\d\d$/)
    expect(times[1].attributes('datetime')).toBe(QUOTA_FAILURE.reset_at)
    expect(times[1].attributes('title')).toMatch(/^2026-12-2[01] \d\d:\d\d$/)
    expect(wrapper.get('[data-testid="quota-failure-1"]').text()).toContain('“Judge spam” in blueprint “spam”')
  })

  it('marks blueprints with failed executions and links the mark and a row button to their temporary traces', async () => {
    api.listFailedTraces.mockResolvedValue(res({ items: [{ blueprint_id: 5, count: 3 }] }))
    const { wrapper, router } = await mountPage([])
    expect(api.listFailedTraces).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const mark = wrapper.get('[data-testid="failed-traces-5"]')
    expect(mark.text()).toBe('3')
    expect(mark.classes()).toContain('tone-red')
    expect(mark.attributes('href')).toBe('/groups/12/blueprints/5?traces=1')
    expect(mark.attributes('aria-label')).toBe('3 failed executions in the last 24 hours; click to see the temporary traces')
    expect(wrapper.find('[data-testid="failed-traces-9"]').exists()).toBe(false)

    await wrapper.get('[data-testid="traces-9"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/groups/12/blueprints/9?traces=1')
  })

  it('shows the temporary traces button to viewers and hides the failure marks when they fail to load', async () => {
    api.listFailedTraces.mockResolvedValue(failed(500))
    const { wrapper } = await mountPage([])
    expect(wrapper.find('[data-testid^="failed-traces-"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="traces-5"]').text()).toBe('Temporary traces')
    expect(wrapper.find('[data-testid="blueprint-5"]').exists()).toBe(true)
  })

  it('shows no quota failure notice when there are none', async () => {
    api.listQuotaFailures.mockResolvedValue(res({ items: [] }))
    const { wrapper } = await mountPage([])
    expect(wrapper.find('[data-testid="quota-failure-0"]').exists()).toBe(false)
  })

  it('keeps permission failures when quota failures fail to load, and the other way round', async () => {
    api.listActionFailures.mockResolvedValue(res({ items: [PERMISSION_FAILURE] }))
    api.listQuotaFailures.mockResolvedValue(failed(500))
    let { wrapper } = await mountPage(['group.actions.view'])
    expect(wrapper.find('[data-testid="failure-notice-0"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="quota-failure-0"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="blueprints-load-error"]').exists()).toBe(false)
    wrapper.unmount()

    api.listActionFailures.mockResolvedValue(failed(500))
    api.listQuotaFailures.mockResolvedValue(res({ items: [QUOTA_FAILURE] }))
    ;({ wrapper } = await mountPage(['group.actions.view']))
    expect(wrapper.find('[data-testid="failure-notice-0"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="quota-failure-0"]').exists()).toBe(true)
  })

  it('puts quota failures right after the permission failures', async () => {
    api.listActionFailures.mockResolvedValue(res({ items: [PERMISSION_FAILURE] }))
    api.listQuotaFailures.mockResolvedValue(res({ items: [QUOTA_FAILURE] }))
    const { wrapper } = await mountPage(['group.actions.view'])
    const notices = wrapper.get('[data-testid="failure-notices"]').findAll('.rg-notice').map((n) => n.attributes('data-testid'))
    expect(notices).toEqual(['failure-notice-0', 'quota-failure-0'])
  })

  const BUSY_FAILURE = { blueprint_id: 5, blueprint_name: 'ad-check', node_id: 'kvdb1', node_name: 'Count warnings', at: '2026-12-19T08:00:00Z' }

  it('shows recent group KV store busy failures with the blueprint name linking to that blueprint', async () => {
    api.listGroupKvBusyFailures.mockResolvedValue(res({ items: [BUSY_FAILURE, { ...BUSY_FAILURE, blueprint_id: 11, blueprint_name: 'spam', node_name: '' }] }))
    const { wrapper } = await mountPage([])
    expect(api.listGroupKvBusyFailures).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const first = wrapper.get('[data-testid="kv-busy-failure-0"]')
    expect(first.classes()).toContain('rg-notice')
    expect(first.classes()).toContain('tone-warning')
    expect(first.text()).toContain('“Count warnings” in blueprint “ad-check” failed 2 hours ago because the group KV store was busy')
    const link = first.get('[data-testid="kv-busy-blueprint"]')
    expect(link.text()).toBe('ad-check')
    expect(link.classes()).toEqual(expect.arrayContaining(['rg-link', 'rg-link-inline']))
    expect(link.attributes('href')).toBe('/groups/12/blueprints/5')
    const time = first.get('time')
    expect(time.attributes('datetime')).toBe(BUSY_FAILURE.at)
    expect(time.attributes('title')).toMatch(/^2026-12-19 \d\d:\d\d$/)
    expect(wrapper.get('[data-testid="kv-busy-failure-1"]').text()).toContain('“kvdb1” in blueprint “spam”')
  })

  it('says the same in Chinese', async () => {
    i18n.global.locale.value = 'zh-CN'
    api.listGroupKvBusyFailures.mockResolvedValue(res({ items: [BUSY_FAILURE] }))
    const { wrapper } = await mountPage([])
    expect(wrapper.get('[data-testid="kv-busy-failure-0"]').text()).toContain('蓝图「ad-check」的「Count warnings」2小时前因群KV库繁忙失败')
  })

  it('shows no busy notice when there are none or the request fails, and keeps the other notices', async () => {
    api.listGroupKvBusyFailures.mockResolvedValue(res({ items: [] }))
    let { wrapper } = await mountPage([])
    expect(wrapper.find('[data-testid="kv-busy-failure-0"]').exists()).toBe(false)
    wrapper.unmount()

    api.listQuotaFailures.mockResolvedValue(res({ items: [QUOTA_FAILURE] }))
    api.listGroupKvBusyFailures.mockResolvedValue(failed(500))
    ;({ wrapper } = await mountPage([]))
    expect(wrapper.find('[data-testid="kv-busy-failure-0"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="quota-failure-0"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="blueprints-load-error"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="blueprints-notice"]').exists()).toBe(false)
  })

  it('puts busy failures after the permission and quota failures', async () => {
    api.listActionFailures.mockResolvedValue(res({ items: [PERMISSION_FAILURE] }))
    api.listQuotaFailures.mockResolvedValue(res({ items: [QUOTA_FAILURE] }))
    api.listGroupKvBusyFailures.mockResolvedValue(res({ items: [BUSY_FAILURE] }))
    const { wrapper } = await mountPage(['group.actions.view'])
    const notices = wrapper.get('[data-testid="failure-notices"]').findAll('.rg-notice').map((n) => n.attributes('data-testid'))
    expect(notices).toEqual(['failure-notice-0', 'quota-failure-0', 'kv-busy-failure-0'])
  })

  it('does not ask for busy failures without group.blueprints.view', async () => {
    api.listGroupKvBusyFailures.mockResolvedValue(res({ items: [BUSY_FAILURE] }))
    const { wrapper } = await mountPage([], { view: false })
    expect(api.listGroupKvBusyFailures).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="kv-busy-failure-0"]').exists()).toBe(false)
  })

  describe('import', () => {
    const GRAPH = { schema: 2, nodes: [{ id: 'src', kind: 'event_source', name: '消息源', ref: 'src', position: { x: 0, y: 0 }, config: { event: 'message' } }], edges: [] }
    const item = (name: string) => ({ name, description: '', on_failure: 'continue', graph: GRAPH })
    const single = { format: 'madoumaki.blueprints', version: 1, blueprints: [item('ad-check')] }
    const folderFile = (name: string, n = 2) => ({ format: 'madoumaki.blueprints', version: 1, folder: { name }, blueprints: Array.from({ length: n }, (_, i) => item(`b${i}`)) })
    const OPTIONS = { limits: STATIC.blueprint_options.limits }
    const created = (id: number, name: string) => res({ id, name, enabled: true, is_default: false, blueprints: [] }, 201)

    async function pick(wrapper: Awaited<ReturnType<typeof mountPage>>['wrapper'], content: unknown, name = 'x.madoumaki.json') {
      const text = typeof content === 'string' ? content : JSON.stringify(content)
      const input = wrapper.get('[data-testid="import-file"]')
      Object.defineProperty(input.element, 'files', { value: [new File([text], name, { type: 'application/json' })], configurable: true })
      await input.trigger('change')
      await flushPromises()
    }

    beforeEach(() => {
      api.getBlueprintOptions.mockResolvedValue(res(OPTIONS))
    })

    it('is offered only with group.blueprints.manage', async () => {
      let { wrapper } = await mountPage([])
      expect(wrapper.find('[data-testid="import"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="import-file"]').exists()).toBe(false)
      wrapper.unmount()
      ;({ wrapper } = await mountPage(['group.blueprints.manage']))
      expect(wrapper.get('[data-testid="import"]').text()).toBe('Import')
      expect(wrapper.get('[data-testid="import-file"]').attributes('accept')).toContain('.json')
    })

    it('asks again for the layout and the options once a file is picked', async () => {
      api.createBlueprintFolder.mockResolvedValue(created(9, 'Anti-Spam'))
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      expect(api.listBlueprints).toHaveBeenCalledTimes(1)
      await pick(wrapper, folderFile('Anti-Spam'))
      expect(api.listBlueprints).toHaveBeenCalledTimes(2)
      expect(api.getBlueprintOptions).toHaveBeenCalledWith({ path: { group_id: 12 } })
    })

    it.each([
      ['not JSON', '{oops', 'The file is not JSON.'],
      ['another format', { format: 'other', version: 1, blueprints: [] }, 'This is not a Madoumaki blueprint file.'],
      ['a newer file', { ...single, version: 2 }, 'The file was made by a newer Madoumaki. Upgrade this instance first.'],
      ['a newer graph', { ...single, blueprints: [{ ...item('ad-check'), graph: { ...GRAPH, schema: 3 } }] }, 'Blueprint “ad-check” uses a newer graph format than this instance supports.'],
      ['too many blueprints', folderFile('f', 8), 'The file has 8 blueprints; this group has room for 7 more.'],
      ['too many nodes', { ...single, blueprints: [{ ...item('ad-check'), graph: { ...GRAPH, nodes: Array(OPTIONS.limits.nodes + 1).fill(GRAPH.nodes[0]) } }] }, `Blueprint “ad-check” has more than ${OPTIONS.limits.nodes} nodes.`],
    ])('creates nothing when the file is refused: %s', async (_, content, text) => {
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      await pick(wrapper, content)
      expect(wrapper.get('[data-testid="blueprints-notice"]').text()).toBe(text)
      expect(api.createBlueprintFolder).not.toHaveBeenCalled()
      expect(api.createBlueprint).not.toHaveBeenCalled()
      expect(activeImport(12)).toBeNull()
    })

    it('refuses a folder file when the folders are full and a file over 10 MB, without reading on', async () => {
      api.listBlueprints.mockResolvedValue(res({ ...layout(), folder_count: 20, folder_limit: 20 }))
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      await pick(wrapper, folderFile('f'))
      expect(wrapper.get('[data-testid="blueprints-notice"]').text()).toBe('This group already has the most blueprint folders it can have (20).')
      const input = wrapper.get('[data-testid="import-file"]')
      const big = new File(['x'], 'big.json')
      Object.defineProperty(big, 'size', { value: 10 * 1024 * 1024 + 1 })
      Object.defineProperty(input.element, 'files', { value: [big], configurable: true })
      await input.trigger('change')
      await flushPromises()
      expect(wrapper.get('[data-testid="blueprints-notice"]').text()).toBe('The file is larger than 10 MB.')
      expect(api.createBlueprintFolder).not.toHaveBeenCalled()
    })

    it('creates the blueprint folder of a folder file and opens the import', async () => {
      api.createBlueprintFolder.mockResolvedValue(created(9, 'Anti-Spam'))
      const { wrapper, router } = await mountPage(['group.blueprints.manage'])
      await pick(wrapper, folderFile('Anti-Spam'))
      expect(api.createBlueprintFolder).toHaveBeenCalledWith({ path: { group_id: 12 }, body: { name: 'Anti-Spam' } })
      expect(api.createBlueprint).not.toHaveBeenCalled()
      expect(router.currentRoute.value.path).toBe('/groups/12/blueprints/import')
      expect(activeImport(12)).toMatchObject({ folder: { id: 9, name: 'Anti-Spam' }, index: 0 })
      expect(activeImport(12)!.file.blueprints).toHaveLength(2)
    })

    it('adds (2), then (3), to a folder name already in the group, shortening a long one', async () => {
      const long = 'a'.repeat(32)
      const base = layout()
      api.listBlueprints.mockResolvedValue(
        res({ ...base, folders: [...base.folders!, { id: 20, name: 'later (2)', enabled: true, is_default: false, blueprints: [] }, { id: 21, name: long, enabled: true, is_default: false, blueprints: [] }] }),
      )
      api.createBlueprintFolder.mockResolvedValue(created(9, 'x'))
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      await pick(wrapper, folderFile('later'))
      expect(api.createBlueprintFolder).toHaveBeenLastCalledWith({ path: { group_id: 12 }, body: { name: 'later (3)' } })
      abandonImport()
      await pick(wrapper, folderFile(long))
      expect(api.createBlueprintFolder).toHaveBeenLastCalledWith({ path: { group_id: 12 }, body: { name: `${'a'.repeat(28)} (2)` } })
    })

    it('moves on to the next suffix when someone just took the name, at most 5 times', async () => {
      api.createBlueprintFolder.mockResolvedValueOnce(failed(409, 'name_taken')).mockResolvedValueOnce(failed(409, 'name_taken')).mockResolvedValueOnce(created(9, 'later (4)'))
      const { wrapper, router } = await mountPage(['group.blueprints.manage'])
      await pick(wrapper, folderFile('later'))
      expect(api.createBlueprintFolder.mock.calls.map((c) => c[0].body.name)).toEqual(['later (2)', 'later (3)', 'later (4)'])
      expect(router.currentRoute.value.path).toBe('/groups/12/blueprints/import')

      await router.push('/groups/12/blueprints')
      abandonImport()
      api.createBlueprintFolder.mockReset()
      api.createBlueprintFolder.mockResolvedValue(failed(409, 'name_taken'))
      const second = await mountPage(['group.blueprints.manage'])
      await pick(second.wrapper, folderFile('Anti-Spam'))
      expect(api.createBlueprintFolder).toHaveBeenCalledTimes(5)
      expect(api.createBlueprintFolder.mock.calls.map((c) => c[0].body.name)).toEqual(['Anti-Spam', 'Anti-Spam (2)', 'Anti-Spam (3)', 'Anti-Spam (4)', 'Anti-Spam (5)'])
      expect(second.wrapper.get('[data-testid="blueprints-notice"]').text()).toContain('already has a blueprint folder with that name')
      expect(activeImport(12)).toBeNull()
      expect(second.router.currentRoute.value.path).toBe('/groups/12/blueprints')
    })

    it('asks which folder a single blueprint goes into, the default one first', async () => {
      const { wrapper, router } = await mountPage(['group.blueprints.manage'])
      await pick(wrapper, single)
      expect(api.createBlueprintFolder).not.toHaveBeenCalled()
      const form = wrapper.get('[data-testid="import-folder-form"]')
      expect(form.findAll('input[type="radio"]').map((r) => r.attributes('value'))).toEqual(['7', '8'])
      expect((wrapper.get('[data-testid="import-folder-7"]').element as HTMLInputElement).checked).toBe(true)
      await wrapper.get('[data-testid="import-folder-8"]').setValue(true)
      await form.trigger('submit')
      await flushPromises()
      expect(router.currentRoute.value.path).toBe('/groups/12/blueprints/import')
      expect(activeImport(12)).toMatchObject({ folder: { id: 8, name: 'later' }, index: 0 })
      expect(api.createBlueprint).not.toHaveBeenCalled()
    })

    it('highlights the folder and says the imported blueprints are disabled when it comes back with some created', async () => {
      startImport(12, folderFile('later') as never, { id: 8, name: 'later' })
      recordCreated('b0')
      recordSkipped()
      finishImport()
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      expect(wrapper.get('section[data-testid="folder-8"]').classes()).toContain('imported')
      expect(wrapper.get('section[data-testid="folder-7"]').classes()).not.toContain('imported')
      expect(wrapper.get('[data-testid="import-outcome"]').text()).toBe('The imported blueprints are all disabled. Try them with a dry run before enabling them.')
    })

    it('says nothing was created when every blueprint was skipped', async () => {
      startImport(12, folderFile('later') as never, { id: 8, name: 'later' })
      recordSkipped()
      recordSkipped()
      finishImport()
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      expect(wrapper.get('section[data-testid="folder-8"]').classes()).toContain('imported')
      expect(wrapper.get('[data-testid="import-outcome"]').text()).toBe('No blueprints were created.')
    })

    it('says the folder was deleted when the import stopped for that', async () => {
      startImport(12, folderFile('later') as never, { id: 99, name: 'gone' })
      recordCreated('b0')
      finishImport('folder_gone')
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      expect(wrapper.get('[data-testid="import-outcome"]').text()).toBe('The blueprint folder was deleted while importing, so the import stopped. Blueprints created before that: 1.')
    })

    it('shows neither without an import result', async () => {
      const { wrapper } = await mountPage(['group.blueprints.manage'])
      expect(wrapper.find('[data-testid="import-outcome"]').exists()).toBe(false)
      expect(wrapper.find('section.imported').exists()).toBe(false)
    })
  })
})
