import type { BlueprintEvent, DecisionNode, EventSourceNode, RecordSinkNode } from '../api/gen/types.gen'
import type { NodeKind } from './flow'

export type SourceConfig = NonNullable<EventSourceNode['config']>
export type DecisionConfig = NonNullable<DecisionNode['config']>
export type Question = NonNullable<DecisionConfig['questions']>[number]
export type QuestionOption = NonNullable<Question['options']>[number]
export type RecordConfig = NonNullable<RecordSinkNode['config']>
export type EventKind = NonNullable<SourceConfig['event']>

export function newQuestion(taken: string[]): Question {
  let i = taken.length + 1
  while (taken.includes(`q${i}`)) i++
  return { name: `q${i}`, type: 'yes_no', instructions: '', options: [] }
}

export function defaultConfig(kind: NodeKind, event: EventKind, events: BlueprintEvent[] | null | undefined): Record<string, unknown> {
  switch (kind) {
    case 'decision': {
      const blocks = events?.find((e) => e.event === event)?.default_blocks ?? []
      return { blocks: [...blocks], questions: [newQuestion([])] } satisfies DecisionConfig
    }
    case 'record_sink':
      return { label: null } satisfies RecordConfig
    default:
      return {}
  }
}
