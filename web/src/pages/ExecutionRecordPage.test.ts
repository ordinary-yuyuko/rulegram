import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref, type PropType } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '../i18n'
import { groupKey } from '../composables/useGroup'
import type { BlueprintEvent, BlueprintNodeKind, ExecutionRecordDetail, Graph, GroupBody, Trace } from '../api/gen/types.gen'
import ExecutionRecordPage from './ExecutionRecordPage.vue'
import { STATIC } from '../mock/static'

const api = vi.hoisted(() => ({ getExecutionRecord: vi.fn(), getBlueprintOptions: vi.fn() }))
vi.mock('../api/gen/sdk.gen', () => api)

const TraceStub = defineComponent({
  name: 'TraceView',
  props: {
    trace: { type: Object as PropType<Trace>, required: true },
    graph: { type: Object as PropType<Graph>, default: null },
    nodeKinds: { type: Array as PropType<BlueprintNodeKind[]>, default: null },
    events: { type: Array as PropType<BlueprintEvent[]>, default: null },
  },
  setup(props) {
    return () =>
      h('div', {
        'data-testid': 'trace-view',
        'data-trace': props.trace.id,
        'data-graph': String(props.graph?.nodes?.length ?? 'none'),
        'data-kinds': (props.nodeKinds ?? []).map((k) => k.kind).join(','),
        'data-vars': (props.events ?? []).flatMap((e) => (e.vars ?? []).map((v) => `${e.event}.${v.name}`)).join(','),
      })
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
    allowed_actions: ['group.view', 'group.records.view', ...actions],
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
    { id: 'src', kind: 'event_source', name: '消息源', ref: 'src', position: { x: 0, y: 0 }, config: { event: 'message' } },
    { id: 'r1', kind: 'record_sink', name: '记录', ref: 'r1', position: { x: 240, y: 0 }, config: { image_storage: 'metadata' } },
  ],
  edges: [{ id: 'e1', from: { node: 'src', port: 'out' }, to: { node: 'r1', port: 'in' } }],
}

function detail(link: string | null): ExecutionRecordDetail {
  return {
    id: 1001,
    bot: { id: 1000000001, username: 'madoumaki_bot', is_instance: true },
    created_at: '2026-12-19T10:00:00Z',
    blueprint_id: 5,
    blueprint_name: 'ad-check',
    version: 3,
    event: 'message',
    trigger: 'auto',
    edited: false,
    labels: ['疑似广告', '链接'],
    summary: { excerpt: 'hi', subject: { name: 'Alice', username: null }, answers: null, link },
    trace: { v: 3, id: 'task1-5', outcome: 'ended', recorded: 'r1', labels: ['疑似广告', '链接'] } as Trace,
    graph: GRAPH,
  }
}

function res(data: unknown, status = 200) {
  return { data, response: new Response(null, { status }) }
}

async function mountPage(actions: string[] = [], path = '/groups/12/records/1001?label=x&label=y') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/groups/:groupId/records/:recordId', component: ExecutionRecordPage },
      { path: '/groups/:groupId/records', component: { render: () => h('div') } },
      { path: '/groups/:groupId/action-logs', component: { render: () => h('div') } },
      { path: '/groups/:groupId/blueprints/:blueprintId', component: { render: () => h('div') } },
    ],
  })
  await router.push(path)
  const wrapper = mount(ExecutionRecordPage, {
    global: {
      plugins: [i18n, router],
      stubs: { TraceView: TraceStub },
      provide: { [groupKey as symbol]: { group: ref(group(actions)), setGroup: vi.fn(), reload: vi.fn() } },
    },
  })
  await flushPromises()
  return wrapper
}

enableAutoUnmount(afterEach)

