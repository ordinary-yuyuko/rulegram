import { afterEach, describe, expect, it, vi } from 'vitest'
import type { BlueprintFile } from '../../api/gen/types.gen'
import { abandonImport, activeImport, finishImport, recordCreated, recordSkipped, startImport, takeOutcome } from './session'

const GRAPH = { schema: 2, nodes: [], edges: [] }
const FILE: BlueprintFile = {
  format: 'madoumaki.blueprints',
  version: 1,
  folder: { name: 'Anti-Spam' },
  blueprints: ['a', 'b', 'c'].map((name) => ({ name, description: '', on_failure: 'continue' as const, graph: GRAPH })),
}

afterEach(() => { abandonImport(); })

describe('import session', () => {
  it('starts at the first blueprint with nothing done', () => {
    const s = startImport(12, FILE, { id: 8, name: 'Anti-Spam' })
    expect(s).toMatchObject({ groupId: 12, folder: { id: 8, name: 'Anti-Spam' }, index: 0, results: ['pending', 'pending', 'pending'], used: [] })
    expect(activeImport(12)).toBe(s)
    expect(activeImport(13)).toBeNull()
  })

  it('records created and skipped blueprints, the names used, and moves on', () => {
    startImport(12, FILE, { id: 8, name: 'Anti-Spam' })
    expect(recordCreated('a (2)')).toBe(true)
    expect(recordSkipped()).toBe(true)
    const s = activeImport(12)!
    expect(s.index).toBe(2)
    expect(s.results).toEqual(['created', 'skipped', 'pending'])
    expect(s.used).toEqual(['a (2)'])
    expect(recordCreated('c')).toBe(false)
    expect(s.results).toEqual(['created', 'skipped', 'created'])
    expect(s.used).toEqual(['a (2)', 'c'])
  })

  it('leaves an outcome for the blueprints page once, then forgets the import', () => {
    startImport(12, FILE, { id: 8, name: 'Anti-Spam' })
    recordCreated('a')
    recordSkipped()
    recordSkipped()
    finishImport()
    expect(activeImport(12)).toBeNull()
    expect(takeOutcome(13)).toBeNull()
    expect(takeOutcome(12)).toEqual({ groupId: 12, folderId: 8, created: 1 })
    expect(takeOutcome(12)).toBeNull()
  })

  it('marks an import that stopped because the folder is gone', () => {
    startImport(12, FILE, { id: 8, name: 'Anti-Spam' })
    finishImport('folder_gone')
    expect(takeOutcome(12)).toEqual({ groupId: 12, folderId: 8, created: 0, aborted: 'folder_gone' })
  })

  it('leaves no outcome when the import is given up', () => {
    startImport(12, FILE, { id: 8, name: 'Anti-Spam' })
    recordCreated('a')
    abandonImport()
    expect(activeImport(12)).toBeNull()
    expect(takeOutcome(12)).toBeNull()
  })

  it('keeps the state only in memory: a fresh module has none', async () => {
    startImport(12, FILE, { id: 8, name: 'Anti-Spam' })
    vi.resetModules()
    const fresh = await import('./session')
    expect(fresh.activeImport(12)).toBeNull()
    expect(fresh.takeOutcome(12)).toBeNull()
  })
})
