import type {
  AccessModeBody,
  InstanceBotGrantBody,
  PreviewAccessModeOutputBody,
  ServiceBotBody,
  ActionLogItem,
  BlueprintSettings,
  GrantSet,
  GroupGrants,
  GroupLookupBudget,
  LookupBudget,
  KvReadNode,
  KvWriteNode,
  ProfileCache,
  RecordExportSettingsBody,
  RetentionSettings,
  BlueprintDetail,
  BlueprintLayout,
  BlueprintOptions,
  BlueprintTraceList,
  BlueprintVersionMeta,
  BotStatus,
  GroupKvBusyFailure,
  GroupKvEntry,
  GroupKvEntryDetail,
  GroupKvLimits,
  GroupKvLimitsRequest,
  GroupKvMember,
  GroupKvSettings,
  GroupKvStatus,
  Step,
  ExecBot,
  ExecutionRecordDetail,
  ExecutionRecordItem,
  Graph,
  GroupBody,
  GroupLlmUpstream,
  GroupLlmUpstreamsBody,
  GroupRetention,
  ListLlmUpstreamsOutputBody,
  ListTemplatesOutputBody,
  LlmUpstreamSettingsBody,
  LoginRequestBody,
  MeBody,
  MyGroupItem,
  PageAdmissionRequestItem,
  PageAllowlistItem,
  PageBlueprintVersionMeta,
  PageRootGroupItem,
  PlatformLlmUpstream,
  PlatformLlmUpstreamDetail,
  RecordExportBody,
  RecordExportListBody,
  RootGroupItem,
  RootRef,
  SessionItem,
  Trace,
  UsageBody,
  UsageRow,
  BotLeaderOutputBody,
  BotRegistrantBody,
  BotSettingsBody,
  ListUserBotsOutputBody,
  MyBotDetail,
  MyBotImpactOutputBody,
  MyBotItem,
  MyBotsBody,
} from '../api/gen/types.gen'
import { OPTIONS as PORT_OPTIONS } from '../blueprint/ports.fixture'

export const GROUP_ID = 12
export const BLUEPRINT_ID = 5
export const RECORD_ID = 1001
export const TRACE_ID = 'task1-5'
export const KV_BLUEPRINT_ID = 10
export const KV_RECORD_ID = 1002
export const KV_TRACE_ID = 'task7-10'

const NOW = new Date('2026-12-22T10:00:00Z')
const ago = (minutes: number) => new Date(NOW.getTime() - minutes * 60_000).toISOString()
const day = (offset: number) => new Date(NOW.getTime() - offset * 86_400_000).toISOString().slice(0, 10)

const ROOT: RootRef = { telegram_id: 999, display_name: 'Root' }
const ALICE = { telegram_id: 111, display_name: 'Alice' } satisfies RootRef

export const ME: MeBody = { telegram_id: 999, display_name: 'Root', username: 'root', is_root: true, scope: 'full' }

export const LOGIN_REQUEST: LoginRequestBody = {
  deep_link: 'https://t.me/madoumaki_bot?start=login-mock',
  digits: 4821,
  expires_at: new Date(Date.now() + 5 * 60_000).toISOString(),
}

export const BOT_STATUS: BotStatus = { username: 'madoumaki_bot', can_read_all_group_messages: true }

export const SESSIONS: SessionItem[] = [
  { id: 'cur', browser: 'Chrome · Windows', ip: '203.0.113.7', created_at: ago(600), last_used_at: ago(1), current: true },
  { id: 'old', browser: 'Firefox · Linux', ip: '198.51.100.2', created_at: ago(9000), last_used_at: ago(180), current: false },
  { id: 'phone', browser: 'Safari · iOS', ip: '192.0.2.44', created_at: ago(20000), last_used_at: ago(3000), current: false },
]

export const MY_GROUPS: MyGroupItem[] = [
  { id: GROUP_ID, chat_id: -1001234567890, title: 'Example group', type: 'supergroup', admin_type: 'owner', serving: true, bot_status: 'present', left_at: null },
  { id: 13, chat_id: -1009876543210, title: 'Other group', type: 'supergroup', admin_type: 'admin', serving: true, bot_status: 'present', left_at: null },
  { id: 14, chat_id: -555, title: 'Blocked group', type: 'group', admin_type: 'admin', serving: false, bot_status: 'present', left_at: null },
  { id: 15, chat_id: -1005789628539, title: 'Kicked group', type: 'supergroup', admin_type: 'owner', serving: false, bot_status: 'left', left_at: '2026-12-22T18:13:00Z' },
]

export const ALL_ACTIONS = [
  'group.view',
  'group.info.refresh',
  'group.settings.manage',
  'group.blueprints.view',
  'group.blueprints.manage',
  'group.blueprints.gc',
  'group.llm_upstreams.view',
  'group.llm_upstreams.manage',
  'group.llm_upstreams.delegate',
  'group.records.view',
  'group.records.delete',
  'group.records.export',
  'group.records.export.delegate',
  'group.retention.manage',
  'group.actions.view',
  'group.kv.view',
  'group.kv.manage',
  'group.service_bot.manage',
  'group.service_bot.delegate',
  'group.send_nodes.manage',
  'group.send_nodes.enable',
]

export function group(id: number): GroupBody {
  const known = MY_GROUPS.find((g) => g.id === id) ?? MY_GROUPS[0]
  return {
    id,
    chat_id: known.chat_id,
    title: known.title,
    type: known.type,
    bot_status: 'present',
    serving: known.serving,
    added_by: ALICE,
    joined_at: ago(6000),
    left_at: null,
    admins_synced_at: ago(5),
    admins_stale: false,
    admin_type: 'owner',
    allowed_actions: ALL_ACTIONS,
    admins: [
      { telegram_id: 111, display_name: 'Alice', username: 'alice', admin_type: 'owner' },
      { telegram_id: 222, display_name: 'Bob', username: null, admin_type: 'admin' },
    ],
    settings: { delete_service_messages: ['join', 'pin'], mute_channel_as_ban: false },
    record_exports: { available: true, delegation: true },
    not_serving_reason: null,
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot', implicit: false, delegation: false },
    send_nodes: { delegation: false },
  }
}

export const GRAPH: Graph = {
  schema: 2,
  nodes: [
    {
      id: 'src',
      kind: 'event_source',
      name: '消息源',
      ref: 'src',
      position: { x: 0, y: 0 },
      config: { event: 'message', edits: false, exclude: { admins: true, bots: true, channel_forwards: true }, sender_profile: true },
    },
    {
      id: 'k1',
      kind: 'decision',
      name: '广告判断',
      ref: 'd1',
      position: { x: 260, y: 0 },
      config: {
        llm_upstream: { kind: 'platform', id: 3 },
        model: { preset_id: 11 },
        blocks: ['message'],
        questions: [{ name: 'ad', type: 'yes_no', instructions: '这条消息是不是广告？', options: [] }],
      },
    },
    { id: 'r1', kind: 'record_sink', name: '记录', ref: 'r1', position: { x: 520, y: 0 }, config: { image_storage: 'metadata' } },
  ],
  edges: [
    { id: 'e1', from: { node: 'src', port: 'out' }, to: { node: 'k1', port: 'in' } },
    { id: 'e2', from: { node: 'src', port: 'message' }, to: { node: 'k1', port: 'event' } },
    { id: 'e3', from: { node: 'k1', port: 'out' }, to: { node: 'r1', port: 'in' } },
  ],
}

