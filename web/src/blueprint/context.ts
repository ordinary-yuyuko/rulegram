import { inject, type InjectionKey } from 'vue'
import type { NodeKind } from './flow'
import type { IsValidConnection } from '@xyflow/vue'
import type { Issue } from './issues'
import { EMPTY_PORTS, type PortSpec } from './ports'

export type Category = 'trigger' | 'condition' | 'action'

export const CATEGORY: Record<NodeKind, Category> = {
  event_source: 'trigger',
  decision: 'condition',
  condition: 'condition',
  record_sink: 'action',
  stop: 'action',
}

export const KIND_ORDER: NodeKind[] = ['event_source', 'decision', 'condition', 'record_sink', 'stop']

export interface CanvasHost {
  errorCount: (nodeId: string) => number
  warningCount: (nodeId: string) => number
  portIssues: (nodeId: string, port: string) => Issue[]
  upstreamName: (ref: { kind?: string; id?: number } | undefined) => string | null
}

export interface PortLink {
  type?: string
}

export type CanvasPort = PortSpec

export interface CanvasPorts {
  inputs: CanvasPort[]
  outputs: CanvasPort[]
}

export type DragState = 'from' | 'ok' | 'blocked'

export interface CanvasContext extends CanvasHost {
  ports: (nodeId: string) => CanvasPorts
  isValidConnection: IsValidConnection
  dragState: (nodeId: string, port: string, input: boolean) => DragState | null
  link: (nodeId: string, port: string, input: boolean) => PortLink | undefined
  readonly: () => boolean
}

export const canvasHostKey: InjectionKey<CanvasHost> = Symbol('blueprint-canvas-host')
export const canvasKey: InjectionKey<CanvasContext> = Symbol('blueprint-canvas')

export const EMPTY_HOST: CanvasHost = {
  errorCount: () => 0,
  warningCount: () => 0,
  portIssues: () => [],
  upstreamName: () => null,
}

const EMPTY: CanvasContext = {
  ...EMPTY_HOST,
  ports: () => EMPTY_PORTS,
  isValidConnection: () => false,
  dragState: () => null,
  link: () => undefined,
  readonly: () => true,
}

export function useCanvasHost(): CanvasHost {
  return inject(canvasHostKey, EMPTY_HOST)
}

export function useCanvas(): CanvasContext {
  return inject(canvasKey, EMPTY)
}
