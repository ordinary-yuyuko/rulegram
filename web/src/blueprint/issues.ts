import type { BlueprintWarning } from '../api/gen/types.gen'
import type { FieldError } from '../api/result'

export interface Issue {
  path: string
  code: string
}

export interface GraphIssues {
  graph: string[]
  nodes: Map<string, Issue[]>
  edges: Map<string, string[]>
}

export const NO_ISSUES: GraphIssues = { graph: [], nodes: new Map(), edges: new Map() }

function push<T>(m: Map<string, T[]>, key: string, v: T) {
  m.set(key, [...(m.get(key) ?? []), v])
}

export function locateErrors(errors: FieldError[]): GraphIssues {
  const out: GraphIssues = { graph: [], nodes: new Map(), edges: new Map() }
  for (const { location, message } of errors) {
    const [head, id, ...rest] = location.split('/')
    if (head === 'nodes' && id) push(out.nodes, id, { path: rest.join('/'), code: message })
    else if (head === 'edges' && id) push(out.edges, id, message)
    else out.graph.push(message)
  }
  return out
}

export function locateWarnings(warnings: BlueprintWarning[] | null | undefined): Map<string, string[]> {
  const out = new Map<string, string[]>()
  for (const w of warnings ?? []) {
    const [head, id] = w.location.split('/')
    if (head === 'nodes' && id) push(out, id, w.code)
  }
  return out
}

export function fieldIssues(issues: Issue[] | undefined, path: string): string[] {
  return (issues ?? []).filter((i) => i.path === path).map((i) => i.code)
}

export function issuesUnder(issues: Issue[] | undefined, prefix: string): Issue[] {
  return (issues ?? []).filter((i) => i.path === prefix || i.path.startsWith(`${prefix}/`))
}
