import { describe, expect, it } from 'vitest'
import { parseBlueprintFile } from '../blueprint/import/file'
import { blueprintFile, folderFile } from './export'
import { BLUEPRINT_OPTIONS, JOIN_BLUEPRINT_ID, JOIN_GRAPH, KV_GRAPH } from './fixtures'
import { graphScope } from './scope'

const protocolOf = (ref: { kind: 'platform' | 'group'; id: number }) => BLUEPRINT_OPTIONS.llm_upstreams?.[ref.kind]?.find((u) => u.id === ref.id)?.protocol

describe('mock graph scope', () => {
  it('gives the join-review refs the fields the editor completes', () => {
    const scope = graphScope(JOIN_GRAPH, protocolOf)
    expect(Object.keys(scope).sort()).toEqual(['d1', 'run', 'src'])
    expect(scope.src.fields?.applicant.fields?.username).toEqual({ kind: 'string' })
    expect(scope.d1.fields?.human.fields?.prob).toEqual({ kind: 'number', unit: true })
    expect(scope.d1.fields?.reason.fields?.answer.values).toEqual(['topic', 'friend', 'unclear'])
    expect(Object.keys(scope.d1.fields?.reason.fields?.probs.fields ?? {})).toEqual(['topic', 'friend', 'unclear'])
  })

  it('gives KV nodes their command result', () => {
    const scope = graphScope(KV_GRAPH, protocolOf)
    expect(scope.kvdb2.fields?.value).toEqual({ kind: 'number' })
  })
})

describe('mock blueprint export', () => {
  it('writes a file the importer accepts, without group-bound config', () => {
    const parsed = parseBlueprintFile(JSON.stringify(blueprintFile(JOIN_BLUEPRINT_ID)))
    expect('file' in parsed).toBe(true)
    const nodes = 'file' in parsed ? (parsed.file.blueprints?.[0].graph.nodes ?? []) : []
    const d1 = nodes.find((n) => n.id === 'd1')?.config as Record<string, unknown>
    expect(d1.llm_upstream).toBeUndefined()
    expect(d1.protocol).toBe('jev')
  })

  it('exports a folder with its name', () => {
    expect(folderFile(8)?.folder?.name).toBe('实验')
    expect(folderFile(404)).toBeNull()
  })
})
