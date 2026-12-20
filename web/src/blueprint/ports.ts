import type { BlueprintEvent, BlueprintNodeKind, BlueprintPort } from '../api/gen/types.gen'

export type PortSpec = BlueprintPort

export interface NodePorts {
  inputs: PortSpec[]
  outputs: PortSpec[]
}

export interface PortTable {
  kinds: Map<string, PortSpec[]>
  prefixes: Map<string, string>
  vars: Map<string, PortSpec[]>
  typeGroups: Record<string, string[]>
}

export interface PortOptions {
  node_kinds?: BlueprintNodeKind[] | null
  events?: BlueprintEvent[] | null
  type_groups?: Record<string, string[] | null> | null
}

export type PortLookup = (nodeId: string) => NodePorts | undefined

export interface PortNode {
  id: string
  type?: string
  data?: { ref?: string; config?: Record<string, unknown> }
}

export const EMPTY_PORTS: NodePorts = { inputs: [], outputs: [] }

export function portTable(options: PortOptions | null | undefined): PortTable {
  const kinds = options?.node_kinds ?? []
  return {
    kinds: new Map(kinds.map((k) => [k.kind, k.ports ?? []])),
    prefixes: new Map(kinds.map((k) => [k.kind, k.ref_prefix])),
    vars: new Map(
      (options?.events ?? []).map((e) => [e.event, (e.vars ?? []).map((v): PortSpec => ({ name: v.name, kind: 'var', type: v.type }))]),
    ),
    typeGroups: Object.fromEntries(Object.entries(options?.type_groups ?? {}).map(([k, v]) => [k, v ?? []])),
  }
}

export function isInput(p: PortSpec): boolean {
  return p.kind === 'exec_in' || p.kind === 'data_in'
}

export function isExec(p: PortSpec): boolean {
  return p.kind === 'exec_in' || p.kind === 'exec_out'
}

export function kindPorts(table: PortTable, kind: string | undefined, event?: string): NodePorts {
  if (!kind) return EMPTY_PORTS
  const all = [...(table.kinds.get(kind) ?? []), ...(kind === 'event_source' && event ? table.vars.get(event) ?? [] : [])]
  return { inputs: all.filter(isInput), outputs: all.filter((p) => !isInput(p)) }
}

export function nodePorts(table: PortTable, node: PortNode): NodePorts {
  return kindPorts(table, node.type, node.data?.config?.event as string | undefined)
}

export function portLookup(nodes: PortNode[], table: PortTable): PortLookup {
  const byId = new Map(nodes.map((n) => [n.id, n]))
  return (id) => {
    const n = byId.get(id)
    return n ? nodePorts(table, n) : undefined
  }
}

export function portNames(p: NodePorts): { inputs: string[]; outputs: string[] } {
  return { inputs: p.inputs.map((x) => x.name), outputs: p.outputs.map((x) => x.name) }
}

export function typeAccepts(table: Pick<PortTable, 'typeGroups'>, want: string | undefined, have: string | undefined): boolean {
  if (!want || !have) return false
  if (want === have) return true
  return (table.typeGroups[want] ?? []).includes(have)
}

export function newRef(table: PortTable, kind: string, taken: Iterable<string | undefined>): string {
  const prefix = table.prefixes.get(kind) ?? kind
  if (kind === 'event_source') return prefix
  const used = new Set(taken)
  for (let i = 1; ; i++) if (!used.has(`${prefix}${i}`)) return `${prefix}${i}`
}