type KVNodeSeed = (KvReadNode | KvWriteNode) & { id: string; name: string; ref: string }

const KV_NODES: KVNodeSeed[] = [
  { id: 'n2', kind: 'kv_read', name: '读警告次数', ref: 'kvdb1', config: { op: 'get', key: 'warn:{{ src.sender.id }}', max_wait: 10 } },
  { id: 'n3', kind: 'kv_write', name: '警告加一', ref: 'kvdb2', config: { op: 'incr', key: 'warn:{{ src.sender.id }}', amount: '1', max_wait: 10 } },
  { id: 'n4', kind: 'kv_write', name: '记下见过', ref: 'kvdb3', config: { op: 'set_add', key: 'seen', member: '{{ src.sender.id }}', max_wait: 10 } },
  {
    id: 'n5',
    kind: 'kv_write',
    name: '留言',
    ref: 'kvdb4',
    config: { op: 'set', key: 'note:{{ src.sender.id }}', value: '{{ src.message.text }}', if: 'always', expiry: 'seconds', expires_in: '600', max_wait: 30 },
  },
  { id: 'n6', kind: 'kv_write', name: '今日计数', ref: 'kvdb5', config: { op: 'incr', key: 'daily:{{ src.sender.id }}', amount: '1', max_wait: 30 } },
]

const KV_CHAIN = ['src', ...KV_NODES.map((n) => n.id), 'r1']

export const KV_GRAPH: Graph = {
  schema: 2,
  nodes: [
    {
      id: 'src',
      kind: 'event_source',
      name: '消息源',
      ref: 'src',
      position: { x: 0, y: 0 },
      config: { event: 'message', edits: false, exclude: { admins: true, bots: true, channel_forwards: true }, sender_profile: false },
    },
    ...KV_NODES.map((n, i) => ({ ...n, position: { x: 260 * (i + 1), y: i % 2 === 0 ? 0 : 120 } })),
    { id: 'r1', kind: 'record_sink', name: '记录', ref: 'r1', position: { x: 260 * 6, y: 0 }, config: { image_storage: 'metadata' } },
  ],
  edges: KV_CHAIN.slice(1).map((to, i) => ({ id: `e${i + 1}`, from: { node: KV_CHAIN[i], port: 'out' }, to: { node: to, port: 'in' } })),
}

export const JOIN_BLUEPRINT_ID = 11

export const JOIN_GRAPH: Graph = {
  schema: 2,
  nodes: [
    {
      id: 'src',
      kind: 'event_source',
      name: '入群申请',
      ref: 'src',
      position: { x: 0, y: 40 },
      config: { event: 'join_request', references: true, public_pages: false, personal_channel: true },
    },
    {
      id: 'd1',
      kind: 'decision',
      name: '看看申请人',
      ref: 'd1',
      position: { x: 260, y: 40 },
      config: {
        llm_upstream: { kind: 'platform', id: 4 },
        model: { preset_id: 12 },
        blocks: ['member', 'join_request'],
        questions: [
          { name: 'human', type: 'yes_no', instructions: '申请看着像真人吗？', options: [] },
          {
            name: 'reason',
            type: 'choice',
            instructions: '申请人大概为什么想进群？',
            options: [
              { name: 'topic', description: '对群里聊的话题感兴趣' },
              { name: 'friend', description: '朋友介绍来的' },
              { name: 'unclear', description: '看不出来' },
            ],
          },
        ],
      },
    },
    {
      id: 'c1',
      kind: 'condition',
      name: '要请管理员看吗',
      ref: 'c1',
      position: { x: 520, y: 40 },
      config: { expr: 'd1.human.prob < 0.8' },
    },
    {
      id: 'a1',
      kind: 'dm_admins',
      name: '请管理员看看',
      ref: 'a1',
      position: { x: 780, y: -50 },
      config: { to: 'admins', selected: [], text: '有一条入群申请拿不准，请看一下' },
    },
    {
      id: 'a2',
      kind: 'approve_join_request',
      name: '批准入群',
      ref: 'a2',
      position: { x: 780, y: 160 },
      config: {},
    },
    { id: 'r1', kind: 'record_sink', name: '记录', ref: 'r1', position: { x: 1040, y: 40 }, config: { image_storage: 'metadata' } },
  ],
  edges: [
    { id: 'e1', from: { node: 'src', port: 'out' }, to: { node: 'd1', port: 'in' } },
    { id: 'e2', from: { node: 'src', port: 'join_request' }, to: { node: 'd1', port: 'event' } },
    { id: 'e3', from: { node: 'd1', port: 'out' }, to: { node: 'c1', port: 'in' } },
    { id: 'e4', from: { node: 'd1', port: 'result' }, to: { node: 'c1', port: 'd1' } },
    { id: 'e5', from: { node: 'c1', port: 'yes' }, to: { node: 'a1', port: 'in' } },
    { id: 'e6', from: { node: 'c1', port: 'no' }, to: { node: 'a2', port: 'in' } },
    { id: 'e7', from: { node: 'src', port: 'join_request' }, to: { node: 'a2', port: 'join_request' } },
    { id: 'e8', from: { node: 'a1', port: 'out' }, to: { node: 'r1', port: 'in' } },
    { id: 'e9', from: { node: 'a2', port: 'out' }, to: { node: 'r1', port: 'in' } },
  ],
}

export const JOIN_REF_INPUTS = {
  c1: { inputs: [{ port: 'd1', node: 'd1', var: 'result', type: 'decision', from: 0, to: 2 }] },
}

export const ALL_NODES_BLUEPRINT_ID = 12

const COL = 225
const ROW = 150
const at = (col: number, row: number) => ({ x: COL * col, y: ROW * row })

