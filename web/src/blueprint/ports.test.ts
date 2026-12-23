import { describe, expect, it } from 'vitest'
import { OPTIONS } from './ports.fixture'
import type { ConditionInput } from '../api/gen/types.gen'
import { isValidConnection } from './flow'
import { CATEGORY, KIND_ORDER } from './context'
import { defaultConfig } from './config'
import { kindPorts, mergeConditions, newRef, nodePorts, portLookup, portNames, portTable, REF_INPUT, typeAccepts, type ConditionInputs, type PortEdge } from './ports'

describe('portTable', () => {
  const table = portTable(OPTIONS)

  it('splits fixed ports into inputs and outputs', () => {
    expect(portNames(kindPorts(table, 'decision'))).toEqual({ inputs: ['in', 'event'], outputs: ['out', 'result'] })
    expect(portNames(kindPorts(table, 'condition'))).toEqual({ inputs: ['in'], outputs: ['yes', 'no'] })
  })

  it('adds the source variables of the configured event', () => {
    expect(portNames(nodePorts(table, { id: 'src', type: 'event_source', data: { config: { event: 'message' } } })).outputs).toEqual([
      'out',
      'message',
      'sender',
      'reply_message',
      'reply_sender',
    ])
    expect(kindPorts(table, 'event_source', 'member_join').outputs.map((p) => [p.name, p.kind, p.type])).toEqual([
      ['out', 'exec_out', undefined],
      ['member_join', 'var', 'member_join'],
      ['member', 'var', 'participant'],
      ['inviter', 'var', 'participant'],
    ])
  })

  it('has no ports for unknown kinds or missing options', () => {
    expect(kindPorts(table, 'ghost')).toEqual({ inputs: [], outputs: [] })
    expect(kindPorts(portTable(null), 'decision')).toEqual({ inputs: [], outputs: [] })
    expect(portLookup([], table)('x')).toBeUndefined()
  })

  it('expands type groups', () => {
    expect(typeAccepts(table, 'event', 'message')).toBe(true)
    expect(typeAccepts(table, 'event', 'member_join')).toBe(true)
    expect(typeAccepts(table, 'event', 'decision')).toBe(false)
    expect(typeAccepts(table, 'participant', 'participant')).toBe(true)
    expect(typeAccepts(table, 'message', 'participant')).toBe(false)
  })
})

describe('action node ports', () => {
  const action = (kind: string, input: string) => ({
    kind,
    ref_prefix: 'a',
    ports: [
      { name: 'in', kind: 'exec_in' as const, required: true },
      { name: input, kind: 'data_in' as const, type: input, required: true },
      { name: 'out', kind: 'exec_out' as const },
    ],
  })
  const table = portTable({
    ...OPTIONS,
    node_kinds: [...OPTIONS.node_kinds!, action('delete_message', 'message'), action('kick', 'participant'), action('ban', 'participant'), action('mute', 'participant')],
  })

  it('reads the four action kinds', () => {
    expect(kindPorts(table, 'delete_message').inputs.map((p) => [p.name, p.kind, p.type])).toEqual([
      ['in', 'exec_in', undefined],
      ['message', 'data_in', 'message'],
    ])
    for (const k of ['kick', 'ban', 'mute']) {
      expect(portNames(kindPorts(table, k))).toEqual({ inputs: ['in', 'participant'], outputs: ['out'] })
      expect(kindPorts(table, k).inputs[1].type).toBe('participant')
    }
    expect(newRef(table, 'mute', ['a1'])).toBe('a2')
    expect(newRef(table, 'kick', [])).toBe('a1')
  })
})

