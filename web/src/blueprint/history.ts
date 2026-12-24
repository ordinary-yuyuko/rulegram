import type { Graph } from '../api/gen/types.gen'

export class GraphHistory {
  past: string[] = []
  future: string[] = []
  present = ''
  open: string | null = null

  constructor(readonly limit = 100) {}

  get canUndo() {
    return this.past.length > 0
  }

  get canRedo() {
    return this.future.length > 0
  }

  reset(state: string) {
    this.past = []
    this.future = []
    this.present = state
    this.open = null
  }

  record(state: string, key: string | null) {
    if (state === this.present) return
    if (key === null || key !== this.open) {
      this.past.push(this.present)
      if (this.past.length > this.limit) this.past.shift()
    }
    this.present = state
    this.open = key
    this.future = []
  }

  replace(state: string) {
    this.present = state
  }

  seal() {
    this.open = null
  }

  undo(): string | null {
    const prev = this.past.pop()
    if (prev === undefined) return null
    this.future.push(this.present)
    this.present = prev
    this.open = null
    return prev
  }

  redo(): string | null {
    const next = this.future.pop()
    if (next === undefined) return null
    this.past.push(this.present)
    this.present = next
    this.open = null
    return next
  }
}

export function changeKey(prev: Graph, next: Graph): string | null {
  const a = prev.nodes ?? []
  const b = next.nodes ?? []
  if (a.length !== b.length || JSON.stringify(prev.edges ?? []) !== JSON.stringify(next.edges ?? [])) return null
  const moved: string[] = []
  for (let i = 0; i < a.length; i++) {
    const x = a[i]
    const y = b[i]
    if (JSON.stringify({ ...x, position: null }) !== JSON.stringify({ ...y, position: null })) return null
    if (x.position?.x !== y.position?.x || x.position?.y !== y.position?.y) moved.push(y.id ?? '')
  }
  return moved.length ? `move:${moved.join(',')}` : null
}