export const ALL_NODES_GRAPH: Graph = {
  schema: 2,
  nodes: [
    {
      id: 'src',
      kind: 'event_source',
      name: '消息源',
      ref: 'src',
      position: at(0, 0),
      config: { event: 'message', edits: false, exclude: { admins: true, bots: true, channel_forwards: false }, sender_profile: true },
    },
    {
      id: 'd1',
      kind: 'decision',
      name: '决策节点',
      ref: 'd1',
      position: at(0, 1.3),
      config: {
        llm_upstream: { kind: 'platform', id: 4 },
        model: { preset_id: 12 },
        blocks: ['message', 'sender'],
        questions: [{ name: 'ask', type: 'yes_no', instructions: '这条消息是在提问吗？', options: [] }],
      },
    },
    { id: 'c1', kind: 'condition', name: '条件节点', ref: 'c1', position: at(0, 2.6), config: { expr: 'd1.ask.prob >= 0.7' } },
    {
      id: 'a1',
      kind: 'send_message',
      name: '发送消息',
      ref: 'a1',
      position: at(1, 0),
      config: { text: '欢迎新朋友！', mentions: [], mention_admins: false, delete_after: 60 },
    },
    { id: 'a2', kind: 'dm_admins', name: '私聊管理员', ref: 'a2', position: at(1, 1), config: { to: 'admins', selected: [], text: '请看一下这条' } },
    { id: 'a3', kind: 'delete_message', name: '删除消息', ref: 'a3', position: at(1, 2), config: {} },
    { id: 'a4', kind: 'mute', name: '禁言', ref: 'a4', position: at(1, 3), config: { seconds: 600 } },
    { id: 'a5', kind: 'kick', name: '踢出', ref: 'a5', position: at(2, 0), config: {} },
    { id: 'a6', kind: 'ban', name: '封禁', ref: 'a6', position: at(2, 1), config: {} },
    { id: 'a7', kind: 'approve_join_request', name: '批准入群申请', ref: 'a7', position: at(2, 2), config: {} },
    { id: 'a8', kind: 'decline_join_request', name: '拒绝入群申请', ref: 'a8', position: at(2, 3), config: {} },
    { id: 'kv1', kind: 'kv_read', name: '读 KV', ref: 'kvdb1', position: at(3, 0), config: { op: 'get', key: 'warn:{{ src.sender.id }}', max_wait: 10 } },
    { id: 'kv2', kind: 'kv_write', name: '写 KV', ref: 'kvdb2', position: at(3, 1), config: { op: 'incr', key: 'warn:{{ src.sender.id }}', amount: '1', max_wait: 10 } },
    { id: 'l1', kind: 'add_labels', name: '添加标签', ref: 'l1', position: at(3, 2), config: { labels: ['提问', '新人'] } },
    { id: 'r1', kind: 'record_sink', name: '记录节点', ref: 'r1', position: at(3, 3), config: { image_storage: 'metadata' } },
    { id: 's1', kind: 'stop', name: '终结节点', ref: 's1', position: at(3, 4), config: {} },
  ],
  edges: [],
}

const ACTION_INPUTS: [string, string, string][] = [
  ['delete_message', 'message', 'message'],
  ['kick', 'participant', 'participant'],
  ['ban', 'participant', 'participant'],
  ['mute', 'participant', 'participant'],
  ['approve_join_request', 'join_request', 'join_request'],
  ['decline_join_request', 'join_request', 'join_request'],
]

export const BLUEPRINT_OPTIONS: BlueprintOptions = {
  service_kinds: ['join', 'leave', 'pin', 'chat_info', 'video_chat', 'auto_delete_timer'],
  send_kinds: ['send_message', 'dm_admins'],
  node_kinds: [
    ...(PORT_OPTIONS.node_kinds ?? []),
    {
      kind: 'send_message',
      ref_prefix: 'a',
      ports: [
        { name: 'in', kind: 'exec_in', required: true },
        { name: 'out', kind: 'exec_out' },
        { name: '@mention', kind: 'data_in', type: 'participant' },
        { name: '@reply', kind: 'data_in', type: 'message' },
      ],
    },
    {
      kind: 'dm_admins',
      ref_prefix: 'a',
      ports: [
        { name: 'in', kind: 'exec_in', required: true },
        { name: 'out', kind: 'exec_out' },
        { name: '@about', kind: 'data_in', type: 'event' },
      ],
    },
    ...ACTION_INPUTS.map(([kind, name, type]) => ({
      kind,
      ref_prefix: 'a',
      ports: [
        { name: 'in', kind: 'exec_in' as const, required: true },
        { name: 'out', kind: 'exec_out' as const },
        { name, kind: 'data_in' as const, type, required: true },
      ],
    })),
  ],
  events: [
    {
      event: 'message',
      blocks: ['sender', 'reply', 'message'],
      default_blocks: ['message', 'sender'],
      config_fields: ['edits', 'exclude', 'sender_profile', 'references', 'public_pages', 'images', 'personal_channel'],
      vars: PORT_OPTIONS.events?.[0].vars ?? null,
    },
    {
      event: 'member_join',
      blocks: ['member', 'join'],
      default_blocks: ['member', 'join'],
      config_fields: ['exclude', 'sender_profile', 'references', 'public_pages', 'personal_channel'],
      vars: PORT_OPTIONS.events?.[1].vars ?? null,
    },
    {
      event: 'join_request',
      blocks: ['member', 'join_request'],
      default_blocks: ['member', 'join_request'],
      config_fields: ['references', 'public_pages', 'personal_channel'],
      vars: [
        { name: 'join_request', type: 'join_request', nullable: false },
        { name: 'applicant', type: 'participant', nullable: false },
      ],
    },
  ],
  type_groups: { event: ['message', 'member_join', 'join_request'] },
  llm_upstreams: {
    platform: [
      { id: 3, name: 'DeepSeek', protocol: 'openai-compatible', allow_images: true, usable: true, reason: null, presets: [{ id: 11, display_name: 'DeepSeek low' }] },
      { id: 4, name: 'Jev', protocol: 'jev', allow_images: false, usable: true, reason: null, presets: [{ id: 12, display_name: 'Jev 1' }] },
    ],
    group: [],
  },
  limits: {
    nodes: 50, questions: 20, options: 255, instructions: 1000, name: 32, label: 32, ref: 32, expr: 1000, description: 200,
    mute_seconds: 31622400, template: 2000, delete_after: 169200, mentions: 20, dm_recipients: 50, labels_per_node: 10,
    labels_per_record: 10, node_description: 120, kv_max_wait_min: 1, kv_max_wait_max: 60,
  },
  grants: { references: true, public_pages: false, images: true, personal_channel: true, image_storage: true },
}

const VERSION: BlueprintVersionMeta = { version: 3, saved_by: ALICE, saved_at: ago(60) }

export const BLUEPRINT_VERSIONS: PageBlueprintVersionMeta = {
  items: [VERSION, { version: 2, saved_by: ALICE, saved_at: ago(600) }, { version: 1, saved_by: ROOT, saved_at: ago(3000) }],
  next_cursor: null,
}

export function blueprint(id: number): BlueprintDetail {
  const item = BLUEPRINTS.folders?.flatMap((f) => f.blueprints ?? []).find((b) => b.id === id)
  return {
    id,
    name: item?.name ?? 'ad-check',
    description: item?.description ?? '删除广告',
    event: id === JOIN_BLUEPRINT_ID ? 'join_request' : 'message',
    enabled: item?.enabled ?? true,
    debug_until: null,
    on_failure: 'continue',
    folder_id: 7,
    current_version: 3,
    version: VERSION,
    graph: { [KV_BLUEPRINT_ID]: KV_GRAPH, [JOIN_BLUEPRINT_ID]: JOIN_GRAPH, [ALL_NODES_BLUEPRINT_ID]: ALL_NODES_GRAPH }[id] ?? GRAPH,
    warnings: [],
    created_by: ALICE,
    created_at: ago(3000),
    pending_send_nodes: [],
    updated_at: ago(60),
  }
}

