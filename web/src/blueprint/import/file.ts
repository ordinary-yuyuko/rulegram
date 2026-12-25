import type { BlueprintFile, BlueprintLayout } from '../../api/gen/types.gen'

export const MAX_FILE_BYTES = 10 * 1024 * 1024
export const FILE_FORMAT = 'madoumaki.blueprints'
export const FILE_VERSION = 1
export const GRAPH_SCHEMA = 2

export type GateCode =
  | 'too_large'
  | 'not_json'
  | 'bad_format'
  | 'file_newer'
  | 'schema_newer'
  | 'too_many_blueprints'
  | 'folders_full'
  | 'too_many_nodes'

export interface GateError {
  code: GateCode
  index?: number
}

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

export function tooLarge(bytes: number): boolean {
  return bytes > MAX_FILE_BYTES
}

export function parseBlueprintFile(text: string): { file: BlueprintFile } | { error: GateError } {
  if (tooLarge(new TextEncoder().encode(text).length)) return { error: { code: 'too_large' } }
  let data: unknown
  try {
    data = JSON.parse(text)
  } catch {
    return { error: { code: 'not_json' } }
  }
  if (!isObject(data) || data.format !== FILE_FORMAT) return { error: { code: 'bad_format' } }
  if (typeof data.version !== 'number' || !Number.isInteger(data.version) || data.version < 1) return { error: { code: 'bad_format' } }
  if (data.version > FILE_VERSION) return { error: { code: 'file_newer' } }
  if ('folder' in data && data.folder !== undefined && !(isObject(data.folder) && typeof data.folder.name === 'string' && data.folder.name !== '')) {
    return { error: { code: 'bad_format' } }
  }
  const list = data.blueprints
  if (!Array.isArray(list) || !list.length) return { error: { code: 'bad_format' } }
  const bad = list.findIndex((b) => !isObject(b) || typeof b.name !== 'string' || b.name === '' || !isObject(b.graph))
  if (bad >= 0) return { error: { code: 'bad_format', index: bad } }
  return {
    file: {
      format: FILE_FORMAT,
      version: FILE_VERSION,
      ...(isObject(data.folder) ? { folder: { name: data.folder.name as string } } : {}),
      blueprints: list.map((b) => ({
        name: b.name,
        description: typeof b.description === 'string' ? b.description : '',
        on_failure: b.on_failure === 'stop' ? 'stop' : 'continue',
        graph: b.graph,
      })),
    },
  }
}

export function gate(file: BlueprintFile, layout: BlueprintLayout, limits: { nodes: number }): GateError | null {
  const list = file.blueprints ?? []
  const newer = list.findIndex((b) => typeof b.graph.schema === 'number' && b.graph.schema > GRAPH_SCHEMA)
  if (newer >= 0) return { code: 'schema_newer', index: newer }
  if (list.length + layout.blueprint_count > layout.blueprint_limit) return { code: 'too_many_blueprints' }
  if (file.folder && layout.folder_count >= layout.folder_limit) return { code: 'folders_full' }
  const crowded = list.findIndex((b) => (b.graph.nodes?.length ?? 0) > limits.nodes)
  if (crowded >= 0) return { code: 'too_many_nodes', index: crowded }
  return null
}
