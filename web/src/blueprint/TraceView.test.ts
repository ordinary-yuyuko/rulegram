import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, type PropType } from 'vue'
import { i18n } from '../i18n'
import type { ActionStep, Answer, BlueprintEvent, BlueprintNodeKind, Graph, Step, StepError, Trace } from '../api/gen/types.gen'
import type { CanvasNode } from './flow'
import type { PortLookup } from './ports'
import { OPTIONS } from './ports.fixture'
import TraceHeader from './TraceHeader.vue'
import TraceView from './TraceView.vue'

const CanvasStub = defineComponent({
  name: 'BlueprintCanvas',
  props: {
    nodes: { type: Array as PropType<CanvasNode[]>, required: true },
    walkedEdges: { type: Object as PropType<Set<string>>, default: undefined },
    readonly: Boolean,
    ports: { type: Function, required: true },
  },
  setup(props, { expose }) {
    expose({ reveal: () => {}, fit: () => {} })
    return () =>
      h(
        'div',
        { 'data-testid': 'canvas', 'data-readonly': String(props.readonly), 'data-walked': [...(props.walkedEdges ?? [])].join(',') },
        props.nodes.map((n) =>
          h('span', {
            'data-testid': `canvas-${n.id}`,
            class: n.class as string,
            'data-step': (n.domAttributes as Record<string, string> | undefined)?.['data-step'],
            'data-outputs': (props.ports as PortLookup)(n.id)?.outputs.map((p) => p.name).join(','),
            'data-inputs': (props.ports as PortLookup)(n.id)
              ?.inputs.map((p) => [p.name, p.kind, p.type].filter(Boolean).join(':'))
              .join(','),
          }),
        ),
      )
  },
})

const GRAPH: Graph = {
  schema: 2,
  nodes: [
    { id: 'src', kind: 'event_source', name: '消息源', ref: 'src', position: { x: 0, y: 0 }, config: { event: 'message' } },
    {
      id: 'k1',
      kind: 'decision',
      name: '金钱',
      ref: 'd1',
      position: { x: 240, y: 0 },
      config: { questions: [{ name: 'money', type: 'yes_no', instructions: 'x', options: [] }, { name: 'kind', type: 'choice', instructions: 'y', options: [] }] },
    },
    { id: 'r1', kind: 'record_sink', name: '记录', ref: 'r1', position: { x: 480, y: 0 }, config: { image_storage: 'metadata' } },
    { id: 's1', kind: 'stop', name: '终结', ref: 's1', position: { x: 480, y: 160 }, config: {} },
  ],
  edges: [
    { id: 'e1', from: { node: 'src', port: 'out' }, to: { node: 'k1', port: 'in' } },
    { id: 'e2', from: { node: 'k1', port: 'out' }, to: { node: 'r1', port: 'in' } },
    { id: 'e3', from: { node: 'src', port: 'message' }, to: { node: 'k1', port: 'event' } },
  ],
}

function trace(over: Partial<Trace> = {}): Trace {
  return {
    v: 3,
    id: 'task1-5',
    task_id: 'task1',
    group_id: 12,
    blueprint_id: 5,
    blueprint_name: 'ad-check',
    version_id: 31,
    version: 3,
    event: 'message',
    trigger: 'auto',
    edited: true,
    edit_date: '2026-12-19T10:00:05Z',
    started_at: '2026-12-19T10:00:00.120Z',
    duration_ms: 1830,
    outcome: 'ended',
    stopped_folder: false,
    recorded: 'r1',
    labels: ['疑似广告'],
    snapshot: {
      v: 1,
      event: 'message',
      chat: { id: -100123, type: 'supergroup' },
      message: {
        id: 42,
        date: 0,
        edit_date: 0,
        text: '看看 这个',
        caption: '',
        entities: null,
        caption_entities: null,
        buttons: null,
        media: [{ type: 'photo' }],
        forward_origin: null as never,
        from: { id: 111, name: 'Alice', username: 'alice', is_bot: false, is_premium: false },
        is_automatic_forward: false,
        quote: null,
        reply: null as never,
        sender_chat: null as never,
        via_bot: null as never,
      },
    },
    facts: { sender_is_admin: false, sender_is_bot: false, automatic_forward: true },
    profiles: [{ kind: 'sender', target: '111', source: 'cache', fetched_at: '2026-12-19T09:58:00Z', status: 'ok' }],
    steps: [
      { node_id: 'src', kind: 'event_source', name: '消息源', started_at: '', duration_ms: 0, status: 'ok', port: 'out' },
      {
        node_id: 'k1',
        kind: 'decision',
        name: '金钱',
        started_at: '',
        duration_ms: 1702,
        status: 'ok',
        port: 'out',
        decision: {
          llm_upstream: { kind: 'platform', id: 3, name: 'Jev' },
          images: null as unknown as NonNullable<Step['decision']>['images'],
          model: 'jev-1',
          key_type: 'platform',
          requests: 1,
          input_tokens: 321,
          output_tokens: null,
          material: { message: [{ text: '看看 这个' }] },
          answers: { kind: { choice: 'ad', probabilities: { ad: 0.8, chat: 0.2 } }, money: { yes: true, probability: 0.93 } },
          missing: [{ kind: 'sender', status: 'failed' }],
          response: null,
          response_truncated: false,
        },
      },
      { node_id: 'r1', kind: 'record_sink', name: '记录', started_at: '', duration_ms: 0, status: 'ok', port: 'out' },
    ],
    ...over,
  }
}

const KINDS: BlueprintNodeKind[] = OPTIONS.node_kinds!.filter((k) => k.kind !== 'condition')

const BRANCHED: Graph = {
  schema: 2,
  nodes: [
    ...GRAPH.nodes!,
    { id: 'c1', kind: 'condition', name: '够不够', ref: 'c1', position: { x: 480, y: 0 }, config: { expr: 'd1.money.prob >= 0.5' } },
  ],
  edges: [
    { id: 'e1', from: { node: 'src', port: 'out' }, to: { node: 'k1', port: 'in' } },
    { id: 'e3', from: { node: 'src', port: 'message' }, to: { node: 'k1', port: 'event' } },
    { id: 'e4', from: { node: 'k1', port: 'out' }, to: { node: 'c1', port: 'in' } },
    { id: 'e5', from: { node: 'k1', port: 'result' }, to: { node: 'c1', port: 'd1' } },
    { id: 'e6', from: { node: 'c1', port: 'yes' }, to: { node: 'r1', port: 'in' } },
    { id: 'e7', from: { node: 'c1', port: 'no' }, to: { node: 's1', port: 'in' } },
  ],
}

function conditionStep(over: Partial<Step> = {}): Step {
  return {
    node_id: 'c1',
    kind: 'condition',
    name: '够不够',
    started_at: '',
    duration_ms: 0,
    status: 'ok',
    port: 'yes',
    condition: { expr: 'd1.money.prob >= 0.5', result: true, reads: [{ path: 'd1.money.prob', nil: false, value: 0.8 }] },
    ...over,
  }
}

function branched(step: Step, next?: Step): Trace {
  const [src, k1] = trace().steps!
  return trace({
    steps: [src, k1, step, ...(next ? [next] : [])],
    recorded: next?.node_id === 'r1' ? 'r1' : null,
    outcome: step.status === 'failed' ? 'failed' : 'ended',
  })
}

function mountView(t: Trace, graph: Graph | null = GRAPH, nodeKinds: BlueprintNodeKind[] | null = KINDS, events: BlueprintEvent[] | null = OPTIONS.events!) {
  return mount(TraceView, {
    props: { trace: t, graph, nodeKinds, events },
    global: { plugins: [i18n], stubs: { BlueprintCanvas: CanvasStub } },
  })
}

enableAutoUnmount(afterEach)