export const BLUEPRINTS: BlueprintLayout = {
  blueprint_count: 6,
  blueprint_limit: 10,
  blueprint_limit_custom: false,
  folder_count: 2,
  folder_limit: 10,
  folders: [
    {
      id: 7,
      name: '默认',
      is_default: true,
      enabled: true,
      blueprints: [
        { id: BLUEPRINT_ID, name: 'ad-check', description: '删除广告', event: 'message', enabled: true, debug_until: null, on_failure: 'continue', current_version: 3, updated_at: ago(60) },
        { id: 6, name: 'welcome', description: '新成员欢迎', event: 'member_join', enabled: true, debug_until: null, on_failure: 'stop', current_version: 1, updated_at: ago(900) },
        { id: JOIN_BLUEPRINT_ID, name: 'join-review', description: '看一眼入群申请再批准', event: 'join_request', enabled: true, debug_until: null, on_failure: 'continue', current_version: 3, updated_at: ago(20) },
        { id: ALL_NODES_BLUEPRINT_ID, name: 'all-nodes', description: '全部节点一览', event: 'message', enabled: false, debug_until: null, on_failure: 'continue', current_version: 1, updated_at: ago(10) },
        { id: KV_BLUEPRINT_ID, name: 'warn-count', description: '记警告次数', event: 'message', enabled: true, debug_until: null, on_failure: 'continue', current_version: 3, updated_at: ago(30) },
      ],
    },
    {
      id: 8,
      name: '实验',
      is_default: false,
      enabled: false,
      blueprints: [
        { id: 9, name: 'link-audit', description: '链接审查', event: 'message', enabled: false, debug_until: null, on_failure: 'continue', current_version: 2, updated_at: ago(2000) },
      ],
    },
  ],
}

export const INSTANCE_EXEC_BOT: ExecBot = { id: 1000000001, username: 'madoumaki_bot', is_instance: true }
export const USER_EXEC_BOT: ExecBot = { id: 7001, username: 'alice_guard_bot', is_instance: false, owner: { telegram_id: 111, display_name: 'Alice' } }

function recordItem(id: number, i: number): ExecutionRecordItem {
  return {
    id,
    created_at: ago(i * 37),
    blueprint_id: BLUEPRINT_ID,
    blueprint_name: 'ad-check',
    bot: i % 4 === 3 ? INSTANCE_EXEC_BOT : USER_EXEC_BOT,
    version: 3,
    event: 'message',
    trigger: 'auto',
    edited: i % 5 === 0,
    labels: i % 2 === 0 ? ['疑似广告'] : ['疑似广告', '链接'],
    summary: {
      excerpt: ['看看 这个', '加我领福利', '今天天气不错', '低价出售账号'][i % 4],
      subject: { name: ['Alice', 'Bob', 'Carol'][i % 3], username: i % 3 === 2 ? null : `user${i}` },
      answers: [{ node: '广告判断', question: 'ad', answer: i % 3 === 0 ? 'no' : 'yes', probability: 0.6 + (i % 4) / 10 }],
      link: `https://t.me/c/1234567890/${40 + i}`,
    },
  }
}

const KV_RECORD_ITEM: ExecutionRecordItem = {
  ...recordItem(KV_RECORD_ID, 0),
  created_at: ago(2),
  blueprint_id: KV_BLUEPRINT_ID,
  blueprint_name: 'warn-count',
  labels: [],
  summary: { excerpt: '加我领福利', subject: { name: 'Alice', username: 'alice' }, answers: [], link: 'https://t.me/c/1234567890/52' },
}

const TRACE: Trace = {
  v: 3,
  id: TRACE_ID,
  task_id: 'task1',
  group_id: GROUP_ID,
  blueprint_id: BLUEPRINT_ID,
  blueprint_name: 'ad-check',
  version: 3,
  version_id: 3,
  event: 'message',
  trigger: 'auto',
  outcome: 'ended',
  recorded: 'r1',
  labels: ['疑似广告', '链接'],
  edited: false,
  edit_date: null,
  started_at: ago(5),
  duration_ms: 1240,
  stopped_folder: false,
  profiles: [],
  steps: [],
  facts: {},
  snapshot: {} as Trace['snapshot'],
}

export const RECORD: ExecutionRecordDetail = {
  ...recordItem(RECORD_ID, 1),
  trace: TRACE,
  graph: GRAPH,
}

function kvStep(i: number, kv: NonNullable<Step['kv']>, over: Partial<Step> = {}): Step {
  const node = KV_NODES[i]
  return {
    node_id: node.id,
    kind: node.kind,
    name: node.name,
    started_at: ago(2),
    duration_ms: 6 + kv.waited_ms,
    status: 'ok',
    port: 'out',
    kv,
    ...over,
  }
}

const SOURCE_STEP: Step = { node_id: 'src', kind: 'event_source', name: '消息源', started_at: ago(2), duration_ms: 0, status: 'ok', port: 'out' }

const BUSY = { category: 'group_kv', reason: 'group_kv_busy' } as const

const KV_STEPS: Step[] = [
  SOURCE_STEP,
  kvStep(0, { op: 'get', args: { key: 'warn:111' }, write: false, waited_ms: 0, result: { exists: true, value: '2', number: 2, full: false } }),
  kvStep(1, { op: 'incr', args: { key: 'warn:111', amount: '1' }, write: true, waited_ms: 0, result: { value: 3, full: false } }),
  kvStep(2, { op: 'set_add', args: { key: 'seen', member: '111' }, write: true, waited_ms: 0, result: { value: 0, full: true } }),
  kvStep(3, { op: 'set', args: { key: 'note:111', value: '加我领福利 速来', expires_in: '600' }, write: true, waited_ms: 1200, result: { ok: true, full: false } }),
  kvStep(4, { op: 'incr', args: { key: 'daily:111', amount: '1' }, write: true, waited_ms: 30000 }, { status: 'failed', port: null, error: BUSY }),
]

function kvTrace(over: Partial<Trace>): Trace {
  return {
    ...TRACE,
    id: KV_TRACE_ID,
    task_id: 'task7',
    blueprint_id: KV_BLUEPRINT_ID,
    blueprint_name: 'warn-count',
    outcome: 'failed',
    recorded: null,
    labels: [],
    started_at: ago(2),
    duration_ms: 31_260,
    steps: KV_STEPS,
    ...over,
  }
}

export const KV_TRACE = kvTrace({})

export const KV_RECORD: ExecutionRecordDetail = {
  ...KV_RECORD_ITEM,
  trace: kvTrace({ outcome: 'ended', recorded: 'r1', duration_ms: 1260, steps: [...KV_STEPS.slice(0, 5), kvStep(4, { op: 'incr', args: { key: 'daily:111', amount: '1' }, write: true, waited_ms: 0, result: { value: 17, full: false } }), { node_id: 'r1', kind: 'record_sink', name: '记录', started_at: ago(2), duration_ms: 4, status: 'ok', port: 'out', record: { downgraded: false, image_storage: 'metadata', labels: [], would_record: false } }] }),
  graph: KV_GRAPH,
}

export const KV_TRACES: BlueprintTraceList = {
  items: [{ id: KV_TRACE_ID, event: 'message', edited: false, started_at: ago(2), outcome: 'failed', kept_for: 'failed', failed_node: 'n6', recorded: false, error: BUSY, queued_ms: 40 }],
  total: 1,
}

