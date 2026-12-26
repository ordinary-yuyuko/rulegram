import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, nextTick, ref } from 'vue'
import type { Graph } from '../api/gen/types.gen'
import { i18n } from '../i18n'
import { VueFlow } from '@xyflow/vue'
import BlueprintCanvas from './BlueprintCanvas.vue'
import ConnectionWatch from './ConnectionWatch.vue'
import { flowToGraph, graphToFlow, type CanvasEdge, type CanvasNode } from './flow'
import { portLookup, portTable, type ConditionInputs } from './ports'
import { OPTIONS } from './ports.fixture'

const GRAPH: Graph = {
  schema: 2,
  nodes: [
    { id: 'src', kind: 'event_source', name: '消息源', ref: 'src', position: { x: 0, y: 0 }, config: { event: 'member_join' } },
    { id: 'k1', kind: 'decision', name: '金钱', ref: 'd1', position: { x: 240, y: 0 }, config: {} },
    { id: 'k2', kind: 'decision', name: '广告', ref: 'd2', position: { x: 480, y: 0 }, config: {} },
  ],
  edges: [
    { id: 'e1', from: { node: 'src', port: 'out' }, to: { node: 'k1', port: 'in' } },
    { id: 'e2', from: { node: 'src', port: 'message' }, to: { node: 'k1', port: 'event' } },
    { id: 'e3', from: { node: 'k1', port: 'result' }, to: { node: 'k2', port: 'event' } },
    { id: 'e4', from: { node: 'k1', port: 'out' }, to: { node: 'k2', port: 'ghost' } },
  ],
}

const CONDITION: Graph = {
  schema: 2,
  nodes: [
    { id: 'src', kind: 'event_source', name: '消息源', ref: 'src', position: { x: 0, y: 0 }, config: { event: 'message' } },
    { id: 'k1', kind: 'decision', name: '金钱', ref: 'd1', position: { x: 240, y: 0 }, config: {} },
    { id: 'c1', kind: 'condition', name: '条件', ref: 'c1', position: { x: 480, y: 0 }, config: { expr: 'd1.money.prob >= 0.5 and src.reply_sender != nil' } },
    { id: 's1', kind: 'stop', name: '终结', ref: 's1', position: { x: 720, y: 0 }, config: {} },
  ],
  edges: [
    { id: 'e1', from: { node: 'k1', port: 'result' }, to: { node: 'c1', port: 'd1' } },
    { id: 'e2', from: { node: 'c1', port: 'yes' }, to: { node: 's1', port: 'in' } },
    { id: 'e3', from: { node: 'c1', port: 'no' }, to: { node: 's1', port: 'in' } },
  ],
}

const INPUTS: ConditionInputs = new Map([
  [
    'c1',
    [
      { port: 'd1', node: 'k1', var: 'result', type: 'decision', from: 0, to: 2 },
      { port: 'src.reply_sender', node: 'src', var: 'reply_sender', type: 'participant', from: 25, to: 41 },
    ],
  ],
])

function edgeClass(e: CanvasEdge | undefined): string {
  const c = e?.class
  if (typeof c !== 'string') throw new Error(`edge class is not a string: ${typeof c}`)
  return c
}

function mountCanvas(
  readonly = false,
  graph = GRAPH,
  inputs?: ConditionInputs,
  edgeWarnings?: Map<string, string>,
  options: Parameters<typeof portTable>[0] = OPTIONS,
  extra: { walkedNodes?: Map<string, { step: number; failed: boolean }>; walkedEdges?: Set<string> } = {},
) {
  const flow = graphToFlow(graph)
  const nodes = ref<CanvasNode[]>(flow.nodes)
  const edges = ref<CanvasEdge[]>(flow.edges)
  const table = portTable(options)
  const Host = defineComponent(() => () =>
    h('div', { style: 'width: 800px; height: 400px' }, [
      h(BlueprintCanvas, {
        nodes: nodes.value,
        edges: edges.value,
        readonly,
        ports: portLookup(nodes.value, table, inputs && { inputs, edges: edges.value }),
        typeGroups: table.typeGroups,
        edgeWarnings,
        ...extra,
        'onUpdate:nodes': (v: CanvasNode[]) => (nodes.value = v),
        'onUpdate:edges': (v: CanvasEdge[]) => (edges.value = v),
      }),
    ]),
  )
  const wrapper = mount(Host, { global: { plugins: [i18n] }, attachTo: document.body })
  return { wrapper, nodes, edges }
}