describe('TraceView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    i18n.global.locale.value = 'en'
  })

  it('shows whether each enrichment item was on, and warns where it was not fetched for lack of permission', () => {
    const w = mountView(trace({ enrichment: { references: 'on', public_pages: 'off', images: 'not_granted', personal_channel: 'off' } }))
    const items = w.findAll('[data-testid="trace-enrichment"] li')
    expect(items.map((i) => i.attributes('data-status'))).toEqual(['on', 'off', 'not_granted', 'off'])
    expect(w.get('[data-testid="trace-enrichment-references"]').text()).toBe('Mentioned and linked profilesOn')
    expect(w.get('[data-testid="trace-enrichment-public_pages"]').text()).toBe('t.me public pagesOff')
    const images = w.get('[data-testid="trace-enrichment-images"]')
    expect(images.text()).toBe('ImagesNot fetched: no permission')
    expect(images.classes()).toContain('tone-warning')
    expect(w.get('[data-testid="trace-enrichment-references"]').classes()).not.toContain('tone-warning')
    expect(w.get('[data-testid="trace-outcome"]').text()).toContain('Ended normally')
  })

  it('leaves out the enrichment row when the execution chain has none', () => {
    expect(mountView(trace()).find('[data-testid="trace-enrichment"]').exists()).toBe(false)
  })

  it('shows how the execution ended and when it ran', () => {
    const w = mountView(trace())
    expect(w.get('[data-testid="trace-outcome"]').text()).toContain('Ended normally')
    expect(w.get('[data-testid="trace-recorded"]').text()).toBe('Recorded · 记录')
    expect(w.get('[data-testid="trace-blueprint"]').text()).toBe('ad-check v3')
    expect(w.get('[data-testid="trace-edited"]').text()).toContain('Edited')
    expect(w.get('[data-testid="trace-duration"]').text()).toBe('1.83 s')
    expect(w.text()).toContain('Automatic')
    expect(w.find('[data-testid="trace-stopped-folder"]').exists()).toBe(false)
  })

  it('lists every step in order with its decision details', () => {
    const w = mountView(trace())
    const names = w.findAll('[data-testid^="step-"]').filter((s) => /^step-\d+$/.test(s.attributes('data-testid')!))
    expect(names.map((s) => s.get('.tv-step-name').text())).toEqual(['消息源', '金钱', '记录'])
    expect(names[0].text()).toContain('→ out')
    expect(names[2].text()).toContain('→ out')

    const d = w.get('[data-testid="decision-1"]')
    expect(d.text()).toContain('Jev')
    expect(d.text()).toContain('jev-1')
    expect(d.text()).toContain('Platform key')
    expect(d.text()).toContain('321 / —')
    const answers = d.findAll('.tv-answer').map((a) => a.attributes('data-testid'))
    expect(answers).toEqual(['answer-1-money', 'answer-1-kind'])
    expect(d.get('[data-testid="answer-1-money"]').text()).toContain('Yes')
    expect(d.get('[data-testid="answer-1-money"]').text()).toContain('93%')
    expect(d.get('[data-testid="answer-1-kind"]').text()).toContain('ad')
    expect(d.get('[data-testid="answer-1-kind"]').text()).toContain('80%')
    expect(d.get('[data-testid="step-missing"]').text()).toContain('Sender profile · Lookup failed')
    expect(d.text()).toContain('Material sent to the LLM upstream')
  })

  function withAnswers(answers: Record<string, Answer>, options: { name: string; description?: string }[] = [], instructions = { money: 'x', kind: 'y' }) {
    const base = trace()
    const t = trace({ steps: [base.steps![0], { ...base.steps![1], decision: { ...base.steps![1].decision!, answers } }, base.steps![2]] })
    const graph: Graph = {
      ...GRAPH,
      nodes: GRAPH.nodes!.map((n) =>
        n.id === 'k1'
          ? { ...n, config: { questions: [{ name: 'money', type: 'yes_no', instructions: instructions.money, options: [] }, { name: 'kind', type: 'choice', instructions: instructions.kind, options }] } }
          : n,
      ) as Graph['nodes'],
    }
    return mountView(t, graph)
  }
  const rows = (w: ReturnType<typeof mountView>, q: string) =>
    w.get(`[data-testid="answer-1-${q}"]`).findAll('.tv-probs li').map((li) => ({
      text: li.findAll('.tv-opt, .tv-pct').map((x) => x.text()).join(' '),
      picked: li.classes('picked'),
      bar: li.get('.tv-meter i').attributes('style'),
    }))

  it('shows both yes and no with their own probability for a yes/no answer', () => {
    const w = withAnswers({ money: { yes: false, probability: 0.41 } })
    expect(w.get('[data-testid="answer-1-money"] [data-testid="answer-picked"]').text()).toBe('No')
    expect(rows(w, 'money')).toEqual([
      { text: 'Yes 41%', picked: false, bar: 'width: 41%;' },
      { text: 'No 59%', picked: true, bar: 'width: 59%;' },
    ])
  })

  it('keeps the two yes/no percentages adding up to 100', () => {
    const w = withAnswers({ money: { yes: true, probability: 0.415 } })
    expect(rows(w, 'money').map((r) => r.text)).toEqual(['Yes 42%', 'No 58%'])
  })

  it('still shows both percentages for an uncertain answer, with neither picked', () => {
    const w = withAnswers({ money: { uncertain: true, probability: 0.5 } })
    expect(w.get('[data-testid="answer-1-money"] [data-testid="answer-picked"]').text()).toBe('Uncertain')
    expect(rows(w, 'money')).toEqual([
      { text: 'Yes 50%', picked: false, bar: 'width: 50%;' },
      { text: 'No 50%', picked: false, bar: 'width: 50%;' },
    ])
  })

  it('lists every choice option in the order the question defines, with the chosen one marked and the confidence kept', () => {
    const w = withAnswers(
      { kind: { choice: 'ad', confidence: 0.72, probabilities: { chat: 0.15, ad: 0.8, scam: 0.05 } } },
      [{ name: 'scam' }, { name: 'ad' }, { name: 'chat' }],
    )
    expect(rows(w, 'kind')).toEqual([
      { text: 'scam 5%', picked: false, bar: 'width: 5%;' },
      { text: 'ad 80%', picked: true, bar: 'width: 80%;' },
      { text: 'chat 15%', picked: false, bar: 'width: 15%;' },
    ])
    expect(w.get('[data-testid="answer-1-kind"]').text()).toContain('confidence 72%')
    expect(w.get('[data-testid="answer-1-kind-ad"]').attributes('aria-current')).toBe('true')
  })

  it('shows the question and each option description from the graph, folded until asked', async () => {
    const long = '这条消息是否在推广某个产品、服务或者频道，包括隐晦的引流和私信暗示。'.repeat(4)
    const w = withAnswers(
      { kind: { choice: 'ad', probabilities: { ad: 0.8, chat: 0.2 } } },
      [{ name: 'ad', description: '推广、引流' }, { name: 'chat', description: '' }],
      { money: '', kind: long },
    )
    const card = w.get('[data-testid="answer-1-kind"]')
    expect(card.get('[data-testid="answer-question"]').text()).toBe(long)
    expect(card.get('[data-testid="answer-question"]').attributes('title')).toBe(long)
    expect(w.get('[data-testid="answer-1-kind-ad"] [data-testid="answer-option-desc"]').text()).toBe('推广、引流')
    expect(w.get('[data-testid="answer-1-kind-chat"] [data-testid="answer-option-desc"]').text()).toBe('')
    const unfold = card.get('[data-testid="answer-1-kind-unfold"]')
    expect(unfold.attributes('aria-expanded')).toBe('false')
    expect(card.classes('unfolded')).toBe(false)
    await unfold.trigger('click')
    expect(unfold.attributes('aria-expanded')).toBe('true')
    expect(card.classes('unfolded')).toBe(true)
    expect(w.find('[data-testid="answer-1-money"] [data-testid="answer-question"]').exists()).toBe(false)
  })

  it('offers no unfold button when the question has no text and its options no descriptions', () => {
    const w = withAnswers({ money: { yes: true, probability: 0.9 } }, [], { money: '', kind: '' })
    expect(w.find('[data-testid="answer-1-money-unfold"]').exists()).toBe(false)
  })

  it('orders choice options by probability when the question no longer lists them', () => {
    const w = withAnswers({ kind: { choice: 'ad', probabilities: { chat: 0.15, gone: 0.05, ad: 0.8 } } }, [{ name: 'chat' }])
    expect(rows(w, 'kind').map((r) => r.text)).toEqual(['chat 15%', 'ad 80%', 'gone 5%'])
    const bare = withAnswers({ kind: { choice: 'ad', probabilities: { chat: 0.15, gone: 0.05, ad: 0.8 } } })
    expect(rows(bare, 'kind').map((r) => r.text)).toEqual(['ad 80%', 'chat 15%', 'gone 5%'])
  })

  function withResponse(response: unknown, truncated = false, status: 'ok' | 'failed' = 'ok') {
    const base = trace()
    const k1 = base.steps![1]
    const step = { ...k1, status, port: status === 'failed' ? null : k1.port, decision: { ...k1.decision!, response, response_truncated: truncated } }
    return mountView(trace({ steps: [base.steps![0], step, base.steps![2]] }))
  }

  it('pretty-prints a JSON reply from the LLM upstream', () => {
    const w = withResponse({ answers: { money: { noul: 0.93 } }, usage: { input: 321 } })
    const fold = w.get('[data-testid="response-1"]')
    expect(fold.get('summary').text()).toBe('What the LLM upstream returned')
    expect(fold.get('pre').text()).toBe('{\n  "answers": {\n    "money": {\n      "noul": 0.93\n    }\n  },\n  "usage": {\n    "input": 321\n  }\n}')
    expect(fold.find('[data-testid="response-1-truncated"]').exists()).toBe(false)
  })

  it('shows a text reply as it came, and says when it was cut at 64 KiB', () => {
    const w = withResponse('{"answers": {"money": tru', true)
    const fold = w.get('[data-testid="response-1"]')
    expect(fold.get('pre').text()).toBe('{"answers": {"money": tru')
    expect(fold.get('[data-testid="response-1-truncated"]').text()).toContain('only the first 64 KiB is kept')
  })

  it('hides the reply when there is none, and says so on a failed step', () => {
    let w = withResponse(null)
    expect(w.find('[data-testid="response-1"]').exists()).toBe(false)
    expect(w.find('[data-testid="response-1-none"]').exists()).toBe(false)
    w.unmount()
    w = withResponse(null, false, 'failed')
    expect(w.find('[data-testid="response-1"]').exists()).toBe(false)
    expect(w.get('[data-testid="response-1-none"]').text()).toBe('No reply came back from the LLM upstream.')
  })

  it('names the failure category and reason of a failed step', () => {
    const t = trace({
      outcome: 'failed',
      recorded: null,
      kept_for: 'failed',
      steps: [
        trace().steps![0],
        { ...trace().steps![1], status: 'failed', port: null, error: { category: 'upstream', reason: 'invalid_key' }, decision: { ...trace().steps![1].decision!, answers: null as never } },
      ],
    })
    const w = mountView(t)
    expect(w.get('[data-testid="trace-outcome"]').text()).toContain('金钱 · LLM upstream error · Invalid key')
    expect(w.get('[data-testid="step-1"] [data-testid="step-error"]').text()).toContain('LLM upstream error · Invalid key')
    expect(w.get('[data-testid="decision-1"]').text()).toContain('No answers came back')
    expect(w.text()).toContain('Kept because')
    expect(w.get('[data-testid="canvas-k1"]').classes()).toContain('trace-failed')
  })

  it.each([
    ['unavailable', 'params_not_in_preset', 'LLM upstream unavailable · The node\'s parameters differ from the model preset'],
    ['timeout', 'task_timeout', 'Timed out · The task ran past its total time limit'],
    ['internal', 'internal', 'Internal error · Internal error. Details are in the server log'],
  ])('describes %s / %s', (category, reason, expected) => {
    const t = trace({ outcome: 'failed', steps: [{ ...trace().steps![1], status: 'failed', port: null, error: { category: category as StepError['category'], reason } }] })
    expect(mountView(t).get('[data-testid="step-error"]').text()).toContain(expected)
  })

  it('draws the graph of the time read-only with the walked nodes numbered', () => {
    const w = mountView(trace())
    const canvas = w.get('[data-testid="canvas"]')
    expect(canvas.attributes('data-readonly')).toBe('true')
    expect(canvas.attributes('data-walked')).toBe('e1,e2')
    expect(w.get('[data-testid="canvas-src"]').attributes('data-step')).toBe('1')
    expect(w.get('[data-testid="canvas-k1"]').attributes('data-step')).toBe('2')
    expect(w.get('[data-testid="canvas-r1"]').classes()).toContain('trace-walked')
    expect(w.get('[data-testid="canvas-s1"]').classes()).toContain('trace-dim')
    expect(w.get('[data-testid="canvas-s1"]').attributes('data-step')).toBeUndefined()
  })

  it('hands the node descriptions of the graph of the time to the canvas', () => {
    const described: Graph = { ...GRAPH, nodes: GRAPH.nodes!.map((n) => (n.id === 'k1' ? { ...n, description: '看消息里有没有谈钱' } : n)) }
    const w = mountView(trace(), described)
    const nodes = w.getComponent(CanvasStub).props('nodes') as CanvasNode[]
    expect(nodes.find((n) => n.id === 'k1')!.data.description).toBe('看消息里有没有谈钱')
    expect(nodes.find((n) => n.id === 'r1')!.data).not.toHaveProperty('description')
  })

  describe('an action step', () => {
    const MUTED: Graph = {
      schema: 2,
      nodes: [...GRAPH.nodes!, { id: 'a1', kind: 'mute', name: '禁言', ref: 'a1', position: { x: 480, y: 0 }, config: { seconds: 3600 } }],
      edges: GRAPH.edges,
    }
    const muteStep = (action: Partial<ActionStep>, over: Partial<Step> = {}): Step => ({
      node_id: 'a1',
      kind: 'mute',
      name: '禁言',
      started_at: '',
      duration_ms: 0,
      status: 'ok',
      port: 'out',
      action: {
        action: 'mute',
        result: 'ok',
        reason: '',
        raw: '',
        effective: '',
        target: { id: 111, name: 'Alice', channel: false },
        message_id: null,
        seconds: 3600,
        text: '',
        truncated: false,
        reads: null,
        error: null as never,
        mentions: null,
        reply_to: null,
        delete_after: null,
        recipients: null,
        ...action,
      },
      ...over,
    })
    const run = (step: Step) => {
      const [src, k1] = trace().steps!
      return mountView(trace({ steps: [src, k1, step], recorded: null, outcome: step.status === 'failed' ? 'failed' : 'ended' }), MUTED, OPTIONS.node_kinds!)
    }

    it.each([
      ['ok', 'Done', 'tone-good'],
      ['failed', 'Failed', 'tone-red'],
      ['undelivered', 'Undelivered', 'tone-warning'],
      ['rate_limited', 'Rate limited', 'tone-warning'],
    ] as const)('shows the %s result', (result, label, tone) => {
      const w = run(muteStep({ result, reason: result === 'failed' ? 'no_restrict_right' : result === 'rate_limited' ? 'rate_limited' : '' }))
      const r = w.get('[data-testid="action-2-result"]')
      expect(r.text()).toBe(label)
      expect(r.classes()).toContain(tone)
      expect(w.get('[data-testid="action-2-target"]').text()).toContain('Alice')
      expect(w.get('[data-testid="action-2-target"]').text()).toContain('111')
      expect(w.text()).toContain('1 h')
      expect(w.find('[data-testid="action-2-reason"]').exists()).toBe(result === 'failed')
      if (result === 'failed') expect(w.get('[data-testid="action-2-reason"]').text()).toContain('“Ban users”')
    })

    it('says a mute turned into a ban', () => {
      i18n.global.locale.value = 'zh-CN'
      const w = run(muteStep({ effective: 'ban' }))
      expect(w.get('[data-testid="action-2-did"]').text()).toBe('禁言（改为封禁）')
    })

    it('lets the raw Telegram error be expanded', async () => {
      const w = run(muteStep({ result: 'failed', reason: 'other', raw: 'Bad Request: something odd' }, { status: 'failed', port: '', error: { category: 'action', reason: 'other' } as StepError }))
      const raw = w.get('[data-testid="action-2-raw"]')
      expect(raw.element.tagName).toBe('DETAILS')
      expect((raw.element as HTMLDetailsElement).open).toBe(false)
      raw.get('summary').trigger('click')
      ;(raw.element as HTMLDetailsElement).open = true
      expect(raw.get('pre').text()).toBe('Bad Request: something odd')
      expect(w.get('[data-testid="step-error"]').text()).toContain('Action failed')
    })

    it('shows the message ID for a deleted message', () => {
      const w = run(muteStep({ action: 'delete_message', target: null as never, seconds: null, message_id: 42 }, { kind: 'delete_message' }))
      expect(w.get('[data-testid="action-2-message"]').text()).toBe('42')
      expect(w.get('[data-testid="action-2-did"]').text()).toBe('Delete message')
    })

    const SENT: Graph = {
      schema: 2,
      nodes: [...GRAPH.nodes!, { id: 'a1', kind: 'send_message', name: '提醒', ref: 'a1', position: { x: 480, y: 0 }, config: { text: '😀 {{ 1 / 0 }} hi', mention_admins: false, mentions: [], delete_after: 60 } }],
      edges: GRAPH.edges,
    }
    const runSent = (step: Step) => {
      const [src, k1] = trace().steps!
      return mountView(trace({ steps: [src, k1, step], recorded: null, outcome: step.status === 'failed' ? 'failed' : 'ended' }), SENT, OPTIONS.node_kinds!)
    }

    it('shows the text a send message step sent, that it was cut, whom it mentioned, the reply and the reads', () => {
      const w = runSent(
        muteStep(
          {
            action: 'send_message',
            target: null as never,
            seconds: null,
            message_id: 4410,
            text: 'Alice 的消息已删除',
            truncated: true,
            mentions: [
              { id: 201, name: 'Bob', username: 'bob' },
              { id: 202, name: 'Carol' },
            ],
            reply_to: 77,
            delete_after: 60,
            reads: [
              { path: 'src.sender.name', nil: false, value: 'Alice' },
              { path: 'src.reply_sender.name', nil: true, nil_at: 'src.reply_sender' },
            ],
          },
          { kind: 'send_message' },
        ),
      )
      expect(w.get('[data-testid="action-2-text"]').text()).toBe('Alice 的消息已删除')
      expect(w.get('[data-testid="action-2-truncated"]').text()).toBe('Truncated')
      const mentions = w.get('[data-testid="action-2-mentions"]').text()
      expect(mentions).toContain('@bob')
      expect(mentions).toContain('Carol')
      expect(w.get('[data-testid="action-2-reply"]').text()).toBe('77')
      expect(w.get('[data-testid="action-2-delete-after"]').text()).toBe('after 60 s')
      expect(w.get('[data-testid="action-2-message"]').text()).toBe('4410')
      expect(w.get('[data-testid="read-2-src.sender.name"]').text()).toContain('"Alice"')
      expect(w.get('[data-testid="read-2-src.reply_sender.name"]').text()).toContain('src.reply_sender')
    })

    it('marks where the text failed to render and names the error', () => {
      const w = runSent(
        muteStep(
          { action: 'send_message', result: '', target: null as never, seconds: null, error: { code: 'expr_other', from: 6, to: 11, detail: 'integer divide by zero' } as never },
          { kind: 'send_message', status: 'failed', port: '', error: { category: 'expression', reason: 'expr_other' } as StepError },
        ),
      )
      expect(w.get('[data-testid="action-2-template"]').text()).toBe('😀 {{ 1 / 0 }} hi')
      expect(w.get('[data-testid="action-2-mark"]').text()).toBe('1 / 0')
      expect(w.get('[data-testid="action-2-error"]').text()).toContain('expr_other')
      expect(w.find('[data-testid="action-2-text"]').exists()).toBe(false)
      expect(w.find('[data-testid="action-2-result"]').exists()).toBe(false)
    })

    it('lists each recipient of a DM admins step with the result, the reason and how many were merged', () => {
      const w = runSent(
        muteStep(
          {
            action: 'dm_admins',
            target: null as never,
            seconds: null,
            text: '请看一下',
            recipients: [
              { id: 1, name: 'Owner', result: 'ok', reason: '', merged: 2 },
              { id: 2, name: 'Admin', result: 'undelivered', reason: 'blocked', merged: 0 },
              { id: 3, name: 'Other', result: 'rate_limited', reason: 'rate_limited', merged: 0 },
            ],
          },
          { kind: 'dm_admins' },
        ),
      )
      expect(w.get('[data-testid="action-2-text"]').text()).toBe('请看一下')
      const owner = w.get('[data-testid="action-2-recipient-1"]')
      expect(owner.text()).toContain('Owner')
      expect(owner.text()).toContain('Done')
      expect(owner.text()).toContain('2 more')
      const admin = w.get('[data-testid="action-2-recipient-2"]')
      expect(admin.text()).toContain('Undelivered')
      expect(admin.find('.tone-warning').exists()).toBe(true)
      expect(w.get('[data-testid="action-2-recipient-3"]').text()).toContain('Rate limited')
      expect(w.get('[data-testid="action-2-recipient-3"]').text()).not.toContain('more')
    })
  })

  describe('a condition step', () => {
    const r1 = () => trace().steps![2]
    const s1: Step = { node_id: 's1', kind: 'stop', name: '终结', started_at: '', duration_ms: 0, status: 'ok', port: 'out' }

    it('shows the expression, the branch taken and the value it read', () => {
      const w = mountView(branched(conditionStep(), r1()), BRANCHED, OPTIONS.node_kinds!)
      const c = w.get('[data-testid="condition-2"]')
      expect(c.get('[data-testid="condition-2-expr"]').text()).toBe('d1.money.prob >= 0.5')
      expect(c.find('[data-testid="condition-2-mark"]').exists()).toBe(false)
      expect(c.get('[data-testid="condition-2-result"]').text()).toBe('Took Yes')
      expect(c.get('[data-testid="condition-2-result"]').classes()).toContain('yes')
      expect(c.get('[data-testid="read-2-d1.money.prob"]').text()).toMatch(/d1\.money\.prob\s*0\.8/)
      expect(w.get('[data-testid="step-2"]').text()).toContain('→ yes')
    })

    it('shows nil reads as 空 and non-nil reads without a value as 有值', () => {
      i18n.global.locale.value = 'zh-CN'
      const step = conditionStep({
        port: 'no',
        condition: {
          expr: 'd1.kind.answer == "ad" and d2 != nil and src.reply_sender != nil',
          result: false,
          reads: [
            { path: 'd1.kind.answer', nil: false, value: 'ad' },
            { path: 'd2', nil: true },
            { path: 'src.reply_sender', nil: false },
          ],
        },
      })
      const w = mountView(branched(step, s1), BRANCHED, OPTIONS.node_kinds!)
      const c = w.get('[data-testid="condition-2"]')
      expect(c.get('[data-testid="condition-2-result"]').text()).toBe('走「否」')
      expect(c.get('[data-testid="condition-2-result"]').classes()).toContain('no')
      expect(c.get('[data-testid="read-2-d1.kind.answer"]').text()).toContain('"ad"')
      expect(c.get('[data-testid="read-2-d2"]').text()).toContain('空')
      expect(c.get('[data-testid="read-2-src.reply_sender"]').text()).toContain('有值')
    })

    it('says so when the expression read nothing', () => {
      const w = mountView(branched(conditionStep({ condition: { expr: 'true', result: true, reads: [] } }), r1()), BRANCHED, OPTIONS.node_kinds!)
      expect(w.get('[data-testid="condition-2"]').text()).toContain('Read no values.')
    })

    it('names the failure and marks the part of the expression it is about', () => {
      const step = conditionStep({
        status: 'failed',
        port: null,
        error: { category: 'expression', reason: 'expr_other' },
        condition: {
          expr: 'd2.ad.answer == "yes"',
          result: null,
          reads: [{ path: 'd2.ad.answer', nil: true }],
          error: { code: 'expr_other', from: 3, to: 5, param: '', detail: 'cannot fetch ad from <nil>' },
        },
      })
      const w = mountView(branched(step), BRANCHED, OPTIONS.node_kinds!)
      const c = w.get('[data-testid="condition-2"]')
      expect(c.get('[data-testid="condition-2-expr"]').text()).toBe('d2.ad.answer == "yes"')
      expect(c.get('[data-testid="condition-2-mark"]').text()).toBe('ad')
      expect(c.get('[data-testid="condition-2-error"]').text()).toContain('The condition expression failed: cannot fetch ad from <nil>')
      expect(c.get('[data-testid="condition-2-result"]').text()).toBe('No result')
      expect(w.get('[data-testid="step-2"] [data-testid="step-error"]').text()).toContain('Condition expression failed')
      expect(w.get('[data-testid="trace-outcome"]').text()).toContain('够不够 · Condition expression failed · The condition expression failed: cannot fetch ad from <nil>')
      expect(w.get('[data-testid="canvas"]').attributes('data-walked')).toBe('e1,e4')
    })

    it('puts the parameter of the error in its text', () => {
      const step = conditionStep({
        status: 'failed',
        port: null,
        error: { category: 'expression', reason: 'expr_unknown_field' },
        condition: { expr: 'd1.ad.prob >= 0.5', result: null, reads: [], error: { code: 'expr_unknown_field', from: 3, to: 5, param: 'ad', detail: '' } },
      })
      const c = mountView(branched(step), BRANCHED, OPTIONS.node_kinds!).get('[data-testid="condition-2"]')
      expect(c.get('[data-testid="condition-2-error"]').text()).toContain('There is no field ad')
    })

    it('highlights only the execution edge the condition took', () => {
      expect(mountView(branched(conditionStep(), r1()), BRANCHED, OPTIONS.node_kinds!).get('[data-testid="canvas"]').attributes('data-walked')).toBe('e1,e4,e6')
      expect(
        mountView(branched(conditionStep({ port: 'no', condition: { expr: 'false', result: false, reads: [] } }), s1), BRANCHED, OPTIONS.node_kinds!)
          .get('[data-testid="canvas"]')
          .attributes('data-walked'),
      ).toBe('e1,e4,e7')
    })

    it('draws the data inputs each condition node had, as data ports', () => {
      const w = mountView(branched(conditionStep(), r1()), BRANCHED, OPTIONS.node_kinds!)
      expect(w.get('[data-testid="canvas-c1"]').attributes('data-inputs')).toBe('in:exec_in,d1:data_in:decision')
      expect(w.get('[data-testid="canvas-k1"]').attributes('data-inputs')).toBe('in:exec_in,event:data_in:event')
      expect(w.get('[data-testid="canvas-c1"]').attributes('data-outputs')).toBe('yes,no')
    })
  })

  it('still draws the ports the old graph used when the current options are not available', () => {
    const w = mountView(trace(), GRAPH, null, null)
    expect(w.get('[data-testid="canvas-src"]').attributes('data-outputs')).toBe('out,message')
    expect(w.get('[data-testid="canvas-k1"]').attributes('data-outputs')).toBe('out')
  })

  it('draws the source variables of the event the graph listened to', () => {
    const w = mountView(trace())
    expect(w.get('[data-testid="canvas-src"]').attributes('data-outputs')).toBe('out,message,sender,reply_message,reply_sender')
    expect(w.get('[data-testid="canvas-k1"]').attributes('data-outputs')).toBe('out,result')
  })

  it('names the record node it reached beside how it ended', () => {
    expect(mountView(trace()).get('[data-testid="trace-recorded"]').text()).toBe('Recorded · 记录')
  })

  it('shows recorded on a failed execution too, and nothing when no record node ran', () => {
    const failed = trace({ outcome: 'failed', steps: [{ ...trace().steps![1], status: 'failed', port: null, error: { category: 'upstream', reason: 'invalid_key' } }] })
    const w = mountView(failed)
    expect(w.get('[data-testid="trace-outcome"]').text()).toContain('Failed')
    expect(w.find('[data-testid="trace-recorded"]').exists()).toBe(true)
    w.unmount()
    expect(mountView(trace({ recorded: null })).find('[data-testid="trace-recorded"]').exists()).toBe(false)
  })

  it('shows every label of the run at the top, in order', () => {
    const w = mountView(trace({ labels: ['广告', 'Ab', 'ab'] }))
    expect(w.get('[data-testid="trace-labels"]').text()).toContain('Labels')
    expect(w.findAll('[data-testid^="trace-label-"]').map((l) => l.text())).toEqual(['广告', 'Ab', 'ab'])
    expect(w.find('[data-testid="trace-labels-unkept"]').exists()).toBe(false)
  })

  it('says a recorded run has no labels, and that labels of an unrecorded run stay only in the temporary trace', () => {
    const w = mountView(trace({ labels: [] }))
    expect(w.get('[data-testid="trace-no-labels"]').text()).toBe('No labels')
    w.unmount()
    const u = mountView(trace({ recorded: null, labels: ['广告'] }))
    expect(u.get('[data-testid="trace-labels-unkept"]').text()).toContain('temporary trace')
    u.unmount()
    expect(mountView(trace({ recorded: null, labels: null })).find('[data-testid="trace-labels"]').exists()).toBe(false)
  })

  it('writes which labels an add labels step added and which it dropped', () => {
    i18n.global.locale.value = 'zh-CN'
    const [src, k1, r1] = trace().steps!
    const step: Step = { node_id: 'l1', kind: 'add_labels', name: '标记', started_at: '', duration_ms: 0, status: 'ok', port: 'out', labels: { added: ['广告', '链接'], dropped: ['k', 'l'] } }
    const w = mountView(trace({ steps: [src, k1, step, r1] }))
    const s = w.get('[data-testid="labels-2"]')
    expect(s.findAll('[data-testid^="labels-2-added-"]').map((x) => x.text())).toEqual(['广告', '链接'])
    expect(w.get('[data-testid="labels-2-dropped"]').text()).toContain('超过 10 个')
    expect(s.findAll('[data-testid^="labels-2-dropped-"]').map((x) => x.text())).toEqual(['k', 'l'])
    expect(w.get('[data-testid="step-2"]').classes()).toContain('cat-action')
  })

  it('says when an add labels step had nothing new to add', () => {
    const [src, k1, r1] = trace().steps!
    const step: Step = { node_id: 'l1', kind: 'add_labels', name: '标记', started_at: '', duration_ms: 0, status: 'ok', port: 'out', labels: { added: [], dropped: [] } }
    const w = mountView(trace({ steps: [src, k1, step, r1] }))
    expect(w.get('[data-testid="labels-2-none"]').text()).toBe('All were already there; nothing new added')
    expect(w.find('[data-testid="labels-2-dropped"]').exists()).toBe(false)
  })

  it('says at the top when the execution record could not be written', () => {
    const w = mountView(trace({ outcome: 'failed', error: { category: 'internal', reason: 'record_write' } }))
    expect(w.get('[data-testid="trace-record-write"]').text()).toContain('could not be written')
    expect(w.element.firstElementChild?.getAttribute('data-testid')).toBe('trace-record-write')
    w.unmount()
    expect(mountView(trace()).find('[data-testid="trace-record-write"]').exists()).toBe(false)
    i18n.global.locale.value = 'zh-CN'
    expect(mountView(trace({ error: { category: 'internal', reason: 'record_write' } })).get('[data-testid="trace-record-write"]').text()).toBe('这次执行的执行记录没有写进去，执行链只留在临时执行日志里。')
  })

  it('shows 已记录 in Chinese', () => {
    i18n.global.locale.value = 'zh-CN'
    expect(mountView(trace()).get('[data-testid="trace-recorded"]').text()).toBe('已记录 · 记录')
  })

  it('says so when the version of the time has been cleaned up', () => {
    const w = mountView(trace(), null)
    expect(w.find('[data-testid="canvas"]').exists()).toBe(false)
    expect(w.get('[data-testid="trace-graph-gone"]').text()).toContain('Version 3')
  })

  it('marks a blueprint that stopped its folder', () => {
    const w = mountView(trace({ stopped_folder: true }))
    expect(w.get('[data-testid="trace-stopped-folder"]').text()).toContain('stopped its blueprint folder')
  })

  it('shows the snapshot, facts and profiles', () => {
    const w = mountView(trace())
    expect(w.text()).toContain('Alice @alice')
    expect(w.text()).toContain('看看 这个')
    expect(w.text()).toContain('photo')
    expect(w.find('[data-testid="fact-automatic_forward"]').exists()).toBe(true)
    expect(w.find('[data-testid="fact-sender_is_bot"]').exists()).toBe(false)
    expect(w.find('[data-testid="fact-sender_is_admin"]').exists()).toBe(false)
    const p = w.get('[data-testid="profile-0"]').text()
    expect(p).toContain('Sender profile')
    expect(p).toContain('Cache')
    expect(p).toContain('Fetched')
    expect(w.get('[data-testid="snapshot-raw"]').text()).toContain('"text": "看看 这个"')
  })

  const PROFILES: Trace['profiles'] = [
    { kind: 'reference', target: 'spamhub', source: 'fetched', fetched_at: '2026-12-19T09:58:00Z', status: 'ok' },
    { kind: 'public_page', target: 'https://t.me/+abc', source: 'task', fetched_at: '2026-12-19T09:58:00Z', status: 'failed' },
    { kind: 'reference', target: 'late', source: '', fetched_at: '2026-12-19T09:58:00Z', status: 'over_budget' },
    { kind: 'reference', target: 'invite:abc', source: '', fetched_at: '2026-12-19T09:58:00Z', status: 'unsupported' },
    { kind: 'reference', target: 'all', source: 'sample', fetched_at: '2026-12-19T09:58:00Z', status: 'not_found' },
    { kind: 'personal_channel', target: '111:-1001234', source: 'cache', fetched_at: '2026-12-19T09:58:00Z', status: 'ok' },
    { kind: 'personal_channel', target: '111:-1005678', source: 'fetched', fetched_at: '2026-12-19T09:58:00Z', status: 'not_found' },
  ]

  function expectProfiles(w: ReturnType<typeof mount>) {
    const row = (i: number) => w.get(`[data-testid="profile-${i}"]`)
    const status = (i: number) => row(i).get('[data-testid="profile-status"]')
    const source = (i: number) => row(i).find('[data-testid="profile-source"]')

    expect(row(0).text()).toContain('Mentioned or linked profile')
    expect(row(0).text()).toContain('spamhub')
    expect(status(0).text()).toBe('Fetched')
    expect(status(0).classes()).toContain('tone-good')

    expect(row(1).text()).toContain('t.me public page')
    expect(status(1).text()).toBe('Lookup failed')
    expect(status(1).classes()).toContain('tone-warning')
    expect(source(1).text()).toBe('Already fetched in this task')

    expect(status(2).text()).toBe('Over budget')
    expect(status(2).classes()).toContain('tone-warning')
    expect(source(2).exists()).toBe(false)

    expect(status(3).text()).toBe('Not supported')
    expect(status(3).classes()).not.toContain('tone-warning')
    expect(status(3).classes()).not.toContain('tone-good')
    expect(source(3).exists()).toBe(false)

    expect(status(4).text()).toBe('Not found')
    expect(status(4).classes()).not.toContain('tone-warning')
    expect(source(4).text()).toBe('Dry-run sample')

    expect(row(5).text()).toContain('Personal channel')
    expect(row(5).text()).toContain('111:-1001234')
    expect(status(5).text()).toBe('Fetched')
    expect(source(5).text()).toBe('Cache')
    expect(status(6).text()).toBe('Not found')
  }

  it('shows the new profile kinds, statuses and sources in the side card', () => {
    expectProfiles(mountView(trace({ profiles: PROFILES })))
  })

  it('shows profiles the same way in the header', () => {
    expectProfiles(mount(TraceHeader, { props: { trace: trace({ profiles: PROFILES }), graph: GRAPH, profiles: true }, global: { plugins: [i18n] } }))
  })

  it('keeps saying a sender has no bio', () => {
    const w = mountView(trace({ profiles: [{ kind: 'sender', target: '111', source: 'fetched', fetched_at: '2026-12-19T09:58:00Z', status: 'not_found' }] }))
    expect(w.get('[data-testid="profile-0"] [data-testid="profile-status"]').text()).toBe('No bio')
  })

  describe('images', () => {
    const IMAGES: NonNullable<Trace['images']> = [
      { id: 'i1', kind: 'photo', owner: 'message', media: 0, file_id: 'f1', file_unique_id: 'u1', status: 'ok', width: 512, height: 384, bytes: 40211, key: 'h1', stored: false },
      { id: 'i2', kind: 'sender_avatar', owner: 'sender', file_id: 'f2', file_unique_id: 'u2', status: 'too_large', width: null, height: null, bytes: null, key: null, stored: false },
      { id: 'i3', kind: 'gif_last', owner: 'message', media: 1, file_id: 'f3', file_unique_id: 'u3', status: 'failed', width: 320, height: 240, bytes: null, key: null, stored: false },
    ]
    function withImages(images: NonNullable<Step['decision']>['images'] | null, entries: Trace['images'] = IMAGES) {
      const base = trace()
      return trace({
        enrichment: { references: 'off', public_pages: 'off', images: 'on', personal_channel: 'off' },
        images: entries,
        steps: [base.steps![0], { ...base.steps![1], decision: { ...base.steps![1].decision!, images: images as NonNullable<Step['decision']>['images'] } }, base.steps![2]],
      })
    }

    it('names the personal channel images', () => {
      const w = mountView(
        withImages({ sent: [], reason: '' }, [
          { id: 'c1', kind: 'channel_avatar', owner: 'sender', file_id: 'f4', file_unique_id: 'u4', status: 'ok', width: 160, height: 160, bytes: 9000, key: 'h4', stored: false },
          { id: 'c2', kind: 'channel_post', owner: 'sender', file_id: 'f5', file_unique_id: 'u5', status: 'ok', width: 800, height: 600, bytes: 52000, key: 'h5', stored: false },
        ]),
      )
      expect(w.get('[data-testid="image-c1"]').text()).toContain('Channel avatar')
      expect(w.get('[data-testid="image-c2"]').text()).toContain('Channel’s latest post image')
    })

    it('lists every image entry on its own line with kind, size and status, warning on the ones not fetched', () => {
      const w = mountView(withImages({ sent: [{ ref: 'img_3f9a01c2', image: 'i1' }], reason: '' }))
      const rows = w.findAll('[data-testid="trace-images"] li')
      expect(rows.map((r) => r.attributes('data-testid'))).toEqual(['image-i1', 'image-i2', 'image-i3'])
      const photo = w.get('[data-testid="image-i1"]')
      expect(photo.text()).toContain('Photo')
      expect(photo.text()).toContain('512 × 384')
      expect(photo.get('[data-testid="image-i1-status"]').text()).toBe('Fetched')
      expect(photo.classes()).not.toContain('tone-warning')
      const avatar = w.get('[data-testid="image-i2"]')
      expect(avatar.text()).toContain('Sender avatar')
      expect(avatar.text()).toContain('Size unknown')
      expect(avatar.get('[data-testid="image-i2-status"]').text()).toBe('Too large, not downloaded')
      expect(avatar.classes()).toContain('tone-warning')
      expect(w.get('[data-testid="image-i3-status"]').text()).toBe('Download failed')
      expect(w.get('[data-testid="image-i3"]').classes()).toContain('tone-warning')
      expect(w.get('[data-testid="trace-outcome"]').text()).toContain('Ended normally')
      expect(w.get('[data-testid="step-1"]').get('.badge').text()).toBe('OK')
    })

    it('says so when images were on but none were fetched, and leaves the section out when images were off', () => {
      expect(mountView(withImages({ sent: [], reason: '' }, [])).get('[data-testid="trace-images"]').text()).toContain('No images were fetched')
      expect(mountView(trace()).find('[data-testid="trace-images"]').exists()).toBe(false)
    })

    it('shows on the decision step which images were sent', () => {
      const w = mountView(withImages({ sent: [{ ref: 'img_3f9a01c2', image: 'i1' }], reason: '' }))
      const sent = w.get('[data-testid="decision-1-images"]')
      expect(sent.text()).toContain('Images sent')
      expect(w.findAll('[data-testid="decision-1-images"] li').map((li) => li.text())).toEqual(['Photoimg_3f9a01c2512 × 384'])
      expect(w.find('[data-testid="decision-1-images"] button').exists()).toBe(false)
      expect(w.find('[data-testid="decision-1-images-reason"]').exists()).toBe(false)
    })

    it('warns on the decision step when the LLM upstream does not allow images, without failing it', () => {
      const w = mountView(withImages({ sent: [], reason: 'llm_upstream_disallows_images' }, []))
      const reason = w.get('[data-testid="decision-1-images-reason"]')
      expect(reason.text()).toBe('The LLM upstream does not allow images')
      expect(reason.classes()).toContain('tone-warning')
      expect(w.get('[data-testid="step-1"]').classes()).not.toContain('failed')
    })

    it('says no images were sent when the list is empty, and shows nothing when the block is null', () => {
      expect(mountView(withImages({ sent: null, reason: '' }, [])).get('[data-testid="decision-1-images"]').text()).toContain('No images sent')
      expect(mountView(withImages(null)).find('[data-testid="decision-1-images"]').exists()).toBe(false)
    })

    it('shows a thumbnail for the stored images and says so when one is no longer available', async () => {
      const stored: NonNullable<Trace['images']> = [{ ...IMAGES[0], stored: true, key: 'ab12' }, IMAGES[1], { ...IMAGES[0], id: 'i4', stored: true, key: 'cd34' }]
      const w = mountView(withImages({ sent: [{ ref: 'img_3f9a01c2', image: 'i1' }], reason: '' }, stored))
      const img = w.get('[data-testid="image-i1-thumb"] img')
      expect(img.attributes('src')).toBe('/api/groups/12/images/ab12')
      expect(img.attributes('alt')).toBe('Thumbnail: Photo')
      expect(w.get('[data-testid="image-i1-stored"]').text()).toBe('Stored')
      expect(w.find('[data-testid="image-i2-thumb"]').exists()).toBe(false)
      expect(w.find('[data-testid="image-i2-stored"]').exists()).toBe(false)
      expect(w.get('[data-testid="decision-1-image-i1"] img').attributes('src')).toBe('/api/groups/12/images/ab12')
      await w.get('[data-testid="image-i4-thumb"] img').trigger('error')
      expect(w.find('[data-testid="image-i4-thumb"] img').exists()).toBe(false)
      expect(w.get('[data-testid="image-i4-gone"]').text()).toBe('Image no longer available')
      expect(w.find('[data-testid="image-i4-stored"]').exists()).toBe(false)
      expect(w.find('[data-testid="image-i4-not-stored"]').exists()).toBe(false)
      expect(w.find('[data-testid="image-i1-thumb"] img').exists()).toBe(true)
      expect(w.find('[data-testid="image-i1-stored"]').exists()).toBe(true)
      await w.get('[data-testid="image-i1-thumb"] img').trigger('error')
      expect(w.find('[data-testid="image-i1-stored"]').exists()).toBe(false)
      expect(w.find('[data-testid="decision-1-image-i1"] img').exists()).toBe(false)
      expect(w.find('[data-testid="decision-1-image-i1-zoom"]').exists()).toBe(false)
      expect(w.get('[data-testid="decision-1-image-i1"]').text()).toContain('Photo')
    })

    it('treats a failed image as no longer available everywhere it appears', async () => {
      const w = mountView(
        withImages({ sent: [{ ref: 'img_1', image: 'i1' }], reason: '' }, [
          { ...IMAGES[0], stored: true, key: 'ab12' },
          { ...IMAGES[0], id: 'i4', stored: true, key: 'ab12' },
        ]),
      )
      await w.get('[data-testid="decision-1-image-i1"] img').trigger('error')
      for (const id of ['i1', 'i4']) {
        expect(w.find(`[data-testid="image-${id}-gone"]`).exists()).toBe(true)
        expect(w.find(`[data-testid="image-${id}-stored"]`).exists()).toBe(false)
      }
      expect(w.find('img').exists()).toBe(false)
    })

    it('says a stored image without a key is no longer available, without requesting it', () => {
      const w = mountView(withImages({ sent: [{ ref: 'img_1', image: 'i1' }], reason: '' }, [{ ...IMAGES[0], stored: true, key: null }]))
      expect(w.get('[data-testid="image-i1-gone"]').text()).toBe('Image no longer available')
      expect(w.find('[data-testid="image-i1-stored"]').exists()).toBe(false)
      expect(w.find('[data-testid="image-i1-not-stored"]').exists()).toBe(false)
      expect(w.find('[data-testid="decision-1-image-i1-zoom"]').exists()).toBe(false)
      expect(w.find('img').exists()).toBe(false)
    })

    it('says an image was not stored, with no thumbnail and no room left for one', () => {
      const w = mountView(withImages({ sent: [{ ref: 'img_1', image: 'i1' }], reason: '' }))
      expect(w.get('[data-testid="image-i1-not-stored"]').text()).toBe('Not stored')
      expect(w.find('[data-testid="image-i1-stored"]').exists()).toBe(false)
      expect(w.find('[data-testid="image-i1-gone"]').exists()).toBe(false)
      expect(w.find('.has-thumbs').exists()).toBe(false)
      expect(w.find('img').exists()).toBe(false)
    })

    it.each([true, false])('does not say whether an image that was not fetched is stored (stored: %s)', (stored) => {
      const w = mountView(withImages({ sent: [], reason: '' }, [{ ...IMAGES[1], stored, key: null }, { ...IMAGES[2], stored, key: 'h3' }]))
      for (const id of ['i2', 'i3']) {
        for (const mark of ['stored', 'not-stored', 'gone', 'thumb']) expect(w.find(`[data-testid="image-${id}-${mark}"]`).exists()).toBe(false)
      }
      expect(w.find('.has-thumbs').exists()).toBe(false)
    })

    it('tells stored, no longer available and not stored apart in one execution chain', () => {
      const w = mountView(
        withImages({ sent: ['a', 'b', 'c'].map((image) => ({ ref: `img_${image}`, image })), reason: '' }, [
          { ...IMAGES[0], id: 'a', stored: true, key: 'AQAD_x-1' },
          { ...IMAGES[0], id: 'b', stored: true, key: null },
          { ...IMAGES[0], id: 'c', stored: false, key: 'AQAD_x-3' },
        ]),
      )
      const marks = (id: string) => ['thumb', 'stored', 'gone', 'not-stored'].filter((m) => w.find(`[data-testid="image-${id}-${m}"]`).exists())
      expect(marks('a')).toEqual(['thumb', 'stored'])
      expect(marks('b')).toEqual(['gone'])
      expect(marks('c')).toEqual(['not-stored'])
      expect(w.findAll('img').map((x) => x.attributes('src'))).toEqual(['/api/groups/12/images/AQAD_x-1', '/api/groups/12/images/AQAD_x-1'])
      expect(w.find('[data-testid="decision-1-image-a-zoom"]').exists()).toBe(true)
      expect(w.find('[data-testid="decision-1-image-b-zoom"]').exists()).toBe(false)
      expect(w.find('[data-testid="decision-1-image-c-zoom"]').exists()).toBe(false)
    })

    it('enlarges a sent image when its thumbnail is clicked, and closes it from the backdrop', async () => {
      const stored: NonNullable<Trace['images']> = [{ ...IMAGES[0], stored: true, key: 'ab12' }, IMAGES[1]]
      const w = mount(TraceView, {
        props: { trace: withImages({ sent: [{ ref: 'img_3f9a01c2', image: 'i1' }], reason: '' }, stored), graph: GRAPH, nodeKinds: KINDS, events: OPTIONS.events! },
        global: { plugins: [i18n], stubs: { BlueprintCanvas: CanvasStub, transition: false } },
      })
      expect(document.querySelector('[data-testid="image-zoom"]')).toBeNull()
      const chip = w.get('[data-testid="decision-1-image-i1-zoom"]')
      expect(chip.element.tagName).toBe('BUTTON')
      expect(chip.text()).toBe('Photoimg_3f9a01c2512 × 384')
      await chip.trigger('click')
      await flushPromises()
      const zoom = document.querySelector<HTMLElement>('[data-testid="image-zoom"]')!
      expect(zoom.querySelector('img')!.getAttribute('src')).toBe('/api/groups/12/images/ab12')
      expect(zoom.textContent).toContain('Photo')
      expect(zoom.textContent).toContain('512 × 384')
      expect(zoom.textContent).toContain('img_3f9a01c2')
      expect(document.documentElement.style.overflow).toBe('hidden')

      w.findComponent({ name: 'Modal' }).vm.$emit('update:show', false)
      await vi.waitFor(() => expect(document.querySelector('[data-testid="image-zoom"]')).toBeNull())
      expect(document.documentElement.style.overflow).toBe('')
      expect(w.findComponent({ name: 'Modal' }).props('maskClosable')).not.toBe(false)
    })

    it('shows the image storage level, with a warning when it was downgraded', () => {
      const plain = mountView(trace({ image_storage: { wanted: 'metadata', actual: 'metadata', downgraded: false } }))
      const tier = plain.get('[data-testid="trace-image-storage"]')
      expect(tier.text()).toContain('Image storage')
      expect(tier.text()).toContain('Metadata only')
      expect(tier.classes()).not.toContain('tone-warning')
      expect(plain.find('[data-testid="trace-image-storage-downgraded"]').exists()).toBe(false)
      const down = mountView(trace({ image_storage: { wanted: 'stored', actual: 'metadata', downgraded: true } }))
      const d = down.get('[data-testid="trace-image-storage"]')
      expect(d.classes()).toContain('tone-warning')
      expect(down.get('[data-testid="trace-image-storage-downgraded"]').text()).toBe('Downgraded: no permission')
      expect(down.get('[data-testid="trace-image-storage-wanted"]').text()).toBe('Store images')
      expect(down.get('[data-testid="trace-outcome"]').text()).toContain('Ended normally')
      expect(mountView(trace()).find('[data-testid="trace-image-storage"]').exists()).toBe(false)
    })

    it('shows the image texts in Chinese', () => {
      i18n.global.locale.value = 'zh-CN'
      const w = mountView(withImages({ sent: [], reason: 'llm_upstream_disallows_images' }))
      expect(w.get('[data-testid="image-i1-status"]').text()).toBe('取到')
      expect(w.get('[data-testid="image-i3-status"]').text()).toBe('下载失败')
      expect(w.get('[data-testid="decision-1-images-reason"]').text()).toBe('LLM上游不允许图片')
      const z = mountView(trace({ image_storage: { wanted: 'stored', actual: 'metadata', downgraded: true }, images: [{ ...IMAGES[0], stored: true, key: 'ab12' }] }))
      expect(z.get('[data-testid="trace-image-storage-downgraded"]').text()).toBe('已降级：没有权限')
      expect(z.get('[data-testid="image-i1-stored"]').text()).toBe('已存')
      expect(w.get('[data-testid="image-i1-not-stored"]').text()).toBe('未存')
      const g = mountView(trace({ images: [{ ...IMAGES[0], stored: true, key: null }] }))
      expect(g.get('[data-testid="image-i1-gone"]').text()).toBe('图片已失效')
    })
  })

  it('shows how a member joined', () => {
    const t = trace({
      event: 'member_join',
      snapshot: {
        v: 1,
        event: 'member_join',
        chat: { id: -100123, type: 'supergroup' },
        join: {
          date: 0,
          member: { id: 222, name: 'Bob', username: null, is_bot: false, is_premium: true },
          actor: { id: 333, name: 'Carol', username: 'carol', is_bot: false, is_premium: false },
          invite_link: null as never,
          via_join_request: false,
          via_chat_folder_invite_link: false,
        },
      },
    })
    i18n.global.locale.value = 'zh-CN'
    const w = mountView({ ...t, facts: { member_is_bot: false, added_by_admin: true } as unknown as Trace['facts'] })
    expect(w.find('[data-testid="fact-sender_is_admin"]').exists()).toBe(false)
    expect(w.get('[data-testid="fact-added_by_admin"]').text()).toContain('由群主或群管理员拉进来')
    expect(w.find('[data-testid="fact-member_is_bot"]').exists()).toBe(false)
    expect(w.text()).toContain('成员入群')
    expect(w.text()).toContain('Bob')
    expect(w.text()).toContain('被 Carol @carol 拉进来')
  })

  it('shows who asked to join, with bio, link and time', () => {
    i18n.global.locale.value = 'zh-CN'
    const w = mountView(
      trace({
        event: 'join_request',
        snapshot: {
          v: 1,
          event: 'join_request',
          chat: { id: -100123, type: 'supergroup' },
          join_request: {
            applicant: { id: 444, name: 'Dave', username: 'dave', is_bot: false, is_premium: false },
            bio: '卖币的',
            date: 1766138400,
            invite_link: { creator: { id: 1, name: 'Owner', username: null, is_bot: false, is_premium: false }, name: '春季活动' },
          },
        },
      }),
    )
    expect(w.get('[data-testid="snapshot-applicant"]').text()).toContain('Dave @dave')
    expect(w.get('[data-testid="snapshot-request-bio"]').text()).toContain('卖币的')
    expect(w.get('[data-testid="snapshot-request-link"]').text()).toContain('春季活动')
    expect(w.get('[data-testid="snapshot-request-date"]').text()).toMatch(/\d{2}:\d{2}:\d{2}/)
  })

  it('jumps to the failed step from the verdict', async () => {
    const failing = trace({
      outcome: 'failed',
      steps: [
        { node_id: 'src', kind: 'event_source', name: '消息源', started_at: '2026-12-19T10:00:00.120Z', duration_ms: 1, status: 'ok', port: 'out' },
        { node_id: 'k1', kind: 'decision', name: '金钱', started_at: '2026-12-19T10:00:00.121Z', duration_ms: 1, status: 'failed', port: null, error: { category: 'timeout', reason: 'deadline' } },
      ] as Step[],
    })
    Element.prototype.scrollIntoView = () => {}
    const w = mountView(failing)
    await w.get('[data-testid="trace-show-failed"]').trigger('click')
    expect(w.get('[data-testid="step-1"]').classes()).toContain('focused')
    expect(mountView(trace()).find('[data-testid="trace-show-failed"]').exists()).toBe(false)
  })

  describe('a dry run', () => {
    const DRY: Graph = {
      schema: 2,
      nodes: [
        ...GRAPH.nodes!,
        { id: 'a1', kind: 'delete_message', name: '删除', ref: 'a1', position: { x: 480, y: 0 }, config: {} },
        { id: 'a2', kind: 'dm_admins', name: '私聊', ref: 'a2', position: { x: 720, y: 0 }, config: { text: 'look', to: 'admins', selected: [] } },
      ],
      edges: GRAPH.edges,
    }
    const action = (over: Partial<ActionStep>): ActionStep => ({
      action: 'delete_message',
      result: 'dry_run',
      reason: '',
      raw: '',
      effective: '',
      target: { id: 111, name: 'Alice', channel: false },
      message_id: 42,
      seconds: null,
      text: '',
      truncated: false,
      reads: null,
      error: null as never,
      mentions: null,
      reply_to: null,
      delete_after: null,
      recipients: null,
      ...over,
    })
    const step = (over: Partial<Step>): Step => ({ node_id: 'x', kind: 'stop', name: '', started_at: '', duration_ms: 0, status: 'ok', port: 'out', ...over })
    const dry = (steps: Step[], over: Partial<Trace> = {}) => {
      const [src] = trace().steps!
      return mountView(trace({ trigger: 'dry_run', task_id: 'dry-ab12', recorded: null, steps: [src, ...steps], ...over }), DRY, OPTIONS.node_kinds!)
    }

    it('says it was a dry run in the header', () => {
      const w = dry([])
      expect(w.text()).toContain('Dry run')
      i18n.global.locale.value = 'zh-CN'
      expect(dry([]).text()).toContain('试跑')
    })

    it('shows what an action node would do, apart from what was really done', () => {
      const w = dry([step({ node_id: 'a1', kind: 'delete_message', name: '删除', action: action({}) })])
      const box = w.get('[data-testid="action-1"]')
      expect(box.classes()).toContain('is-dry')
      expect(w.get('[data-testid="action-1-would"]').text()).toBe('Would do')
      const r = w.get('[data-testid="action-1-result"]')
      expect(r.text()).toBe('Not carried out')
      expect(r.classes()).toContain('tone-dry')
      expect(r.classes()).not.toContain('tone-good')
      expect(w.get('[data-testid="step-1-dry"]').text()).toBe('Dry run')
      expect(w.get('[data-testid="step-1"]').find('.tone-good').exists()).toBe(false)
    })

    it('shows the text each admin would get', () => {
      i18n.global.locale.value = 'zh-CN'
      const w = dry([
        step({
          node_id: 'a2',
          kind: 'dm_admins',
          name: '私聊',
          action: action({
            action: 'dm_admins',
            target: null as never,
            message_id: null,
            text: 'look',
            recipients: [{ id: 7, name: 'Owner', result: 'dry_run', reason: '', merged: 0, text: 'look\nhttps://example.test/records/1' }],
          }),
        }),
      ])
      expect(w.get('[data-testid="action-1-would"]').text()).toBe('会做什么')
      expect(w.get('[data-testid="action-1-recipient-7"]').text()).toContain('没有真做')
      expect(w.get('[data-testid="action-1-recipient-7-text"]').text()).toContain('https://example.test/records/1')
    })

    it('keeps a failed planned action looking failed', () => {
      const w = dry([
        step({ node_id: 'a1', kind: 'delete_message', name: '删除', status: 'failed', port: '', error: { category: 'action', reason: 'other' } as StepError, action: action({ result: 'failed', reason: 'other' }) }),
      ])
      expect(w.get('[data-testid="action-1-result"]').classes()).toContain('tone-red')
      expect(w.find('[data-testid="step-1-dry"]').exists()).toBe(false)
      expect(w.get('[data-testid="action-1"]').classes()).not.toContain('is-dry')
    })

    it('says the record node would write an execution record, with the labels and the image storage of that moment', () => {
      const w = dry(
        [step({ node_id: 'r1', kind: 'record_sink', name: '记录', record: { would_record: true, labels: ['广告', 'spam'], image_storage: 'metadata', downgraded: true } })],
        { labels: ['广告', 'spam', 'later'] },
      )
      const box = w.get('[data-testid="record-1"]')
      expect(box.text()).toContain('Would write an execution record')
      expect(box.classes()).toContain('is-dry')
      expect(w.get('[data-testid="record-1-labels"]').findAll('li').map((l) => l.text())).toEqual(['广告', 'spam'])
      expect(w.get('[data-testid="record-1-storage"]').text()).toContain('Metadata only')
      expect(w.get('[data-testid="record-1-downgraded"]').text()).toBe('Downgraded: no permission')
      expect(w.find('[data-testid="step-1-dry"]').exists()).toBe(true)
      expect(w.find('[data-testid="trace-labels-unkept"]').exists()).toBe(false)
    })

    it('says when the record node had no labels yet', () => {
      i18n.global.locale.value = 'zh-CN'
      const w = dry([step({ node_id: 'r1', kind: 'record_sink', name: '记录', record: { would_record: true, labels: [], image_storage: 'stored', downgraded: false } })])
      expect(w.get('[data-testid="record-1"]').text()).toContain('会写执行记录')
      expect(w.get('[data-testid="record-1-labels"]').text()).toBe('没有标签')
      expect(w.get('[data-testid="record-1-storage"]').text()).toBe('存图片')
      expect(w.find('[data-testid="record-1-downgraded"]').exists()).toBe(false)
    })

    it('says the stop node would stop the blueprint folder', () => {
      const w = dry([step({ node_id: 's1', kind: 'stop', name: '终结', port: null, stop: 'would_stop' })])
      expect(w.get('[data-testid="stop-1"]').text()).toContain('Would stop this blueprint folder')
      expect(w.find('[data-testid="step-1-dry"]').exists()).toBe(true)
      i18n.global.locale.value = 'zh-CN'
      const z = dry([step({ node_id: 's1', kind: 'stop', name: '终结', port: null, stop: 'would_stop' })])
      expect(z.get('[data-testid="stop-1"]').text()).toContain('会终结本蓝图组')
    })

    it('shows none of this on a real execution', () => {
      const w = mountView(trace())
      expect(w.find('[data-testid^="record-"]').exists()).toBe(false)
      expect(w.find('[data-testid^="stop-"]').exists()).toBe(false)
      expect(w.find('.tone-dry').exists()).toBe(false)
    })
  })
})
