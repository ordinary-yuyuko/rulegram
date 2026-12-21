import type { BlueprintFile } from '../../api/gen/types.gen'

export type ItemResult = 'pending' | 'created' | 'skipped'

export interface ImportSession {
  groupId: number
  file: BlueprintFile
  folder: { id: number; name: string }
  index: number
  results: ItemResult[]
  used: string[]
}

export interface ImportOutcome {
  groupId: number
  folderId: number
  created: number
  aborted?: 'folder_gone'
}

let current: ImportSession | null = null
let outcome: ImportOutcome | null = null

export function startImport(groupId: number, file: BlueprintFile, folder: { id: number; name: string }): ImportSession {
  outcome = null
  current = { groupId, file, folder, index: 0, results: (file.blueprints ?? []).map(() => 'pending'), used: [] }
  return current
}

export function activeImport(groupId: number): ImportSession | null {
  return current && current.groupId === groupId ? current : null
}

function advance(result: ItemResult): boolean {
  if (!current) return false
  current.results[current.index] = result
  current.index++
  return current.index < current.results.length
}

export function recordCreated(name: string): boolean {
  if (!current) return false
  current.used.push(name)
  return advance('created')
}

export function recordSkipped(): boolean {
  return advance('skipped')
}

export function finishImport(aborted?: ImportOutcome['aborted']): ImportOutcome | null {
  if (!current) return null
  const created = current.results.filter((r) => r === 'created').length
  outcome = { groupId: current.groupId, folderId: current.folder.id, created, ...(aborted ? { aborted } : {}) }
  current = null
  return outcome
}

export function abandonImport(): void {
  current = null
  outcome = null
}

export function takeOutcome(groupId: number): ImportOutcome | null {
  if (!outcome || outcome.groupId !== groupId) return null
  const o = outcome
  outcome = null
  return o
}