export const KV_DRY_RUN: Trace = kvTrace({
  id: 'dry1-10',
  task_id: 'dry1',
  trigger: 'dry_run',
  outcome: 'ended',
  recorded: 'r1',
  duration_ms: 48,
  steps: [
    SOURCE_STEP,
    kvStep(0, { op: 'get', args: { key: 'warn:111' }, write: false, waited_ms: 0, result: { exists: false, value: null, number: null, full: false } }),
    kvStep(1, { op: 'incr', args: { key: 'warn:111', amount: '1' }, write: true, dry_run: true, waited_ms: 0, result: { value: 1, full: false } }),
    kvStep(2, { op: 'set_add', args: { key: 'seen', member: '111' }, write: true, dry_run: true, waited_ms: 0, result: { value: 1, full: false } }),
    kvStep(3, { op: 'set', args: { key: 'note:111', value: '加我领福利 速来', expires_in: '600' }, write: true, dry_run: true, waited_ms: 0, result: { ok: true, full: false } }),
    kvStep(4, { op: 'incr', args: { key: 'daily:111', amount: '1' }, write: true, dry_run: true, waited_ms: 0, result: { value: 1, full: false } }),
    { node_id: 'r1', kind: 'record_sink', name: '记录', started_at: ago(2), duration_ms: 1, status: 'ok', port: 'out', record: { downgraded: false, image_storage: 'metadata', labels: [], would_record: true } },
  ],
})

export const JOIN_RECORD_ID = 1003
export const JOIN_TRACE_ID = 'task9-11'

const APPLICANT = { id: 5203348817, name: '林小舟', username: 'xiaozhou_lin', is_bot: false, is_premium: false }
const APPLICANT_BIO = '周末玩陶艺，作品都记在 @kiln_notes'
const KILN_CHANNEL = { title: '窑边笔记', username: 'kiln_notes', subscribers: 1284, description: '素坯、釉色和开窑失败品，每周更新一次' }
const KILN_POST = { date: '2026-12-20T07:00:00Z', text: '这周试了青瓷釉，开窑裂了两只，剩下一只留着当笔筒。' }
const JOIN_DM_TEXT = '有一条入群申请拿不准，请看一下'

const JOIN_RECORD_ITEM: ExecutionRecordItem = {
  id: JOIN_RECORD_ID,
  created_at: ago(1),
  blueprint_id: JOIN_BLUEPRINT_ID,
  blueprint_name: 'join-review',
  bot: INSTANCE_EXEC_BOT,
  version: 3,
  event: 'join_request',
  trigger: 'auto',
  edited: false,
  labels: [],
  summary: {
    excerpt: APPLICANT_BIO,
    subject: { name: APPLICANT.name, username: APPLICANT.username },
    answers: [{ node: '看看申请人', question: 'human', answer: 'yes', probability: 0.62 }],
    link: null,
  },
}

const JOIN_STEPS: Step[] = [
  { node_id: 'src', kind: 'event_source', name: '入群申请', started_at: ago(1), duration_ms: 0, status: 'ok', port: 'out' },
  {
    node_id: 'd1',
    kind: 'decision',
    name: '看看申请人',
    started_at: ago(1),
    duration_ms: 1480,
    status: 'ok',
    port: 'out',
    decision: {
      llm_upstream: { kind: 'platform', id: 4, name: 'Jev' },
      model: 'jev-1',
      key_type: 'platform',
      requests: 1,
      input_tokens: 412,
      output_tokens: 38,
      images: { reason: '', sent: [] },
      missing: null,
      material: {
        member: {
          name: APPLICANT.name,
          username: APPLICANT.username,
          is_bot: false,
          is_premium: false,
          bio: APPLICANT_BIO,
          links: [{ text: '@kiln_notes', profile: { kind: 'channel', name: KILN_CHANNEL.title, description: KILN_CHANNEL.description, audience: '1 284 subscribers' } }],
          personal_channel: { ...KILN_CHANNEL, latest_post: KILN_POST },
        },
        join_request: { invite_link_name: '公开邀请' },
      },
      answers: {
        human: { yes: true, probability: 0.62 },
        reason: { choice: 'topic', confidence: 0.58, probabilities: { topic: 0.58, friend: 0.12, unclear: 0.3 } },
      },
      response: {
        answers: {
          q0: { type: 'noul', noul: 0.62 },
          q1: { type: 'choice', choice: 'topic', confidence: 0.58, probabilities: { topic: 0.58, friend: 0.12, unclear: 0.3 } },
        },
      },
      response_truncated: false,
    },
  },
  {
    node_id: 'c1',
    kind: 'condition',
    name: '要请管理员看吗',
    started_at: ago(1),
    duration_ms: 0,
    status: 'ok',
    port: 'yes',
    condition: { expr: 'd1.human.prob < 0.8', result: true, reads: [{ path: 'd1.human.prob', nil: false, value: 0.62 }] },
  },
  {
    node_id: 'a1',
    kind: 'dm_admins',
    name: '请管理员看看',
    started_at: ago(1),
    duration_ms: 226,
    status: 'ok',
    port: 'out',
    action: {
      action: 'dm_admins',
      result: 'ok',
      reason: '',
      raw: '',
      effective: '',
      target: null as never,
      message_id: null,
      seconds: null,
      text: JOIN_DM_TEXT,
      truncated: false,
      reads: [],
      error: null as never,
      mentions: [],
      reply_to: null,
      delete_after: null,
      recipients: [
        { id: 111, name: 'Alice', result: 'ok', reason: '', merged: 0 },
        { id: 222, name: 'Bob', result: 'ok', reason: '', merged: 0 },
      ],
    },
  },
  {
    node_id: 'r1',
    kind: 'record_sink',
    name: '记录',
    started_at: ago(1),
    duration_ms: 3,
    status: 'ok',
    port: 'out',
    record: { downgraded: false, image_storage: 'metadata', labels: [], would_record: false },
  },
]

export const JOIN_TRACE: Trace = {
  ...TRACE,
  id: JOIN_TRACE_ID,
  task_id: 'task9',
  blueprint_id: JOIN_BLUEPRINT_ID,
  blueprint_name: 'join-review',
  event: 'join_request',
  bot: { id: INSTANCE_EXEC_BOT.id },
  labels: [],
  started_at: ago(1),
  duration_ms: 1712,
  queued_ms: 35,
  enrichment: { references: 'on', public_pages: 'off', images: 'off', personal_channel: 'on' },
  profiles: [
    { kind: 'sender', target: String(APPLICANT.id), source: 'cache', fetched_at: ago(40), status: 'ok' },
    { kind: 'reference', target: 'kiln_notes', source: 'fetched', fetched_at: ago(1), status: 'ok' },
    { kind: 'personal_channel', target: '-1001987654321', source: 'fetched', fetched_at: ago(1), status: 'ok' },
  ],
  facts: {},
  snapshot: {
    v: 1,
    event: 'join_request',
    chat: { id: -1001234567890, title: 'Example group', type: 'supergroup' },
    join_request: {
      applicant: APPLICANT,
      bio: APPLICANT_BIO,
      date: Math.floor(new Date(ago(1)).getTime() / 1000),
      invite_link: { creator: { id: 111, name: 'Alice', username: 'alice', is_bot: false, is_premium: false }, name: '公开邀请' },
    },
  },
  steps: JOIN_STEPS,
}

export const JOIN_RECORD: ExecutionRecordDetail = { ...JOIN_RECORD_ITEM, trace: JOIN_TRACE, graph: JOIN_GRAPH }

