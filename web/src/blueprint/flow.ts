import type { Connection, Edge as FlowEdge, Node as FlowNode } from '@xyflow/vue'
import type { BlueprintNodeKind, Graph } from '../api/gen/types.gen'

export type GraphNode = NonNullable<Graph['nodes']>[number]
export type GraphEdge = NonNullable<Graph['edges']>[number]
export type NodeKind = GraphNode['kind']

export type NodeData = { name: string; config: Record<string, unknown> }
export type CanvasNode = FlowNode<NodeData, NodeKind>
export type CanvasEdge = FlowEdge

export interface Ports {
  inputs: string[]
  outputs: string[]
}

export type PortLookup = (nodeId: string) => Ports | undefined

export const DROP_TYPE = 'application/x-rulegram-node'

export const NODE_WIDTH = 168
export const NODE_HEIGHT = 107

function clone<T>(v: T): T {
  return v === undefined ? v : (JSON.parse(JSON.stringify(v)) as T)
}

export function graphToFlow(graph: Graph): { nodes: CanvasNode[]; edges: CanvasEdge[] } {
  const nodes = (graph.nodes ?? []).map(
    (n): CanvasNode => ({
      id: n.id ?? '',
      type: n.kind,
      position: { x: n.position?.x ?? 0, y: n.position?.y ?? 0 },
      data: { name: n.name ?? '', config: clone((n.config ?? {}) as Record<string, unknown>) },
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
    schema: 1,
    nodes: nodes.map(
      (n) =>
        ({
          id: n.id,
          kind: n.type,
          name: n.data.name,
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

export function portTable(kinds: BlueprintNodeKind[] | null | undefined): Map<string, Ports> {
  return new Map((kinds ?? []).map((k) => [k.kind, { inputs: k.inputs ?? [], outputs: k.outputs ?? [] }]))
}

export function portLookup(nodes: Pick<CanvasNode, 'id' | 'type'>[], table: Map<string, Ports>): PortLookup {
  const byId = new Map(nodes.map((n) => [n.id, n.type]))
  return (id) => {
    const kind = byId.get(id)
    return kind ? table.get(kind) : undefined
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

export function isValidConnection(
  conn: Connection | CanvasEdge,
  edges: Pick<CanvasEdge, 'id' | 'source' | 'sourceHandle' | 'target'>[],
  ports: PortLookup,
): boolean {
  // Vue Flow 也用这个函数复查已经在图里的连线，那时 conn 就是连线本身，不能把它自己算作「输出端口已有线」
  const self = 'id' in conn ? conn.id : null
  if (self !== null) edges = edges.filter((e) => e.id !== self)
  const { source, target } = conn
  const sourceHandle = conn.sourceHandle ?? null
  const targetHandle = conn.targetHandle ?? null
  if (!sourceHandle || !targetHandle) return false
  if (!ports(source)?.outputs.includes(sourceHandle)) return false
  if (!ports(target)?.inputs.includes(targetHandle)) return false
  if (source === target) return false
  if (edges.some((e) => e.source === source && e.sourceHandle === sourceHandle)) return false
  return !reaches(target, source, edges)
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
