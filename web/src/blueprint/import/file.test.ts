import { describe, expect, it } from 'vitest'
import type { BlueprintFile, BlueprintLayout } from '../../api/gen/types.gen'
import { gate, MAX_FILE_BYTES, parseBlueprintFile, type GateError } from './file'

const GRAPH = { schema: 2, nodes: [{ id: 'src', kind: 'event_source', name: '消息源', ref: 'src', position: { x: 0, y: 0 }, config: { event: 'message' } }], edges: [] }

function item(over: Record<string, unknown> = {}) {
  return { name: 'ad-check', description: '', on_failure: 'continue', graph: GRAPH, ...over }
}

function file(over: Record<string, unknown> = {}) {
  return { format: 'madoumaki.blueprints', version: 1, blueprints: [item()], ...over }
}

function layout(over: Partial<BlueprintLayout> = {}): BlueprintLayout {
  return { blueprint_count: 3, blueprint_limit: 10, blueprint_limit_custom: false, folder_count: 2, folder_limit: 20, folders: [], ...over }
}

const LIMITS = { nodes: 3 }

function parsed(text: string): BlueprintFile {
  const r = parseBlueprintFile(text)
  if ('error' in r) throw new Error(`refused: ${r.error.code}`)
  return r.file
}

describe('parseBlueprintFile', () => {
  it('reads a single blueprint file and a blueprint folder file', () => {
    expect(parsed(JSON.stringify(file())).blueprints).toHaveLength(1)
    const folder = parsed(JSON.stringify(file({ folder: { name: 'Anti-Spam 套装' }, blueprints: [item(), item({ name: 'b' })] })))
    expect(folder.folder).toEqual({ name: 'Anti-Spam 套装' })
    expect(folder.blueprints!.map((b) => b.name)).toEqual(['ad-check', 'b'])
  })

  const rows: { name: string; text: string; code: GateError['code'] }[] = [
    { name: 'a file over 10 MB', text: JSON.stringify(file({ pad: 'x'.repeat(MAX_FILE_BYTES) })), code: 'too_large' },
    { name: 'text that is not JSON', text: '{"format": "madoumaki.blueprints",', code: 'not_json' },
    { name: 'JSON of another format', text: JSON.stringify(file({ format: 'something.else' })), code: 'bad_format' },
    { name: 'no blueprints', text: JSON.stringify(file({ blueprints: [] })), code: 'bad_format' },
    { name: 'blueprints that are not a list', text: JSON.stringify(file({ blueprints: { name: 'x' } })), code: 'bad_format' },
    { name: 'a blueprint without a name', text: JSON.stringify(file({ blueprints: [item(), item({ name: '' })] })), code: 'bad_format' },
    { name: 'a blueprint without a graph', text: JSON.stringify(file({ blueprints: [item({ graph: undefined })] })), code: 'bad_format' },
    { name: 'a file version newer than 1', text: JSON.stringify(file({ version: 2 })), code: 'file_newer' },
  ]

  it.each(rows)('refuses $name with $code', ({ text, code }) => {
    const r = parseBlueprintFile(text)
    expect('error' in r && r.error.code).toBe(code)
  })

  it('refuses an array or null at the top', () => {
    for (const text of ['[]', 'null', '"x"']) {
      const r = parseBlueprintFile(text)
      expect('error' in r && r.error.code).toBe('bad_format')
    }
  })

  it('counts the 10 MB in bytes', () => {
    const r = parseBlueprintFile(JSON.stringify(file({ pad: '字'.repeat(Math.ceil(MAX_FILE_BYTES / 3) + 1) })))
    expect('error' in r && r.error.code).toBe('too_large')
    expect(MAX_FILE_BYTES).toBe(10 * 1024 * 1024)
  })
})

describe('gate', () => {
  const rows: { name: string; file: Record<string, unknown>; layout?: Partial<BlueprintLayout>; code: GateError['code']; index?: number }[] = [
    { name: 'a graph schema newer than 2', file: file({ blueprints: [item(), item({ graph: { ...GRAPH, schema: 3 } })] }), code: 'schema_newer', index: 1 },
    { name: 'more blueprints than the group has room for', file: file({ blueprints: [item(), item(), item()] }), layout: { blueprint_count: 8, blueprint_limit: 10 }, code: 'too_many_blueprints' },
    { name: 'a blueprint folder file when the folders are full', file: file({ folder: { name: 'f' } }), layout: { folder_count: 20, folder_limit: 20 }, code: 'folders_full' },
    { name: 'a graph with more nodes than allowed', file: file({ blueprints: [item({ graph: { ...GRAPH, nodes: [1, 2, 3, 4] } })] }), code: 'too_many_nodes', index: 0 },
  ]

  it.each(rows)('refuses $name with $code', ({ file: f, layout: l, code, index }) => {
    const err = gate(f as unknown as BlueprintFile, layout(l), LIMITS)
    expect(err?.code).toBe(code)
    if (index !== undefined) expect(err?.index).toBe(index)
  })

  it('lets schema 1 graphs through, the check upgrades them', () => {
    expect(gate(file({ blueprints: [item({ graph: { ...GRAPH, schema: 1 } })] }) as unknown as BlueprintFile, layout(), LIMITS)).toBeNull()
  })

  it('lets a file through that exactly fills the room', () => {
    expect(gate(file({ blueprints: [item(), item()] }) as unknown as BlueprintFile, layout({ blueprint_count: 8, blueprint_limit: 10 }), LIMITS)).toBeNull()
    expect(gate(file({ blueprints: [item({ graph: { ...GRAPH, nodes: [1, 2, 3] } })] }) as unknown as BlueprintFile, layout(), LIMITS)).toBeNull()
  })

  it('does not look at the folder count for a single blueprint file', () => {
    expect(gate(file() as unknown as BlueprintFile, layout({ folder_count: 20, folder_limit: 20 }), LIMITS)).toBeNull()
  })
})
