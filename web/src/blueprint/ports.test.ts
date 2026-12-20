import { describe, expect, it } from 'vitest'
import { OPTIONS } from './ports.fixture'
import { kindPorts, newRef, nodePorts, portLookup, portNames, portTable, typeAccepts } from './ports'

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
