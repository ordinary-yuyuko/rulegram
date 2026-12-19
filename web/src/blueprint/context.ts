import { inject, type InjectionKey } from 'vue'
import type { NodeKind, Ports } from './flow'

export type Category = 'trigger' | 'condition' | 'action'

export const CATEGORY: Record<NodeKind, Category> = {
  event_source: 'trigger',
  decision: 'condition',
  record_sink: 'action',
  stop: 'action',
}

export const KIND_ORDER: NodeKind[] = ['event_source', 'decision', 'record_sink', 'stop']

export interface CanvasContext {
  ports: (kind: string) => Ports
  errorCount: (nodeId: string) => number
  warningCount: (nodeId: string) => number
  upstreamName: (ref: { kind?: string; id?: number } | undefined) => string | null
}

export const canvasKey: InjectionKey<CanvasContext> = Symbol('blueprint-canvas')

const EMPTY: CanvasContext = {
  ports: () => ({ inputs: [], outputs: [] }),
  errorCount: () => 0,
  warningCount: () => 0,
  upstreamName: () => null,
}

export function useCanvas(): CanvasContext {
  return inject(canvasKey, EMPTY)
}