export const RECORDS: ExecutionRecordItem[] = [JOIN_RECORD_ITEM, KV_RECORD_ITEM, ...Array.from({ length: 12 }, (_, i) => recordItem(RECORD_ID - i, i))]

const inMinutes = (minutes: number) => new Date(Date.now() + minutes * 60_000).toISOString()

const KV_STATUS: Record<number, GroupKvStatus> = {
  12: { used: 2000, limit: 2000, full: true, disabled: false },
  13: { used: 37, limit: -1, full: false, disabled: false },
  14: { used: 412, limit: 2000, full: false, disabled: true },
}

export function kvStatus(groupId: number): GroupKvStatus {
  return KV_STATUS[groupId] ?? { used: 0, limit: 2000, full: false, disabled: false }
}

export function kvBusyFailures(groupId: number): GroupKvBusyFailure[] {
  if (groupId !== GROUP_ID) return []
  return [
    { blueprint_id: KV_BLUEPRINT_ID, blueprint_name: 'warn-count', node_id: 'n6', node_name: '今日计数', at: inMinutes(-2) },
    { blueprint_id: KV_BLUEPRINT_ID, blueprint_name: 'warn-count', node_id: 'n5', node_name: '留言', at: inMinutes(-95) },
  ]
}


const KV_MEMBERS: Record<string, GroupKvMember[]> = {
  'list:trusted': ['42', '111', '222', '9001'].map((member) => ({ member, value: null })),
  seen: Array.from({ length: 45 }, (_, i) => ({ member: String(100 + i * 7), value: null })),
  'profile:111': [
    { member: 'first_seen', value: '2026-11-02' },
    { member: 'nick', value: 'Alice' },
    { member: 'note', value: '老成员，别误伤' },
  ],
}

const KV_STRINGS: Record<string, string> = {
  'cd:111': '1',
  'daily:111': '17',
  'note:111': '加我领福利 速来',
  'warn:111': '3',
  'warn:222': '1',
  'warn:42': '5',
  motd: '欢迎来到 Example group，发广告直接移出。',
  'a/b?c#d%e': 'odd',
  '计数:今天': '128',
}

const KV_EXPIRY: Record<string, string> = {
  'cd:111': inMinutes(4),
  'daily:111': inMinutes(14 * 60),
  'note:111': inMinutes(8),
}

const KV_ENTRIES: GroupKvEntry[] = [
  ...Object.keys(KV_STRINGS).map((name): GroupKvEntry => ({ name, type: 'string', items: 1, expires_at: KV_EXPIRY[name] ?? null })),
  { name: 'list:trusted', type: 'set', items: KV_MEMBERS['list:trusted'].length, expires_at: null },
  { name: 'seen', type: 'set', items: KV_MEMBERS.seen.length, expires_at: null },
  { name: 'profile:111', type: 'hash', items: KV_MEMBERS['profile:111'].length, expires_at: inMinutes(30 * 24 * 60) },
]
KV_ENTRIES.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0))

function pageOf<T>(all: T[], page: number, limit: number) {
  const p = Number.isSafeInteger(page) && page > 0 ? page : 1
  const l = Number.isSafeInteger(limit) && limit > 0 ? Math.min(limit, 100) : 50
  return { items: all.slice((p - 1) * l, p * l), total: all.length }
}

export function kvEntries(prefix: string, page: number, limit: number) {
  return pageOf(
    KV_ENTRIES.filter((e) => e.name.startsWith(prefix)),
    page,
    limit,
  )
}

export function kvEntry(name: string): GroupKvEntryDetail | null {
  const e = KV_ENTRIES.find((x) => x.name === name)
  if (!e) return null
  return e.type === 'string' ? { ...e, value: KV_STRINGS[name] } : { ...e }
}

export function kvMembers(name: string, page: number, limit: number) {
  const e = KV_ENTRIES.find((x) => x.name === name)
  if (!e) return null
  if (e.type === 'string') return 'wrong_type' as const
  return pageOf(KV_MEMBERS[name] ?? [], page, limit)
}

export const KV_SETTINGS: GroupKvSettings = { item_limit: 2000, rate: 10, burst: 30 }

const KV_CUSTOM: Record<number, GroupKvLimitsRequest> = {
  13: { item_limit: -1, rate: 20, burst: 60, disabled: false },
  14: { item_limit: null, rate: null, burst: null, disabled: true },
}

export function kvLimits(groupId: number, req?: GroupKvLimitsRequest): GroupKvLimits {
  const r = req ?? KV_CUSTOM[groupId] ?? { item_limit: null, rate: null, burst: null, disabled: false }
  const pick = (v: number | null, d: number) => ({ value: v ?? d, custom: v !== null })
  return {
    item_limit: pick(r.item_limit, KV_SETTINGS.item_limit),
    rate: pick(r.rate, KV_SETTINGS.rate),
    burst: pick(r.burst, KV_SETTINGS.burst),
    disabled: r.disabled,
    used: kvStatus(groupId).used,
  }
}

export const ACTION_LOGS: ActionLogItem[] = Array.from({ length: 8 }, (_, i) => ({
  id: 100 - i,
  action: (['delete_message', 'mute', 'kick', 'ban'] as const)[i % 4],
  blueprint_id: BLUEPRINT_ID,
  blueprint_name: 'ad-check',
  bot: i % 4 === 3 ? INSTANCE_EXEC_BOT : USER_EXEC_BOT,
  created_at: ago(i * 45),
  delete_after: null,
  effective: null,
  merged: null,
  message_id: 42 + i,
  node_id: 'k1',
  node_name: '广告判断',
  permission: false,
  raw: null,
  reason: null,
  record_id: i % 2 === 0 ? RECORD_ID - i : null,
  result: i === 3 ? 'failed' : 'ok',
  seconds: null,
  service_kind: 'join',
  source: 'blueprint',
  target: { id: 777 + i, name: ['Alice', 'Bob', 'Carol'][i % 3] },
  version: 3,
}))

export const RETENTION: GroupRetention = {
  cap: { records: 10000, days: 90 },
  cap_custom: false,
  own: { records: null, days: null },
  effective: { records: 10000, days: 90 },
  capped: { records: false, days: false },
}

function usageRows(groupIds: number[]): UsageRow[] {
  const rows: UsageRow[] = []
  for (let d = 6; d >= 0; d--) {
    for (const gid of groupIds) {
      const n = 20 + ((d * 7 + gid) % 13) * 4
      rows.push({ day: day(d), group_id: gid, llm_upstream: { kind: 'platform', id: 3 }, quota_unit: 'tokens', source: 'blueprint', requests: n, ok: n - 1, input_tokens: n * 820, output_tokens: n * 35, cache_tokens: n * 300, no_token_requests: 0 })
      rows.push({ day: day(d), group_id: gid, llm_upstream: { kind: 'group', id: 7 }, quota_unit: 'calls', source: 'dry_run', requests: 3, ok: 3, input_tokens: 2100, output_tokens: 90, cache_tokens: 0, no_token_requests: 0 })
    }
  }
  return rows
}

