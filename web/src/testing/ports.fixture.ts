import type { BlueprintOptions } from '../api/gen/types.gen'

export const OPTIONS: Pick<BlueprintOptions, 'node_kinds' | 'events' | 'type_groups'> = {
  node_kinds: [
    { kind: 'event_source', ref_prefix: 'src', ports: [{ name: 'out', kind: 'exec_out' }] },
    {
      kind: 'decision',
      ref_prefix: 'd',
      ports: [
        { name: 'in', kind: 'exec_in', required: true },
        { name: 'event', kind: 'data_in', type: 'event', required: true },
        { name: 'out', kind: 'exec_out' },
        { name: 'result', kind: 'var', type: 'decision' },
      ],
    },
    {
      kind: 'condition',
      ref_prefix: 'c',
      ports: [
        { name: 'in', kind: 'exec_in', required: true },
        { name: 'yes', kind: 'exec_out' },
        { name: 'no', kind: 'exec_out' },
      ],
    },
    { kind: 'add_labels', ref_prefix: 'l', ports: [{ name: 'in', kind: 'exec_in', required: true }, { name: 'out', kind: 'exec_out' }] },
    {
      kind: 'kv_read',
      ref_prefix: 'kvdb',
      ports: [
        { name: 'in', kind: 'exec_in', required: true },
        { name: 'out', kind: 'exec_out' },
        { name: 'result', kind: 'var', type: 'kv' },
      ],
    },
    {
      kind: 'kv_write',
      ref_prefix: 'kvdb',
      ports: [
        { name: 'in', kind: 'exec_in', required: true },
        { name: 'out', kind: 'exec_out' },
        { name: 'result', kind: 'var', type: 'kv' },
      ],
    },
    { kind: 'record_sink', ref_prefix: 'r', ports: [{ name: 'in', kind: 'exec_in', required: true }, { name: 'out', kind: 'exec_out' }] },
    { kind: 'stop', ref_prefix: 's', ports: [{ name: 'in', kind: 'exec_in', required: true }, { name: 'out', kind: 'exec_out' }] },
  ],
  events: [
    {
      event: 'message',
      blocks: [],
      default_blocks: [],
      config_fields: ['edits', 'exclude', 'sender_profile', 'references', 'public_pages', 'images', 'personal_channel'],
      vars: [
        { name: 'message', type: 'message', nullable: false },
        { name: 'sender', type: 'participant', nullable: false },
        { name: 'reply_message', type: 'message', nullable: true },
        { name: 'reply_sender', type: 'participant', nullable: true },
      ],
    },
    {
      event: 'member_join',
      blocks: [],
      default_blocks: [],
      config_fields: ['exclude', 'sender_profile', 'references', 'public_pages', 'personal_channel'],
      vars: [
        { name: 'member_join', type: 'member_join', nullable: false },
        { name: 'member', type: 'participant', nullable: false },
        { name: 'inviter', type: 'participant', nullable: true },
      ],
    },
  ],
  type_groups: { event: ['message', 'member_join'] },
}
