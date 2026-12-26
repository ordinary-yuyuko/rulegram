import type { BlueprintEvent, BlueprintNodeKind, BlueprintPort, Condition, ConditionInput } from '../api/gen/types.gen'

export type PortSpec = BlueprintPort & { stray?: boolean; ref?: { node: string; var: string } }

export interface RefInput {
  fields: string[]
  template: boolean
}

const KV_FIELDS = ['key', 'member', 'field', 'value', 'amount', 'seconds', 'expires_in']

export const REF_INPUT: Record<string, RefInput> = {
  condition: { fields: ['expr'], template: false },
  send_message: { fields: ['text'], template: true },
  dm_admins: { fields: ['text'], template: true },
  kv_read: { fields: KV_FIELDS, template: true },
  kv_write: { fields: KV_FIELDS, template: true },
}

export function hasRefInput(kind: string | undefined): boolean {
  return !!kind && kind in REF_INPUT
}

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

export type ConditionInputs = Map<string, ConditionInput[]>

export interface PortEdge {
  source: string
  sourceHandle?: string | null
  target: string
  targetHandle?: string | null
}

export interface ConditionPorts {
  inputs: ConditionInputs
  edges: PortEdge[]
}

export function renamePort(port: string, old: string, next: string): string {
  if (old === '') return port
  if (port === old) return next
  return port.startsWith(`${old}.`) ? next + port.slice(old.length) : port
}

export function renameInputs(inputs: ConditionInputs, old: string, next: string): ConditionInputs {
  if (old === '' || old === next) return inputs
  return new Map([...inputs].map(([id, list]) => [id, list.map((i) => ({ ...i, port: renamePort(i.port, old, next) }))]))
}

export function mergeConditions(prev: ConditionInputs, conditions: Record<string, Condition> | null | undefined): ConditionInputs {
  const next = new Map(prev)
  for (const [id, c] of Object.entries(conditions ?? {})) next.set(id, c.inputs ?? [])
  return next
}

function conditionPorts(id: string, fixed: NodePorts, cond: ConditionPorts | undefined, base: (id: string) => NodePorts | undefined): NodePorts {
  const known = cond?.inputs.get(id)
  const inputs: PortSpec[] = [
    ...fixed.inputs,
    ...(known ?? []).map((i): PortSpec => ({ name: i.port, kind: 'data_in', type: i.type, required: true, ref: { node: i.node, var: i.var } })),
  ]
  for (const e of cond?.edges ?? []) {
    const name = e.targetHandle
    if (e.target !== id || !name || inputs.some((p) => p.name === name)) continue
    const from = base(e.source)?.outputs.find((p) => p.name === e.sourceHandle)
    if (from && isExec(from)) continue
    inputs.push({ name, kind: 'data_in', type: from?.type, ...(known ? { stray: true } : {}) })
  }
  return { inputs, outputs: fixed.outputs }
}

export function portLookup(nodes: PortNode[], table: PortTable, cond?: ConditionPorts): PortLookup {
  const byId = new Map(nodes.map((n) => [n.id, n]))
  const fixed = new Map(nodes.map((n) => [n.id, nodePorts(table, n)]))
  const base = (id: string) => fixed.get(id)
  const full = new Map<string, NodePorts>()
  return (id) => {
    const n = byId.get(id)
    if (!n) return undefined
    if (!hasRefInput(n.type)) return fixed.get(id)
    let p = full.get(id)
    if (!p) {
      const own = fixed.get(id)
      if (!own) return undefined
      full.set(id, (p = conditionPorts(id, own, cond, base)))
    }
    return p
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
