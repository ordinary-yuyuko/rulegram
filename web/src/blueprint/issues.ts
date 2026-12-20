import type { BlueprintProblem } from '../api/gen/types.gen'
import type { FieldError } from '../api/result'

export interface Problem {
  location: string
  code: string
  from?: number
  to?: number
  param?: string
  detail?: string
}

export type Issue = Omit<Problem, 'location'> & { path: string }

export interface GraphIssues {
  graph: Issue[]
  nodes: Map<string, Issue[]>
  edges: Map<string, Issue[]>
}

export const NO_ISSUES: GraphIssues = { graph: [], nodes: new Map(), edges: new Map() }

export const UNCONNECTED = 'input_unconnected'

function push<T>(m: Map<string, T[]>, key: string, v: T) {
  m.set(key, [...(m.get(key) ?? []), v])
}

function extras(v: Record<string, unknown> | null | undefined): Omit<Problem, 'location' | 'code'> {
  const out: Omit<Problem, 'location' | 'code'> = {}
  if (!v) return out
  if (typeof v.from === 'number') out.from = v.from
  if (typeof v.to === 'number') out.to = v.to
  if (typeof v.param === 'string' && v.param !== '') out.param = v.param
  if (typeof v.detail === 'string' && v.detail !== '') out.detail = v.detail
  return out
}

export function problemOf(item: FieldError | BlueprintProblem): Problem {
  if ('code' in item) return { location: item.location, code: item.code, ...extras(item as unknown as Record<string, unknown>) }
  return { location: item.location, code: item.message, ...extras(item.value) }
}

export function locate(items: readonly (FieldError | BlueprintProblem)[] | null | undefined): GraphIssues {
  const out: GraphIssues = { graph: [], nodes: new Map(), edges: new Map() }
  for (const item of items ?? []) {
    const { location, ...rest } = problemOf(item)
    const [head, id, ...path] = location.split('/')
    if (head === 'nodes' && id) push(out.nodes, id, { ...rest, path: path.join('/') })
    else if (head === 'edges' && id) push(out.edges, id, { ...rest, path: path.join('/') })
    else out.graph.push({ ...rest, path: location })
  }
  return out
}

export function countIssues(i: GraphIssues): number {
  return i.graph.length + [...i.nodes.values(), ...i.edges.values()].reduce((n, l) => n + l.length, 0)
}

export function fieldIssues(issues: Issue[] | undefined, path: string): Issue[] {
  return (issues ?? []).filter((i) => i.path === path)
}

export function issuesUnder(issues: Issue[] | undefined, prefix: string): Issue[] {
  return (issues ?? []).filter((i) => i.path === prefix || i.path.startsWith(`${prefix}/`))
}

export function portIssues(issues: Issue[] | undefined, port: string): Issue[] {
  return fieldIssues(issues, `ports/${port}`)
}
