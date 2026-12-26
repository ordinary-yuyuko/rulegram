import type { Edge as FlowEdge, Node as FlowNode } from '@xyflow/vue'
import type { Graph } from '../api/gen/types.gen'
import { renameRef, renameTemplateRef } from './expr/rename'
import { hasRefInput, isExec, REF_INPUT, renamePort, typeAccepts, type PortLookup, type PortSpec, type PortTable } from './ports'

export type GraphNode = NonNullable<Graph['nodes']>[number]
export type GraphEdge = NonNullable<Graph['edges']>[number]
export type NodeKind = GraphNode['kind']

export type NodeData = { name: string; ref: string; description?: string; config: Record<string, unknown> }
export type CanvasNode = FlowNode<NodeData, NodeKind>
export type CanvasEdge = FlowEdge

export const DROP_TYPE = 'application/x-madoumaki-node'

export const NODE_WIDTH = 168
export const PORT_ROW = 20
export const NODE_DESCRIPTION = 33
const NODE_CHROME = 76

export function nodeHeight(p: { inputs: unknown[]; outputs: unknown[] }, description = ''): number {
  return NODE_CHROME + (description ? NODE_DESCRIPTION : 0) + PORT_ROW * Math.max(p.inputs.length, p.outputs.length)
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
      data: {
        name: n.name ?? '',
        ref: n.ref ?? '',
        ...(n.description ? { description: n.description } : {}),
        config: clone((n.config ?? {}) as Record<string, unknown>),
      },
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
          ...(n.data.description ? { description: n.data.description } : {}),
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

export function renameNodeRef(nodes: CanvasNode[], edges: CanvasEdge[], id: string, next: string): { nodes: CanvasNode[]; edges: CanvasEdge[] } {
  const old = nodes.find((n) => n.id === id)?.data.ref
  if (old === undefined || old === next) return { nodes, edges }
  if (old === '') return { nodes: nodes.map((n) => (n.id === id ? { ...n, data: { ...n.data, ref: next } } : n)), edges }
  const conditions = new Set(nodes.filter((n) => hasRefInput(n.type)).map((n) => n.id))
  return {
    nodes: nodes.map((n) => {
      const ref = n.id === id ? next : n.data.ref
      const spec = n.type ? REF_INPUT[n.type] : undefined
      const cfg = (n.data.config ?? {})
      const patch: Record<string, string> = {}
      for (const f of spec?.fields ?? []) {
        const expr = cfg[f]
        if (typeof expr !== 'string') continue
        const renamed = (spec?.template ? renameTemplateRef : renameRef)(expr, old, next)
        if (renamed !== expr) patch[f] = renamed
      }
      const changed = Object.keys(patch).length > 0
      if (ref === n.data.ref && !changed) return n
      return { ...n, data: { ...n.data, ref, config: changed ? { ...n.data.config, ...patch } : n.data.config } }
    }),
    edges: edges.map((e) => {
      if (!conditions.has(e.target) || !e.targetHandle) return e
      const port = renamePort(e.targetHandle, old, next)
      return port === e.targetHandle ? e : { ...e, targetHandle: port }
    }),
  }
}

function reaches(from: string, goal: string, edges: Pick<CanvasEdge, 'source' | 'target'>[]): boolean {
  const next = new Map<string, string[]>()
  for (const e of edges) next.set(e.source, [...(next.get(e.source) ?? []), e.target])
  const seen = new Set<string>()
  const stack = [from]
  while (stack.length) {
    const cur = stack.pop()
    if (cur === undefined) break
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

export const CONNECTION_REASONS = ['self', 'port_unknown', 'exec_data', 'output_taken', 'input_taken', 'ref_mismatch', 'type_mismatch', 'cycle'] as const

export type ConnectionReason = (typeof CONNECTION_REASONS)[number]

export interface ConnectionProblem {
  code: ConnectionReason
  ref?: string
  want?: string
  have?: string
}

export function replacedEdge<E extends EdgeLike>(conn: ConnectionLike, edges: E[], ports: PortLookup): E | undefined {
  const out = portOf(ports(conn.source)?.outputs, conn.sourceHandle ?? '')
  if (!out || !isExec(out)) return undefined
  return edges.find((e) => e.source === conn.source && e.sourceHandle === (conn.sourceHandle ?? ''))
}

export function connectionProblem(
  conn: ConnectionLike,
  all: EdgeLike[],
  ports: PortLookup,
  typeGroups: PortTable['typeGroups'] = {},
  opts: { replace?: boolean } = {},
): ConnectionProblem | null {
  const old = opts.replace ? replacedEdge(conn, all, ports) : undefined
  const edges = old ? all.filter((e) => e !== old) : all
  const { source, target } = conn
  const sourceHandle = conn.sourceHandle ?? ''
  const targetHandle = conn.targetHandle ?? ''
  if (source === target) return { code: 'self' }
  const out = portOf(ports(source)?.outputs, sourceHandle)
  const inp = portOf(ports(target)?.inputs, targetHandle)
  if (!out || !inp || out.stray || inp.stray) return { code: 'port_unknown' }
  const exec = isExec(out)
  if (exec !== isExec(inp)) return { code: 'exec_data' }
  if (exec && edges.some((e) => e.source === source && e.sourceHandle === sourceHandle)) return { code: 'output_taken' }
  if (!exec) {
    if (edges.some((e) => e.target === target && e.targetHandle === targetHandle)) return { code: 'input_taken' }
    if (inp.ref && (inp.ref.node !== source || inp.ref.var !== sourceHandle)) return { code: 'ref_mismatch', ref: inp.name }
    if (!typeAccepts({ typeGroups }, inp.type, out.type)) return { code: 'type_mismatch', want: inp.type, have: out.type }
  }
  const same = edges.filter((e) => {
    const p = portOf(ports(e.source)?.outputs, e.sourceHandle ?? '')
    return p ? isExec(p) === exec : exec
  })
  return reaches(target, source, same) ? { code: 'cycle' } : null
}

export function isValidConnection(
  conn: ConnectionLike,
  edges: EdgeLike[],
  ports: PortLookup,
  table?: Pick<PortTable, 'typeGroups'>,
): boolean {
  return connectionProblem(conn, edges, ports, table?.typeGroups) === null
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
