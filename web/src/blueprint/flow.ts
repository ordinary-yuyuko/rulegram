import type { Edge as FlowEdge, Node as FlowNode } from '@xyflow/vue'
import type { Graph } from '../api/gen/types.gen'
import { isExec, typeAccepts, type PortLookup, type PortSpec, type PortTable } from './ports'

export type GraphNode = NonNullable<Graph['nodes']>[number]
export type GraphEdge = NonNullable<Graph['edges']>[number]
export type NodeKind = GraphNode['kind']

export type NodeData = { name: string; ref: string; config: Record<string, unknown> }
export type CanvasNode = FlowNode<NodeData, NodeKind>
export type CanvasEdge = FlowEdge

export const DROP_TYPE = 'application/x-rulegram-node'

export const NODE_WIDTH = 168
export const PORT_ROW = 20
const NODE_CHROME = 76

export function nodeHeight(p: { inputs: unknown[]; outputs: unknown[] }): number {
  return NODE_CHROME + PORT_ROW * Math.max(p.inputs.length, p.outputs.length)
}

function clone<T>(v: T): T {
  return v === undefined ? v : (JSON.parse(JSON.stringify(v)) as T)
}

export function graphToFlow(graph: Graph): { nodes: CanvasNode[]; edges: CanvasEdge[] } {
  const nodes = (graph.nodes ?? []).map(
    (n): CanvasNode => ({
      id: n.id ?? '',
      type: n.kind,
      position: { x: n.position?.x ?? 0, y: n.position?.y ?? 0 },
      data: { name: n.name ?? '', ref: n.ref ?? '', config: clone((n.config ?? {}) as Record<string, unknown>) },
      deletable: n.kind !== 'event_source',
    }),
  )
  const edges = (graph.edges ?? []).map(
    (e): CanvasEdge => ({
      id: e.id,
      source: e.from.node,
      sourceHandle: e.from.port,
      target: e.to.node,
      targetHandle: e.to.port,
    }),
  )
  return { nodes, edges }
}

export function flowToGraph(nodes: CanvasNode[], edges: CanvasEdge[]): Graph {
  return {
    schema: 2,
    nodes: nodes.map(
      (n) =>
        ({
          id: n.id,
          kind: n.type,
          name: n.data.name,
          ref: n.data.ref,
          position: { x: n.position.x, y: n.position.y },
          config: clone(n.data.config),
        }) as GraphNode,
    ),
    edges: edges.map((e) => ({
      id: e.id,
      from: { node: e.source, port: e.sourceHandle ?? '' },
      to: { node: e.target, port: e.targetHandle ?? '' },
    })),
  }
}

function reaches(from: string, goal: string, edges: Pick<CanvasEdge, 'source' | 'target'>[]): boolean {
  const next = new Map<string, string[]>()
  for (const e of edges) next.set(e.source, [...(next.get(e.source) ?? []), e.target])
  const seen = new Set<string>()
  const stack = [from]
  while (stack.length) {
    const cur = stack.pop()!
    if (cur === goal) return true
    if (seen.has(cur)) continue
    seen.add(cur)
    stack.push(...(next.get(cur) ?? []))
  }
  return false
}

type EdgeLike = Pick<CanvasEdge, 'id' | 'source' | 'sourceHandle' | 'target' | 'targetHandle'>

function portOf(list: PortSpec[] | undefined, name: string): PortSpec | undefined {
  return list?.find((p) => p.name === name)
}

export type ConnectionLike = Pick<CanvasEdge, 'source' | 'sourceHandle' | 'target' | 'targetHandle'>

export function isValidConnection(
  conn: ConnectionLike,
  edges: EdgeLike[],
  ports: PortLookup,
  table?: Pick<PortTable, 'typeGroups'>,
): boolean {
  const { source, target } = conn
  const sourceHandle = conn.sourceHandle ?? null
  const targetHandle = conn.targetHandle ?? null
  if (!sourceHandle || !targetHandle) return false
  if (source === target) return false
  const out = portOf(ports(source)?.outputs, sourceHandle)
  const inp = portOf(ports(target)?.inputs, targetHandle)
  if (!out || !inp || inp.stray || out.stray) return false
  if (inp.ref && (inp.ref.node !== source || inp.ref.var !== sourceHandle)) return false
  const exec = isExec(out)
  if (exec !== isExec(inp)) return false
  if (exec) {
    if (edges.some((e) => e.source === source && e.sourceHandle === sourceHandle)) return false
  } else {
    if (edges.some((e) => e.target === target && e.targetHandle === targetHandle)) return false
    if (!typeAccepts({ typeGroups: table?.typeGroups ?? {} }, inp.type, out.type)) return false
  }
  const same = edges.filter((e) => {
    const p = portOf(ports(e.source)?.outputs, e.sourceHandle ?? '')
    return p ? isExec(p) === exec : exec
  })
  return !reaches(target, source, same)
}

const ID_CHARS = 'abcdefghijklmnopqrstuvwxyz0123456789'

export function newId(taken: Iterable<string>, prefix = ''): string {
  const used = new Set(taken)
  for (;;) {
    let id = prefix
    for (let i = 0; i < 6; i++) id += ID_CHARS[Math.floor(Math.random() * ID_CHARS.length)]
    if (!used.has(id)) return id
  }
}

export function uniqueName(base: string, taken: Iterable<string>): string {
  const used = new Set(taken)
  if (!used.has(base)) return base
  for (let i = 2; ; i++) {
    const name = `${base} ${i}`
    if (!used.has(name)) return name
  }
}
