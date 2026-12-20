import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref } from 'vue'
import type { Graph } from '../api/gen/types.gen'
import { i18n } from '../i18n'
import BlueprintCanvas from './BlueprintCanvas.vue'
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

function mountCanvas(readonly = false, graph = GRAPH, inputs?: ConditionInputs) {
  const flow = graphToFlow(graph)
  const nodes = ref<CanvasNode[]>(flow.nodes)
  const edges = ref<CanvasEdge[]>(flow.edges)
  const table = portTable(OPTIONS)
  const Host = defineComponent(() => () =>
    h('div', { style: 'width: 800px; height: 400px' }, [
      h(BlueprintCanvas, {
        nodes: nodes.value,
        edges: edges.value,
        readonly,
        ports: portLookup(nodes.value, table, inputs && { inputs, edges: edges.value }),
        typeGroups: table.typeGroups,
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

  it('draws the edge leaving No dashed, and Yes solid', async () => {
    const { edges } = mountCanvas(false, CONDITION, INPUTS)
    await flushPromises()
    const cls = Object.fromEntries(edges.value.map((e) => [e.id, String(e.class)]))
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
    expect(String(edges.value.find((e) => e.id === 'e1')!.class)).toContain('has-error')
  })
})
