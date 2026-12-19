import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { groupKey } from '../composables/useGroup'
import type { BlueprintLayout, GroupBody } from '../api/gen/types.gen'
import GroupBlueprintsPage from './GroupBlueprintsPage.vue'

const api = vi.hoisted(() => ({
  listBlueprints: vi.fn(),
  createBlueprint: vi.fn(),
  updateBlueprint: vi.fn(),
  deleteBlueprint: vi.fn(),
}))
vi.mock('../api/gen/sdk.gen', () => api)

const dialog = vi.hoisted(() => ({ warning: vi.fn(), error: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => dialog,
  useMessage: () => ({ success: vi.fn() }),
}))

const ModalStub = defineComponent({
  props: { show: Boolean },
  setup(props, { slots }) {
    return () => (props.show ? h('div', { 'data-testid': 'modal' }, slots.default?.()) : null)
  },
})

function group(actions: string[]): GroupBody {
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
    allowed_actions: ['group.view', 'group.blueprints.view', ...actions],
    admins: [],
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
          { id: 5, name: 'ad-check', event: 'message', enabled: true, debug_until: '2026-12-20T08:30:00Z', on_failure: 'continue', current_version: 3, updated_at: '2026-12-19T09:00:00Z' },
          { id: 9, name: 'welcome', event: 'member_join', enabled: false, debug_until: null, on_failure: 'stop', current_version: 1, updated_at: '2026-12-19T09:00:00Z' },
        ],
      },
      {
        id: 8,
        name: 'later',
        enabled: false,
        is_default: false,
        blueprints: [{ id: 11, name: 'spam', event: 'message', enabled: true, debug_until: null, on_failure: 'continue', current_version: 2, updated_at: '2026-12-19T09:00:00Z' }],
      },
    ],
  }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number, reason?: string, errors: unknown[] = []) {
  const headers = reason ? { 'X-Rulegram-Reason': reason } : undefined
  return { data: undefined, error: { status, errors }, response: new Response(null, { status, headers }) }
}

async function mountPage(actions: string[]) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups/:groupId/blueprints', component: GroupBlueprintsPage },
      { path: '/groups/:groupId/blueprints/:blueprintId', component: { render: () => h('div', 'editor') } },
    ],
  })
  await router.push('/groups/12/blueprints')
  const wrapper = mount(GroupBlueprintsPage, {
    global: {
      plugins: [i18n, router],
      stubs: { NModal: ModalStub, Modal: ModalStub },
      provide: { [groupKey as symbol]: { group: ref(group(actions)), setGroup: vi.fn(), reload: vi.fn() } },
    },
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
    for (const fn of [...Object.values(api), dialog.warning, dialog.error]) fn.mockReset()
    api.listBlueprints.mockResolvedValue(res(layout()))
  })
  afterEach(() => vi.useRealTimers())

  it('lists blueprint folders and their blueprints in order with each setting', async () => {
    const { wrapper } = await mountPage([])
    expect(api.listBlueprints).toHaveBeenCalledWith({ path: { group_id: 12 } })
    const folders = wrapper.findAll('[data-testid^="folder-"]').map((f) => f.attributes('data-testid'))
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

  it('shows the empty state when the group has no blueprints', async () => {
    api.listBlueprints.mockResolvedValue(res({ ...layout(), folders: [{ id: 7, name: '默认', enabled: true, is_default: true, blueprints: [] }] }))
    const { wrapper } = await mountPage(['group.blueprints.manage'])
    expect(wrapper.find('[data-testid="blueprints-empty"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="create"]').exists()).toBe(true)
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
    expect(wrapper.get('[data-testid="create-error"]').text()).toContain('already has a blueprint with that name')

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
    dialog.error.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    expect(api.deleteBlueprint).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 } })
    expect(api.listBlueprints).toHaveBeenCalledTimes(2)
  })

  it('shows not found for a group the user cannot see', async () => {
    api.listBlueprints.mockResolvedValue(failed(404))
    const { wrapper } = await mountPage([])
    expect(wrapper.find('[data-testid="blueprints-not-found"]').exists()).toBe(true)
  })
})
