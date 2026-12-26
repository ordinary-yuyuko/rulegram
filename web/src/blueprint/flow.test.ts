import { describe, expect, it } from 'vitest'
import type { Graph } from '../api/gen/types.gen'
import { CONNECTION_REASONS, connectionProblem, flowToGraph, graphToFlow, isValidConnection, newId, replacedEdge, NODE_DESCRIPTION, nodeHeight, PORT_ROW, renameNodeRef, uniqueName } from './flow'
import { portLookup, portTable, renameInputs, type ConditionInputs } from './ports'
import { OPTIONS } from '../testing/ports.fixture'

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
    { id: 'r1', kind: 'record_sink', name: '记录', ref: 'r1', position: { x: 480, y: 0 }, config: { image_storage: 'metadata' } },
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
    ;(nodes[2].data.config as { image_storage: string }).image_storage = 'stored'
    expect(GRAPH.nodes![2].config).toEqual({ image_storage: 'metadata' })
    const back = flowToGraph(nodes, edges)
    ;(nodes[2].data.config as { image_storage: string }).image_storage = 'metadata'
    expect(back.nodes![2].config).toEqual({ image_storage: 'stored' })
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

  it('leaves the description out of nodes that have none', () => {
    const { nodes, edges } = graphToFlow(GRAPH)
    expect(nodes.every((n) => !n.data.description)).toBe(true)
    expect(flowToGraph(nodes, edges).nodes!.some((n) => 'description' in n)).toBe(false)
  })

  it('carries a node description both ways', () => {
    const described: Graph = { ...GRAPH, nodes: GRAPH.nodes!.map((n) => (n.id === 'k3f9a2' ? { ...n, description: '看消息里有没有谈钱' } : n)) }
    const { nodes, edges } = graphToFlow(described)
    expect(nodes[1].data.description).toBe('看消息里有没有谈钱')
    expect(flowToGraph(nodes, edges)).toEqual(described)
  })

  it('drops the key once the description is cleared', () => {
    const described: Graph = { ...GRAPH, nodes: GRAPH.nodes!.map((n) => (n.id === 'r1' ? { ...n, description: '留个底' } : n)) }
    const { nodes, edges } = graphToFlow(described)
    const cleared = nodes.map((n) => (n.id === 'r1' ? { ...n, data: { ...n.data, description: '' } } : n))
    const out = flowToGraph(cleared, edges)
    expect('description' in out.nodes!.find((n) => n.id === 'r1')!).toBe(false)
    expect(out).toEqual(GRAPH)
  })
})

