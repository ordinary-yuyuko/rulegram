import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, inject, ref, type PropType } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { i18n } from '../i18n'
import { groupKey } from '../composables/useGroup'
import type { BlueprintDetail, BlueprintOptions, GroupBody, Graph } from '../api/gen/types.gen'
import type { CanvasNode } from '../blueprint/flow'
import type { PortLookup } from '../blueprint/ports'
import { canvasHostKey } from '../blueprint/context'
import BlueprintEditorPage from './BlueprintEditorPage.vue'
import { OPTIONS as PORT_OPTIONS } from '../blueprint/ports.fixture'
import { abandonImport, activeImport, recordCreated, startImport, takeOutcome } from '../blueprint/import/session'

const api = vi.hoisted(() => ({
  getBlueprint: vi.fn(),
  getBlueprintOptions: vi.fn(),
  getBlueprintVersion: vi.fn(),
  listBlueprintVersions: vi.fn(),
  saveBlueprintVersion: vi.fn(),
  updateBlueprint: vi.fn(),
  listBlueprintTraces: vi.fn(),
  clearBlueprintTraces: vi.fn(),
  getBlueprintTrace: vi.fn(),
  checkBlueprintGraph: vi.fn(),
  runBlueprintDryRun: vi.fn(),
  exportBlueprint: vi.fn(),
  listBlueprints: vi.fn(),
  createBlueprint: vi.fn(),
  enableSendNodes: vi.fn(),
}))
const download = vi.hoisted(() => ({ saveJson: vi.fn() }))
vi.mock('../blueprint/download', async (orig) => ({ ...(await orig<typeof import('../blueprint/download')>()), saveJson: download.saveJson }))
const toast = vi.hoisted(() => ({ success: vi.fn(), warning: vi.fn(), info: vi.fn() }))
const canvasApi = vi.hoisted(() => ({ keepVisible: vi.fn() }))
const dryDialogApi = vi.hoisted(() => ({ refresh: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

const dialog = vi.hoisted(() => ({ warning: vi.fn(), error: vi.fn() }))
vi.mock('naive-ui', async (orig) => ({
  ...(await orig<typeof import('naive-ui')>()),
  useDialog: () => dialog,
  useMessage: () => toast,
}))

const CanvasStub = defineComponent({
  props: {
    nodes: { type: Array as PropType<CanvasNode[]>, required: true },
    readonly: Boolean,
    ports: { type: Function as PropType<PortLookup>, default: () => () => undefined },
    edgeWarnings: { type: Map as PropType<Map<string, string>>, default: undefined },
    walkedNodes: { type: Map as PropType<Map<string, { step: number; failed: boolean }>>, default: undefined },
    walkedEdges: { type: Set as PropType<Set<string>>, default: undefined },
  },
  emits: ['select'],
  setup(props, { emit, expose }) {
    expose(canvasApi)
    const host = inject(canvasHostKey, null)
    return () =>
      h(
        'div',
        {
          'data-testid': 'canvas',
          'data-readonly': String(props.readonly),
          'data-walked-nodes': props.walkedNodes ? [...props.walkedNodes].map(([id, w]) => `${id}:${w.step}${w.failed ? '!' : ''}`).join(',') : undefined,
          'data-walked-edges': props.walkedEdges ? [...props.walkedEdges].join(',') : undefined,
        },
        [
          ...[...(props.edgeWarnings ?? [])].map(([id, text]) => h('i', { 'data-testid': `edge-warning-${id}` }, text)),
          ...props.nodes.map((n) =>
            h(
              'button',
              {
                'data-testid': `pick-${n.id}`,
                'data-inputs': (props.ports(n.id)?.inputs ?? []).map((p) => `${p.name}${p.stray ? '!' : ''}`).join(','),
                'data-pending': host?.pendingSend?.(n.id) ? 'yes' : undefined,
                onClick: () => { emit('select', { node: n.id, edge: null }); },
              },
              n.data.name,
            ),
          ),
        ],
      )
  },
})

const Show = defineComponent({
  props: { show: Boolean },
  setup(props, { slots }) {
    return () => (props.show ? h('div', slots.default?.()) : null)
  },
})
const TraceStub = defineComponent({
  name: 'TraceView',
  props: { trace: { type: Object, required: true }, graph: { type: Object, default: null }, nodeKinds: { type: Array, default: null } },
  setup(props) {
    return () =>
      h('div', {
        'data-testid': 'trace-view',
        'data-trace': (props.trace as { id: string }).id,
        'data-graph': props.graph ? 'yes' : 'none',
        'data-kinds': String((props.nodeKinds ?? []).length),
      })
  },
})
const ExprStub = defineComponent({
  name: 'ExprInput',
  props: { modelValue: { type: String, required: true }, invalid: Boolean, readonly: Boolean, scope: { type: Object, default: undefined } },
  emits: ['update:modelValue'],
  setup(props, { emit }) {
    return () =>
      h('textarea', {
        value: props.modelValue,
        disabled: props.readonly,
        'aria-invalid': String(props.invalid),
        'data-scope': JSON.stringify(props.scope ?? null),
        onInput: (e: Event) => { emit('update:modelValue', (e.target as HTMLTextAreaElement).value); },
      })
  },
})
const DryDialogStub = defineComponent({
  name: 'DryRunDialog',
  props: {
    show: Boolean,
    event: { type: String, default: '' },
    running: Boolean,
    error: { type: String, default: null },
    fieldErrors: { type: Array, default: () => [] },
  },
  emits: ['run', 'update:show'],
  setup(props, { emit, expose }) {
    expose(dryDialogApi)
    return () =>
      props.show
        ? h('div', { 'data-testid': 'dry-dialog', 'data-event': props.event, 'data-running': String(props.running) }, [
            h('p', { 'data-testid': 'dry-dialog-error' }, props.error ?? ''),
            h('i', { 'data-testid': 'dry-dialog-fields' }, JSON.stringify(props.fieldErrors)),
            h('button', { 'data-testid': 'dry-dialog-run', onClick: () => { emit('run', { record_id: 77 }, []); } }),
            h('button', { 'data-testid': 'dry-dialog-close', onClick: () => { emit('update:show', false); } }),
          ])
        : null
  },
})
const Pass = defineComponent({ setup: (_, { slots }) => () => h('div', [slots.header?.(), slots.default?.()]) })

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
    settings: { delete_service_messages: [], mute_channel_as_ban: false },
    record_exports: { available: false, delegation: false },
    not_serving_reason: null,
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
  }
}

const GRAPH: Graph = {
  schema: 2,
  nodes: [
    {
      id: 'src',
      kind: 'event_source',
      name: '消息源',
      ref: 'src',
      position: { x: 0, y: 0 },
      config: { event: 'message', edits: false, exclude: { admins: true, bots: true, channel_forwards: true }, sender_profile: true },
    },
    {
      id: 'k1',
      kind: 'decision',
      name: 'money',
      ref: 'd1',
      position: { x: 240, y: 0 },
      config: { llm_upstream: { kind: 'platform', id: 3 }, model: { preset_id: 11 }, blocks: ['message'], questions: [{ name: 'q1', type: 'yes_no', instructions: '', options: [] }] },
    },
    { id: 'r1', kind: 'record_sink', name: 'record', ref: 'r1', position: { x: 480, y: 0 }, config: { image_storage: 'metadata' } },
  ],
  edges: [
    { id: 'e1', from: { node: 'src', port: 'out' }, to: { node: 'k1', port: 'in' } },
    { id: 'e2', from: { node: 'src', port: 'message' }, to: { node: 'k1', port: 'event' } },
  ],
}

const OLD: Graph = { schema: 2, nodes: [GRAPH.nodes![0]], edges: [] }

const SAVER = { telegram_id: 111, display_name: 'Alice' }

function detail(over: Partial<BlueprintDetail> = {}): BlueprintDetail {
  return {
    id: 5,
    name: 'ad-check',
    description: 'Deletes ads',
    event: 'message',
    enabled: true,
    debug_until: null,
    on_failure: 'continue',
    folder_id: 7,
    current_version: 3,
    version: { version: 3, saved_by: SAVER, saved_at: '2026-12-19T10:05:00Z' },
    graph: GRAPH,
    warnings: [{ location: 'nodes/k1', code: 'no_key' }],
    created_by: SAVER,
    created_at: '2026-12-19T10:00:00Z',
    updated_at: '2026-12-19T10:05:00Z',
    pending_send_nodes: [],
    ...over,
  }
}

const OPTIONS: BlueprintOptions = {
  service_kinds: [],
  send_kinds: ['send_message', 'dm_admins'],
  node_kinds: PORT_OPTIONS.node_kinds!.filter((k) => k.kind !== 'condition'),
  events: [
    { event: 'message', blocks: ['sender', 'reply', 'message'], default_blocks: ['message', 'sender'], config_fields: ['edits', 'exclude', 'sender_profile', 'references', 'public_pages', 'images', 'personal_channel'], vars: PORT_OPTIONS.events![0].vars },
    { event: 'member_join', blocks: ['member', 'join'], default_blocks: ['member', 'join'], config_fields: ['exclude', 'sender_profile', 'references', 'public_pages', 'personal_channel'], vars: PORT_OPTIONS.events![1].vars },
  ],
  type_groups: PORT_OPTIONS.type_groups,
  llm_upstreams: {
    platform: [{ id: 3, name: 'Jev', protocol: 'jev', allow_images: false, usable: false, reason: 'no_key', presets: [{ id: 11, display_name: 'Jev default' }] }],
    group: [],
  },
  limits: { nodes: 50, questions: 20, options: 255, instructions: 1000, name: 32, label: 32, ref: 32, expr: 1000, description: 200, mute_seconds: 31622400, template: 2000, delete_after: 169200, mentions: 20, dm_recipients: 50, labels_per_node: 10, labels_per_record: 10, node_description: 120, kv_max_wait_min: 1, kv_max_wait_max: 60 },
  grants: { references: false, public_pages: false, images: false, personal_channel: false, image_storage: false },
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

function failed(status: number, reason: string, errors: unknown[] = [], detail?: string) {
  return { data: undefined, error: { status, errors, detail }, response: new Response(null, { status, headers: { 'X-Madoumaki-Reason': reason } }) }
}

async function mountPage(actions: string[], { realDrawer = false, attach = false, path = '/groups/12/blueprints/5' } = {}) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/groups/:groupId/blueprints/:blueprintId', component: BlueprintEditorPage }],
  })
  await router.push(path)
  const wrapper = mount(BlueprintEditorPage, {
    global: {
      plugins: [i18n, router],
      stubs: {
        BlueprintCanvas: CanvasStub,
        TraceView: TraceStub,
        ExprInput: ExprStub,
        DryRunDialog: DryDialogStub,
        ...(realDrawer ? { transition: false } : { NDrawer: Show, Drawer: Show, NDrawerContent: Pass, DrawerContent: Pass }),
      },
      provide: { [groupKey as symbol]: { group: ref(group(actions)), setGroup: vi.fn(), reload: vi.fn() } },
    },
    attachTo: realDrawer || attach ? document.body : undefined,
  })
  await flushPromises()
  return wrapper
}

async function rename(wrapper: Awaited<ReturnType<typeof mountPage>>, id: string, name: string) {
  await wrapper.get(`[data-testid="pick-${id}"]`).trigger('click')
  await wrapper.get('[data-testid="node-name"]').setValue(name)
}

async function move(wrapper: Awaited<ReturnType<typeof mountPage>>, id: string, position: { x: number; y: number }) {
  const canvas = wrapper.getComponent(CanvasStub)
  canvas.vm.$emit('update:nodes', canvas.props('nodes').map((n) => (n.id === id ? { ...n, position } : n)))
  await flushPromises()
}

function press(key: string, mods: { ctrl?: boolean; meta?: boolean; shift?: boolean } = {}, target: EventTarget = document) {
  const e = new KeyboardEvent('keydown', { key, ctrlKey: !!mods.ctrl, metaKey: !!mods.meta, shiftKey: !!mods.shift, bubbles: true, cancelable: true })
  target.dispatchEvent(e)
  return e
}

function names(wrapper: Awaited<ReturnType<typeof mountPage>>) {
  return wrapper.findAll('[data-testid^="pick-"]').map((b) => b.text())
}

enableAutoUnmount(afterEach)
afterEach(() => vi.useRealTimers())

