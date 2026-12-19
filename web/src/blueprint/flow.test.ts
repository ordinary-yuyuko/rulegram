import { describe, expect, it } from 'vitest'
import type { Graph } from '../api/gen/types.gen'
import { flowToGraph, graphToFlow, isValidConnection, newId, portLookup, portTable, uniqueName } from './flow'

const GRAPH: Graph = {
  schema: 1,
  nodes: [
    {
      id: 'src',
      kind: 'event_source',
      name: '消息源',
      position: { x: 0, y: 0 },
      config: { event: 'message', edits: false, exclude: { admins: true, bots: true, channel_forwards: true }, sender_profile: true },
    },
    {
      id: 'k3f9a2',
      kind: 'decision',
      name: '金钱',
      position: { x: 240, y: 12.5 },
      config: {
        llm_upstream: { kind: 'platform', id: 3 },
        model: { preset_id: 11 },
        blocks: ['message', 'sender'],
        questions: [
          { name: 'money', type: 'yes_no', instructions: '是否包含金钱相关内容', options: [] },
          { name: 'kind', type: 'choice', instructions: '哪一类', options: [{ name: 'ad', description: '推广' }, { name: 'chat', description: '' }] },
        ],
      },
    },
    { id: 'r1', kind: 'record_sink', name: '记录', position: { x: 480, y: 0 }, config: { label: null } },
    { id: 's1', kind: 'stop', name: '终结', position: { x: 480, y: 160 }, config: {} },
  ],
  edges: [
    { id: 'e1', from: { node: 'src', port: 'out' }, to: { node: 'k3f9a2', port: 'in' } },
    { id: 'e2', from: { node: 'k3f9a2', port: 'out' }, to: { node: 'r1', port: 'in' } },
  ],
}

const KINDS = [
  { kind: 'event_source', inputs: [], outputs: ['out'] },
  { kind: 'decision', inputs: ['in'], outputs: ['out'] },
  { kind: 'record_sink', inputs: ['in'], outputs: [] },
  { kind: 'stop', inputs: ['in'], outputs: ['out'] },
]

describe('graphToFlow / flowToGraph', () => {
  it('round-trips a graph without losing fields', () => {
    const { nodes, edges } = graphToFlow(GRAPH)
    expect(flowToGraph(nodes, edges)).toEqual(GRAPH)
  })

  it('maps nodes and edges onto the canvas shape', () => {
    const { nodes, edges } = graphToFlow(GRAPH)
    expect(nodes[1]).toMatchObject({ id: 'k3f9a2', type: 'decision', position: { x: 240, y: 12.5 }, data: { name: '金钱' } })
    expect(nodes[0].deletable).toBe(false)
    expect(nodes[1].deletable).toBe(true)
    expect(edges[0]).toEqual({ id: 'e1', source: 'src', sourceHandle: 'out', target: 'k3f9a2', targetHandle: 'in' })
  })

  it('copies config so canvas edits do not reach the source graph', () => {
    const { nodes, edges } = graphToFlow(GRAPH)
    ;(nodes[2].data.config as { label: string | null }).label = 'changed'
    expect(GRAPH.nodes![2].config).toEqual({ label: null })
    const back = flowToGraph(nodes, edges)
    ;(nodes[2].data.config as { label: string | null }).label = 'again'
    expect(back.nodes![2].config).toEqual({ label: 'changed' })
  })

  it('ignores canvas-only node state', () => {
    const { nodes, edges } = graphToFlow(GRAPH)
    const decorated = nodes.map((n) => ({ ...n, selected: true, dragging: false, measured: { width: 168, height: 107 } }))
    expect(flowToGraph(decorated, edges.map((e) => ({ ...e, selected: true, class: 'x' })))).toEqual(GRAPH)
  })
})

describe('isValidConnection', () => {
  const { nodes, edges } = graphToFlow(GRAPH)
  const ports = portLookup(nodes, portTable(KINDS))
  const conn = (source: string, sourceHandle: string, target: string, targetHandle: string) => ({ source, sourceHandle, target, targetHandle })

  it('accepts an output port to an input port', () => {
    expect(isValidConnection(conn('k3f9a2', 'out', 's1', 'in'), edges.filter((e) => e.id !== 'e2'), ports)).toBe(true)
  })

  it('rejects anything but output to input', () => {
    expect(isValidConnection(conn('r1', 'in', 's1', 'in'), [], ports)).toBe(false)
    expect(isValidConnection(conn('s1', 'out', 'src', 'out'), [], ports)).toBe(false)
    expect(isValidConnection(conn('s1', 'missing', 'r1', 'in'), [], ports)).toBe(false)
    expect(isValidConnection(conn('ghost', 'out', 'r1', 'in'), [], ports)).toBe(false)
  })

  it('rejects a connection to the same node', () => {
    expect(isValidConnection(conn('s1', 'out', 's1', 'in'), [], ports)).toBe(false)
  })

  it('rejects a connection that closes a cycle', () => {
    const chain = [...edges, { id: 'e3', source: 'r1', sourceHandle: 'out', target: 's1', targetHandle: 'in' }]
    expect(isValidConnection(conn('s1', 'out', 'k3f9a2', 'in'), chain, ports)).toBe(false)
    expect(isValidConnection(conn('s1', 'out', 'k3f9a2', 'in'), edges, ports)).toBe(true)
  })

  it('rejects a second edge from an output port that already has one', () => {
    expect(isValidConnection(conn('k3f9a2', 'out', 's1', 'in'), edges, ports)).toBe(false)
  })

  it('accepts an edge already in the graph when it is checked again', () => {
    expect(isValidConnection(edges[1], edges, ports)).toBe(true)
  })

  it('takes ports from the node kind table', () => {
    const noOut = portLookup(nodes, portTable(KINDS.map((k) => (k.kind === 'stop' ? { ...k, outputs: [] } : k))))
    expect(isValidConnection(conn('s1', 'out', 'r1', 'in'), [], noOut)).toBe(false)
  })
})

describe('ids and names', () => {
  it('makes ids that match the graph rule and are not taken', () => {
    const id = newId(['abc'])
    expect(id).toMatch(/^[A-Za-z0-9_-]{1,32}$/)
    expect(id).not.toBe('abc')
  })

  it('makes names unique within the graph', () => {
    expect(uniqueName('记录', ['消息源'])).toBe('记录')
    expect(uniqueName('记录', ['记录', '记录 2'])).toBe('记录 3')
  })
})
