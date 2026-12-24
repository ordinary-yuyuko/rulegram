import { inject, type InjectionKey, type Ref } from 'vue'
import type { IconName } from '../components/icons'
import type { NodeKind } from './flow'
import type { IsValidConnection } from '@xyflow/vue'
import type { Issue } from './issues'
import { EMPTY_PORTS, type PortSpec } from './ports'

export type Category = 'trigger' | 'condition' | 'action' | 'data'

export const ACTION_KINDS = [
  'delete_message',
  'kick',
  'ban',
  'mute',
  'send_message',
  'dm_admins',
  'approve_join_request',
  'decline_join_request',
] as const

export function isActionKind(kind: string | undefined): kind is (typeof ACTION_KINDS)[number] {
  return (ACTION_KINDS as readonly string[]).includes(kind ?? '')
}

export type KnownKind = NodeKind | (typeof ACTION_KINDS)[number]

export const CATEGORY: Record<KnownKind, Category> = {
  event_source: 'trigger',
  decision: 'condition',
  condition: 'condition',
  delete_message: 'action',
  kick: 'action',
  ban: 'action',
  mute: 'action',
  send_message: 'action',
  dm_admins: 'action',
  approve_join_request: 'action',
  decline_join_request: 'action',
  add_labels: 'action',
  kv_read: 'data',
  kv_write: 'data',
  record_sink: 'action',
  stop: 'action',
}

export const ICON: Record<KnownKind, IconName> = {
  event_source: 'bolt',
  decision: 'decision',
  condition: 'branch',
  delete_message: 'trash',
  kick: 'logout',
  ban: 'ban',
  mute: 'mute',
  send_message: 'telegram',
  dm_admins: 'shield',
  approve_join_request: 'check',
  decline_join_request: 'cross',
  add_labels: 'tag',
  kv_read: 'stack',
  kv_write: 'box',
  record_sink: 'record',
  stop: 'stop',
}

export const KIND_ORDER = ['event_source', 'decision', 'condition', ...ACTION_KINDS, 'add_labels', 'kv_read', 'kv_write', 'record_sink', 'stop'] as NodeKind[]

export interface CanvasHost {
  errorCount: (nodeId: string) => number
  warningCount: (nodeId: string) => number
  nodeWarnings: (nodeId: string) => Issue[]
  portIssues: (nodeId: string, port: string) => Issue[]
  upstreamName: (ref: { kind?: string; id?: number } | undefined) => string | null
  pendingSend?: (nodeId: string) => boolean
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

export interface NodeWalk {
  step: number
  failed: boolean
}

export interface CanvasContext extends CanvasHost {
  ports: (nodeId: string) => CanvasPorts
  isValidConnection: IsValidConnection
  dragState: (nodeId: string, port: string, input: boolean) => DragState | null
  link: (nodeId: string, port: string, input: boolean) => PortLink | undefined
  readonly: () => boolean
  walk: (nodeId: string) => NodeWalk | 'dim' | null
}

export const canvasHostKey: InjectionKey<CanvasHost> = Symbol('blueprint-canvas-host')
export const canvasKey: InjectionKey<CanvasContext> = Symbol('blueprint-canvas')

export const EMPTY_HOST: CanvasHost = {
  errorCount: () => 0,
  warningCount: () => 0,
  nodeWarnings: () => [],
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
  walk: () => null,
}

export function useCanvasHost(): CanvasHost {
  return inject(canvasHostKey, EMPTY_HOST)
}

export function useCanvas(): CanvasContext {
  return inject(canvasKey, EMPTY)
}

export type PendingInput = (key: string, problem: string | null) => void

export const pendingInputKey: InjectionKey<PendingInput> = Symbol('blueprint-pending-input')

export function usePendingInput(): PendingInput | null {
  return inject(pendingInputKey, null)
}

export interface RevealRequest {
  path: string
  n: number
}

export const revealKey: InjectionKey<Readonly<Ref<RevealRequest | null>>> = Symbol('blueprint-reveal')

export function useReveal(): Readonly<Ref<RevealRequest | null>> | null {
  return inject(revealKey, null)
}
