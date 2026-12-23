import type { AddLabelsNode, BlueprintEvent, ConditionNode, DecisionNode, DmAdminsNode, EventSourceNode, KvReadNode, KvWriteNode, MuteNode, RecordSinkNode, SendMessageNode } from '../api/gen/types.gen'
import type { NodeKind } from './flow'

export type SourceConfig = NonNullable<EventSourceNode['config']>
export type DecisionConfig = NonNullable<DecisionNode['config']>
export type Question = NonNullable<DecisionConfig['questions']>[number]
export type QuestionOption = NonNullable<Question['options']>[number]
export type ConditionConfig = NonNullable<ConditionNode['config']>
export type RecordConfig = NonNullable<RecordSinkNode['config']>
export type ImageStorage = RecordConfig['image_storage']
export const IMAGE_STORAGE: ImageStorage[] = ['metadata', 'stored']
export type AddLabelsConfig = NonNullable<AddLabelsNode['config']>
export type EventKind = NonNullable<SourceConfig['event']>
export type MuteConfig = NonNullable<MuteNode['config']>
export type SendMessageConfig = NonNullable<SendMessageNode['config']>
export type Mention = SendMessageConfig['mentions'][number]
export type DmAdminsConfig = NonNullable<DmAdminsNode['config']>
type KVWriteConfig = NonNullable<KvWriteNode['config']>
export type KVOp = NonNullable<KvReadNode['config']>['op'] | KVWriteConfig['op']
export type KVIf = NonNullable<KVWriteConfig['if']>
export type KVExpiry = NonNullable<KVWriteConfig['expiry']>
export type KVConfig = Omit<KVWriteConfig, 'op'> & { op: KVOp }

export const MUTE_PRESETS = [600, 3600, 86400, 604800, 0] as const

export type DurationUnit = 'forever' | 'day' | 'hour' | 'min' | 'sec'

export function duration(seconds: number): { unit: DurationUnit; n: number } {
  if (seconds === 0) return { unit: 'forever', n: 0 }
  for (const [unit, size] of [['day', 86400], ['hour', 3600], ['min', 60]] as const) {
    if (seconds % size === 0) return { unit, n: seconds / size }
  }
  return { unit: 'sec', n: seconds }
}

export function newQuestion(taken: string[]): Question {
  let i = taken.length + 1
  while (taken.includes(`q${i}`)) i++
  return { name: `q${i}`, type: 'yes_no', instructions: '', options: [] }
}

export const EVENTS: EventKind[] = ['message', 'member_join', 'join_request']

export function defaultSourceConfig(event: EventKind): SourceConfig {
  switch (event) {
    case 'join_request':
      return { event, references: false, public_pages: false, personal_channel: false }
    case 'member_join':
      return { event, exclude: { bots: true, added_by_admins: true }, sender_profile: true, references: false, public_pages: false, personal_channel: false }
    default:
      return {
        event,
        edits: false,
        exclude: { admins: true, bots: true, channel_forwards: true },
        sender_profile: true,
        references: false,
        public_pages: false,
        images: false,
        personal_channel: false,
      }
  }
}

export function defaultConfig(kind: NodeKind, event: EventKind, events: BlueprintEvent[] | null | undefined): Record<string, unknown> {
  switch (kind) {
    case 'decision': {
      const blocks = events?.find((e) => e.event === event)?.default_blocks ?? []
      return { blocks: [...blocks], questions: [newQuestion([])] } satisfies DecisionConfig
    }
    case 'condition':
      return { expr: 'true' } satisfies ConditionConfig
    case 'record_sink':
      return { image_storage: 'metadata' } satisfies RecordConfig
    case 'add_labels':
      return { labels: [] } satisfies AddLabelsConfig
    case 'mute':
      return { seconds: 3600 } satisfies MuteConfig
    case 'send_message':
      return { text: '', mention_admins: false, mentions: [], delete_after: 0 } satisfies SendMessageConfig
    case 'dm_admins':
      return { to: 'owner', selected: [], text: '' } satisfies DmAdminsConfig
    case 'kv_read':
      return { op: 'get', key: '', max_wait: 10 } satisfies KVConfig
    case 'kv_write':
      return { op: 'set', key: '', value: '', if: 'always', expiry: 'clear', max_wait: 10 } satisfies KVConfig
    default:
      return {}
  }
}