describe('join request ports', () => {
  const action = (kind: string) => ({
    kind,
    ref_prefix: 'a',
    ports: [
      { name: 'in', kind: 'exec_in' as const, required: true },
      { name: 'join_request', kind: 'data_in' as const, type: 'join_request', required: true },
      { name: 'out', kind: 'exec_out' as const },
    ],
  })
  const table = portTable({
    node_kinds: [...OPTIONS.node_kinds!, action('approve_join_request'), action('decline_join_request')],
    events: [
      ...OPTIONS.events!,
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
  })

  it('reads approve and decline', () => {
    for (const k of ['approve_join_request', 'decline_join_request']) {
      expect(kindPorts(table, k).inputs.map((p) => [p.name, p.kind, p.type])).toEqual([
        ['in', 'exec_in', undefined],
        ['join_request', 'data_in', 'join_request'],
      ])
      expect(portNames(kindPorts(table, k)).outputs).toEqual(['out'])
    }
  })

  it('gives the source its join request variables and type', () => {
    expect(kindPorts(table, 'event_source', 'join_request').outputs.map((p) => [p.name, p.type])).toEqual([
      ['out', undefined],
      ['join_request', 'join_request'],
      ['applicant', 'participant'],
    ])
    expect(typeAccepts(table, 'join_request', 'join_request')).toBe(true)
    expect(typeAccepts(table, 'event', 'join_request')).toBe(true)
    expect(typeAccepts(table, 'join_request', 'member_join')).toBe(false)
  })
})

describe('newRef', () => {
  const table = portTable(OPTIONS)

  it('names the source src', () => {
    expect(newRef(table, 'event_source', [])).toBe('src')
  })

  it('takes the smallest positive integer not used yet', () => {
    expect(newRef(table, 'decision', [])).toBe('d1')
    expect(newRef(table, 'decision', ['src', 'd1', 'd3'])).toBe('d2')
    expect(newRef(table, 'condition', ['c1', 'c2', ''])).toBe('c3')
    expect(newRef(table, 'record_sink', ['d1'])).toBe('r1')
  })
})

describe('condition node data inputs', () => {
  const table = portTable(OPTIONS)
  const nodes = [
    { id: 'src', type: 'event_source', data: { ref: 'src', config: { event: 'message' } } },
    { id: 'k1', type: 'decision', data: { ref: 'd1', config: {} } },
    { id: 'k2', type: 'decision', data: { ref: 'd2', config: {} } },
    { id: 'c1', type: 'condition', data: { ref: 'c1', config: { expr: 'd1.money.prob >= 0.5' } } },
  ]
  const d1: ConditionInput = { port: 'd1', node: 'k1', var: 'result', type: 'decision', from: 0, to: 2 }
  const reply: ConditionInput = { port: 'src.reply_sender', node: 'src', var: 'reply_sender', type: 'participant', from: 9, to: 25 }
  const edge = (source: string, sourceHandle: string, target: string, targetHandle: string): PortEdge => ({ source, sourceHandle, target, targetHandle })
  const lookup = (inputs: ConditionInputs, edges: PortEdge[] = []) => portLookup(nodes, table, { inputs, edges })
  const view = (inputs: ConditionInputs, edges: PortEdge[] = []) =>
    lookup(inputs, edges)('c1')!.inputs.map((p) => [p.name, p.kind, p.type, !!p.stray])

  it('takes the data inputs from the check result, typed by what they read', () => {
    expect(view(new Map([['c1', [d1, reply]]]))).toEqual([
      ['in', 'exec_in', undefined, false],
      ['d1', 'data_in', 'decision', false],
      ['src.reply_sender', 'data_in', 'participant', false],
    ])
    expect(lookup(new Map([['c1', [d1]]]))('c1')!.inputs[1]).toMatchObject({ required: true, ref: { node: 'k1', var: 'result' } })
    expect(portNames(lookup(new Map([['c1', [d1]]]))('c1')!).outputs).toEqual(['yes', 'no'])
  })

  it('has only the inputs of existing edges before the first check comes back, not marked as errors', () => {
    const edges = [edge('src', 'out', 'c1', 'in'), edge('k1', 'result', 'c1', 'd1'), edge('src', 'reply_sender', 'c1', 'src.reply_sender')]
    expect(view(new Map(), edges)).toEqual([
      ['in', 'exec_in', undefined, false],
      ['d1', 'data_in', 'decision', false],
      ['src.reply_sender', 'data_in', 'participant', false],
    ])
  })

  it('keeps an input an edge still reads after the expression dropped it, marked as an error', () => {
    const edges = [edge('k1', 'result', 'c1', 'd1'), edge('k2', 'result', 'c1', 'd2')]
    expect(view(new Map([['c1', [d1]]]), edges)).toEqual([
      ['in', 'exec_in', undefined, false],
      ['d1', 'data_in', 'decision', false],
      ['d2', 'data_in', 'decision', true],
    ])
    expect(view(new Map([['c1', []]]), [])).toEqual([['in', 'exec_in', undefined, false]])
  })

  it('keeps the previous inputs of a node the check result has no key for', () => {
    const prev: ConditionInputs = new Map([['c1', [d1]], ['c2', [reply]]])
    const next = mergeConditions(prev, { c2: { inputs: null } })
    expect(next.get('c1')).toEqual([d1])
    expect(next.get('c2')).toEqual([])
    expect(prev.get('c2')).toEqual([reply])
    expect(mergeConditions(prev, {})).toEqual(prev)
    expect(mergeConditions(new Map(), { c1: { inputs: [d1] } }).get('c1')).toEqual([d1])
  })

  it('only connects the variable a ref input names, and nothing to an input marked as an error', () => {
    const ports = lookup(new Map([['c1', [d1, reply]]]), [edge('k2', 'result', 'c1', 'd2')])
    const conn = (source: string, sourceHandle: string, targetHandle: string) => ({ source, sourceHandle, target: 'c1', targetHandle })
    expect(isValidConnection(conn('k1', 'result', 'd1'), [], ports, table)).toBe(true)
    expect(isValidConnection(conn('k2', 'result', 'd1'), [], ports, table)).toBe(false)
    expect(isValidConnection(conn('src', 'reply_sender', 'src.reply_sender'), [], ports, table)).toBe(true)
    expect(isValidConnection(conn('src', 'sender', 'src.reply_sender'), [], ports, table)).toBe(false)
    expect(isValidConnection(conn('k2', 'result', 'd2'), [], ports, table)).toBe(false)
  })
})

describe('send message and DM admins ports', () => {
  const table = portTable({
    ...OPTIONS,
    node_kinds: [
      ...OPTIONS.node_kinds!,
      {
        kind: 'send_message',
        ref_prefix: 'a',
        ports: [
          { name: 'in', kind: 'exec_in', required: true },
          { name: '@mention', kind: 'data_in', type: 'participant', required: false },
          { name: '@reply', kind: 'data_in', type: 'message', required: false },
          { name: 'out', kind: 'exec_out' },
        ],
      },
      {
        kind: 'dm_admins',
        ref_prefix: 'a',
        ports: [
          { name: 'in', kind: 'exec_in', required: true },
          { name: '@about', kind: 'data_in', type: 'event', required: false },
          { name: 'out', kind: 'exec_out' },
        ],
      },
    ],
  })
  const nodes = [
    { id: 'src', type: 'event_source', data: { ref: 'src', config: { event: 'message' } } },
    { id: 'k1', type: 'decision', data: { ref: 'd1', config: {} } },
    { id: 'm1', type: 'send_message', data: { ref: 'a1', config: { text: '{{ d1.ad.answer }}' } } },
    { id: 'm2', type: 'dm_admins', data: { ref: 'a2', config: { text: '{{ src.sender.name }}' } } },
  ]
  const d1: ConditionInput = { port: 'd1', node: 'k1', var: 'result', type: 'decision', from: 3, to: 5 }
  const sender: ConditionInput = { port: 'src.sender', node: 'src', var: 'sender', type: 'participant', from: 3, to: 13 }

  it('keeps the fixed optional inputs optional and adds the required ref inputs the check gives each node', () => {
    const inputs = mergeConditions(new Map(), { m1: { inputs: [d1] }, m2: { inputs: [sender] } })
    const ports = portLookup(nodes, table, { inputs, edges: [] })
    expect(ports('m1')!.inputs.map((p) => [p.name, !!p.required, !!p.ref])).toEqual([
      ['in', true, false],
      ['@mention', false, false],
      ['@reply', false, false],
      ['d1', true, true],
    ])
    expect(ports('m2')!.inputs.map((p) => [p.name, !!p.required, !!p.ref])).toEqual([
      ['in', true, false],
      ['@about', false, false],
      ['src.sender', true, true],
    ])
  })

  it('connects any event to @about and only the named variable to a ref input', () => {
    const inputs = mergeConditions(new Map(), { m2: { inputs: [sender] } })
    const ports = portLookup(nodes, table, { inputs, edges: [] })
    const conn = (sourceHandle: string, targetHandle: string) => ({ source: 'src', sourceHandle, target: 'm2', targetHandle })
    expect(isValidConnection(conn('message', '@about'), [], ports, table)).toBe(true)
    expect(isValidConnection(conn('sender', 'src.sender'), [], ports, table)).toBe(true)
    expect(isValidConnection(conn('reply_sender', 'src.sender'), [], ports, table)).toBe(false)
  })
})

describe('kv nodes', () => {
  it('are listed in the node order', () => {
    expect(KIND_ORDER).toContain('kv_read')
    expect(KIND_ORDER).toContain('kv_write')
    expect(CATEGORY.kv_read).toBe('data')
    expect(CATEGORY.kv_write).toBe('data')
    const fields = ['key', 'member', 'field', 'value', 'amount', 'seconds', 'expires_in']
    expect(REF_INPUT.kv_read).toEqual({ fields, template: true })
    expect(REF_INPUT.kv_write).toEqual({ fields, template: true })
    expect(defaultConfig('kv_read', 'message', [])).toEqual({ op: 'get', key: '', max_wait: 10 })
    expect(defaultConfig('kv_write', 'message', [])).toEqual({ op: 'set', key: '', value: '', if: 'always', expiry: 'clear', max_wait: 10 })
  })
})
