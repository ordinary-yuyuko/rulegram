import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref } from 'vue'
import type { Graph } from '../api/gen/types.gen'
import { i18n } from '../i18n'
import BlueprintCanvas from './BlueprintCanvas.vue'
import { flowToGraph, graphToFlow, type CanvasEdge, type CanvasNode } from './flow'
import { portLookup, portTable } from './ports'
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

function mountCanvas(readonly = false) {
  const flow = graphToFlow(GRAPH)
  const nodes = ref<CanvasNode[]>(flow.nodes)
  const edges = ref<CanvasEdge[]>(flow.edges)
  const table = portTable(OPTIONS)
  const Host = defineComponent(() => () =>
    h('div', { style: 'width: 800px; height: 400px' }, [
      h(BlueprintCanvas, {
        nodes: nodes.value,
        edges: edges.value,
        readonly,
        ports: portLookup(nodes.value, table),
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
})