describe('nodeHeight', () => {
  const ports = { inputs: [1, 2], outputs: [1] }

  it('adds a fixed band for a node with a description, so the ports start lower', () => {
    expect(nodeHeight(ports)).toBe(76 + 2 * PORT_ROW)
    expect(nodeHeight(ports, '')).toBe(nodeHeight(ports))
    expect(nodeHeight(ports, '看消息里有没有谈钱')).toBe(nodeHeight(ports) + NODE_DESCRIPTION)
    expect(nodeHeight(ports, 'x'.repeat(120))).toBe(nodeHeight(ports, 'x'))
    expect(NODE_DESCRIPTION).toBeGreaterThan(0)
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

  it('takes source variables from the event in its config', () => {
    const join = portLookup(
      nodes.map((n) => (n.id === 'src' ? { ...n, data: { ...n.data, config: { event: 'member_join' } } } : n)),
      table,
    )
    expect(isValidConnection(conn('src', 'message', 'k3f9a2', 'event'), [], join, table)).toBe(false)
    expect(isValidConnection(conn('src', 'member_join', 'k3f9a2', 'event'), [], join, table)).toBe(true)
  })
})

describe('connectionProblem', () => {
  const table = portTable(OPTIONS)
  const nodes = [
    { id: 'src', type: 'event_source', data: { ref: 'src', config: { event: 'message' } } },
    { id: 'k1', type: 'decision', data: { ref: 'd1', config: {} } },
    { id: 'k2', type: 'decision', data: { ref: 'd2', config: {} } },
    { id: 'k3', type: 'decision', data: { ref: 'd3', config: {} } },
    { id: 'c1', type: 'condition', data: { ref: 'c1', config: { expr: 'src.reply_sender != nil' } } },
    { id: 'c2', type: 'condition', data: { ref: 'c2', config: { expr: 'true' } } },
  ]
  const inputs: ConditionInputs = new Map([['c1', [{ port: 'src.reply_sender', node: 'src', var: 'reply_sender', type: 'participant', from: 0, to: 16 }]]])
  type E = [source: string, sourceHandle: string, target: string, targetHandle: string]
  const edge = ([source, sourceHandle, target, targetHandle]: E, i: number) => ({ id: `x${i}`, source, sourceHandle, target, targetHandle })

  const rows: { name: string; conn: E; edges?: E[]; want: ReturnType<typeof connectionProblem> }[] = [
    { name: 'a node to itself', conn: ['k1', 'out', 'k1', 'in'], want: { code: 'self' } },
    { name: 'a port that does not exist', conn: ['k1', 'ghost', 'k2', 'in'], want: { code: 'port_unknown' } },
    { name: 'an input to an input', conn: ['k1', 'in', 'k2', 'in'], want: { code: 'port_unknown' } },
    { name: 'a decision result to another decision event', conn: ['k1', 'result', 'k2', 'event'], want: { code: 'type_mismatch', want: 'event', have: 'decision' } },
    { name: 'the source out to a decision event', conn: ['src', 'out', 'k1', 'event'], want: { code: 'exec_data' } },
    { name: 'the source message to a decision in', conn: ['src', 'message', 'k1', 'in'], want: { code: 'exec_data' } },
    { name: 'a second edge from a condition yes', conn: ['c1', 'yes', 'k2', 'in'], edges: [['c1', 'yes', 'k1', 'in']], want: { code: 'output_taken' } },
    { name: 'two condition no outputs into one decision in', conn: ['c2', 'no', 'k3', 'in'], edges: [['c1', 'no', 'k3', 'in']], want: null },
    { name: 'a decision event that already reads message', conn: ['src', 'reply_message', 'k1', 'event'], edges: [['src', 'message', 'k1', 'event']], want: { code: 'input_taken' } },
    { name: 'the source message to two decision events', conn: ['src', 'message', 'k2', 'event'], edges: [['src', 'message', 'k1', 'event']], want: null },
    { name: 'the source sender to src.reply_sender', conn: ['src', 'sender', 'c1', 'src.reply_sender'], want: { code: 'ref_mismatch', ref: 'src.reply_sender' } },
    { name: 'the source reply_sender to src.reply_sender', conn: ['src', 'reply_sender', 'c1', 'src.reply_sender'], want: null },
    { name: 'a participant to a decision event', conn: ['src', 'sender', 'k1', 'event'], want: { code: 'type_mismatch', want: 'event', have: 'participant' } },
    { name: 'd1 out back to d1 in through d2', conn: ['k2', 'out', 'k1', 'in'], edges: [['k1', 'out', 'k2', 'in']], want: { code: 'cycle' } },
    { name: 'an execution edge against data edges the other way', conn: ['k2', 'out', 'k1', 'in'], edges: [['k1', 'result', 'c1', 'd1'], ['k1', 'out', 'c2', 'in']], want: null },
  ]

  it.each(rows)('$name', ({ conn, edges = [], want }) => {
    const list = edges.map(edge)
    const ports = portLookup(nodes, table, { inputs, edges: list })
    const [source, sourceHandle, target, targetHandle] = conn
    expect(connectionProblem({ source, sourceHandle, target, targetHandle }, list, ports, table.typeGroups)).toEqual(want)
    expect(isValidConnection({ source, sourceHandle, target, targetHandle }, list, ports, table)).toBe(want === null)
  })

  it('checks the reasons in the contract order and covers every one', () => {
    const covered = new Set(rows.flatMap((r) => (r.want ? [r.want.code] : [])))
    expect([...CONNECTION_REASONS].filter((c) => !covered.has(c))).toEqual([])
    const ports = portLookup(nodes, table, { inputs, edges: [] })
    const taken = [edge(['src', 'message', 'k1', 'event'], 0)]
    expect(connectionProblem({ source: 'k1', sourceHandle: 'result', target: 'k1', targetHandle: 'event' }, taken, ports)?.code).toBe('self')
    expect(connectionProblem({ source: 'k2', sourceHandle: 'out', target: 'k1', targetHandle: 'event' }, taken, ports)?.code).toBe('exec_data')
    expect(connectionProblem({ source: 'k2', sourceHandle: 'result', target: 'k1', targetHandle: 'event' }, taken, ports, table.typeGroups)?.code).toBe('input_taken')
    expect(connectionProblem({ source: 'k1', sourceHandle: 'result', target: 'c1', targetHandle: 'src.reply_sender' }, [], ports, table.typeGroups)?.code).toBe('ref_mismatch')
  })

  it('lets a new edge from a taken execution output replace the old one, and says which', () => {
    const list = [edge(['c1', 'yes', 'k1', 'in'], 0)]
    const ports = portLookup(nodes, table, { inputs, edges: list })
    const conn = { source: 'c1', sourceHandle: 'yes', target: 'k2', targetHandle: 'in' }
    expect(connectionProblem(conn, list, ports, table.typeGroups, { replace: true })).toBeNull()
    expect(replacedEdge(conn, list, ports)?.id).toBe('x0')
    expect(replacedEdge({ source: 'src', sourceHandle: 'message', target: 'k2', targetHandle: 'event' }, [edge(['src', 'message', 'k1', 'event'], 0)], ports)).toBeUndefined()
    const loop = [edge(['k1', 'out', 'k2', 'in'], 0), edge(['k2', 'out', 'k3', 'in'], 1)]
    const loopPorts = portLookup(nodes, table, { inputs, edges: loop })
    expect(connectionProblem({ source: 'k2', sourceHandle: 'out', target: 'k1', targetHandle: 'in' }, loop, loopPorts, table.typeGroups, { replace: true })?.code).toBe('cycle')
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

describe('renameNodeRef', () => {
  const REFERENCED: Graph = {
    schema: 2,
    nodes: [
      GRAPH.nodes![0],
      GRAPH.nodes![1],
      { id: 'c1', kind: 'condition', name: '多半是广告', ref: 'c1', position: { x: 480, y: 0 }, config: { expr: 'd1.money.prob >= 0.5 and src.reply_sender != nil' } },
      { id: 'c2', kind: 'condition', name: '选了广告', ref: 'c2', position: { x: 480, y: 160 }, config: { expr: 'd1.d1x.answer == "d1" or d10.money.prob > 0.5' } },
    ],
    edges: [
      { id: 'e1', from: { node: 'src', port: 'out' }, to: { node: 'k3f9a2', port: 'in' } },
      { id: 'e2', from: { node: 'k3f9a2', port: 'out' }, to: { node: 'c1', port: 'in' } },
      { id: 'e3', from: { node: 'k3f9a2', port: 'result' }, to: { node: 'c1', port: 'd1' } },
      { id: 'e4', from: { node: 'k3f9a2', port: 'result' }, to: { node: 'c2', port: 'd1' } },
      { id: 'e5', from: { node: 'src', port: 'reply_sender' }, to: { node: 'c1', port: 'src.reply_sender' } },
    ],
  }
  const exprs = (g: Graph) => Object.fromEntries(g.nodes!.filter((n) => n.kind === 'condition').map((n) => [n.id, (n.config as { expr: string }).expr]))
  const ports = (g: Graph) => g.edges!.map((e) => `${e.id}:${e.to.node}.${e.to.port}`)

  it('renames d1 referenced by two condition nodes to jev, in the expressions, the data inputs and their edges', () => {
    const { nodes, edges } = graphToFlow(REFERENCED)
    const out = flowToGraph(...(Object.values(renameNodeRef(nodes, edges, 'k3f9a2', 'jev')) as [typeof nodes, typeof edges]))
    expect(out.nodes!.find((n) => n.id === 'k3f9a2')!.ref).toBe('jev')
    expect(exprs(out)).toEqual({
      c1: 'jev.money.prob >= 0.5 and src.reply_sender != nil',
      c2: 'jev.d1x.answer == "d1" or d10.money.prob > 0.5',
    })
    expect(ports(out)).toEqual(['e1:k3f9a2.in', 'e2:c1.in', 'e3:c1.jev', 'e4:c2.jev', 'e5:c1.src.reply_sender'])
    expect(out.edges!.map((e) => `${e.from.node}.${e.from.port}`)).toEqual(REFERENCED.edges!.map((e) => `${e.from.node}.${e.from.port}`))
  })

  it('renames d1 inside every template field of a KV node, leaving the op and the other fields alone', () => {
    const g: Graph = {
      schema: 2,
      nodes: [
        GRAPH.nodes![0],
        GRAPH.nodes![1],
        {
          id: 'w1',
          kind: 'kv_write',
          name: '记一下',
          ref: 'kvdb1',
          position: { x: 480, y: 0 },
          config: { op: 'hash_set', key: 'd1:{{ d1.money.answer }}', field: 'f', value: '{{ d1.money.prob }} d1', max_wait: 10 },
        },
      ],
      edges: [{ id: 'e1', from: { node: 'k3f9a2', port: 'result' }, to: { node: 'w1', port: 'd1' } }],
    }
    const { nodes, edges } = graphToFlow(g)
    const out = flowToGraph(...(Object.values(renameNodeRef(nodes, edges, 'k3f9a2', 'jev')) as [typeof nodes, typeof edges]))
    expect(out.nodes!.find((n) => n.id === 'w1')!.config).toEqual({ op: 'hash_set', key: 'd1:{{ jev.money.answer }}', field: 'f', value: '{{ jev.money.prob }} d1', max_wait: 10 })
    expect(out.edges!.map((e) => `${e.id}:${e.to.node}.${e.to.port}`)).toEqual(['e1:w1.jev'])
  })

  it('renames d1 referenced by a condition node and a send message node, inside the text only within {{ }}', () => {
    const g: Graph = {
      schema: 2,
      nodes: [
        GRAPH.nodes![0],
        GRAPH.nodes![1],
        { id: 'c1', kind: 'condition', name: '条件', ref: 'c1', position: { x: 480, y: 0 }, config: { expr: 'd1.money.prob >= 0.5' } },
        { id: 'm1', kind: 'send_message', name: '提醒', ref: 'a1', position: { x: 720, y: 0 }, config: { text: 'd1 说：{{ d1.money.answer }}', mention_admins: false, mentions: [], delete_after: 0 } },
      ],
      edges: [
        { id: 'e1', from: { node: 'k3f9a2', port: 'result' }, to: { node: 'c1', port: 'd1' } },
        { id: 'e2', from: { node: 'k3f9a2', port: 'result' }, to: { node: 'm1', port: 'd1' } },
        { id: 'e3', from: { node: 'src', port: 'sender' }, to: { node: 'm1', port: '@mention' } },
      ],
    }
    const { nodes, edges } = graphToFlow(g)
    const out = flowToGraph(...(Object.values(renameNodeRef(nodes, edges, 'k3f9a2', 'jev')) as [typeof nodes, typeof edges]))
    expect((out.nodes!.find((n) => n.id === 'c1')!.config as { expr: string }).expr).toBe('jev.money.prob >= 0.5')
    expect((out.nodes!.find((n) => n.id === 'm1')!.config as { text: string }).text).toBe('d1 说：{{ jev.money.answer }}')
    expect(out.edges!.map((e) => `${e.id}:${e.to.node}.${e.to.port}`)).toEqual(['e1:c1.jev', 'e2:m1.jev', 'e3:m1.@mention'])
    const inputs: ConditionInputs = new Map([
      ['c1', [{ port: 'd1', node: 'k3f9a2', var: 'result', type: 'decision', from: 0, to: 2 }]],
      ['m1', [{ port: 'd1', node: 'k3f9a2', var: 'result', type: 'decision', from: 8, to: 10 }]],
    ])
    expect([...renameInputs(inputs, 'd1', 'jev').values()].map((l) => l.map((i) => i.port))).toEqual([['jev'], ['jev']])
  })

  it('renames the event source and the data inputs that start with its name', () => {
    const { nodes, edges } = graphToFlow(REFERENCED)
    const r = renameNodeRef(nodes, edges, 'src', 'm')
    const out = flowToGraph(r.nodes, r.edges)
    expect(exprs(out).c1).toBe('d1.money.prob >= 0.5 and m.reply_sender != nil')
    expect(ports(out)).toContain('e5:c1.m.reply_sender')
    expect(ports(out)).toContain('e3:c1.d1')
  })

  it('follows an intermediate name and comes back to a consistent graph', () => {
    const { nodes, edges } = graphToFlow(REFERENCED)
    const invalid = renameNodeRef(nodes, edges, 'k3f9a2', '1a')
    expect(exprs(flowToGraph(invalid.nodes, invalid.edges)).c1).toBe('1a.money.prob >= 0.5 and src.reply_sender != nil')
    expect(ports(flowToGraph(invalid.nodes, invalid.edges))).toContain('e3:c1.1a')
    const half = renameNodeRef(nodes, edges, 'k3f9a2', 'd')
    expect(ports(flowToGraph(half.nodes, half.edges))).toContain('e4:c2.d')
    const back = renameNodeRef(half.nodes, half.edges, 'k3f9a2', 'd1')
    expect(flowToGraph(back.nodes, back.edges)).toEqual(REFERENCED)
  })

  it('only sets the ref when the old name is empty', () => {
    const { nodes, edges } = graphToFlow(REFERENCED)
    const blank = nodes.map((n) => (n.id === 'k3f9a2' ? { ...n, data: { ...n.data, ref: '' } } : n))
    const r = renameNodeRef(blank, edges, 'k3f9a2', 'jev')
    expect(r.nodes.find((n) => n.id === 'k3f9a2')!.data.ref).toBe('jev')
    expect(exprs(flowToGraph(r.nodes, r.edges))).toEqual(exprs(REFERENCED))
    expect(r.edges).toBe(edges)
  })

  it('renames the data inputs from the last check the same way', () => {
    const inputs: ConditionInputs = new Map([
      ['c1', [{ port: 'd1', node: 'k3f9a2', var: 'result', type: 'decision', from: 0, to: 2 }, { port: 'src.reply_sender', node: 'src', var: 'reply_sender', type: 'participant', from: 29, to: 45 }]],
      ['c2', [{ port: 'd1', node: 'k3f9a2', var: 'result', type: 'decision', from: 0, to: 2 }]],
    ])
    const out = renameInputs(inputs, 'd1', 'jev')
    expect([...out].map(([id, list]) => [id, list.map((i) => i.port)])).toEqual([
      ['c1', ['jev', 'src.reply_sender']],
      ['c2', ['jev']],
    ])
    expect(renameInputs(inputs, '', 'jev')).toBe(inputs)
  })
})