enableAutoUnmount(afterEach)

describe('BlueprintCanvas', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    )
  })
  afterEach(() => vi.unstubAllGlobals())

  it.each([false, true])('keeps loaded edges that no longer fit their ports (readonly %s)', async (readonly) => {
    const { wrapper, nodes, edges } = mountCanvas(readonly)
    await flushPromises()
    expect(edges.value.map((e) => e.id)).toEqual(['e1', 'e2', 'e3', 'e4'])
    expect(flowToGraph(nodes.value, edges.value).edges).toEqual(GRAPH.edges)
    expect(wrapper.find('[data-testid="canvas-counts"]').text()).toContain('4')
  })

  it('speaks the canvas in the interface language and names the zoom group', async () => {
    const locale = i18n.global.locale.value
    onTestFinished(() => void (i18n.global.locale.value = locale))
    const { wrapper } = mountCanvas()
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    expect(wrapper.get('.bp-zoom').attributes('aria-label')).toBe('缩放')
    expect(document.body.textContent).toContain('按回车或空格选中节点')
    expect(wrapper.get('.bp-zoom-value').attributes('aria-live')).toBeUndefined()
  })

  it('draws a placeholder port for an edge whose port is gone', async () => {
    const { wrapper } = mountCanvas()
    await flushPromises()
    const src = wrapper.get('[data-testid="node-src"]')
    expect(src.find('.bp-port.stray[data-handleid="message"]').exists()).toBe(true)
    expect(src.find('.bp-port[data-handleid="member"]').classes()).not.toContain('stray')
    expect(wrapper.get('[data-testid="node-k2"]').find('.bp-port.stray[data-handleid="ghost"]').exists()).toBe(true)
  })
  it('draws a condition node with its expression, labelled branches and typed ref inputs', async () => {
    const { wrapper } = mountCanvas(false, CONDITION, INPUTS)
    const locale = i18n.global.locale.value
    onTestFinished(() => void (i18n.global.locale.value = locale))
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    const node = wrapper.get('[data-testid="node-c1"]')
    const expr = node.get('[data-testid="node-expr-c1"]')
    expect(expr.text()).toBe('d1.money.prob >= 0.5 and src.reply_sender != nil')
    expect(expr.attributes('title')).toBe('d1.money.prob >= 0.5 and src.reply_sender != nil')
    expect(expr.classes()).toContain('mono')
    expect(node.classes()).toContain('cat-condition')
    const labels = node.findAll('.bp-port-label').map((l) => [l.text(), l.classes().includes('mono')])
    expect(labels).toEqual([
      ['d1', true],
      ['src.reply_sender', true],
      ['是', false],
      ['否', false],
    ])
    expect(node.get('.bp-port[data-handleid="d1"]').classes()).toEqual(expect.arrayContaining(['data', 'bp-type-decision', 'linked']))
    expect(node.get('.bp-port[data-handleid="src.reply_sender"]').classes()).toEqual(expect.arrayContaining(['data', 'bp-type-participant']))
    expect(node.get('.bp-port[data-handleid="yes"]').classes()).toContain('exec')
  })

  it('draws optional data inputs dashed and named as optional until connected, and names fixed inputs in the interface language', async () => {
    const options = {
      ...OPTIONS,
      node_kinds: [
        ...OPTIONS.node_kinds!,
        {
          kind: 'send_message',
          ref_prefix: 'a',
          ports: [
            { name: 'in', kind: 'exec_in' as const, required: true },
            { name: '@mention', kind: 'data_in' as const, type: 'participant', required: false },
            { name: '@reply', kind: 'data_in' as const, type: 'message', required: false },
            { name: 'out', kind: 'exec_out' as const },
          ],
        },
      ],
    }
    const graph: Graph = {
      schema: 2,
      nodes: [
        { id: 'src', kind: 'event_source', name: '消息源', ref: 'src', position: { x: 0, y: 0 }, config: { event: 'message' } },
        { id: 'm1', kind: 'send_message', name: '提醒', ref: 'a1', position: { x: 240, y: 0 }, config: { text: '{{ d1.ad.answer }} 第一行\n第二行', mention_admins: false, mentions: [], delete_after: 60 } },
      ],
      edges: [{ id: 'e1', from: { node: 'src', port: 'sender' }, to: { node: 'm1', port: '@mention' } }],
    }
    const inputs: ConditionInputs = new Map([['m1', [{ port: 'd1', node: 'k1', var: 'result', type: 'decision', from: 3, to: 5 }]]])
    const { wrapper } = mountCanvas(false, graph, inputs, undefined, options)
    const locale = i18n.global.locale.value
    onTestFinished(() => void (i18n.global.locale.value = locale))
    i18n.global.locale.value = 'zh-CN'
    await flushPromises()
    const node = wrapper.get('[data-testid="node-m1"]')
    expect(node.classes()).toContain('cat-action')
    expect(node.findAll('.bp-port-cell.in .bp-port-label').map((l) => l.text())).toEqual(['@', '回复（可选）', 'd1'])
    expect(node.get('.bp-port[data-handleid="@reply"]').classes()).toContain('optional')
    expect(node.get('.bp-port[data-handleid="@mention"]').classes()).not.toContain('optional')
    expect(node.get('.bp-port[data-handleid="@mention"]').classes()).toContain('linked')
    expect(node.get('.bp-port[data-handleid="d1"]').classes()).not.toContain('optional')
    expect(node.find('[data-testid="port-unconnected-m1-@reply"]').exists()).toBe(false)
    const text = node.get('[data-testid="node-text-m1"]')
    expect(text.text()).toBe('{{ d1.ad.answer }} 第一行')
    expect(text.attributes('title')).toBe('{{ d1.ad.answer }} 第一行\n第二行')
    expect(node.get('[data-testid="action-summary-m1"]').text()).toContain('· 60 秒后删除')
  })

  describe('right-drag box selection', () => {
    const at = (type: string, x: number, y: number, target: EventTarget = window) =>
      target.dispatchEvent(new MouseEvent(type, { button: 2, clientX: x, clientY: y, bubbles: true, cancelable: true }))

    async function boxSelect(readonly: boolean, from: [number, number], to: [number, number]) {
      const m = mountCanvas(readonly)
      await flushPromises()
      const flow = m.wrapper.findComponent(VueFlow).vm as unknown as { setViewport: (v: { x: number; y: number; zoom: number }) => Promise<boolean> }
      await flow.setViewport({ x: 0, y: 0, zoom: 1 })
      const pane = m.wrapper.get('.vue-flow__pane').element
      at('pointerdown', ...from, pane)
      at('pointermove', ...to)
      await nextTick()
      const drawn = m.wrapper.find('[data-testid="marquee"]').exists()
      at('pointerup', ...to)
      await flushPromises()
      return { ...m, drawn, pane }
    }

    const picked = (nodes: CanvasNode[]) => nodes.filter((n) => n.selected).map((n) => n.id)
    const selections = (w: ReturnType<typeof mountCanvas>['wrapper']) =>
      w.findComponent(BlueprintCanvas).emitted('select') as [{ node: string | null; edge: string | null }][] | undefined

    it('selects every node the box touches, and closes the single-node selection', async () => {
      const { wrapper, nodes, drawn } = await boxSelect(false, [-20, -20], [300, 40])
      expect(drawn).toBe(true)
      expect(picked(nodes.value)).toEqual(['src', 'k1'])
      expect(selections(wrapper)?.at(-1)).toEqual([{ node: null, edge: null }])
      expect(wrapper.find('[data-testid="marquee"]').exists()).toBe(false)
    })

    it('selects a lone node as the inspected node', async () => {
      const { wrapper, nodes } = await boxSelect(false, [470, -20], [500, 40])
      expect(picked(nodes.value)).toEqual(['k2'])
      expect(selections(wrapper)?.at(-1)).toEqual([{ node: 'k2', edge: null }])
    })

    it('treats a right click without movement as no selection, and swallows the pane menu', async () => {
      const { nodes, drawn, pane } = await boxSelect(false, [-20, -20], [-18, -19])
      expect(drawn).toBe(false)
      expect(picked(nodes.value)).toEqual([])
      expect(at('contextmenu', 0, 0, pane)).toBe(false)
    })

    it('does nothing on a read-only canvas', async () => {
      const { nodes, drawn, pane } = await boxSelect(true, [-20, -20], [300, 40])
      expect(drawn).toBe(false)
      expect(picked(nodes.value)).toEqual([])
      expect(at('contextmenu', 0, 0, pane)).toBe(true)
    })
  })

  it('draws the edge leaving No dashed, and Yes solid', async () => {
    const { edges } = mountCanvas(false, CONDITION, INPUTS)
    await flushPromises()
    const cls = Object.fromEntries(edges.value.map((e) => [e.id, edgeClass(e)]))
    expect(cls.e3).toContain('branch-no')
    expect(cls.e3).toContain('exec')
    expect(cls.e2).not.toContain('branch-no')
    expect(cls.e1).toContain('bp-type-decision')
    expect(cls.e1).not.toContain('has-error')
  })

  it('marks an edge on a data input the expression no longer uses as an error', async () => {
    const { wrapper, edges } = mountCanvas(false, CONDITION, new Map([['c1', []]]))
    await flushPromises()
    expect(wrapper.get('[data-testid="node-c1"]').find('.bp-port.stray[data-handleid="d1"]').exists()).toBe(true)
    expect(edgeClass(edges.value.find((e) => e.id === 'e1'))).toContain('has-error')
  })
  it('draws a warned data edge in the warning style and names the warning on hover', async () => {
    const { wrapper, edges } = mountCanvas(false, CONDITION, INPUTS, new Map([['e1', 'may read nil']]))
    await flushPromises()
    expect(edgeClass(edges.value.find((e) => e.id === 'e1'))).toContain('has-warning')
    expect(edgeClass(edges.value.find((e) => e.id === 'e2'))).not.toContain('has-warning')
    const flow = wrapper.findComponent(VueFlow)
    flow.vm.$emit('edgeMouseEnter', { event: new MouseEvent('mouseenter', { clientX: 40, clientY: 30 }), edge: { id: 'e1' } })
    await flushPromises()
    expect(wrapper.get('[data-testid="edge-hint"]').text()).toBe('may read nil')
    flow.vm.$emit('edgeMouseLeave', { event: new MouseEvent('mouseleave'), edge: { id: 'e1' } })
    await flushPromises()
    expect(wrapper.find('[data-testid="edge-hint"]').exists()).toBe(false)
    flow.vm.$emit('edgeMouseEnter', { event: new MouseEvent('mouseenter'), edge: { id: 'e2' } })
    await flushPromises()
    expect(wrapper.find('[data-testid="edge-hint"]').exists()).toBe(false)
  })

  it('leaves every exec edge undimmed when no walked edges are given', async () => {
    const { edges } = mountCanvas(true, CONDITION, INPUTS)
    await flushPromises()
    for (const e of edges.value) {
      expect(edgeClass(e)).not.toContain('dim')
      expect(edgeClass(e)).not.toContain('walked')
    }
  })

  it('marks walked nodes with their step and dims the rest, without touching the bound nodes', async () => {
    const walkedNodes = new Map([
      ['k1', { step: 1, failed: false }],
      ['c1', { step: 2, failed: true }],
    ])
    const { wrapper, nodes } = mountCanvas(false, CONDITION, INPUTS, undefined, OPTIONS, { walkedNodes, walkedEdges: new Set(['e1']) })
    await flushPromises()
    const k1 = wrapper.get('[data-testid="node-k1"]')
    expect(k1.attributes('data-step')).toBe('1')
    expect(k1.classes()).toContain('trace-walked')
    expect(k1.classes()).not.toContain('trace-failed')
    const c1 = wrapper.get('[data-testid="node-c1"]')
    expect(c1.attributes('data-step')).toBe('2')
    expect(c1.classes()).toEqual(expect.arrayContaining(['trace-walked', 'trace-failed']))
    const s1 = wrapper.get('[data-testid="node-s1"]')
    expect(s1.attributes('data-step')).toBeUndefined()
    expect(s1.classes()).toContain('trace-dim')
    for (const n of nodes.value) {
      expect(n.class).toBeUndefined()
      expect(n.domAttributes).toBeUndefined()
    }
  })

  describe('while dragging a connection', () => {
    const cell = (w: ReturnType<typeof mountCanvas>['wrapper'], node: string, port: string) =>
      w.get(`[data-testid="node-${node}"]`).get(`.bp-port[data-handleid="${port}"]`).element.closest('.bp-port-cell')!.classList

    async function start(node: string, handleId: string, handleType: 'source' | 'target' = 'source') {
      const m = mountCanvas(false, CONDITION, INPUTS)
      await flushPromises()
      m.wrapper.findComponent(VueFlow).vm.$emit('connectStart', { nodeId: node, handleId, handleType })
      await nextTick()
      return m
    }

    function over(w: ReturnType<typeof mountCanvas>['wrapper'], nodeId: string, id: string, type: 'source' | 'target' = 'target') {
      w.findComponent(ConnectionWatch).vm.$emit('change', {
        inProgress: true,
        isValid: false,
        toHandle: { nodeId, id, type },
        pointer: { x: 120, y: 60 },
      })
      return nextTick()
    }

    it('highlights the ports it can connect to and dims the rest', async () => {
      const { wrapper } = await start('src', 'reply_sender')
      expect(cell(wrapper, 'src', 'reply_sender')).toContain('drag-from')
      expect(cell(wrapper, 'c1', 'src.reply_sender')).toContain('drag-ok')
      expect(cell(wrapper, 'c1', 'd1')).toContain('drag-blocked')
      expect(cell(wrapper, 'c1', 'in')).toContain('drag-blocked')
      expect(cell(wrapper, 'k1', 'event')).toContain('drag-blocked')
      expect(cell(wrapper, 'src', 'sender')).toContain('drag-blocked')
      wrapper.findComponent(VueFlow).vm.$emit('connectEnd', { event: new MouseEvent('mouseup'), connectionState: { toHandle: null, isValid: null } })
      await nextTick()
      expect(cell(wrapper, 'c1', 'src.reply_sender')).not.toContain('drag-ok')
      expect(cell(wrapper, 'c1', 'd1')).not.toContain('drag-blocked')
    })

    it('works from an input too', async () => {
      const { wrapper } = await start('s1', 'in', 'target')
      expect(cell(wrapper, 's1', 'in')).toContain('drag-from')
      expect(cell(wrapper, 'k1', 'out')).toContain('drag-ok')
      expect(cell(wrapper, 'c1', 'yes')).toContain('drag-ok')
      expect(cell(wrapper, 'k1', 'result')).toContain('drag-blocked')
    })

    it('names the reason beside the pointer over a port it cannot connect to', async () => {
      const { wrapper } = await start('src', 'sender')
      await over(wrapper, 'c1', 'src.reply_sender')
      const tip = wrapper.get('[data-testid="connect-hint"]')
      expect(tip.text()).toBe('This input needs src.reply_sender')
      expect(tip.attributes('style')).toContain('left: 134px')
      await over(wrapper, 'k1', 'event')
      expect(wrapper.get('[data-testid="connect-hint"]').text()).toBe('Needs Event (Message, Join event), this is Participant')
      await over(wrapper, 'k1', 'out', 'source')
      expect(wrapper.get('[data-testid="connect-hint"]').text()).toBe('Cannot connect here')
    })

    it('says nothing over a port it can connect to', async () => {
      const { wrapper } = await start('src', 'reply_sender')
      await over(wrapper, 'c1', 'src.reply_sender')
      expect(wrapper.find('[data-testid="connect-hint"]').exists()).toBe(false)
    })

    it('keeps the reason for a moment after dropping on a port it cannot connect to', async () => {
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
      onTestFinished(() => void vi.useRealTimers())
      const { wrapper } = await start('k1', 'result')
      await over(wrapper, 'k1', 'event')
      wrapper.findComponent(ConnectionWatch).vm.$emit('change', { inProgress: false, toHandle: null })
      wrapper.findComponent(VueFlow).vm.$emit('connectEnd', {
        event: new MouseEvent('mouseup', { clientX: 40, clientY: 30 }),
        connectionState: { toHandle: { nodeId: 'k1', id: 'event', type: 'target' }, isValid: false },
      })
      await nextTick()
      const tip = wrapper.get('[data-testid="connect-hint"]')
      expect(tip.text()).toBe('Cannot connect a node to itself')
      expect(tip.classes()).toContain('dropped')
      vi.advanceTimersByTime(2400)
      await nextTick()
      expect(wrapper.find('[data-testid="connect-hint"]').exists()).toBe(false)
    })
  })
})
