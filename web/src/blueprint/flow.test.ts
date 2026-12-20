import { describe, expect, it } from 'vitest'
import type { Graph } from '../api/gen/types.gen'
import { flowToGraph, graphToFlow, isValidConnection, newId, uniqueName } from './flow'
import { portLookup, portTable } from './ports'
import { OPTIONS } from './ports.fixture'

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
      id: 'k3f9a2',
      kind: 'decision',
      name: '金钱',
      ref: 'd1',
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
    { id: 'r1', kind: 'record_sink', name: '记录', ref: 'r1', position: { x: 480, y: 0 }, config: { label: null } },
    { id: 's1', kind: 'stop', name: '终结', ref: 's1', position: { x: 480, y: 160 }, config: {} },
  ],
  edges: [
    { id: 'e1', from: { node: 'src', port: 'out' }, to: { node: 'k3f9a2', port: 'in' } },
    { id: 'e2', from: { node: 'k3f9a2', port: 'out' }, to: { node: 'r1', port: 'in' } },
    { id: 'e3', from: { node: 'src', port: 'message' }, to: { node: 'k3f9a2', port: 'event' } },
  ],
}

describe('graphToFlow / flowToGraph', () => {
  it('round-trips a graph without losing fields', () => {
    const { nodes, edges } = graphToFlow(GRAPH)
    expect(flowToGraph(nodes, edges)).toEqual(GRAPH)
  })

  it('maps nodes and edges onto the canvas shape', () => {
    const { nodes, edges } = graphToFlow(GRAPH)
    expect(nodes[1]).toMatchObject({ id: 'k3f9a2', type: 'decision', position: { x: 240, y: 12.5 }, data: { name: '金钱', ref: 'd1' } })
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

  it('writes schema 2 and keeps a missing ref empty', () => {
    const { nodes, edges } = graphToFlow({ schema: 2, nodes: [{ id: 'x', kind: 'stop', name: 'n', position: { x: 0, y: 0 }, config: {} }], edges: [] })
    expect(nodes[0].data.ref).toBe('')
    expect(flowToGraph(nodes, edges).schema).toBe(2)
  })

  it('ignores canvas-only node state', () => {
    const { nodes, edges } = graphToFlow(GRAPH)
    const decorated = nodes.map((n) => ({ ...n, selected: true, dragging: false, measured: { width: 168, height: 107 } }))
    expect(flowToGraph(decorated, edges.map((e) => ({ ...e, selected: true, class: 'x' })))).toEqual(GRAPH)
  })
})

describe('isValidConnection', () => {
  const table = portTable(OPTIONS)
  const { nodes, edges } = graphToFlow(GRAPH)
  const extra = [
    { id: 'k2', type: 'decision', data: { ref: 'd2', config: {} } },
    { id: 'c1', type: 'condition', data: { ref: 'c1', config: {} } },
    { id: 'c2', type: 'condition', data: { ref: 'c2', config: {} } },
  ]
  const ports = portLookup([...nodes, ...extra], table)
  const conn = (source: string, sourceHandle: string, target: string, targetHandle: string) => ({ source, sourceHandle, target, targetHandle })
  const edge = (id: string, source: string, sourceHandle: string, target: string, targetHandle: string) => ({ id, ...conn(source, sourceHandle, target, targetHandle) })
  const ok = (c: ReturnType<typeof conn>, list: Parameters<typeof isValidConnection>[1] = []) => isValidConnection(c, list, ports, table)

  it('accepts an execution output to an execution input', () => {
    expect(ok(conn('k3f9a2', 'out', 's1', 'in'), edges.filter((e) => e.id !== 'e2'))).toBe(true)
  })

  it('rejects unknown ports and input to output', () => {
    expect(ok(conn('r1', 'in', 's1', 'in'))).toBe(false)
    expect(ok(conn('s1', 'out', 'src', 'out'))).toBe(false)
    expect(ok(conn('s1', 'missing', 'r1', 'in'))).toBe(false)
    expect(ok(conn('ghost', 'out', 'r1', 'in'))).toBe(false)
  })

  it('rejects a connection to the same node', () => {
    expect(ok(conn('s1', 'out', 's1', 'in'))).toBe(false)
  })

  it('keeps execution ports and data ports apart', () => {
    expect(ok(conn('src', 'out', 'k2', 'event'))).toBe(false)
    expect(ok(conn('src', 'message', 'k2', 'in'))).toBe(false)
  })

  it('allows one edge per execution output, many per execution input', () => {
    expect(ok(conn('c1', 'yes', 's1', 'in'), [edge('x', 'c1', 'yes', 'r1', 'in')])).toBe(false)
    expect(ok(conn('c2', 'no', 'k2', 'in'), [edge('x', 'c1', 'no', 'k2', 'in')])).toBe(true)
  })

  it('allows one edge per data input, many per variable', () => {
    const read = [edge('x', 'src', 'message', 'k2', 'event')]
    expect(ok(conn('src', 'reply_message', 'k2', 'event'), read)).toBe(false)
    expect(ok(conn('src', 'message', 'k3f9a2', 'event'), read)).toBe(true)
  })

  it('matches blueprint types, with event as a type group', () => {
    expect(ok(conn('k3f9a2', 'result', 'k2', 'event'))).toBe(false)
    expect(ok(conn('src', 'sender', 'k2', 'event'))).toBe(false)
    expect(ok(conn('src', 'reply_message', 'k2', 'event'))).toBe(true)
  })

  it('rejects an execution cycle but ignores data edges for it', () => {
    const chain = [...edges, edge('e9', 'r1', 'out', 's1', 'in')]
    expect(ok(conn('s1', 'out', 'k3f9a2', 'in'), chain)).toBe(false)
    expect(ok(conn('s1', 'out', 'k3f9a2', 'in'), edges)).toBe(true)
    expect(ok(conn('k2', 'out', 'k3f9a2', 'in'), [edge('x', 'k3f9a2', 'result', 'k2', 'event')])).toBe(true)
  })

  it('accepts an edge already in the graph when it is checked again', () => {
    expect(isValidConnection(edges[1], edges, ports, table)).toBe(true)
  })

  it('takes source variables from the event in its config', () => {
    const join = portLookup(
      nodes.map((n) => (n.id === 'src' ? { ...n, data: { ...n.data, config: { event: 'member_join' } } } : n)),
      table,
    )
    expect(isValidConnection(conn('src', 'message', 'k3f9a2', 'event'), [], join, table)).toBe(false)
    expect(isValidConnection(conn('src', 'member_join', 'k3f9a2', 'event'), [], join, table)).toBe(true)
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