export function usage(groupIds: number[]): UsageBody {
  return {
    timezone: 'Asia/Shanghai',
    rows: usageRows(groupIds),
    groups: MY_GROUPS.filter((g) => groupIds.includes(g.id)).map((g) => ({ id: g.id, title: g.title })),
    llm_upstreams: [
      { kind: 'platform', id: 3, name: 'DeepSeek' },
      { kind: 'group', id: 7, name: 'Our DeepSeek' },
    ],
    retention_days: 92,
    retained_from: day(91),
  }
}

const OWN_UPSTREAM: GroupLlmUpstream = {
  id: 7,
  name: 'Our DeepSeek',
  template: { id: 2, name: 'DeepSeek BYOK' },
  protocol: 'openai-compatible',
  host: 'https://api.deepseek.com',
  key_last4: 'a1b2',
  allow_images: true,
  usable: true,
  unusable_reason: null,
  created_by: ALICE,
  created_at: ago(4000),
  updated_at: ago(4000),
  retry: { timeout_ms: null, max_retries: 1, retry_backoff_ms: null },
  effective: { timeout_ms: 30000, max_retries: 1, retry_backoff_ms: 1000 },
  warnings: [],
}

const OWN_CUSTOM_UPSTREAM: GroupLlmUpstream = {
  ...OWN_UPSTREAM,
  id: 8,
  name: 'Our gateway',
  template: undefined,
  base_url: 'https://llm.example.com/v1',
  host: 'https://llm.example.com',
  key_last4: 'c3d4',
  allow_images: false,
}

export const GROUP_UPSTREAMS: GroupLlmUpstreamsBody = {
  platform_llm_upstreams: [
    { id: 3, name: 'DeepSeek', protocol: 'openai-compatible', allow_images: true, usable: true, unusable_reason: null, presets: [{ id: 11, display_name: 'DeepSeek low', model_id: 'deepseek-chat' }] },
    { id: 4, name: 'Jev', protocol: 'jev', allow_images: false, usable: false, unusable_reason: 'no_key', presets: [] },
  ],
  templates: [{ id: 2, name: 'DeepSeek BYOK', protocol: 'openai-compatible', host: 'https://api.deepseek.com' }],
  group_llm_upstreams: [OWN_UPSTREAM, OWN_CUSTOM_UPSTREAM],
  group_llm_upstream_count: 2,
  group_llm_upstream_limit: 10,
  custom_base_url: true,
  delegation: false,
}

const STAMP: Pick<PlatformLlmUpstream, 'created_by' | 'updated_by' | 'created_at' | 'updated_at'> = { created_by: ROOT, updated_by: ROOT, created_at: ago(5000), updated_at: ago(300) }

const PLATFORM_DEEPSEEK: PlatformLlmUpstream = {
  id: 3,
  name: 'DeepSeek',
  protocol: 'openai-compatible',
  base_url: 'https://api.deepseek.com',
  enabled: true,
  has_key: true,
  key_last4: '9f2c',
  allow_images: true,
  preset_count: 1,
  retry: { timeout_ms: null, max_retries: null, retry_backoff_ms: null },
  effective: { timeout_ms: 30000, max_retries: 2, retry_backoff_ms: 1000 },
  limits: { max_concurrency: null, per_minute: null },
  quota: { unit: null, period: null, limit: null, input_tokens: null, output_tokens: null, cache_tokens: null },
  warnings: [],
  ...STAMP,
}

export const PLATFORM_UPSTREAMS: ListLlmUpstreamsOutputBody = {
  items: [PLATFORM_DEEPSEEK, { ...PLATFORM_DEEPSEEK, id: 4, name: 'Jev', protocol: 'jev', base_url: 'https://api.typesafe.ai', has_key: false, key_last4: null, allow_images: false, preset_count: 0, enabled: false }],
}

export const PLATFORM_UPSTREAM_DETAIL: PlatformLlmUpstreamDetail = {
  ...PLATFORM_DEEPSEEK,
  presets: [{ id: 11, display_name: 'DeepSeek low', model_id: 'deepseek-chat', extra_params: '{"reasoning_effort":"low"}', created_at: STAMP.created_at, updated_at: STAMP.updated_at }],
}

export const TEMPLATES: ListTemplatesOutputBody = {
  items: [{ id: 2, name: 'DeepSeek BYOK', protocol: 'openai-compatible', base_url: 'https://api.deepseek.com', enabled: true, group_count: 3, ...STAMP }],
}

export const UPSTREAM_SETTINGS: LlmUpstreamSettingsBody = {
  group_llm_upstream_limit: 10,
  group_custom_base_url: true,
  group_proxy: 'socks5://byok:xxxxx@127.0.0.1:1080',
  program_identity: { enabled: true, referer: 'https://github.com/madousho-ai/madoumaki', title: 'Madoumaki', default_referer: 'https://github.com/madousho-ai/madoumaki', default_title: 'Madoumaki' },
  updated_at: null,
}

function exportItem(id: number, over: Partial<RecordExportBody>): RecordExportBody {
  return {
    id,
    submitted_at: ago(id * 300),
    submitted_by: { id: 111, name: 'Alice' },
    filter: {},
    limit: { mode: 'all', n: 0 },
    with_images: false,
    redaction: ['group'],
    status: 'ready',
    fail_reason: null,
    counts_toward_limit: true,
    ahead: null,
    matched: 1200,
    progress: 0,
    records: 1200,
    skipped_records: 0,
    images: 0,
    skipped_images: 0,
    size_bytes: 5 * 1024 * 1024,
    expires_at: new Date(NOW.getTime() + 6 * 86_400_000).toISOString(),
    ...over,
  }
}

export const RECORD_EXPORTS: RecordExportListBody = {
  items: [
    exportItem(4, { status: 'running', progress: 340, records: null, skipped_records: null, images: null, skipped_images: null, size_bytes: null, expires_at: null }),
    exportItem(3, { status: 'ready' }),
    exportItem(2, { status: 'failed', fail_reason: 'too_large', records: null, size_bytes: null, expires_at: null }),
    exportItem(1, { status: 'expired' }),
  ],
  total: 4,
  page: 1,
  limit: 20,
  quota: { limit: 3, period: 'day', used: 1, resets_at: new Date(NOW.getTime() + 86_400_000).toISOString() },
  window: { start: '03:00', end: '06:00', timezone: 'Asia/Shanghai', open: false, next_open_at: new Date(NOW.getTime() + 17 * 3600_000).toISOString() },
  max_bytes: 2147483648,
}

const KV_ROOT_ROWS: Record<number, RootGroupItem['kv']> = {
  12: { used: 2000, limit: 2000, busy_24h: 12, disabled: false },
  13: { used: 37, limit: -1, busy_24h: 0, disabled: false },
  14: { used: 412, limit: 2000, busy_24h: 0, disabled: true },
  15: { used: 0, limit: 2000, busy_24h: 0, disabled: false },
}

export const ALL_GROUPS: PageRootGroupItem = {
  items: MY_GROUPS.map((g): RootGroupItem => ({
    id: g.id,
    chat_id: g.chat_id,
    title: g.title,
    type: g.type,
    bot_status: g.bot_status,
    serving: g.serving,
    added_by: ALICE,
    joined_at: ago(6000),
    left_at: g.left_at,
    blueprints: { count: 3, limit: 10, custom: false },
    group_llm_upstreams: { count: 1, limit: 3, custom: g.id === 13 },
    grants_custom: false,
    kv: { ...KV_ROOT_ROWS[g.id] },
    service_bot: { kind: 'instance', bot_id: null, username: 'madoumaki_bot' },
    instance_bot_granted: true,
  })),
  next_cursor: null,
}