describe('BlueprintEditorPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    for (const fn of [...Object.values(api), dialog.warning, dialog.error, canvasApi.keepVisible, dryDialogApi.refresh, download.saveJson, toast.success, toast.warning, toast.info]) fn.mockReset()
    api.getBlueprint.mockResolvedValue(res(detail()))
    api.getBlueprintOptions.mockResolvedValue(res(OPTIONS))
    api.checkBlueprintGraph.mockReturnValue(new Promise(() => {}))
    api.listBlueprintVersions.mockResolvedValue(
      res({ items: [{ version: 3, saved_by: SAVER, saved_at: '2026-12-19T10:05:00Z' }, { version: 2, saved_by: SAVER, saved_at: '2026-12-19T10:01:00Z' }], next_cursor: null }),
    )
  })

  it('loads the blueprint, its options and the current graph', async () => {
    const wrapper = await mountPage(['group.blueprints.manage'])
    expect(api.getBlueprint).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 } })
    expect(api.getBlueprintOptions).toHaveBeenCalledWith({ path: { group_id: 12 } })
    expect(wrapper.get('[data-testid="editor-title"]').text()).toBe('ad-check')
    expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('v3')
    expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Applied')
    expect(wrapper.findAll('[data-testid^="pick-"]').map((b) => b.text())).toEqual(['消息源', 'money', 'record'])
    expect(wrapper.get('[data-testid="save"]').attributes('disabled')).toBeDefined()
  })

  it('is read-only without group.blueprints.manage', async () => {
    const wrapper = await mountPage([])
    expect(wrapper.find('[data-testid="save"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="readonly-notice"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="canvas"]').attributes('data-readonly')).toBe('true')
    expect(wrapper.find('[data-testid="palette-decision"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="toggle-enabled"]').exists()).toBe(false)
    await wrapper.get('[data-testid="open-settings"]').trigger('click')
    expect(wrapper.find('[data-testid="description-input"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="description-text"]').text()).toBe('Deletes ads')
    for (const s of ['toggle-enabled', 'toggle-debug', 'on-failure']) {
      expect(wrapper.get(`[data-testid="${s}"]`).attributes('disabled')).toBeDefined()
    }
    await wrapper.get('[data-testid="pick-k1"]').trigger('click')
    expect(wrapper.get('[data-testid="node-name"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="decision-upstream"]').attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-testid="delete-node"]').exists()).toBe(false)
  })

  it('shows notices from the server on the node and names why', async () => {
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="pick-k1"]').trigger('click')
    expect(wrapper.get('[data-testid="inspector-warnings"]').text()).toContain('no platform key')
    expect(wrapper.get('[data-testid="decision-upstream-reason"]').text()).toContain('no platform key')
  })

  it('does not offer a second event source', async () => {
    const wrapper = await mountPage(['group.blueprints.manage'])
    expect(wrapper.get('[data-testid="palette-event_source"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="palette-stop"]').attributes('disabled')).toBeUndefined()
    await wrapper.get('[data-testid="pick-src"]').trigger('click')
    expect(wrapper.find('[data-testid="delete-node"]').exists()).toBe(false)
  })

  it('adds a decision node with the default blocks for the event kind and an empty question', async () => {
    api.saveBlueprintVersion.mockResolvedValue(res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }, 201))
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="palette-decision"]').trigger('click')
    await wrapper.get('[data-testid="save"]').trigger('click')
    await flushPromises()
    const graph = api.saveBlueprintVersion.mock.calls[0][0].body.graph as Graph
    const added = graph.nodes!.find((n) => n.kind === 'decision' && n.id !== 'k1')!
    expect(added.name).toBe('Decision node')
    expect(added.id).toMatch(/^[a-z0-9]{6}$/)
    expect(added.config).toEqual({ blocks: ['message', 'sender'], questions: [{ name: 'q1', type: 'yes_no', instructions: '', options: [] }] })
  })

  it('adds an add labels node before the record node in the palette and edits it in its own inspector', async () => {
    api.saveBlueprintVersion.mockResolvedValue(res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }, 201))
    const wrapper = await mountPage(['group.blueprints.manage'])
    const palette = wrapper.findAll('[data-testid^="palette-"]').map((b) => b.attributes('data-testid'))
    expect(palette.indexOf('palette-add_labels')).toBe(palette.indexOf('palette-record_sink') - 1)
    await wrapper.get('[data-testid="palette-add_labels"]').trigger('click')
    const pick = wrapper.findAll('[data-testid^="pick-"]').find((b) => b.text() === 'Add labels')!
    await pick.trigger('click')
    expect(wrapper.find('[data-testid="add-labels"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="inspector-warnings"]').exists()).toBe(false)
    await wrapper.get('[data-testid="add-labels-add"]').trigger('click')
    await flushPromises()
    const input = wrapper.get('[data-testid="add-labels-input"]')
    await input.setValue('广告')
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    await wrapper.get('[data-testid="save"]').trigger('click')
    await flushPromises()
    const graph = api.saveBlueprintVersion.mock.calls[0][0].body.graph as Graph
    expect(graph.nodes!.find((n) => n.kind === 'add_labels')!.config).toEqual({ labels: ['广告'] })
  })

  it('shows the image storage options for the record node', async () => {
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="pick-r1"]').trigger('click')
    expect(wrapper.get('[data-testid="record-storage-metadata"]').attributes('aria-checked')).toBe('true')
    expect(wrapper.find('[data-testid="record-label"]').exists()).toBe(false)
  })

  it('saves on top of the current version and marks the result as applied', async () => {
    api.saveBlueprintVersion.mockResolvedValue(res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }, 201))
    const wrapper = await mountPage(['group.blueprints.manage'])
    await rename(wrapper, 'r1', 'ads')
    expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Unsaved')
    await wrapper.get('[data-testid="save"]').trigger('click')
    await flushPromises()
    const call = api.saveBlueprintVersion.mock.calls[0][0]
    expect(call.path).toEqual({ group_id: 12, blueprint_id: 5 })
    expect(call.body.base_version).toBe(3)
    expect(call.body.graph.edges).toEqual(GRAPH.edges)
    expect(call.body.graph.nodes.find((n: { id: string }) => n.id === 'r1').name).toBe('ads')
    expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('v4')
    expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Applied')
  })

  it('turns off on the canvas what the save turned off, keeps it saved and says what was turned off', async () => {
    const src = { ...GRAPH.nodes![0], config: { ...(GRAPH.nodes![0].config as object), images: true } } as NonNullable<Graph['nodes']>[number]
    api.getBlueprint.mockResolvedValue(res(detail({ graph: { ...GRAPH, nodes: [src, ...GRAPH.nodes!.slice(1)] } })))
    api.saveBlueprintVersion.mockResolvedValue(
      res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [], turned_off: [{ node_id: 'src', field: 'images' }] }, 201),
    )
    const wrapper = await mountPage(['group.blueprints.manage'])
    await rename(wrapper, 'r1', 'ads')
    await wrapper.get('[data-testid="save"]').trigger('click')
    await flushPromises()
    expect(api.saveBlueprintVersion.mock.calls[0][0].body.graph.nodes[0].config.images).toBe(true)
    expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Applied')
    expect(wrapper.get('[data-testid="version-strip"]').text()).not.toContain('Unsaved')
    expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain('Images: no permission, turned off')
    await wrapper.get('[data-testid="pick-src"]').trigger('click')
    const images = wrapper.get('[data-testid="source-images"]').element as HTMLInputElement
    expect(images.checked).toBe(false)
    expect(images.disabled).toBe(true)
  })

  it('puts structural errors from a refused save on the nodes and fields they belong to', async () => {
    api.saveBlueprintVersion.mockResolvedValue(
      failed(422, 'graph_invalid', [
        { location: 'nodes/k1/config/questions/0/instructions', message: 'required' },
        { location: 'nodes/r1', message: 'input_unconnected' },
        { location: 'graph', message: 'too_many_nodes' },
      ]),
    )
    const wrapper = await mountPage(['group.blueprints.manage'])
    await rename(wrapper, 'r1', 'ads')
    await wrapper.get('[data-testid="save"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain('3 problems')
    expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Unsaved')

    const k1 = wrapper.get('[data-testid="inspector-k1"]')
    expect(k1.get('[data-testid="question-0"]').text()).toContain('Required')
    expect(k1.get('[data-testid="question-0-instructions"]').attributes('aria-invalid')).toBe('true')

    await wrapper.get('[data-testid="pick-r1"]').trigger('click')
    expect(wrapper.get('[data-testid="inspector-r1"]').text()).toContain('Required, not connected')

    const canvas = wrapper.getComponent(CanvasStub)
    canvas.vm.$emit('select', { node: null, edge: null })
    await flushPromises()
    expect(wrapper.find('[data-testid="inspector"]').exists()).toBe(false)
    await wrapper.get('[data-testid="open-issues"]').trigger('click')
    const all = wrapper.get('[data-testid="graph-issues"]')
    expect(all.text()).toContain('Too many nodes')
    expect(all.find('[data-testid="flagged-r1"]').exists()).toBe(true)
    await all.get('[data-testid="flagged-k1"]').trigger('click')
    expect(wrapper.find('[data-testid="graph-issues"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="inspector-k1"]').exists()).toBe(true)
  })

  it('opens the whole-graph problems when a refused save names no node', async () => {
    api.saveBlueprintVersion.mockResolvedValue(failed(422, 'graph_invalid', [{ location: 'graph', message: 'too_many_nodes' }]))
    const wrapper = await mountPage(['group.blueprints.manage'])
    await rename(wrapper, 'r1', 'ads')
    wrapper.getComponent(CanvasStub).vm.$emit('select', { node: null, edge: null })
    await wrapper.get('[data-testid="save"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="graph-issues"]').text()).toContain('Too many nodes')
  })

  describe('in the real inspector drawer', () => {
    function drawer() {
      return document.querySelector<HTMLElement>('[data-testid="inspector"]')
    }

    it('opens beside the canvas without a mask, lets its fields be typed in and closes on Esc', async () => {
      const wrapper = await mountPage(['group.blueprints.manage'], { realDrawer: true })
      expect(drawer()).toBeNull()
      await wrapper.get('[data-testid="pick-k1"]').trigger('click')
      await flushPromises()
      expect(drawer()!.closest('.bp-work')).not.toBeNull()
      expect(document.querySelector('.n-drawer-mask')).toBeNull()
      expect(wrapper.get('[data-testid="canvas"]').element.isConnected).toBe(true)

      const input = document.querySelector<HTMLInputElement>('[data-testid="node-name"]')!
      input.focus()
      await flushPromises()
      expect(document.activeElement).toBe(input)
      input.value = 'money check'
      input.dispatchEvent(new Event('input'))
      await flushPromises()
      expect(document.activeElement).toBe(input)
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Unsaved')

      input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', code: 'Escape', bubbles: true }))
      await flushPromises()
      expect(document.querySelector('[data-testid="inspector-k1"]')).toBeNull()
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Unsaved')
      expect(wrapper.get('[data-testid="pick-k1"]').text()).toBe('money check')
    })

    it('closes from its close button and deselects the node', async () => {
      const wrapper = await mountPage([], { realDrawer: true })
      await wrapper.get('[data-testid="pick-src"]').trigger('click')
      await flushPromises()
      expect(document.querySelector<HTMLInputElement>('[data-testid="node-name"]')!.disabled).toBe(true)
      drawer()!.querySelector<HTMLElement>('.n-base-close')!.click()
      await flushPromises()
      expect(document.querySelector('[data-testid="inspector-src"]')).toBeNull()
      await wrapper.get('[data-testid="pick-src"]').trigger('click')
      await flushPromises()
      expect(document.querySelector('[data-testid="inspector-src"]')).not.toBeNull()
    })

    it('opens on the node of the first error after a refused save and focuses the field', async () => {
      api.saveBlueprintVersion.mockResolvedValue(failed(422, 'graph_invalid', [{ location: 'nodes/k1/config/questions/0/instructions', message: 'required' }]))
      const wrapper = await mountPage(['group.blueprints.manage'], { realDrawer: true })
      await rename(wrapper, 'r1', 'ads')
      wrapper.getComponent(CanvasStub).vm.$emit('select', { node: null, edge: null })
      await flushPromises()
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(document.querySelector('[data-testid="inspector-k1"]')).not.toBeNull()
      expect(document.activeElement).toBe(document.querySelector('[data-testid="question-0-instructions"]'))
    })

    it('points each inspector field at its hint and error', async () => {
      const wrapper = await mountPage(['group.blueprints.manage'], { realDrawer: true })
      await wrapper.get('[data-testid="pick-k1"]').trigger('click')
      await flushPromises()
      const input = document.querySelector('[data-testid="question-0-name"]')!
      const ids = input.getAttribute('aria-describedby')!.split(' ')
      expect(ids.map((id) => document.getElementById(id)!.textContent).join(' ')).toContain('d1.money.prob')
    })

    it('opens a folded question to reach the field of the first error', async () => {
      api.saveBlueprintVersion.mockResolvedValue(
        failed(422, 'graph_invalid', [
          { location: 'nodes/k1/config/questions/0/name', message: 'required' },
          { location: 'nodes/r1/name', message: 'required' },
        ]),
      )
      const wrapper = await mountPage(['group.blueprints.manage'], { realDrawer: true })
      await wrapper.get('[data-testid="pick-k1"]').trigger('click')
      await flushPromises()
      document.querySelector<HTMLElement>('[data-testid="question-0-toggle"]')!.click()
      await flushPromises()
      expect(document.querySelector('[data-testid="question-0-name"]')).toBeNull()
      await wrapper.get('[data-testid="pick-r1"]').trigger('click')
      await wrapper.get('[data-testid="node-name"]').setValue('ads')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(document.activeElement).toBe(document.querySelector('[data-testid="question-0-name"]'))
    })

    it('focuses the port in the list for a port error, and selects the edge for an edge error', async () => {
      api.saveBlueprintVersion.mockResolvedValue(failed(422, 'graph_invalid', [{ location: 'nodes/k1/ports/event', message: 'input_unconnected' }]))
      const wrapper = await mountPage(['group.blueprints.manage'], { realDrawer: true })
      await rename(wrapper, 'r1', 'ads')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect((document.activeElement as HTMLElement).dataset.issuePath).toBe('ports/event')
      expect(document.activeElement!.closest('[data-testid="port-issues"]')).not.toBeNull()

      api.saveBlueprintVersion.mockResolvedValue(failed(422, 'graph_invalid', [{ location: 'edges/e2', message: 'type_mismatch' }]))
      await wrapper.get('[data-testid="pick-r1"]').trigger('click')
      await wrapper.get('[data-testid="node-name"]').setValue('ads2')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(document.querySelector('[data-testid="inspector-edge"]')).not.toBeNull()
    })
  })

  it('tells the user someone else saved first and reloads on request', async () => {
    api.saveBlueprintVersion.mockResolvedValue(failed(409, 'version_conflict', [], 'current version 5'))
    const wrapper = await mountPage(['group.blueprints.manage'])
    await rename(wrapper, 'r1', 'ads')
    await wrapper.get('[data-testid="save"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain('version 5')

    api.getBlueprint.mockResolvedValue(res(detail({ current_version: 5, version: { version: 5, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' } })))
    dialog.warning.mockReturnValue({})
    await wrapper.get('[data-testid="reload"]').trigger('click')
    expect(api.getBlueprint).toHaveBeenCalledTimes(1)
    const ask = dialog.warning.mock.calls[0][0]
    expect(ask.positiveText).toBe('Reload and discard my changes')
    const body = mount({ render: () => ask.content() }, { global: { plugins: [i18n] } })
    expect(body.text()).toContain('Your changes will be lost')
    await body.get('[data-testid="download-draft"]').trigger('click')
    expect(download.saveJson).toHaveBeenCalledWith('ad-check', expect.objectContaining({ format: 'madoumaki.blueprints', version: 1 }))
    const file = download.saveJson.mock.calls[0][1]
    expect(file.blueprints[0].graph.nodes.find((n: { id: string }) => n.id === 'r1').name).toBe('ads')
    await ask.onPositiveClick()
    await flushPromises()
    expect(api.getBlueprint).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('v5')
    expect(wrapper.find('[data-testid="editor-notice"]').exists()).toBe(false)
  })

  it('restores an old version by saving its graph on top of the current version', async () => {
    api.getBlueprintVersion.mockResolvedValue(res({ version: 2, saved_by: SAVER, saved_at: '2026-12-19T10:01:00Z', graph: OLD }))
    api.saveBlueprintVersion.mockResolvedValue(res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }, 201))
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="open-history"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="restore-3"]').exists()).toBe(false)
    await wrapper.get('[data-testid="restore-2"]').trigger('click')
    expect(dialog.warning).toHaveBeenCalledTimes(1)
    dialog.warning.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    expect(api.getBlueprintVersion).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5, version: 2 } })
    expect(api.saveBlueprintVersion).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 }, body: { base_version: 3, graph: OLD } })
    expect(wrapper.findAll('[data-testid^="pick-"]').map((b) => b.text())).toEqual(['消息源'])
    expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('v4')
  })

  it('offers to open a version that no longer passes validation in the editor', async () => {
    api.getBlueprintVersion.mockResolvedValue(res({ version: 2, saved_by: SAVER, saved_at: '2026-12-19T10:01:00Z', graph: GRAPH }))
    api.saveBlueprintVersion.mockResolvedValue(failed(422, 'graph_invalid', [{ location: 'nodes/k1/config/llm_upstream', message: 'llm_upstream_not_found' }]))
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="open-history"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="view-2"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="viewing-banner"]').text()).toContain('version 2')
    expect(wrapper.get('[data-testid="canvas"]').attributes('data-readonly')).toBe('true')

    await wrapper.get('[data-testid="restore-viewing"]').trigger('click')
    dialog.warning.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain('version 2 no longer passes validation')

    await wrapper.get('[data-testid="open-failed-version"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="viewing-banner"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="canvas"]').attributes('data-readonly')).toBe('false')
    await wrapper.get('[data-testid="pick-k1"]').trigger('click')
    expect(wrapper.get('[data-testid="inspector-k1"]').text()).toContain('does not exist or does not belong to this group')
  })

  it('changes settings without saving a new version', async () => {
    api.updateBlueprint.mockResolvedValue(res(detail({ debug_until: new Date(Date.now() + 24 * 3600_000).toISOString() })))
    const wrapper = await mountPage(['group.blueprints.manage'])
    expect(wrapper.find('[data-testid="debug-badge"]').exists()).toBe(false)
    await wrapper.get('[data-testid="open-settings"]').trigger('click')
    const debug = wrapper.get('[data-testid="toggle-debug"]')
    ;(debug.element as HTMLInputElement).checked = true
    await debug.trigger('change')
    await flushPromises()
    expect(api.updateBlueprint).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 }, body: { debug: true } })
    expect(wrapper.get('[data-testid="debug-left"]').text()).toMatch(/^2[34]h \d+m left$/)
    expect(wrapper.get('[data-testid="debug-badge"]').text()).toMatch(/^Debug mode · 2[34]h \d+m left$/)
    expect(api.saveBlueprintVersion).not.toHaveBeenCalled()

    api.updateBlueprint.mockResolvedValue(res(detail({ on_failure: 'stop' })))
    await wrapper.get('[data-testid="on-failure"]').setValue('stop')
    await flushPromises()
    expect(api.updateBlueprint).toHaveBeenLastCalledWith({ path: { group_id: 12, blueprint_id: 5 }, body: { on_failure: 'stop' } })
  })

  it('turns debug mode on from the temporary traces drawer', async () => {
    api.listBlueprintTraces.mockResolvedValue(res({ items: [], total: 0 }))
    api.updateBlueprint.mockResolvedValue(res(detail({ debug_until: new Date(Date.now() + 24 * 3600_000).toISOString() })))
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="open-traces"]').trigger('click')
    await flushPromises()
    const debug = wrapper.get('[data-testid="traces-toggle-debug"]')
    expect((debug.element as HTMLInputElement).checked).toBe(false)
    ;(debug.element as HTMLInputElement).checked = true
    await debug.trigger('change')
    await flushPromises()
    expect(api.updateBlueprint).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 }, body: { debug: true } })
    expect((wrapper.get('[data-testid="traces-toggle-debug"]').element as HTMLInputElement).checked).toBe(true)
    wrapper.unmount()

    const viewer = await mountPage([])
    await viewer.get('[data-testid="open-traces"]').trigger('click')
    await flushPromises()
    expect(viewer.get('[data-testid="traces-toggle-debug"]').attributes('disabled')).toBeDefined()
  })

  it('opens the temporary traces drawer when the link asks for it, then drops the query', async () => {
    api.listBlueprintTraces.mockResolvedValue(res({ items: [], total: 0 }))
    const wrapper = await mountPage([], { path: '/groups/12/blueprints/5?traces=1' })
    expect(api.listBlueprintTraces).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 }, query: { page: 1, limit: 50 } })
    expect(wrapper.find('[data-testid="traces-empty"]').exists()).toBe(true)
    expect(wrapper.vm.$router.currentRoute.value.fullPath).toBe('/groups/12/blueprints/5')
  })

  it('clears the temporary traces after confirming, only for managers', async () => {
    const row = { id: 't2-5', started_at: '2026-12-19T10:02:00Z', outcome: 'failed', recorded: false, kept_for: 'failed', edited: false, failed_node: null }
    api.listBlueprintTraces.mockResolvedValueOnce(res({ items: [row], total: 1 })).mockResolvedValue(res({ items: [], total: 0 }))
    api.clearBlueprintTraces.mockResolvedValue({ data: undefined, response: new Response(null, { status: 204 }) })
    const d = { loading: false }
    dialog.error.mockReturnValue(d)
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="open-traces"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="traces-clear"]').trigger('click')
    const ask = dialog.error.mock.calls[0][0]
    expect(ask.title).toBe('Clear the temporary traces?')
    expect(ask.positiveText).toBe('Clear')
    expect(api.clearBlueprintTraces).not.toHaveBeenCalled()
    await ask.onPositiveClick()
    await flushPromises()
    expect(api.clearBlueprintTraces).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 } })
    expect(toast.success).toHaveBeenCalledWith('Temporary traces cleared')
    expect(wrapper.find('[data-testid="traces-empty"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="traces-clear"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()

    api.listBlueprintTraces.mockResolvedValue(res({ items: [row], total: 1 }))
    const viewer = await mountPage([])
    await viewer.get('[data-testid="open-traces"]').trigger('click')
    await flushPromises()
    expect(viewer.find('[data-testid="traces-clear"]').exists()).toBe(false)
  })

  it('says so when clearing the temporary traces fails', async () => {
    api.listBlueprintTraces.mockResolvedValue(res({ items: [{ id: 't2-5', started_at: '2026-12-19T10:02:00Z', outcome: 'failed', recorded: false, kept_for: 'failed', edited: false, failed_node: null }], total: 1 }))
    api.clearBlueprintTraces.mockResolvedValue({ data: undefined, error: {}, response: new Response(null, { status: 503 }) })
    dialog.error.mockReturnValue({})
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="open-traces"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="traces-clear"]').trigger('click')
    await dialog.error.mock.calls[0][0].onPositiveClick()
    await flushPromises()
    expect(wrapper.get('[data-testid="trace-notice"]').text()).toBe(i18n.global.t('common.unavailable'))
    expect(toast.success).not.toHaveBeenCalled()
  })

  it('shows the description under the title', async () => {
    const wrapper = await mountPage([])
    const desc = wrapper.get('[data-testid="editor-description"]')
    expect(desc.text()).toBe('Deletes ads')
    expect(desc.attributes('title')).toBe('Deletes ads')
    wrapper.unmount()

    api.getBlueprint.mockResolvedValue(res(detail({ description: '' })))
    const bare = await mountPage([])
    expect(bare.find('[data-testid="editor-description"]').exists()).toBe(false)
  })

  it('edits the description in the blueprint settings without saving a new version', async () => {
    api.updateBlueprint.mockResolvedValue(res(detail({ description: 'Deletes ads with outside links' })))
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="open-settings"]').trigger('click')
    const input = wrapper.get('[data-testid="description-input"]')
    expect((input.element as HTMLInputElement).value).toBe('Deletes ads')
    expect(input.attributes('maxlength')).toBe('200')
    expect(wrapper.get('[data-testid="description-count"]').text()).toBe('11 / 200')
    expect(wrapper.get('[data-testid="description-save"]').attributes('disabled')).toBeDefined()

    await input.setValue('  Deletes ads with outside links ')
    expect(wrapper.get('[data-testid="description-save"]').attributes('disabled')).toBeUndefined()
    await wrapper.get('[data-testid="description-form"]').trigger('submit')
    await flushPromises()
    expect(api.updateBlueprint).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 }, body: { description: 'Deletes ads with outside links' } })
    expect(api.saveBlueprintVersion).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="editor-description"]').text()).toBe('Deletes ads with outside links')
    expect((wrapper.get('[data-testid="description-input"]').element as HTMLInputElement).value).toBe('Deletes ads with outside links')
    expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Applied')

    api.updateBlueprint.mockResolvedValue(res(detail({ description: '' })))
    await wrapper.get('[data-testid="description-input"]').setValue('')
    await wrapper.get('[data-testid="description-form"]').trigger('submit')
    await flushPromises()
    expect(api.updateBlueprint).toHaveBeenLastCalledWith({ path: { group_id: 12, blueprint_id: 5 }, body: { description: '' } })
    expect(wrapper.find('[data-testid="editor-description"]').exists()).toBe(false)
  })

  it('says why a description was refused and can revert it', async () => {
    api.updateBlueprint.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.description', message: 'invalid_chars' }]))
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="open-settings"]').trigger('click')
    await wrapper.get('[data-testid="description-input"]').setValue('bad\u0007')
    await wrapper.get('[data-testid="description-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="description-error"]').text()).toContain('single line')
    expect(wrapper.get('[data-testid="description-input"]').attributes('aria-invalid')).toBe('true')
    expect(wrapper.find('[data-testid="editor-notice"]').exists()).toBe(false)

    api.updateBlueprint.mockResolvedValue(failed(422, 'invalid_input', [{ location: 'body.description', message: 'too_long' }]))
    await wrapper.get('[data-testid="description-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="description-error"]').text()).toBe('The description can be at most 200 characters')

    await wrapper.get('[data-testid="description-revert"]').trigger('click')
    expect((wrapper.get('[data-testid="description-input"]').element as HTMLInputElement).value).toBe('Deletes ads')
    expect(wrapper.find('[data-testid="description-error"]').exists()).toBe(false)
  })

  it('tells the user the bot must be an admin to receive member joins', async () => {
    let wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="pick-src"]').trigger('click')
    expect(wrapper.find('[data-testid="member-join-hint"]').exists()).toBe(false)
    wrapper.unmount()

    const join = { ...GRAPH, nodes: [{ ...GRAPH.nodes![0], config: { event: 'member_join', exclude: { bots: true, added_by_admins: true }, sender_profile: true } }] } as Graph
    api.getBlueprint.mockResolvedValue(res(detail({ event: 'member_join', graph: join })))
    wrapper = await mountPage([])
    expect(wrapper.find('[data-testid="member-join-hint"]').exists()).toBe(false)
    await wrapper.get('[data-testid="pick-src"]').trigger('click')
    expect(wrapper.get('[data-testid="member-join-hint"]').text()).toContain('The bot must be a group admin to receive member join events')
    expect(wrapper.get('[data-testid="editor-event"]').text()).toBe('Member join')
  })

  it('switches the event source to member join with its default settings and fields', async () => {
    api.saveBlueprintVersion.mockResolvedValue(res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }, 201))
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="pick-src"]').trigger('click')
    expect(wrapper.find('[data-testid="source-edits"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="source-event-message"]').attributes('aria-checked')).toBe('true')

    await wrapper.get('[data-testid="source-exclude-bots"]').setValue(false)
    await wrapper.get('[data-testid="source-event-member_join"]').trigger('click')
    expect(wrapper.get('[data-testid="source-event-member_join"]').attributes('aria-checked')).toBe('true')
    const fields = wrapper.findAll('[data-testid^="source-"]').map((f) => f.attributes('data-testid')).filter((id) => !id!.startsWith('source-event'))
    expect(fields).toEqual([
      'source-exclude-bots',
      'source-exclude-added_by_admins',
      'source-sender_profile',
      'source-enrich',
      'source-references',
      'source-public_pages',
      'source-personal_channel',
    ])
    expect((wrapper.get('[data-testid="source-exclude-bots"]').element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.find('[data-testid="member-join-hint"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="editor-event"]').text()).toBe('Member join')

    await wrapper.get('[data-testid="palette-decision"]').trigger('click')
    await wrapper.get('[data-testid="save"]').trigger('click')
    await flushPromises()
    const graph = api.saveBlueprintVersion.mock.calls[0][0].body.graph as Graph
    expect(graph.nodes!.find((n) => n.id === 'src')!.config).toEqual({
      event: 'member_join',
      exclude: { bots: true, added_by_admins: true },
      sender_profile: true,
      references: false,
      public_pages: false,
      personal_channel: false,
    })
    const added = graph.nodes!.find((n) => n.kind === 'decision' && n.id !== 'k1')!
    expect((added.config as { blocks: string[] }).blocks).toEqual(['member', 'join'])
  })

  it('keeps material the new event kind does not have visible so it can be unticked', async () => {
    const wrapper = await mountPage(['group.blueprints.manage'])
    await wrapper.get('[data-testid="pick-src"]').trigger('click')
    await wrapper.get('[data-testid="source-event-member_join"]').trigger('click')
    await wrapper.get('[data-testid="pick-k1"]').trigger('click')
    expect(wrapper.find('[data-testid="decision-block-member"]').exists()).toBe(true)
    const stray = wrapper.get('[data-testid="decision-stray-message"]')
    expect(stray.text()).toContain('Member join has no such material')
    await wrapper.get('[data-testid="decision-block-message"]').setValue(false)
    expect(wrapper.find('[data-testid="decision-stray-message"]').exists()).toBe(false)
  })

  it('does not let a read-only user switch the event kind', async () => {
    const wrapper = await mountPage([])
    await wrapper.get('[data-testid="pick-src"]').trigger('click')
    expect(wrapper.get('[data-testid="source-event-member_join"]').attributes('disabled')).toBeDefined()
  })

  it('shows not found for a blueprint of another group', async () => {
    api.getBlueprint.mockResolvedValue(failed(404, ''))
    const wrapper = await mountPage([])
    expect(wrapper.find('[data-testid="editor-not-found"]').exists()).toBe(true)
  })

  it('lists the temporary traces and opens one in the trace view', async () => {
    api.listBlueprintTraces.mockResolvedValue(
      res({
        items: [
          { id: 't2-5', started_at: '2026-12-19T10:02:00Z', outcome: 'failed', recorded: false, kept_for: 'failed', edited: false, failed_node: 'k1', error: { category: 'upstream', reason: 'invalid_key' } },
          { id: 't1-5', started_at: '2026-12-19T10:01:00Z', outcome: 'ended', recorded: true, kept_for: 'debug', edited: true, failed_node: null },
          { id: 't0-5', started_at: '2026-12-19T10:00:00Z', outcome: 'failed', recorded: true, kept_for: 'failed', edited: false, failed_node: null, error: { category: 'internal', reason: 'record_write' } },
        ],
        total: 3,
      }),
    )
    api.getBlueprintTrace.mockResolvedValue(res({ trace: { id: 't2-5' }, graph: GRAPH }))
    const wrapper = await mountPage([])
    await wrapper.get('[data-testid="open-traces"]').trigger('click')
    await flushPromises()
    expect(api.listBlueprintTraces).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 }, query: { page: 1, limit: 50 } })
    expect(wrapper.get('[data-testid="pager-total"]').text()).toBe('3 in total')
    expect(wrapper.find('[data-testid="pager-next"]').exists()).toBe(false)
    const failedRow = wrapper.get('[data-testid="trace-t2-5"]')
    expect(failedRow.text()).toContain('Failed')
    expect(failedRow.text()).toContain('Execution failed')
    expect(wrapper.get('[data-testid="trace-error-t2-5"]').text()).toBe('money · LLM upstream error · Invalid key')
    const debugRow = wrapper.get('[data-testid="trace-t1-5"]')
    expect(debugRow.text()).toContain('Ended normally')
    expect(debugRow.text()).toContain('Debug mode')
    expect(debugRow.text()).toContain('Edited message')
    expect(wrapper.get('[data-testid="trace-recorded-t1-5"]').text()).toBe('Recorded')
    expect(wrapper.find('[data-testid="trace-recorded-t2-5"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="trace-error-t0-5"]').text()).toBe(`${i18n.global.t('failure.category.internal')} · The execution record could not be written`)

    await failedRow.trigger('click')
    await flushPromises()
    expect(api.getBlueprintTrace).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5, trace_id: 't2-5' } })
    const view = wrapper.get('[data-testid="trace-view"]')
    expect(view.attributes('data-trace')).toBe('t2-5')
    expect(view.attributes('data-graph')).toBe('yes')
    expect(view.attributes('data-kinds')).toBe(String(OPTIONS.node_kinds!.length))

    await wrapper.get('[data-testid="traces-back"]').trigger('click')
    expect(wrapper.find('[data-testid="trace-view"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="traces"]').exists()).toBe(true)
  })

  it('lists an expired trace with a neutral label and how long it queued', async () => {
    api.listBlueprintTraces.mockResolvedValue(
      res({ items: [{ id: 't3-5', started_at: '2026-12-19T10:03:00Z', outcome: 'expired', recorded: false, kept_for: 'expired', edited: false, failed_node: null, queued_ms: 61000 }], total: 1 }),
    )
    const wrapper = await mountPage([])
    await wrapper.get('[data-testid="open-traces"]').trigger('click')
    await flushPromises()
    const row = wrapper.get('[data-testid="trace-t3-5"]')
    expect(row.classes()).not.toContain('failed')
    const badge = row.get('[data-testid="trace-kept-expired"]')
    expect(badge.text()).toBe('Expired · queued 1 m 1 s')
    expect(badge.classes()).not.toContain('tone-red')
    expect(badge.classes()).not.toContain('tone-warning')
    expect(row.find('.tone-red').exists()).toBe(false)
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(row.get('[data-testid="trace-kept-expired"]').text()).toBe('过期放弃 · 排了 1 m 1 s')
    i18n.global.locale.value = 'en'
  })

  it('pages the temporary traces and refreshes the page it is on', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const row = (id: string) => ({ id, started_at: '2026-12-19T10:01:00Z', outcome: 'ended', recorded: false, kept_for: 'debug', edited: false, failed_node: null })
    api.listBlueprintTraces.mockResolvedValue(res({ items: Array.from({ length: 50 }, (_, i) => row(`a${i}`)), total: 60 }))
    const wrapper = await mountPage([])
    await wrapper.get('[data-testid="open-traces"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="pager-total"]').text()).toBe('60 in total')
    api.listBlueprintTraces.mockResolvedValue(res({ items: Array.from({ length: 10 }, (_, i) => row(`b${i}`)), total: 60 }))
    await wrapper.get('[data-testid="pager-page-2"]').trigger('click')
    await flushPromises()
    expect(api.listBlueprintTraces).toHaveBeenLastCalledWith({ path: { group_id: 12, blueprint_id: 5 }, query: { page: 2, limit: 50 } })
    expect(wrapper.findAll('[data-testid^="trace-b"]')).toHaveLength(10)
    vi.advanceTimersByTime(5000)
    await flushPromises()
    expect(api.listBlueprintTraces).toHaveBeenLastCalledWith({ path: { group_id: 12, blueprint_id: 5 }, query: { page: 2, limit: 50 } })

    api.listBlueprintTraces.mockResolvedValueOnce(res({ items: [], total: 40 })).mockResolvedValue(res({ items: [row('c0')], total: 40 }))
    vi.advanceTimersByTime(5000)
    await flushPromises()
    expect(api.listBlueprintTraces).toHaveBeenLastCalledWith({ path: { group_id: 12, blueprint_id: 5 }, query: { page: 1, limit: 50 } })
    expect(wrapper.find('[data-testid="trace-c0"]').exists()).toBe(true)
    vi.useRealTimers()
  })

  it('refreshes the temporary trace list every 5 seconds while it is shown', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    try {
      const row = { id: 't1-5', started_at: '2026-12-19T10:01:00Z', outcome: 'ended', recorded: false, kept_for: 'debug', edited: false, failed_node: null }
      api.listBlueprintTraces.mockResolvedValue(res({ items: [row], total: 1 }))
      api.getBlueprintTrace.mockResolvedValue(res({ trace: { id: 't1-5' }, graph: null }))
      const wrapper = await mountPage([])
      vi.advanceTimersByTime(5000)
      await flushPromises()
      expect(api.listBlueprintTraces).not.toHaveBeenCalled()

      await wrapper.get('[data-testid="open-traces"]').trigger('click')
      await flushPromises()
      expect(api.listBlueprintTraces).toHaveBeenCalledTimes(1)
      vi.advanceTimersByTime(5000)
      await flushPromises()
      expect(api.listBlueprintTraces).toHaveBeenCalledTimes(2)
      const button = wrapper.get('[data-testid="traces-refresh"]')
      expect(button.attributes('disabled')).toBeUndefined()
      const fill = button.get('.bp-traces-auto-fill').element
      vi.advanceTimersByTime(5000)
      await flushPromises()
      expect(api.listBlueprintTraces).toHaveBeenCalledTimes(3)
      expect(wrapper.get('.bp-traces-auto-fill').element).not.toBe(fill)

      vi.advanceTimersByTime(3000)
      const beforeClick = wrapper.get('.bp-traces-auto-fill').element
      await wrapper.get('[data-testid="traces-refresh"]').trigger('click')
      await flushPromises()
      expect(api.listBlueprintTraces).toHaveBeenCalledTimes(4)
      expect(wrapper.get('.bp-traces-auto-fill').element).not.toBe(beforeClick)
      vi.advanceTimersByTime(4000)
      await flushPromises()
      expect(api.listBlueprintTraces).toHaveBeenCalledTimes(4)
      vi.advanceTimersByTime(1000)
      await flushPromises()
      expect(api.listBlueprintTraces).toHaveBeenCalledTimes(5)

      await wrapper.get('[data-testid="trace-t1-5"]').trigger('click')
      await flushPromises()
      vi.advanceTimersByTime(15000)
      await flushPromises()
      expect(api.listBlueprintTraces).toHaveBeenCalledTimes(5)

      await wrapper.get('[data-testid="traces-back"]').trigger('click')
      await flushPromises()
      expect(api.listBlueprintTraces).toHaveBeenCalledTimes(6)
      vi.advanceTimersByTime(5000)
      await flushPromises()
      expect(api.listBlueprintTraces).toHaveBeenCalledTimes(7)

      wrapper.unmount()
      vi.advanceTimersByTime(5000)
      await flushPromises()
      expect(api.listBlueprintTraces).toHaveBeenCalledTimes(7)
    } finally {
      vi.useRealTimers()
    }
  })

  it('says when there are no temporary traces and when one has expired', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    api.listBlueprintTraces.mockResolvedValueOnce(res({ items: [], total: 0 }))
    const wrapper = await mountPage([])
    await wrapper.get('[data-testid="open-traces"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="traces-empty"]').text()).toContain('No temporary traces in the last 24 hours')

    api.listBlueprintTraces.mockResolvedValue(res({ items: [{ id: 't1-5', started_at: '2026-12-19T10:01:00Z', outcome: 'ended', recorded: false, kept_for: 'debug', edited: false, failed_node: null }], total: 1 }))
    vi.advanceTimersByTime(5000)
    await flushPromises()
    api.getBlueprintTrace.mockResolvedValue(failed(404, ''))
    await wrapper.get('[data-testid="trace-t1-5"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="trace-notice"]').text()).toContain('expired')
    expect(api.listBlueprintTraces).toHaveBeenCalledTimes(3)
    vi.useRealTimers()
  })

  describe('with a condition node', () => {
    const WITH_CONDITION: Graph = {
      schema: 2,
      nodes: [
        ...GRAPH.nodes!,
        { id: 'c1', kind: 'condition', name: 'money?', ref: 'c1', position: { x: 480, y: 160 }, config: { expr: 'true' } },
      ],
      edges: [...GRAPH.edges!, { id: 'e3', from: { node: 'k1', port: 'out' }, to: { node: 'c1', port: 'in' } }],
    }
    const D1 = { port: 'd1', node: 'k1', var: 'result', type: 'decision', from: 0, to: 2 }

    beforeEach(() => {
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
      api.getBlueprint.mockResolvedValue(res(detail({ graph: WITH_CONDITION, warnings: [] })))
      api.getBlueprintOptions.mockResolvedValue(res({ ...OPTIONS, node_kinds: PORT_OPTIONS.node_kinds }))
      api.checkBlueprintGraph.mockResolvedValue(res({ errors: [], warnings: [], ref_inputs: { c1: { inputs: [] } }, scope: {} }))
    })
    afterEach(() => vi.useRealTimers())

    async function checked() {
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()
    }

    it('adds the data input d1 once the check of d1.money.prob >= 0.5 comes back', async () => {
      const wrapper = await mountPage(['group.blueprints.manage'])
      await checked()
      expect(api.checkBlueprintGraph).toHaveBeenCalledTimes(1)
      expect(wrapper.get('[data-testid="pick-c1"]').attributes('data-inputs')).toBe('in')

      api.checkBlueprintGraph.mockResolvedValue(res({ errors: [], warnings: [], ref_inputs: { c1: { inputs: [D1] } }, scope: {} }))
      await wrapper.get('[data-testid="pick-c1"]').trigger('click')
      await wrapper.get('[data-testid="condition-expr"]').setValue('d1.money.prob >= 0.5')
      expect(wrapper.get('[data-testid="pick-c1"]').attributes('data-inputs')).toBe('in')
      await checked()
      expect(api.checkBlueprintGraph).toHaveBeenCalledTimes(2)
      const sent = api.checkBlueprintGraph.mock.calls[1][0]
      expect(sent.path).toEqual({ group_id: 12 })
      expect(sent.body.graph.nodes.find((n: { id: string }) => n.id === 'c1').config).toEqual({ expr: 'd1.money.prob >= 0.5' })
      expect(wrapper.get('[data-testid="pick-c1"]').attributes('data-inputs')).toBe('in,d1')
    })

    it('keeps the data inputs while the expression does not parse, and puts the check errors on the node', async () => {
      api.checkBlueprintGraph.mockResolvedValue(res({ errors: [], warnings: [], ref_inputs: { c1: { inputs: [D1] } }, scope: {} }))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await checked()
      expect(wrapper.get('[data-testid="pick-c1"]').attributes('data-inputs')).toBe('in,d1')

      api.checkBlueprintGraph.mockResolvedValue(
        res({
          errors: [{ location: 'nodes/c1/config/expr', code: 'expr_syntax', from: 0, to: 15 }],
          warnings: [{ location: 'nodes/k1', code: 'no_key' }],
          ref_inputs: {},
          scope: {},
        }),
      )
      await wrapper.get('[data-testid="pick-c1"]').trigger('click')
      await wrapper.get('[data-testid="condition-expr"]').setValue('d1.money.prob >=')
      await checked()
      expect(wrapper.get('[data-testid="pick-c1"]').attributes('data-inputs')).toBe('in,d1')
      expect(wrapper.get('[data-testid="condition-expr"]').attributes('aria-invalid')).toBe('true')
      expect(wrapper.find('[data-testid="open-issues"]').exists()).toBe(true)
    })

    it('adds a condition node after the decision node with the expression true', async () => {
      const wrapper = await mountPage(['group.blueprints.manage'])
      const palette = wrapper.findAll('[data-testid^="palette-"]').map((b) => b.attributes('data-testid'))
      expect(palette.indexOf('palette-condition')).toBe(palette.indexOf('palette-decision') + 1)
      await wrapper.get('[data-testid="palette-condition"]').trigger('click')
      const added = wrapper.findAll('[data-testid^="pick-"]').at(-1)!
      expect(added.text()).toBe('Condition node')
      expect((wrapper.get('[data-testid="condition-expr"]').element as HTMLTextAreaElement).value).toBe('true')
    })

    it('lists the problems of the live check where they belong, warnings on edges included', async () => {
      api.checkBlueprintGraph.mockResolvedValue(
        res({
          errors: [
            { location: 'nodes/c1/ports/d1', code: 'input_unconnected' },
            { location: 'nodes/c1/ref', code: 'ref_reserved' },
            { location: 'edges/e2', code: 'edge_type_mismatch', param: 'event,decision' },
          ],
          warnings: [{ location: 'edges/e1', code: 'maybe_nil' }],
          ref_inputs: { c1: { inputs: [D1] } },
          scope: {},
        }),
      )
      const wrapper = await mountPage(['group.blueprints.manage'])
      await checked()
      await wrapper.get('[data-testid="pick-c1"]').trigger('click')
      expect(wrapper.get('[data-testid="port-issues"]').text()).toContain('d1')
      expect(wrapper.get('[data-testid="port-issues"]').text()).toContain('Required, not connected')
      expect((wrapper.get('[data-testid="node-ref"]').element as HTMLInputElement).value).toBe('c1')
      expect(wrapper.get('[data-testid="node-ref"]').attributes('aria-invalid')).toBe('true')
      expect(wrapper.get('[data-testid="node-ref-issues"]').text()).not.toBe('')
      wrapper.getComponent(CanvasStub).vm.$emit('select', { node: null, edge: null })
      await flushPromises()
      await wrapper.get('[data-testid="open-issues"]').trigger('click')
      expect(wrapper.find('[data-testid="flagged-edge-e2"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="flagged-edge-warning-e1"]').exists()).toBe(true)
    })

    it('draws a maybe_nil warning on its data edge with the hint as hover text', async () => {
      api.checkBlueprintGraph.mockResolvedValue(
        res({ errors: [], warnings: [{ location: 'edges/e1', code: 'maybe_nil' }], ref_inputs: { c1: { inputs: [D1] } }, scope: {} }),
      )
      const wrapper = await mountPage(['group.blueprints.manage'])
      expect(wrapper.find('[data-testid^="edge-warning-"]').exists()).toBe(false)
      await checked()
      expect(wrapper.findAll('[data-testid^="edge-warning-"]').map((w) => w.attributes('data-testid'))).toEqual(['edge-warning-e1'])
      expect(wrapper.get('[data-testid="edge-warning-e1"]').text()).toBe('One execution path skips the node of this blueprint variable, so it may read nil')
      i18n.global.locale.value = 'zh-CN'
      await flushPromises()
      expect(wrapper.get('[data-testid="edge-warning-e1"]').text()).toBe('有一条执行路径不经过这个蓝图变量所在的节点，读到的可能是空')
    })

    it('replaces the live check result with the errors of a refused save', async () => {
      api.checkBlueprintGraph.mockResolvedValue(
        res({ errors: [{ location: 'nodes/c1/ref', code: 'ref_reserved' }], warnings: [], ref_inputs: {}, scope: {} }),
      )
      api.saveBlueprintVersion.mockResolvedValue(
        failed(422, 'graph_invalid', [{ location: 'nodes/c1/config/expr', message: 'expr_unknown_field', value: { from: 3, to: 7, param: 'mony' } }]),
      )
      const wrapper = await mountPage(['group.blueprints.manage'])
      await checked()
      await wrapper.get('[data-testid="pick-c1"]').trigger('click')
      expect(wrapper.find('[data-testid="node-ref-issues"]').exists()).toBe(true)
      await wrapper.get('[data-testid="condition-expr"]').setValue('d1.mony.prob >= 0.5')
      api.checkBlueprintGraph.mockReturnValue(new Promise(() => {}))
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="node-ref-issues"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="condition-expr"]').attributes('aria-invalid')).toBe('true')
    })

    it('shows expression errors and warnings under the expression with the part they are about', async () => {
      api.getBlueprint.mockResolvedValue(
        res(detail({ graph: { ...WITH_CONDITION, nodes: WITH_CONDITION.nodes!.map((n) => (n.id === 'c1' ? ({ ...n, config: { expr: 'd1.mony.prob >= 50' } } as typeof n) : n)) }, warnings: [] })),
      )
      api.checkBlueprintGraph.mockResolvedValue(
        res({
          errors: [{ location: 'nodes/c1/config/expr', code: 'expr_unknown_field', from: 3, to: 7, param: 'mony' }],
          warnings: [{ location: 'nodes/c1/config/expr', code: 'expr_out_of_range', from: 16, to: 18 }],
          ref_inputs: { c1: { inputs: [D1] } },
          scope: {},
        }),
      )
      const wrapper = await mountPage(['group.blueprints.manage'])
      await checked()
      await wrapper.get('[data-testid="pick-c1"]').trigger('click')
      const errors = wrapper.get('[data-testid="condition-expr-issues"]')
      expect(errors.text()).toContain('There is no field mony')
      expect(errors.get('[data-testid="issue-slice"]').text()).toBe('mony')
      expect(wrapper.get('[data-testid="condition-expr-warnings"]').text()).toContain('outside that range')
      expect(wrapper.get('[data-testid="condition-expr-warnings"]').text()).toContain('50')
      expect(wrapper.find('[data-testid="inspector-warnings"]').exists()).toBe(false)
    })

    it('hands the scope of the live check to the expression input', async () => {
      const scope = { d1: { kind: 'struct', fields: { money: { kind: 'struct', fields: { prob: { kind: 'number' } } } } } }
      api.checkBlueprintGraph.mockResolvedValue(res({ errors: [], warnings: [], ref_inputs: { c1: { inputs: [] } }, scope }))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await wrapper.get('[data-testid="pick-c1"]').trigger('click')
      expect(JSON.parse(wrapper.get('[data-testid="condition-expr"]').attributes('data-scope')!)).toEqual({})
      await checked()
      expect(JSON.parse(wrapper.get('[data-testid="condition-expr"]').attributes('data-scope')!)).toEqual(scope)
    })

    it('renames d1 used by two condition nodes, keeps both data edges and saves the renamed graph', async () => {
      const TWO: Graph = {
        schema: 2,
        nodes: [
          ...GRAPH.nodes!,
          { id: 'c1', kind: 'condition', name: 'money?', ref: 'c1', position: { x: 480, y: 160 }, config: { expr: 'd1.money.prob >= 0.5' } },
          { id: 'c2', kind: 'condition', name: 'sure?', ref: 'c2', position: { x: 480, y: 320 }, config: { expr: 'd1 != nil and d1.d1x.answer == "d1"' } },
        ],
        edges: [
          ...GRAPH.edges!,
          { id: 'e3', from: { node: 'k1', port: 'out' }, to: { node: 'c1', port: 'in' } },
          { id: 'e4', from: { node: 'k1', port: 'result' }, to: { node: 'c1', port: 'd1' } },
          { id: 'e5', from: { node: 'k1', port: 'result' }, to: { node: 'c2', port: 'd1' } },
        ],
      }
      api.getBlueprint.mockResolvedValue(res(detail({ graph: TWO, warnings: [] })))
      api.checkBlueprintGraph.mockResolvedValue(res({ errors: [], warnings: [], ref_inputs: { c1: { inputs: [D1] }, c2: { inputs: [D1] } }, scope: {} }))
      api.saveBlueprintVersion.mockResolvedValue(res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }, 201))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await checked()
      expect(wrapper.get('[data-testid="pick-c1"]').attributes('data-inputs')).toBe('in,d1')

      api.checkBlueprintGraph.mockReturnValue(new Promise(() => {}))
      await wrapper.get('[data-testid="pick-k1"]').trigger('click')
      const ref = wrapper.get('[data-testid="node-ref"]')
      expect(ref.attributes('maxlength')).toBe('32')
      for (const typed of ['', 'j', 'je', 'jev']) {
        ;(ref.element as HTMLInputElement).value = typed
        await ref.trigger('input')
      }
      await ref.trigger('change')
      expect(wrapper.get('[data-testid="pick-c1"]').attributes('data-inputs')).toBe('in,jev')
      expect(wrapper.get('[data-testid="pick-c2"]').attributes('data-inputs')).toBe('in,jev')

      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      const graph = api.saveBlueprintVersion.mock.calls[0][0].body.graph as Graph
      const node = (id: string) => graph.nodes!.find((n) => n.id === id)!
      expect(node('k1').ref).toBe('jev')
      expect(node('c1').config).toEqual({ expr: 'jev.money.prob >= 0.5' })
      expect(node('c2').config).toEqual({ expr: 'jev != nil and jev.d1x.answer == "d1"' })
      expect(graph.edges!.map((e) => `${e.id} ${e.from.node}.${e.from.port}->${e.to.node}.${e.to.port}`)).toEqual([
        'e1 src.out->k1.in',
        'e2 src.message->k1.event',
        'e3 k1.out->c1.in',
        'e4 k1.result->c1.jev',
        'e5 k1.result->c2.jev',
      ])
    })

    it('saves the graph as it is right after the expression changed, without waiting for the check', async () => {
      api.saveBlueprintVersion.mockResolvedValue(res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }, 201))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await checked()
      const calls = api.checkBlueprintGraph.mock.calls.length
      api.checkBlueprintGraph.mockReturnValue(new Promise(() => {}))
      await wrapper.get('[data-testid="pick-c1"]').trigger('click')
      await wrapper.get('[data-testid="condition-expr"]').setValue('d1.money.prob >= 0.7')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(api.checkBlueprintGraph.mock.calls.length).toBe(calls)
      expect(api.saveBlueprintVersion).toHaveBeenCalledTimes(1)
      const graph = api.saveBlueprintVersion.mock.calls[0][0].body.graph as Graph
      expect(graph.nodes!.find((n) => n.id === 'c1')!.config).toEqual({ expr: 'd1.money.prob >= 0.7' })
    })

    it('does not check an old version opened read-only from the history', async () => {
      api.getBlueprintVersion.mockResolvedValue(res({ version: 2, saved_by: SAVER, saved_at: '2026-12-19T10:01:00Z', graph: WITH_CONDITION }))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await checked()
      const calls = api.checkBlueprintGraph.mock.calls.length
      await wrapper.get('[data-testid="open-history"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="view-2"]').trigger('click')
      await flushPromises()
      await checked()
      await wrapper.get('[data-testid="pick-c1"]').trigger('click')
      expect(wrapper.get('[data-testid="condition-expr"]').attributes('disabled')).toBeDefined()
      expect(wrapper.get('[data-testid="node-ref"]').attributes('disabled')).toBeDefined()
      await checked()
      expect(api.checkBlueprintGraph.mock.calls.length).toBe(calls)
    })

    it('does not check a read-only blueprint', async () => {
      await mountPage([])
      await checked()
      expect(api.checkBlueprintGraph).not.toHaveBeenCalled()
    })
  })

  describe('with KV nodes', () => {
    const KEY = 'warn:{{ src.sender.name }}'
    const WITH_KV: Graph = {
      schema: 2,
      nodes: [...GRAPH.nodes!, { id: 'w1', kind: 'kv_write', name: 'count', ref: 'kvdb1', position: { x: 480, y: 160 }, config: { op: 'incr', key: KEY, amount: '1', max_wait: 10 } }],
      edges: [...GRAPH.edges!, { id: 'e3', from: { node: 'k1', port: 'out' }, to: { node: 'w1', port: 'in' } }],
    }
    const SENDER = { port: 'src.sender', node: 'src', var: 'sender', type: 'participant', from: 10, to: 23 }

    beforeEach(() => {
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
      api.checkBlueprintGraph.mockResolvedValue(res({ errors: [], warnings: [], ref_inputs: {}, scope: {} }))
    })
    afterEach(() => vi.useRealTimers())

    async function checked() {
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()
    }

    it('lists both KV nodes under Data and adds them as kvdb1 and kvdb2 with an empty key and a 10 second wait', async () => {
      api.saveBlueprintVersion.mockResolvedValue(res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }, 201))
      const wrapper = await mountPage(['group.blueprints.manage'])
      const groups = wrapper.findAll('.bp-palette-group')
      expect(groups.map((g) => g.get('h3').text())).toContain('Data')
      const data = groups.find((g) => g.get('h3').text() === 'Data')!
      expect(data.findAll('[data-testid^="palette-"]').map((b) => b.attributes('data-testid'))).toEqual(['palette-kv_read', 'palette-kv_write'])
      expect(data.get('[data-testid="palette-kv_read"]').classes()).toContain('cat-data')
      await wrapper.get('[data-testid="palette-kv_read"]').trigger('click')
      await wrapper.get('[data-testid="palette-kv_write"]').trigger('click')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      const graph = api.saveBlueprintVersion.mock.calls[0][0].body.graph as Graph
      const added = graph.nodes!.filter((n) => n.kind === 'kv_read' || n.kind === 'kv_write')
      expect(added.map((n) => [n.kind, n.ref, n.name])).toEqual([
        ['kv_read', 'kvdb1', 'Read KV'],
        ['kv_write', 'kvdb2', 'Write KV'],
      ])
      expect(added[0].config).toEqual({ op: 'get', key: '', max_wait: 10 })
      expect(added[1].config).toEqual({ op: 'set', key: '', value: '', if: 'always', expiry: 'clear', max_wait: 10 })
    })

    it('opens the KV inspector and puts the key errors and warnings in the form, not in the summary', async () => {
      api.getBlueprint.mockResolvedValue(res(detail({ graph: WITH_KV, warnings: [] })))
      api.checkBlueprintGraph.mockResolvedValue(
        res({
          errors: [{ location: 'nodes/w1/config/key', code: 'kv_key_invalid', from: 0, to: KEY.length }],
          warnings: [
            { location: 'nodes/w1/config/op', code: 'group_kv_disabled' },
            { location: 'nodes/w1/config/key', code: 'kv_key_free_text' },
          ],
          ref_inputs: { w1: { inputs: [SENDER] } },
          scope: {},
        }),
      )
      const wrapper = await mountPage(['group.blueprints.manage'])
      await checked()
      expect(wrapper.get('[data-testid="pick-w1"]').attributes('data-inputs')).toBe('in,src.sender')
      await wrapper.get('[data-testid="pick-w1"]').trigger('click')
      expect((wrapper.get('[data-testid="kv-op"]').element as HTMLSelectElement).value).toBe('incr')
      expect(wrapper.get('[data-testid="kv-key-issues"]').text()).toContain('Invalid key name')
      expect(wrapper.get('[data-testid="kv-key-warnings"]').text()).toContain('free text')
      expect(wrapper.get('[data-testid="kv-warnings"]').text()).toContain('group KV store is not available')
      expect(wrapper.find('[data-testid="inspector-warnings"]').exists()).toBe(false)
    })
  })

  it('refreshes the debug time left every minute', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'Date'] })
    try {
      vi.setSystemTime(Date.parse('2026-12-19T10:00:00Z'))
      api.getBlueprint.mockResolvedValue(res(detail({ debug_until: '2026-12-19T12:00:00Z' })))
      const wrapper = await mountPage(['group.blueprints.manage'])
      expect(wrapper.get('[data-testid="debug-badge"]').text()).toBe('Debug mode · 2h 0m left')
      await wrapper.get('[data-testid="open-settings"]').trigger('click')
      expect(wrapper.get('[data-testid="debug-left"]').text()).toBe('2h 0m left')
      vi.advanceTimersByTime(61_000)
      await flushPromises()
      expect(wrapper.get('[data-testid="debug-left"]').text()).toBe('1h 59m left')
    } finally {
      vi.useRealTimers()
    }
  })

  describe('dry run', () => {
    const DRY_TRACE = {
      v: 3,
      id: 'dry-ab12-5',
      task_id: 'dry-ab12',
      group_id: 12,
      blueprint_id: 5,
      blueprint_name: 'ad-check',
      version_id: 31,
      version: 3,
      event: 'message',
      trigger: 'dry_run',
      edited: false,
      edit_date: null,
      started_at: '2026-12-19T10:00:00Z',
      duration_ms: 120,
      outcome: 'ended',
      stopped_folder: false,
      recorded: null,
      labels: [],
      snapshot: { v: 1, event: 'message', chat: { id: -100123, type: 'supergroup' } },
      facts: {},
      profiles: [],
      steps: [
        { node_id: 'src', kind: 'event_source', name: '消息源', started_at: '', duration_ms: 0, status: 'ok', port: 'out' },
        { node_id: 'k1', kind: 'decision', name: 'money', started_at: '', duration_ms: 100, status: 'failed', port: null, error: { category: 'upstream', reason: 'timeout' } },
      ],
    }

    function deferred<T>() {
      let resolve!: (v: T) => void
      const promise = new Promise<T>((r) => (resolve = r))
      return { promise, resolve }
    }

    async function dryRun(wrapper: Awaited<ReturnType<typeof mountPage>>) {
      await wrapper.get('[data-testid="open-dry-run"]').trigger('click')
      await wrapper.get('[data-testid="dry-dialog-run"]').trigger('click')
      await flushPromises()
    }

    it('is not offered without group.blueprints.manage', async () => {
      const wrapper = await mountPage([])
      expect(wrapper.find('[data-testid="open-dry-run"]').exists()).toBe(false)
    })

    it('dry runs the unsaved graph and marks the walked nodes and lines on the canvas', async () => {
      api.runBlueprintDryRun.mockResolvedValue(res({ trace: DRY_TRACE }))
      const wrapper = await mountPage(['group.blueprints.manage'])
      expect(wrapper.get('[data-testid="open-dry-run"]').text()).toBe('Dry run')
      expect(wrapper.get('[data-testid="canvas"]').attributes('data-walked-nodes')).toBeUndefined()
      await rename(wrapper, 'r1', 'ads')
      await wrapper.get('[data-testid="open-dry-run"]').trigger('click')
      expect(wrapper.get('[data-testid="dry-dialog"]').attributes('data-event')).toBe('message')
      await wrapper.get('[data-testid="dry-dialog-run"]').trigger('click')
      await flushPromises()
      const call = api.runBlueprintDryRun.mock.calls[0][0]
      expect(call.path).toEqual({ group_id: 12, blueprint_id: 5 })
      expect(call.body.sample).toEqual({ record_id: 77 })
      expect(call.body.images).toBeUndefined()
      expect(call.body.graph.nodes.find((n: { id: string }) => n.id === 'r1').name).toBe('ads')
      const canvas = wrapper.get('[data-testid="canvas"]')
      expect(canvas.attributes('data-walked-nodes')).toBe('src:1,k1:2!')
      expect(canvas.attributes('data-walked-edges')).toBe('e1')
      expect(wrapper.find('[data-testid="dry-dialog"]').exists()).toBe(false)
      const drawer = wrapper.get('[data-testid="dry-run-drawer"]')
      expect(drawer.text()).toContain('Dry run')
      expect(drawer.text()).toContain('no action node was carried out')
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Unsaved')
    })

    it('finds the node of a step on the canvas', async () => {
      api.runBlueprintDryRun.mockResolvedValue(res({ trace: DRY_TRACE }))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await dryRun(wrapper)
      canvasApi.keepVisible.mockReset()
      await wrapper.get('[data-testid="dry-run-drawer"] [data-testid="step-1"] .tv-step-title').trigger('focus')
      expect(canvasApi.keepVisible).toHaveBeenCalledWith('k1', expect.any(Number))
    })

    it('keeps the marks when a node is only moved', async () => {
      api.runBlueprintDryRun.mockResolvedValue(res({ trace: DRY_TRACE }))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await dryRun(wrapper)
      await move(wrapper, 'k1', { x: 300, y: 40 })
      expect(wrapper.get('[data-testid="canvas"]').attributes('data-walked-nodes')).toBe('src:1,k1:2!')
      expect(wrapper.find('[data-testid="dry-run-stale"]').exists()).toBe(false)
    })

    it('keeps the result once the graph changes, takes the marks off the canvas and says it is out of date', async () => {
      api.runBlueprintDryRun.mockResolvedValue(res({ trace: DRY_TRACE }))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await dryRun(wrapper)
      expect(wrapper.find('[data-testid="dry-run-drawer"]').exists()).toBe(true)
      await rename(wrapper, 'k1', 'money2')
      expect(wrapper.get('[data-testid="canvas"]').attributes('data-walked-nodes')).toBeUndefined()
      expect(wrapper.get('[data-testid="canvas"]').attributes('data-walked-edges')).toBeUndefined()
      expect(wrapper.find('[data-testid="dry-run-drawer"]').exists()).toBe(true)
      expect(wrapper.get('[data-testid="dry-run-stale"]').text()).toBe('Out of date')
    })

    it('reopens the result and clears the marks from the toolbar', async () => {
      api.runBlueprintDryRun.mockResolvedValue(res({ trace: DRY_TRACE }))
      const wrapper = await mountPage(['group.blueprints.manage'])
      expect(wrapper.find('[data-testid="dry-run-result"]').exists()).toBe(false)
      await dryRun(wrapper)
      await wrapper.get('[data-testid="dry-run-clear"]').trigger('click')
      expect(wrapper.find('[data-testid="dry-run-result"]').exists()).toBe(false)

      await dryRun(wrapper)
      wrapper.getComponent({ name: 'DryRunDrawer' }).vm.$emit('update:show', false)
      await flushPromises()
      expect(wrapper.find('[data-testid="dry-run-drawer"]').exists()).toBe(false)
      await wrapper.get('[data-testid="dry-run-result"]').trigger('click')
      expect(wrapper.find('[data-testid="dry-run-drawer"]').exists()).toBe(true)
      await wrapper.get('[data-testid="dry-run-clear-marks"]').trigger('click')
      expect(wrapper.get('[data-testid="canvas"]').attributes('data-walked-nodes')).toBeUndefined()
      expect(wrapper.find('[data-testid="dry-run-result"]').exists()).toBe(false)
    })

    it('shows it is running, lets the dialog close without cancelling, and drops a result for a graph that has changed since', async () => {
      const pending = deferred<ReturnType<typeof res>>()
      api.runBlueprintDryRun.mockReturnValue(pending.promise)
      const wrapper = await mountPage(['group.blueprints.manage'])
      await wrapper.get('[data-testid="open-dry-run"]').trigger('click')
      await wrapper.get('[data-testid="dry-dialog-run"]').trigger('click')
      expect(wrapper.get('[data-testid="open-dry-run"]').text()).toBe('Dry run in progress')
      expect(wrapper.get('[data-testid="dry-dialog"]').attributes('data-running')).toBe('true')
      await wrapper.get('[data-testid="dry-dialog-close"]').trigger('click')
      expect(wrapper.find('[data-testid="dry-dialog"]').exists()).toBe(false)
      await rename(wrapper, 'r1', 'ads')
      pending.resolve(res({ trace: DRY_TRACE }))
      await flushPromises()
      expect(api.runBlueprintDryRun).toHaveBeenCalledTimes(1)
      expect(wrapper.get('[data-testid="canvas"]').attributes('data-walked-nodes')).toBeUndefined()
      expect(wrapper.find('[data-testid="dry-run-drawer"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain('The graph changed during the dry run')
      expect(wrapper.get('[data-testid="open-dry-run"]').text()).toBe('Dry run')
    })

    it('keeps a result that comes back after the dialog was closed', async () => {
      const pending = deferred<ReturnType<typeof res>>()
      api.runBlueprintDryRun.mockReturnValue(pending.promise)
      const wrapper = await mountPage(['group.blueprints.manage'])
      await wrapper.get('[data-testid="open-dry-run"]').trigger('click')
      await wrapper.get('[data-testid="dry-dialog-run"]').trigger('click')
      await wrapper.get('[data-testid="dry-dialog-close"]').trigger('click')
      pending.resolve(res({ trace: DRY_TRACE }))
      await flushPromises()
      expect(wrapper.get('[data-testid="canvas"]').attributes('data-walked-nodes')).toBe('src:1,k1:2!')
    })

    it('locates graph errors like a refused save', async () => {
      api.runBlueprintDryRun.mockResolvedValue(failed(422, 'graph_invalid', [{ location: 'nodes/k1/config/questions/0/instructions', message: 'required' }]))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await dryRun(wrapper)
      expect(wrapper.find('[data-testid="dry-dialog"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain('1 error')
      expect(wrapper.get('[data-testid="inspector-k1"]').get('[data-testid="question-0"]').text()).toContain('Required')
    })

    it('says when the sample is a different event kind', async () => {
      api.runBlueprintDryRun.mockResolvedValue(failed(422, 'sample_event_mismatch'))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await dryRun(wrapper)
      expect(wrapper.get('[data-testid="dry-dialog-error"]').text()).toBe('The sample is a different event kind from the blueprint.')
      expect(wrapper.get('[data-testid="dry-dialog-fields"]').text()).toBe('[]')
    })

    it('says when the sample is gone and refreshes the lists', async () => {
      api.runBlueprintDryRun.mockResolvedValue(failed(404, 'sample_not_found'))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await dryRun(wrapper)
      expect(wrapper.get('[data-testid="dry-dialog-error"]').text()).toBe('This sample is gone; the list has been refreshed.')
      expect(dryDialogApi.refresh).toHaveBeenCalled()
    })

    it('puts a refused form on its fields', async () => {
      api.runBlueprintDryRun.mockResolvedValue(failed(422, 'sample_invalid', [{ location: 'body.sample.form.sender.name', message: 'required' }]))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await dryRun(wrapper)
      expect(wrapper.get('[data-testid="dry-dialog-error"]').text()).toContain('not valid')
      expect(JSON.parse(wrapper.get('[data-testid="dry-dialog-fields"]').text())).toEqual([{ location: 'body.sample.form.sender.name', message: 'required' }])
    })

    it('says how long to wait when dry runs are too frequent', async () => {
      api.runBlueprintDryRun.mockResolvedValue({
        data: undefined,
        error: { status: 429 },
        response: new Response(null, { status: 429, headers: { 'X-Madoumaki-Reason': 'dry_run_rate_limited', 'Retry-After': '37' } }),
      })
      const wrapper = await mountPage(['group.blueprints.manage'])
      await dryRun(wrapper)
      expect(wrapper.get('[data-testid="dry-dialog-error"]').text()).toBe('Too many dry runs. Try again in 37 s.')
    })

    it('says in Chinese how long to wait when the dialog was closed meanwhile', async () => {
      i18n.global.locale.value = 'zh-CN'
      const pending = deferred<unknown>()
      api.runBlueprintDryRun.mockReturnValue(pending.promise)
      const wrapper = await mountPage(['group.blueprints.manage'])
      await wrapper.get('[data-testid="open-dry-run"]').trigger('click')
      await wrapper.get('[data-testid="dry-dialog-run"]').trigger('click')
      await wrapper.get('[data-testid="dry-dialog-close"]').trigger('click')
      pending.resolve({
        data: undefined,
        error: { status: 429 },
        response: new Response(null, { status: 429, headers: { 'X-Madoumaki-Reason': 'dry_run_rate_limited', 'Retry-After': '5' } }),
      })
      await flushPromises()
      expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain('试跑太频繁，5 秒后再试。')
    })

    it('says when dry runs are not available right now', async () => {
      api.runBlueprintDryRun.mockResolvedValue(failed(503, 'dry_run_unavailable'))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await dryRun(wrapper)
      expect(wrapper.get('[data-testid="dry-dialog-error"]').text()).toBe('Dry runs are not available right now. Try again later.')
    })

    it('says when the uploaded images are too large', async () => {
      api.runBlueprintDryRun.mockResolvedValue(failed(413, ''))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await dryRun(wrapper)
      expect(wrapper.get('[data-testid="dry-dialog-error"]').text()).toBe('The uploaded images are too large.')
    })
  })

  describe('download', () => {
    const FILE = {
      format: 'madoumaki.blueprints',
      version: 1,
      blueprints: [{ name: 'ad-check', description: 'Deletes ads', on_failure: 'continue', graph: GRAPH }],
    }

    it('downloads the saved blueprint as a file, also without group.blueprints.manage', async () => {
      api.exportBlueprint.mockResolvedValue(res(FILE))
      const wrapper = await mountPage([])
      await wrapper.get('[data-testid="download"]').trigger('click')
      await flushPromises()
      expect(api.exportBlueprint).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 } })
      expect(download.saveJson).toHaveBeenCalledWith('ad-check', FILE)
      expect(toast.warning).not.toHaveBeenCalled()
    })

    it('says the file is the saved version when there are unsaved changes, and downloads anyway', async () => {
      api.exportBlueprint.mockResolvedValue(res(FILE))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await rename(wrapper, 'r1', 'ads')
      await wrapper.get('[data-testid="download"]').trigger('click')
      await flushPromises()
      expect(toast.warning).toHaveBeenCalledWith('The download is the saved version, without the unsaved changes')
      expect(download.saveJson).toHaveBeenCalledWith('ad-check', FILE)
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Unsaved')
    })

    it('shows the usual failure notice when the download fails', async () => {
      api.exportBlueprint.mockResolvedValueOnce(failed(500, ''))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await wrapper.get('[data-testid="download"]').trigger('click')
      await flushPromises()
      expect(download.saveJson).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain('Download failed')

      api.exportBlueprint.mockResolvedValueOnce(failed(404, ''))
      await wrapper.get('[data-testid="download"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain(i18n.global.t('blueprints.reason.gone'))
    })
  })

  describe('node description', () => {
    const DESCRIBED: Graph = { ...GRAPH, nodes: GRAPH.nodes!.map((n) => (n.id === 'k1' ? { ...n, description: '看有没有谈钱' } : n)) }
    const saved = () => res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }, 201)

    it('edits the description right after the name, counted against the limit from the options', async () => {
      api.getBlueprintOptions.mockResolvedValue(res({ ...OPTIONS, limits: { ...OPTIONS.limits, node_description: 64 } }))
      api.saveBlueprintVersion.mockResolvedValue(saved())
      const wrapper = await mountPage(['group.blueprints.manage'])
      await wrapper.get('[data-testid="pick-k1"]').trigger('click')
      const fields = wrapper.get('[data-testid="inspector-k1"]').findAll('input').map((i) => i.attributes('data-testid'))
      expect(fields.indexOf('node-description')).toBe(fields.indexOf('node-name') + 1)
      const input = wrapper.get('[data-testid="node-description"]')
      expect(input.attributes('maxlength')).toBe('64')
      expect((input.element as HTMLInputElement).value).toBe('')
      expect(wrapper.get('[data-testid="node-description-count"]').text()).toBe('0 / 64')
      await input.setValue('看有没有谈钱')
      expect(wrapper.get('[data-testid="node-description-count"]').text()).toBe('6 / 64')
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Unsaved')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      const graph = api.saveBlueprintVersion.mock.calls[0][0].body.graph as Graph
      expect(graph.nodes!.find((n) => n.id === 'k1')!.description).toBe('看有没有谈钱')
      expect(graph.nodes!.filter((n) => 'description' in n).map((n) => n.id)).toEqual(['k1'])
    })

    it('leaves the key out once the description is cleared', async () => {
      api.getBlueprint.mockResolvedValue(res(detail({ graph: DESCRIBED })))
      api.saveBlueprintVersion.mockResolvedValue(saved())
      const wrapper = await mountPage(['group.blueprints.manage'])
      await wrapper.get('[data-testid="pick-k1"]').trigger('click')
      expect((wrapper.get('[data-testid="node-description"]').element as HTMLInputElement).value).toBe('看有没有谈钱')
      await wrapper.get('[data-testid="node-description"]').setValue('')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      const graph = api.saveBlueprintVersion.mock.calls[0][0].body.graph as Graph
      expect(graph.nodes!.some((n) => 'description' in n)).toBe(false)
    })

    it('puts the structural errors at nodes/<id>/description on the description field', async () => {
      api.saveBlueprintVersion.mockResolvedValueOnce(failed(422, 'graph_invalid', [{ location: 'nodes/k1/description', message: 'too_long' }]))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await rename(wrapper, 'k1', 'money2')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="node-description"]').attributes('aria-invalid')).toBe('true')
      expect(wrapper.get('[data-testid="node-name"]').attributes('aria-invalid')).toBe('false')
      expect(wrapper.get('[data-testid="node-description-issues"]').text()).toBe('Longer than 120 characters')

      api.saveBlueprintVersion.mockResolvedValueOnce(failed(422, 'graph_invalid', [{ location: 'nodes/k1/description', message: 'invalid_chars' }]))
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="node-description-issues"]').text()).toBe('No line breaks, tabs or other control characters')
    })

    it('shows the description but does not let it change without group.blueprints.manage', async () => {
      api.getBlueprint.mockResolvedValue(res(detail({ graph: DESCRIBED })))
      const wrapper = await mountPage([])
      await wrapper.get('[data-testid="pick-k1"]').trigger('click')
      const input = wrapper.get('[data-testid="node-description"]')
      expect((input.element as HTMLInputElement).value).toBe('看有没有谈钱')
      expect(input.attributes('disabled')).toBeDefined()
    })

    it('does not count an opened graph as unsaved, with or without descriptions', async () => {
      for (const graph of [GRAPH, DESCRIBED]) {
        api.getBlueprint.mockResolvedValue(res(detail({ graph })))
        const wrapper = await mountPage(['group.blueprints.manage'])
        expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Applied')
        expect(wrapper.get('[data-testid="save"]').attributes('disabled')).toBeDefined()
        wrapper.unmount()
      }
    })
  })

  describe('import mode', () => {
    const SOURCE = GRAPH.nodes![0]
    const graphOf = (name: string): Graph => ({ schema: 2, nodes: [{ ...SOURCE, name: `${name} source` }], edges: [] })
    const item = (name: string, over: Record<string, unknown> = {}) => ({ name, description: '', on_failure: 'continue' as const, graph: graphOf(name), ...over })
    const FILE = {
      format: 'madoumaki.blueprints' as const,
      version: 1 as const,
      folder: { name: 'Anti-Spam' },
      blueprints: [item('ad-check', { description: 'Deletes ads', on_failure: 'stop' }), item('links'), item('ad-check')],
    }
    const LAYOUT = {
      blueprint_count: 2,
      blueprint_limit: 10,
      blueprint_limit_custom: false,
      folder_count: 2,
      folder_limit: 20,
      folders: [
        { id: 7, name: '默认', enabled: true, is_default: true, blueprints: [{ id: 5, name: 'ad-check', description: '', event: 'message', enabled: true, debug_until: null, on_failure: 'continue', current_version: 3, updated_at: '' }] },
        { id: 9, name: 'Anti-Spam', enabled: true, is_default: false, blueprints: [] },
      ],
    }
    const checked = (over: Record<string, unknown> = {}) => res({ errors: [], warnings: [], ref_inputs: {}, scope: {}, ...over })
    const createdAs = (id: number, name: string) => res(detail({ id, name, enabled: false }), 201)
    const Blueprints = defineComponent({ render: () => h('div', { 'data-testid': 'blueprints-page' }, 'blueprints') })

    async function mountImport(actions = ['group.blueprints.manage']) {
      const router = createRouter({
        history: createMemoryHistory(),
        routes: [
          { path: '/groups/:groupId/blueprints', name: 'groupBlueprints', component: Blueprints },
          { path: '/groups/:groupId/blueprints/import', name: 'blueprintImport', component: BlueprintEditorPage },
          { path: '/groups/:groupId/blueprints/:blueprintId', name: 'blueprintEditor', component: BlueprintEditorPage },
          { path: '/elsewhere', component: { render: () => h('div', 'elsewhere') } },
        ],
      })
      await router.push('/groups/12/blueprints/import')
      const wrapper = mount(defineComponent({ render: () => h(RouterView) }), {
        global: {
          plugins: [i18n, router],
          stubs: { BlueprintCanvas: CanvasStub, TraceView: TraceStub, ExprInput: ExprStub, DryRunDialog: DryDialogStub, NDrawer: Show, Drawer: Show, NDrawerContent: Pass, DrawerContent: Pass },
          provide: { [groupKey as symbol]: { group: ref(group(actions)), setGroup: vi.fn(), reload: vi.fn() } },
        },
      })
      await flushPromises()
      return { wrapper, router }
    }

    const names = (w: Awaited<ReturnType<typeof mountImport>>['wrapper']) => w.findAll('[data-testid^="pick-"]').map((b) => b.text())

    beforeEach(() => {
      api.listBlueprints.mockResolvedValue(res(LAYOUT))
      api.checkBlueprintGraph.mockResolvedValue(checked())
      startImport(12, FILE, { id: 9, name: 'Anti-Spam' })
    })
    afterEach(() => { abandonImport(); })

    it('shows the progress and a name box filled from the file, with a suffix when the name is taken', async () => {
      api.createBlueprint.mockResolvedValue(createdAs(21, 'ad-check (2)'))
      const { wrapper } = await mountImport()
      expect(api.getBlueprint).not.toHaveBeenCalled()
      expect(api.listBlueprints).toHaveBeenCalledWith({ path: { group_id: 12 } })
      expect(wrapper.get('[data-testid="import-progress"]').text()).toBe('Import 1 / 3: ad-check')
      const name = wrapper.get('[data-testid="import-name"]')
      expect((name.element as HTMLInputElement).value).toBe('ad-check (2)')
      expect(names(wrapper)).toEqual(['ad-check source'])
      await wrapper.get('[data-testid="import-create"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="import-progress"]').text()).toBe('Import 2 / 3: links')
      expect((wrapper.get('[data-testid="import-name"]').element as HTMLInputElement).value).toBe('links')
      await wrapper.get('[data-testid="import-skip"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="import-progress"]').text()).toBe('Import 3 / 3: ad-check')
      expect((wrapper.get('[data-testid="import-name"]').element as HTMLInputElement).value).toBe('ad-check (3)')
    })

    it('leaves out everything that belongs to a saved blueprint', async () => {
      const { wrapper } = await mountImport()
      for (const id of ['version-strip', 'open-history', 'open-traces', 'open-dry-run', 'download', 'save', 'disabled-badge', 'debug-badge']) {
        expect(wrapper.find(`[data-testid="${id}"]`).exists()).toBe(false)
      }
      await wrapper.get('[data-testid="open-settings"]').trigger('click')
      const settings = wrapper.get('[data-testid="settings"]')
      expect(settings.find('[data-testid="description-input"]').exists()).toBe(true)
      expect(settings.find('[data-testid="on-failure"]').exists()).toBe(true)
      for (const id of ['toggle-enabled', 'toggle-debug', 'description-save']) expect(settings.find(`[data-testid="${id}"]`).exists()).toBe(false)
      expect((settings.get('[data-testid="description-input"]').element as HTMLInputElement).value).toBe('Deletes ads')
      expect((settings.get('[data-testid="on-failure"]').element as HTMLSelectElement).value).toBe('stop')
      expect(api.updateBlueprint).not.toHaveBeenCalled()
    })

    it('cannot create while the check is out or found structural errors, but can with only notices', async () => {
      api.checkBlueprintGraph.mockReturnValueOnce(new Promise(() => {}))
      let { wrapper } = await mountImport()
      expect(wrapper.get('[data-testid="import-create"]').attributes('disabled')).toBeDefined()
      expect(wrapper.get('[data-testid="import-skip"]').attributes('disabled')).toBeUndefined()
      wrapper.unmount()

      expect(activeImport(12)).toBeNull()
      startImport(12, FILE, { id: 9, name: 'Anti-Spam' })
      api.checkBlueprintGraph.mockResolvedValueOnce(checked({ errors: [{ location: 'nodes/src/config/event', code: 'required' }] }))
      ;({ wrapper } = await mountImport())
      expect(wrapper.get('[data-testid="import-create"]').attributes('disabled')).toBeDefined()
      wrapper.unmount()

      startImport(12, FILE, { id: 9, name: 'Anti-Spam' })
      api.checkBlueprintGraph.mockResolvedValueOnce(checked({ warnings: [{ location: 'nodes/src', code: 'no_key' }] }))
      ;({ wrapper } = await mountImport())
      expect(wrapper.get('[data-testid="import-create"]').attributes('disabled')).toBeUndefined()
    })

    it('creates, skips and creates in the order of the file, then goes back to the blueprints page', async () => {
      api.createBlueprint.mockResolvedValueOnce(createdAs(21, 'mine')).mockResolvedValueOnce(createdAs(22, 'ad-check (2)'))
      const { wrapper, router } = await mountImport()
      await wrapper.get('[data-testid="import-name"]').setValue('mine')
      await wrapper.get('[data-testid="open-settings"]').trigger('click')
      await wrapper.get('[data-testid="description-input"]').setValue('Mine now')
      await wrapper.get('[data-testid="import-create"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="import-skip"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="import-create"]').trigger('click')
      await flushPromises()
      expect(api.createBlueprint).toHaveBeenCalledTimes(2)
      const [first, second] = api.createBlueprint.mock.calls.map((c) => c[0])
      expect(first).toEqual({ path: { group_id: 12 }, body: { name: 'mine', description: 'Mine now', on_failure: 'stop', folder_id: 9, graph: graphOf('ad-check') } })
      expect(second).toEqual({ path: { group_id: 12 }, body: { name: 'ad-check (2)', description: '', on_failure: 'continue', folder_id: 9, graph: graphOf('ad-check') } })
      expect(dialog.warning).not.toHaveBeenCalled()
      expect(router.currentRoute.value.path).toBe('/groups/12/blueprints')
      expect(takeOutcome(12)).toEqual({ groupId: 12, folderId: 9, created: 2 })
    })

    it('asks before skipping a blueprint that was changed', async () => {
      dialog.warning.mockReturnValue({})
      const { wrapper } = await mountImport()
      await wrapper.get('[data-testid="pick-src"]').trigger('click')
      await wrapper.get('[data-testid="node-name"]').setValue('changed')
      await wrapper.get('[data-testid="import-skip"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="import-progress"]').text()).toBe('Import 1 / 3: ad-check')
      const ask = dialog.warning.mock.calls[0][0]
      expect(ask.positiveText).toBe('Skip and discard changes')
      await ask.onPositiveClick()
      await flushPromises()
      expect(wrapper.get('[data-testid="import-progress"]').text()).toBe('Import 2 / 3: links')
    })

    it('puts the graph from the check on the canvas, only the first time', async () => {
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
      const upgraded: Graph = { schema: 2, nodes: [{ ...SOURCE, name: 'upgraded' }], edges: [] }
      api.checkBlueprintGraph.mockResolvedValue(checked({ graph: { schema: 2, nodes: [{ ...SOURCE, name: 'again' }], edges: [] } }))
      api.checkBlueprintGraph.mockResolvedValueOnce(checked({ graph: upgraded }))
      const { wrapper } = await mountImport()
      expect(api.checkBlueprintGraph.mock.calls[0][0]).toEqual({ path: { group_id: 12 }, body: { graph: graphOf('ad-check') } })
      expect(names(wrapper)).toEqual(['upgraded'])
      await rename(wrapper, 'src', 'renamed')
      vi.advanceTimersByTime(1000)
      await flushPromises()
      expect(api.checkBlueprintGraph.mock.calls.length).toBeGreaterThan(1)
      expect(names(wrapper)).toEqual(['renamed'])
    })

    it('marks name_taken on the name, stays on limit_reached, and stops when the folder is gone', async () => {
      api.createBlueprint.mockResolvedValueOnce(failed(409, 'name_taken'))
      const { wrapper, router } = await mountImport()
      await wrapper.get('[data-testid="import-create"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="import-name"]').attributes('aria-invalid')).toBe('true')
      expect(wrapper.get('[data-testid="import-name-error"]').text()).toContain('already has a blueprint with that name')
      expect(wrapper.get('[data-testid="import-progress"]').text()).toBe('Import 1 / 3: ad-check')

      api.createBlueprint.mockResolvedValueOnce(failed(422, 'invalid_input', [{ location: 'body.name', message: 'invalid_chars' }]))
      await wrapper.get('[data-testid="import-create"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="import-name-error"]').text()).toBe('No whitespace or control characters')

      api.createBlueprint.mockResolvedValueOnce(failed(409, 'limit_reached'))
      await wrapper.get('[data-testid="import-create"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain('reached its blueprint limit')
      expect(wrapper.get('[data-testid="import-progress"]').text()).toBe('Import 1 / 3: ad-check')

      api.createBlueprint.mockResolvedValueOnce(failed(409, 'folder_not_found'))
      await wrapper.get('[data-testid="import-create"]').trigger('click')
      await flushPromises()
      expect(router.currentRoute.value.path).toBe('/groups/12/blueprints')
      expect(takeOutcome(12)).toEqual({ groupId: 12, folderId: 9, created: 0, aborted: 'folder_gone' })
      expect(dialog.warning).not.toHaveBeenCalled()
    })

    it('puts structural errors from a refused create on the nodes and stays on this blueprint', async () => {
      api.createBlueprint.mockResolvedValueOnce(failed(422, 'graph_invalid', [{ location: 'nodes/src/config/event', message: 'required' }]))
      const { wrapper } = await mountImport()
      await wrapper.get('[data-testid="import-create"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain('1 problem')
      expect(wrapper.find('[data-testid="inspector-src"]').exists()).toBe(true)
      expect(wrapper.get('[data-testid="import-progress"]').text()).toBe('Import 1 / 3: ad-check')
      expect(wrapper.get('[data-testid="import-create"]').attributes('disabled')).toBeDefined()
    })

    it('goes back to the blueprints page when there is no import going on', async () => {
      abandonImport()
      const { router } = await mountImport()
      expect(router.currentRoute.value.path).toBe('/groups/12/blueprints')
      expect(api.listBlueprints).not.toHaveBeenCalled()
    })

    it('asks before leaving, saying what stays', async () => {
      const { router } = await mountImport()
      const nav = router.push('/elsewhere')
      await flushPromises()
      expect(dialog.warning).toHaveBeenCalledTimes(1)
      const opts = dialog.warning.mock.calls[0][0]
      expect(opts.title).toBe('Leave the import?')
      expect(opts.content).toBe('Blueprints already created stay, but the import cannot be picked up again later.')
      opts.onNegativeClick()
      await nav
      expect(router.currentRoute.value.path).toBe('/groups/12/blueprints/import')
      expect(activeImport(12)).not.toBeNull()
    })

    it('keeps the marks of a created blueprint and says how many send nodes wait for the owner', async () => {
      const SEND_KIND = { kind: 'send_message', ref_prefix: 'm', ports: [{ name: 'in', kind: 'exec_in', required: true }, { name: 'out', kind: 'exec_out' }] }
      api.getBlueprintOptions.mockResolvedValue(res({ ...OPTIONS, node_kinds: [...OPTIONS.node_kinds!, SEND_KIND] }))
      api.createBlueprint.mockResolvedValueOnce(res({ ...detail({ id: 21, name: 'ad-check (2)', enabled: false }), turned_off: [], pending_send_nodes: ['m1', 'm2'] }, 201))
      api.createBlueprint.mockResolvedValueOnce(createdAs(22, 'links'))
      const { wrapper } = await mountImport()
      expect(wrapper.find('[data-testid="send-nodes-hint"]').exists()).toBe(false)
      await wrapper.get('[data-testid="palette-send_message"]').trigger('click')
      expect(wrapper.get('[data-testid="send-nodes-hint"]').text()).toBe('Send nodes you add or change only send once the owner enables them')
      await wrapper.get('[data-testid="import-create"]').trigger('click')
      await flushPromises()
      expect(toast.warning).toHaveBeenCalledWith('Created “ad-check (2)”; send nodes awaiting the owner: 2')
      expect(wrapper.get('[data-testid="import-progress"]').text()).toBe('Import 2 / 3: links')
      expect(wrapper.find('[data-testid="send-nodes-hint"]').exists()).toBe(false)
      await wrapper.get('[data-testid="import-create"]').trigger('click')
      await flushPromises()
      expect(toast.warning).toHaveBeenCalledTimes(1)
    })

    it('gives up the import after confirming and keeps what was created', async () => {
      recordCreated('ad-check (2)')
      const { wrapper, router } = await mountImport()
      expect(wrapper.get('[data-testid="import-progress"]').text()).toBe('Import 2 / 3: links')
      await wrapper.get('[data-testid="import-abandon"]').trigger('click')
      expect(dialog.warning).toHaveBeenCalledTimes(1)
      expect(router.currentRoute.value.path).toBe('/groups/12/blueprints/import')
      dialog.warning.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(dialog.warning).toHaveBeenCalledTimes(1)
      expect(router.currentRoute.value.path).toBe('/groups/12/blueprints')
      expect(activeImport(12)).toBeNull()
      expect(takeOutcome(12)).toBeNull()
    })
  })

  describe('send nodes awaiting the owner', () => {
    const SEND_KIND = { kind: 'send_message', ref_prefix: 'm', ports: [{ name: 'in', kind: 'exec_in', required: true }, { name: 'out', kind: 'exec_out' }] }
    const SEND_OPTIONS = { ...OPTIONS, node_kinds: [...OPTIONS.node_kinds!, SEND_KIND] } as BlueprintOptions
    const send = (id: string, text: string) =>
      ({ id, kind: 'send_message', name: `say ${id}`, ref: id, position: { x: 720, y: 0 }, config: { text, delete_after: 0, mention_admins: false, mentions: [] } }) as NonNullable<Graph['nodes']>[number]
    const SEND_GRAPH: Graph = { ...GRAPH, nodes: [...GRAPH.nodes!, send('m1', 'hi'), send('m2', 'bye')] }
    const OWNER = ['group.blueprints.manage', 'group.send_nodes.manage', 'group.send_nodes.enable']
    const ADMIN = ['group.blueprints.manage']
    const saved = (version: number, pending: string[]) => res({ version: { version, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [], turned_off: [], pending_send_nodes: pending }, 201)
    const pendingOn = (w: Awaited<ReturnType<typeof mountPage>>) => w.findAll('[data-testid^="pick-"]').filter((b) => b.attributes('data-pending') === 'yes').map((b) => b.attributes('data-testid'))

    beforeEach(() => {
      api.getBlueprintOptions.mockResolvedValue(res(SEND_OPTIONS))
      api.getBlueprint.mockResolvedValue(res(detail({ graph: SEND_GRAPH, warnings: [], pending_send_nodes: ['m1', 'm2'] })))
    })

    it('marks the nodes from the blueprint detail apart from the notices', async () => {
      const wrapper = await mountPage(OWNER)
      expect(pendingOn(wrapper)).toEqual(['pick-m1', 'pick-m2'])
      expect(wrapper.find('[data-testid="open-issues"]').exists()).toBe(false)
      await wrapper.get('[data-testid="pick-k1"]').trigger('click')
      expect(wrapper.find('[data-testid="pending-note"]').exists()).toBe(false)
    })

    it('lets the owner enable one node or all of them and takes the marks from the response', async () => {
      api.enableSendNodes.mockResolvedValueOnce(saved(4, ['m2'])).mockResolvedValueOnce(saved(5, []))
      const wrapper = await mountPage(OWNER)
      await wrapper.get('[data-testid="pick-m1"]').trigger('click')
      expect(wrapper.get('[data-testid="pending-note"]').text()).toContain('when a run reaches it, it sends nothing')
      expect(wrapper.get('[data-testid="enable-all"]').text()).toBe('Enable all (2)')
      await wrapper.get('[data-testid="enable-node"]').trigger('click')
      await flushPromises()
      expect(dialog.warning).not.toHaveBeenCalled()
      expect(api.enableSendNodes).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 }, body: { base_version: 3, node_ids: ['m1'] } })
      expect(toast.success).toHaveBeenCalledWith('Send nodes enabled: 1')
      expect(pendingOn(wrapper)).toEqual(['pick-m2'])
      expect(wrapper.find('[data-testid="pending-note"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('v4')
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Applied')

      await wrapper.get('[data-testid="pick-m2"]').trigger('click')
      expect(wrapper.find('[data-testid="enable-all"]').exists()).toBe(false)
      await wrapper.get('[data-testid="enable-node"]').trigger('click')
      await flushPromises()
      expect(api.enableSendNodes).toHaveBeenLastCalledWith({ path: { group_id: 12, blueprint_id: 5 }, body: { base_version: 4, node_ids: ['m2'] } })
      expect(pendingOn(wrapper)).toEqual([])
    })

    it('enables all waiting nodes at once', async () => {
      api.enableSendNodes.mockResolvedValue(saved(4, []))
      const wrapper = await mountPage(OWNER)
      await wrapper.get('[data-testid="pick-m2"]').trigger('click')
      await wrapper.get('[data-testid="enable-all"]').trigger('click')
      await flushPromises()
      expect(api.enableSendNodes).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 }, body: { base_version: 3, node_ids: ['m1', 'm2'] } })
      expect(pendingOn(wrapper)).toEqual([])
    })

    it('asks to save unsaved changes first and enables on top of the saved version', async () => {
      api.saveBlueprintVersion.mockResolvedValue(saved(4, ['m1', 'm2']))
      api.enableSendNodes.mockResolvedValue(saved(5, ['m2']))
      const wrapper = await mountPage(OWNER)
      await rename(wrapper, 'r1', 'ads')
      await wrapper.get('[data-testid="pick-m1"]').trigger('click')
      await wrapper.get('[data-testid="enable-node"]').trigger('click')
      expect(api.enableSendNodes).not.toHaveBeenCalled()
      expect(dialog.warning).toHaveBeenCalledTimes(1)
      const opts = dialog.warning.mock.calls[0][0]
      expect(opts.title).toBe('Save your changes first')
      expect(opts.positiveText).toBe('Save and enable')
      await opts.onPositiveClick()
      await flushPromises()
      expect(api.saveBlueprintVersion.mock.calls[0][0].body.base_version).toBe(3)
      expect(api.enableSendNodes).toHaveBeenCalledWith({ path: { group_id: 12, blueprint_id: 5 }, body: { base_version: 4, node_ids: ['m1'] } })
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('v5')
      expect(pendingOn(wrapper)).toEqual(['pick-m2'])
    })

    it('says who can enable without group.send_nodes.enable and offers no button', async () => {
      const wrapper = await mountPage(ADMIN)
      await wrapper.get('[data-testid="pick-m1"]').trigger('click')
      expect(wrapper.get('[data-testid="pending-note"]').text()).toContain('Only the owner can enable it.')
      expect(wrapper.find('[data-testid="enable-node"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="enable-all"]').exists()).toBe(false)
    })

    it('shows the marks of the version opened from the history, without enable buttons', async () => {
      api.getBlueprintVersion.mockResolvedValue(res({ version: 2, saved_by: SAVER, saved_at: '2026-12-19T10:01:00Z', graph: SEND_GRAPH, pending_send_nodes: ['m2'] }))
      const wrapper = await mountPage(OWNER)
      await wrapper.get('[data-testid="open-history"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="view-2"]').trigger('click')
      await flushPromises()
      expect(pendingOn(wrapper)).toEqual(['pick-m2'])
      await wrapper.get('[data-testid="pick-m2"]').trigger('click')
      expect(wrapper.find('[data-testid="pending-note"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="enable-node"]').exists()).toBe(false)
    })

    it('tells a group admin without group.send_nodes.manage that a changed send node waits, and how many wait after saving', async () => {
      api.getBlueprint.mockResolvedValue(res(detail({ graph: SEND_GRAPH, warnings: [], pending_send_nodes: [] })))
      api.saveBlueprintVersion.mockResolvedValue(saved(4, ['m1', 'x']))
      const wrapper = await mountPage(ADMIN)
      expect(wrapper.find('[data-testid="send-nodes-hint"]').exists()).toBe(false)
      await rename(wrapper, 'm1', 'renamed')
      expect(wrapper.find('[data-testid="send-nodes-hint"]').exists()).toBe(false)
      await wrapper.get('[data-testid="palette-send_message"]').trigger('click')
      expect(wrapper.get('[data-testid="send-nodes-hint"]').text()).toBe('Send nodes you add or change only send once the owner enables them')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(toast.warning).toHaveBeenCalledWith('Saved as version 4; send nodes awaiting the owner: 2')
      expect(toast.success).not.toHaveBeenCalled()
      expect(wrapper.find('[data-testid="send-nodes-hint"]').exists()).toBe(false)
      expect(pendingOn(wrapper)).toEqual(['pick-m1'])
    })

    it('does not show the hint to someone whose send node changes take effect', async () => {
      const wrapper = await mountPage(OWNER)
      await wrapper.get('[data-testid="palette-send_message"]').trigger('click')
      expect(wrapper.find('[data-testid="send-nodes-hint"]').exists()).toBe(false)
    })

    it('says in Chinese how many wait after saving', async () => {
      i18n.global.locale.value = 'zh-CN'
      api.saveBlueprintVersion.mockResolvedValue(saved(4, ['m1']))
      const wrapper = await mountPage(ADMIN)
      await rename(wrapper, 'r1', 'ads')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(toast.warning).toHaveBeenCalledWith('已保存为第 4 版，1 个发送类节点待群主启用')
      await wrapper.get('[data-testid="pick-m1"]').trigger('click')
      expect(wrapper.get('[data-testid="pending-note"]').text()).toContain('只有群主能启用')
    })
  })

  describe('undo and redo', () => {
    const MANAGE = ['group.blueprints.manage']

    it('undoes and redoes a change of the graph with the keyboard and the toolbar', async () => {
      const wrapper = await mountPage(MANAGE)
      expect(wrapper.get('[data-testid="undo"]').attributes('disabled')).toBeDefined()
      expect(wrapper.get('[data-testid="undo"]').attributes('aria-label')).toBe('Undo')
      expect(wrapper.get('[data-testid="redo"]').attributes('aria-label')).toBe('Redo')
      await rename(wrapper, 'r1', 'ads')
      expect(wrapper.get('[data-testid="undo"]').attributes('disabled')).toBeUndefined()
      expect(press('z', { ctrl: true }).defaultPrevented).toBe(true)
      await flushPromises()
      expect(names(wrapper)).toEqual(['消息源', 'money', 'record'])
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Applied')
      press('z', { ctrl: true, shift: true })
      await flushPromises()
      expect(names(wrapper)).toContain('ads')
      press('z', { meta: true })
      await flushPromises()
      press('y', { ctrl: true })
      await flushPromises()
      expect(names(wrapper)).toContain('ads')
      await wrapper.get('[data-testid="undo"]').trigger('click')
      expect(names(wrapper)).toContain('record')
      await wrapper.get('[data-testid="redo"]').trigger('click')
      expect(names(wrapper)).toContain('ads')
      expect(wrapper.get('[data-testid="redo"]').attributes('disabled')).toBeDefined()
    })

    it('takes back typing in one field as one step, and a new step after the field lost focus', async () => {
      const wrapper = await mountPage(MANAGE)
      await wrapper.get('[data-testid="pick-r1"]').trigger('click')
      const input = wrapper.get('[data-testid="node-name"]')
      for (const v of ['r', 'ra', 'rad']) await input.setValue(v)
      await input.trigger('focusout')
      await input.setValue('rads')
      press('z', { ctrl: true })
      await flushPromises()
      expect(names(wrapper)).toContain('rad')
      press('z', { ctrl: true })
      await flushPromises()
      expect(names(wrapper)).toContain('record')
    })

    it('takes back one drag as one step', async () => {
      const wrapper = await mountPage(MANAGE)
      const at = () => wrapper.getComponent(CanvasStub).props('nodes').find((n) => n.id === 'k1')!.position
      await move(wrapper, 'k1', { x: 250, y: 4 })
      await move(wrapper, 'k1', { x: 260, y: 8 })
      wrapper.getComponent(CanvasStub).vm.$emit('drag-end')
      await move(wrapper, 'k1', { x: 300, y: 8 })
      press('z', { ctrl: true })
      await flushPromises()
      expect(at()).toEqual({ x: 260, y: 8 })
      press('z', { ctrl: true })
      await flushPromises()
      expect(at()).toEqual({ x: 240, y: 0 })
    })

    it('brings back a deleted node with its edges', async () => {
      const wrapper = await mountPage(MANAGE)
      await wrapper.get('[data-testid="pick-k1"]').trigger('click')
      await wrapper.get('[data-testid="delete-node"]').trigger('click')
      expect(names(wrapper)).toEqual(['消息源', 'record'])
      press('z', { ctrl: true })
      await flushPromises()
      expect(names(wrapper)).toEqual(['消息源', 'money', 'record'])
      expect(wrapper.get('[data-testid="save"]').attributes('disabled')).toBeDefined()
    })

    it('leaves the keys to a text field that has focus', async () => {
      const wrapper = await mountPage(MANAGE, { attach: true })
      await rename(wrapper, 'r1', 'ads')
      const e = press('z', { ctrl: true }, wrapper.get('[data-testid="node-name"]').element)
      await flushPromises()
      expect(e.defaultPrevented).toBe(false)
      expect(names(wrapper)).toContain('ads')
    })

    it('keeps the steps across a save, and undoing past it makes the graph unsaved again', async () => {
      api.saveBlueprintVersion.mockResolvedValue(res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }))
      const wrapper = await mountPage(MANAGE)
      await rename(wrapper, 'r1', 'ads')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Applied')
      press('z', { ctrl: true })
      await flushPromises()
      expect(names(wrapper)).toContain('record')
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Unsaved')
    })

    it('forgets the steps when the blueprint is loaded again', async () => {
      api.saveBlueprintVersion.mockResolvedValue(failed(409, 'version_conflict', [], 'current version 5'))
      dialog.warning.mockReturnValue({})
      const wrapper = await mountPage(MANAGE)
      await rename(wrapper, 'r1', 'ads')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="reload"]').trigger('click')
      await flushPromises()
      await dialog.warning.mock.calls[0][0].onPositiveClick()
      await flushPromises()
      expect(wrapper.get('[data-testid="undo"]').attributes('disabled')).toBeDefined()
    })

    it('is not there for a read-only user, and does nothing while an old version is shown', async () => {
      const viewer = await mountPage([])
      expect(viewer.find('[data-testid="undo"]').exists()).toBe(false)
      viewer.unmount()

      api.getBlueprintVersion.mockResolvedValue(res({ version: 2, graph: OLD, saved_by: SAVER, saved_at: '2026-12-19T10:01:00Z' }))
      const wrapper = await mountPage(MANAGE)
      await rename(wrapper, 'r1', 'ads')
      await wrapper.get('[data-testid="open-history"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="view-2"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="undo"]').attributes('disabled')).toBeDefined()
      press('z', { ctrl: true })
      await wrapper.get('[data-testid="back-to-current"]').trigger('click')
      expect(names(wrapper)).toContain('ads')
    })
  })

  describe('keyboard', () => {
    it('saves with Ctrl+S, also from a text field', async () => {
      api.saveBlueprintVersion.mockResolvedValue(res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }))
      const wrapper = await mountPage(['group.blueprints.manage'], { attach: true })
      await rename(wrapper, 'r1', 'ads')
      const e = press('s', { ctrl: true }, wrapper.get('[data-testid="node-name"]').element)
      await flushPromises()
      expect(e.defaultPrevented).toBe(true)
      expect(api.saveBlueprintVersion).toHaveBeenCalledTimes(1)
    })

    it('lists the shortcuts from the toolbar and with ?', async () => {
      const wrapper = await mountPage(['group.blueprints.manage'], { attach: true })
      const panel = () => document.querySelector('[data-testid="shortcuts"]')
      expect(panel()).toBeNull()
      await wrapper.get('[data-testid="open-shortcuts"]').trigger('click')
      await flushPromises()
      const text = panel()!.textContent
      for (const s of ['Undo', 'Redo', 'Save', 'Delete', 'Right mouse button', 'Shift', 'Arrow keys']) expect(text).toContain(s)
      wrapper.unmount()
      await flushPromises()
      await mountPage(['group.blueprints.manage'], { attach: true })
      expect(panel()).toBeNull()
      press('?', { shift: true })
      await flushPromises()
      expect(panel()).not.toBeNull()
    })
  })

  describe('blueprint settings switches', () => {
    it('puts a switch back when the change fails', async () => {
      api.updateBlueprint.mockResolvedValue(failed(503, 'unavailable'))
      const wrapper = await mountPage(['group.blueprints.manage'])
      await wrapper.get('[data-testid="open-settings"]').trigger('click')
      for (const id of ['toggle-enabled', 'toggle-debug']) {
        const el = wrapper.get(`[data-testid="${id}"]`).element as HTMLInputElement
        const was = el.checked
        el.checked = !was
        await wrapper.get(`[data-testid="${id}"]`).trigger('change')
        await flushPromises()
        expect(el.checked).toBe(was)
      }
    })
  })

  describe('editing details', () => {
    const MANAGE = ['group.blueprints.manage']

    it('counts an unsaved description draft as an unsaved change and keeps it when the drawer closes', async () => {
      const wrapper = await mountPage(MANAGE)
      await wrapper.get('[data-testid="open-settings"]').trigger('click')
      await wrapper.get('[data-testid="description-input"]').setValue('Deletes ads and links')
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Applied')
      wrapper.findAllComponents(Show).find((c) => c.find('[data-testid="settings"]').exists())!.vm.$emit('update:show', false)
      await flushPromises()
      await wrapper.get('[data-testid="open-settings"]').trigger('click')
      expect((wrapper.get('[data-testid="description-input"]').element as HTMLInputElement).value).toBe('Deletes ads and links')
      expect(wrapper.find('[data-testid="description-unsaved"]').exists()).toBe(true)
    })

    it('treats what changed while saving as unsaved', async () => {
      let resolve!: (v: unknown) => void
      api.saveBlueprintVersion.mockReturnValue(new Promise((r) => (resolve = r)))
      const wrapper = await mountPage(MANAGE)
      await rename(wrapper, 'r1', 'ads')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await wrapper.get('[data-testid="node-name"]').setValue('ads2')
      resolve(res({ version: { version: 4, saved_by: SAVER, saved_at: '2026-12-19T11:00:00Z' }, warnings: [] }))
      await flushPromises()
      expect(wrapper.get('[data-testid="version-strip"]').text()).toContain('Unsaved')
      expect(api.saveBlueprintVersion.mock.calls[0][0].body.graph.nodes.find((n: { id: string }) => n.id === 'r1').name).toBe('ads')
    })

    it('lets the problems notice be closed and drops it once the problems are fixed', async () => {
      api.saveBlueprintVersion.mockResolvedValue(failed(422, 'graph_invalid', [{ location: 'nodes/r1/name', message: 'required' }]))
      const wrapper = await mountPage(MANAGE)
      await rename(wrapper, 'r1', '')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="editor-notice"]').exists()).toBe(true)
      await wrapper.get('[data-testid="notice-close"]').trigger('click')
      expect(wrapper.find('[data-testid="editor-notice"]').exists()).toBe(false)

      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      api.checkBlueprintGraph.mockResolvedValue(res({ errors: [], warnings: [], ref_inputs: {}, scope: {} }))
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
      await wrapper.get('[data-testid="node-name"]').setValue('record')
      vi.advanceTimersByTime(400)
      await flushPromises()
      expect(wrapper.find('[data-testid="editor-notice"]').exists()).toBe(false)
    })

    it('does not save while a typed label is not valid yet', async () => {
      const wrapper = await mountPage(MANAGE)
      await wrapper.get('[data-testid="palette-add_labels"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="add-labels-add"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="add-labels-input"]').setValue(' spam')
      await flushPromises()
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(api.saveBlueprintVersion).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="editor-notice"]').text()).toContain('nothing was saved')
    })

    it('replaces the edge of a taken execution output and says so', async () => {
      const wrapper = await mountPage(MANAGE)
      wrapper.getComponent(CanvasStub).vm.$emit('connect', { source: 'src', sourceHandle: 'out', target: 'r1', targetHandle: 'in' })
      await flushPromises()
      expect(toast.info).toHaveBeenCalledWith('Replaced the edge 消息源 → money: an execution output has only one edge')
      await wrapper.get('[data-testid="pick-r1"]').trigger('click')
      press('z', { ctrl: true })
      await flushPromises()
      expect(api.saveBlueprintVersion).not.toHaveBeenCalled()
    })

    it('does not offer a second record node', async () => {
      const wrapper = await mountPage(MANAGE)
      const item = wrapper.get('[data-testid="palette-record_sink"]')
      expect(item.attributes('disabled')).toBeDefined()
      expect(item.attributes('title')).toBe('A blueprint has at most one record node')
    })

    it('folds the node palette away when read-only', async () => {
      const wrapper = await mountPage([])
      expect(wrapper.find('.bp-palette').exists()).toBe(false)
      expect(wrapper.get('.bp-work').classes()).toContain('no-palette')
    })

    it('says what is wrong with each edge, names both ends and finds the edge on click', async () => {
      const wrapper = await mountPage(MANAGE)
      api.saveBlueprintVersion.mockResolvedValue(failed(422, 'graph_invalid', [{ location: 'edges/e2', message: 'type_mismatch' }]))
      await rename(wrapper, 'r1', 'ads')
      await wrapper.get('[data-testid="save"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="inspector-edge"]').exists()).toBe(true)
      await wrapper.get('[data-testid="open-issues"]').trigger('click')
      const row = wrapper.get('[data-testid="flagged-edge-e2"]')
      expect(row.text()).toContain('消息源')
      expect(row.text()).toContain('money')
      await row.trigger('click')
      expect(wrapper.get('[data-testid="inspector-edge"]').text()).toContain('消息源 · Message')
    })
  })
})