describe('ExecutionRecordPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
    api.getExecutionRecord.mockReset()
    api.getBlueprintOptions.mockReset()
    api.getExecutionRecord.mockResolvedValue(res(detail('https://t.me/c/1234567890/42')))
    api.getBlueprintOptions.mockResolvedValue(
      res({
        node_kinds: STATIC.blueprint_options.node_kinds.filter((k) => k.kind === 'event_source'),
        events: STATIC.blueprint_options.events.filter((e) => e.event === 'message'),
      }),
    )
  })

  it('shows the trace with the graph it ran', async () => {
    const w = await mountPage()
    expect(api.getExecutionRecord).toHaveBeenCalledWith({ path: { group_id: 12, record_id: 1001 } })
    expect(w.text()).toContain('Execution record #1001')
    const view = w.get('[data-testid="trace-view"]')
    expect(view.attributes('data-trace')).toBe('task1-5')
    expect(view.attributes('data-graph')).toBe('2')
    expect(w.get('[data-testid="back"]').attributes('href')).toBe('/groups/12/records?label=x&label=y')
  })

  it('shows every label of the record in the head', async () => {
    const w = await mountPage()
    expect(w.findAll('[data-testid^="record-label-"]').map((l) => l.text())).toEqual(['疑似广告', '链接'])
  })

  it('says the instance bot ran it', async () => {
    const w = await mountPage()
    expect(w.get('[data-testid="record-bot-instance"]').text()).toBe('Instance bot')
    expect(w.find('[data-testid="record-bot-name"]').exists()).toBe(false)
  })

  it('names a user bot and its registrant', async () => {
    api.getExecutionRecord.mockResolvedValue(res({ ...detail(null), bot: { id: 7001, username: 'alice_guard_bot', is_instance: false, owner: { telegram_id: 111, display_name: 'Alice' } } }))
    const w = await mountPage()
    expect(w.text()).toContain('Run by bot')
    expect(w.get('[data-testid="record-bot-name"]').text()).toBe('@alice_guard_bot')
    expect(w.get('[data-testid="record-bot-owner"]').text()).toBe('Registered by Alice')
    expect(w.find('[data-testid="record-bot-instance"]').exists()).toBe(false)
  })

  it('shows the bot ID of a deleted user bot', async () => {
    i18n.global.locale.value = 'zh-CN'
    api.getExecutionRecord.mockResolvedValue(res({ ...detail(null), bot: { id: 7001, username: null, is_instance: false, owner: { telegram_id: 111, display_name: 'Alice' } } }))
    const w = await mountPage()
    expect(w.text()).toContain('执行的 Bot')
    expect(w.get('[data-testid="record-bot-name"]').text()).toBe('Bot ID 7001')
    expect(w.get('[data-testid="record-bot-owner"]').text()).toBe('登记人 Alice')
  })

  it('shows no labels when the record has none', async () => {
    api.getExecutionRecord.mockResolvedValue(res({ ...detail(null), labels: null }))
    const w = await mountPage()
    expect(w.find('[data-testid="record-labels"]').exists()).toBe(false)
  })

  it('goes back to the action logs it was opened from, with their filters', async () => {
    const w = await mountPage([], '/groups/12/records/1001?result=failed&page=2&from=actions')
    const back = w.get('[data-testid="back"]')
    expect(back.attributes('href')).toBe('/groups/12/action-logs?result=failed&page=2')
    expect(back.text()).toBe(i18n.global.t('records.backToActionLogs'))
  })

  it('links to the message in Telegram for a supergroup', async () => {
    const w = await mountPage()
    const a = w.get('[data-testid="open-in-telegram"]')
    expect(a.attributes('href')).toBe('https://t.me/c/1234567890/42')
    expect(a.attributes('target')).toBe('_blank')
    expect(a.attributes('rel')).toContain('noopener')
  })

  it('has no Telegram link when the record has none', async () => {
    api.getExecutionRecord.mockResolvedValue(res(detail(null)))
    const w = await mountPage()
    expect(w.find('[data-testid="open-in-telegram"]').exists()).toBe(false)
  })

  it('uses the current port table and links the blueprint with group.blueprints.view', async () => {
    const w = await mountPage(['group.blueprints.view'])
    expect(w.get('[data-testid="trace-view"]').attributes('data-kinds')).toBe('event_source')
    expect(w.get('[data-testid="trace-view"]').attributes('data-vars')).toBe(
      STATIC.blueprint_options.events.find((e) => e.event === 'message')!.vars!.map((v) => `message.${v.name}`).join(','),
    )
    expect(w.get('[data-testid="open-blueprint"]').attributes('href')).toBe('/groups/12/blueprints/5')
  })

  it('does not ask for blueprint options without group.blueprints.view', async () => {
    const w = await mountPage()
    expect(api.getBlueprintOptions).not.toHaveBeenCalled()
    expect(w.find('[data-testid="open-blueprint"]').exists()).toBe(false)
  })

  it('shows not found for a record of another group', async () => {
    api.getExecutionRecord.mockResolvedValue({ data: undefined, error: { status: 404 }, response: new Response(null, { status: 404 }) })
    const w = await mountPage()
    expect(w.find('[data-testid="record-not-found"]').exists()).toBe(true)
  })

  it('shows not found for an id that is not a number', async () => {
    const w = await mountPage([], '/groups/12/records/abc')
    expect(api.getExecutionRecord).not.toHaveBeenCalled()
    expect(w.find('[data-testid="record-not-found"]').exists()).toBe(true)
  })
})