export const ALLOWLIST: PageAllowlistItem = {
  items: [
    { chat_id: -1001234567890, title: 'Example group', source: 'mode_switch', created_by: ROOT, created_at: ago(7000), group: { id: GROUP_ID, bot_status: 'present' } },
    { chat_id: -1002, title: null, source: 'manual', created_by: { telegram_id: 998, display_name: null }, created_at: ago(3000) },
  ],
  next_cursor: null,
}

export const ADMISSION_REQUESTS: PageAdmissionRequestItem = {
  items: [
    { chat_id: -1003, title: 'Request -1003', added_by: ALICE, first_seen_at: ago(900), last_seen_at: ago(60), count: 2, status: 'pending' },
    { chat_id: -1004, title: 'Request -1004', added_by: ALICE, first_seen_at: ago(1900), last_seen_at: ago(600), count: 1, status: 'pending' },
  ],
  next_cursor: null,
}

export const ACCESS_MODE: AccessModeBody = { mode: 'allowlist', updated_at: ago(2000), updated_by: ROOT }

export const BLUEPRINT_SETTINGS: BlueprintSettings = { group_limit: 10, dry_run_per_minute: 6, send_per_minute: 20 }

export const GRANT_DEFAULTS: GrantSet = { references: true, public_pages: false, images: true, personal_channel: false, image_storage: false }

export const GROUP_GRANTS: GroupGrants = {
  custom: true,
  defaults: GRANT_DEFAULTS,
  exceptions: { references: null, public_pages: true, images: null, personal_channel: null, image_storage: true },
  effective: { ...GRANT_DEFAULTS, public_pages: true, image_storage: true },
}

export const LOOKUP_BUDGET: LookupBudget = { lookups: 12, window_seconds: 10 }

export const GROUP_LOOKUP_BUDGET: GroupLookupBudget = {
  custom: true,
  defaults: LOOKUP_BUDGET,
  override: { lookups: 4, window_seconds: null },
  effective: { lookups: 4, window_seconds: 10 },
}

export const RETENTION_SETTINGS: RetentionSettings = { records: 10000, days: 90, usage_days: 92 }

export const RECORD_EXPORT_SETTINGS: RecordExportSettingsBody = {
  window_start: '03:00',
  window_end: '06:00',
  concurrency: 1,
  batch_gap_minutes: 5,
  limit_count: 3,
  limit_period: 'day',
  ttl_days: 7,
  max_bytes: 2147483648,
  timezone: 'Asia/Shanghai',
  backend: { id: 'main', type: 'local' },
}

export const PROFILE_CACHE: ProfileCache = { kinds: [{ kind: 'sender', ttl_seconds: 1800, default_seconds: 1800, max_seconds: 3600 }] }

export const SERVICE_BOT: ServiceBotBody = {
  current: {
    kind: 'instance',
    bot_id: null,
    username: 'madoumaki_bot',
    name: null,
    status: 'present',
    is_admin: null,
    reads_all_messages: true,
    dm_link: 'https://t.me/madoumaki_bot',
  },
  implicit: false,
  serving: true,
  not_serving_reason: null,
  unbound_reason: null,
  unbound_at: null,
  main_bot: { status: 'present' },
  candidates: [
    { kind: 'instance', bot_id: null, username: 'madoumaki_bot', name: null, selectable: true, why: null },
    { kind: 'user', bot_id: 7001, username: 'my_guard_bot', name: 'Guard', selectable: true, why: null },
    { kind: 'user', bot_id: 7002, username: 'night_watch_bot', name: '夜巡', selectable: false, why: 'not_allowed' },
    { kind: 'user', bot_id: 7003, username: 'old_helper_bot', name: null, selectable: false, why: 'token_invalid' },
  ],
}

export const SERVICE_BOT_UNBOUND: ServiceBotBody = {
  implicit: false,
  main_bot: SERVICE_BOT.main_bot,
  candidates: SERVICE_BOT.candidates,
  serving: false,
  not_serving_reason: 'unbound',
  unbound_reason: 'manual',
  unbound_at: ago(30),
}

export const INSTANCE_BOT_GRANT: InstanceBotGrantBody = { exception: true, default: false, effective: true }

export const ACCESS_MODE_PREVIEW: PreviewAccessModeOutputBody = { added_to_allowlist: 3, instance_bot_groups: 2 }

export const MY_BOT_ID = 7001

const MY_BOT_ITEMS: MyBotItem[] = [
  { bot_id: MY_BOT_ID, username: 'guard_bot', name: 'Guard', state: 'ok', reads_all_messages: false, registered_at: ago(8000), groups_in_use: 1, idle_since: null },
  { bot_id: 7002, username: 'helper_bot', name: 'Helper', state: 'occupied', reads_all_messages: true, registered_at: ago(3000), groups_in_use: 0, idle_since: ago(3000) },
]

export const MY_BOTS: MyBotsBody = { items: MY_BOT_ITEMS, used: 2, limit: -1, can_register: true, cannot_register: null, add_link: 'https://t.me/madoumaki_bot' }

export function myBot(id: number): MyBotDetail {
  const item = MY_BOT_ITEMS.find((b) => b.bot_id === id) ?? { ...MY_BOT_ITEMS[0], bot_id: id }
  return {
    ...item,
    chats: [
      { chat_id: -100123, title: MY_GROUPS[0].title, group_id: GROUP_ID, status: 'present', is_admin: true, my_admin_type: 'owner', in_use: true, allowed: true, auto_off_reason: null, unavailable: null },
      { chat_id: -100456, title: 'Elsewhere', group_id: null, status: 'present', is_admin: false, my_admin_type: null, in_use: false, allowed: false, auto_off_reason: null, unavailable: 'main_bot_absent' },
    ],
  }
}

export const MY_BOT_IMPACT: MyBotImpactOutputBody = { groups: [{ group_id: GROUP_ID, title: MY_GROUPS[0].title }] }

export const USER_BOTS: ListUserBotsOutputBody = {
  items: MY_BOT_ITEMS.map((b, i) => ({
    ...b,
    owner: ROOT,
    disabled: false,
    last_update_at: i === 0 ? ago(2) : null,
    groups: i === 0 ? [{ group_id: GROUP_ID, title: MY_GROUPS[0].title }] : [],
  })),
  total: 2,
  limit_total: 200,
}

export const BOT_LEADER: BotLeaderOutputBody = { held: true, id: 'a1b2c3', host: 'madoumaki-1', since: ago(600) }

export function botRegistrant(tgId: number): BotRegistrantBody {
  return { telegram_id: tgId, display_name: 'Root', banned: false, bot_limit: null, bots: MY_BOT_ITEMS, registered_today: 1 }
}

export const BOT_SETTINGS: BotSettingsBody = { register_per_minute: 2, register_per_day: 10, total_limit: 200, per_user_limit: 2, recycle_days: 30 }
