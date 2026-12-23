import { checkBlueprintGraph, createBlueprint, enableSendNodes, getBlueprint, getBlueprintOptions, listBlueprints, saveBlueprintVersion } from '../api/gen/sdk.gen'
import type { BlueprintCheck, BlueprintDetail, BlueprintOptions, CreatedBlueprint, Graph } from '../api/gen/types.gen'
import { unwrap } from '../api/result'

export type EditorSource = 'saved' | 'draft'

export interface Draft {
  name: string
  description: string
  on_failure: BlueprintDetail['on_failure']
}

export async function loadSaved(groupId: number, blueprintId: number): Promise<{ detail: BlueprintDetail; options: BlueprintOptions }> {
  const [d, o] = await Promise.all([
    getBlueprint({ path: { group_id: groupId, blueprint_id: blueprintId } }),
    getBlueprintOptions({ path: { group_id: groupId } }),
  ])
  return { detail: unwrap(d), options: unwrap(o) }
}

export async function saveVersion(groupId: number, detail: BlueprintDetail, graph: Graph) {
  return unwrap(
    await saveBlueprintVersion({
      path: { group_id: groupId, blueprint_id: detail.id },
      body: { base_version: detail.current_version, graph },
    }),
  )
}

export async function enableNodes(groupId: number, detail: BlueprintDetail, nodeIds: string[]) {
  return unwrap(
    await enableSendNodes({
      path: { group_id: groupId, blueprint_id: detail.id },
      body: { base_version: detail.current_version, node_ids: nodeIds },
    }),
  )
}

export async function loadDraftContext(groupId: number): Promise<{ options: BlueprintOptions; names: string[] }> {
  const [o, l] = await Promise.all([getBlueprintOptions({ path: { group_id: groupId } }), listBlueprints({ path: { group_id: groupId } })])
  const layout = unwrap(l)
  return { options: unwrap(o), names: (layout.folders ?? []).flatMap((f) => (f.blueprints ?? []).map((b) => b.name)) }
}

export async function checkDraft(groupId: number, graph: Graph): Promise<BlueprintCheck> {
  return unwrap(await checkBlueprintGraph({ path: { group_id: groupId }, body: { graph } }))
}

export async function createFromDraft(groupId: number, folderId: number, draft: Draft, graph: Graph): Promise<CreatedBlueprint> {
  return unwrap(
    await createBlueprint({
      path: { group_id: groupId },
      body: { name: draft.name, description: draft.description, on_failure: draft.on_failure, folder_id: folderId, graph },
    }),
  )
}

function eventOf(graph: Graph): BlueprintDetail['event'] {
  const src = (graph.nodes ?? []).find((n) => n.kind === 'event_source')
  const event = (src?.config as { event?: unknown } | undefined)?.event
  return event === 'member_join' || event === 'join_request' ? event : 'message'
}

export function draftDetail(draft: Draft, graph: Graph, folderId: number): BlueprintDetail {
  const nobody = { telegram_id: 0, display_name: '' }
  return {
    id: 0,
    name: draft.name,
    description: draft.description,
    event: eventOf(graph),
    enabled: false,
    debug_until: null,
    on_failure: draft.on_failure,
    folder_id: folderId,
    current_version: 0,
    version: { version: 0, saved_by: nobody, saved_at: '' },
    graph,
    warnings: [],
    created_by: nobody,
    created_at: '',
    updated_at: '',
    pending_send_nodes: [],
  }
}

const SEND_KINDS = ['send_message', 'dm_admins']

function canonical(v: unknown): string {
  if (Array.isArray(v)) return `[${v.map(canonical).join(',')}]`
  if (v && typeof v === 'object') {
    const o = v as Record<string, unknown>
    return `{${Object.keys(o)
      .filter((k) => o[k] !== undefined)
      .sort()
      .map((k) => `${JSON.stringify(k)}:${canonical(o[k])}`)
      .join(',')}}`
  }
  return JSON.stringify(v ?? null)
}

function sendInputs(graph: Graph, kinds: string[]) {
  const nodes = (graph.nodes ?? []) as { id?: string; kind: string; ref?: string; config?: unknown }[]
  const byId = new Map(nodes.map((n) => [n.id ?? '', n]))
  const out = new Map<string, string[]>()
  for (const n of nodes) if (kinds.includes(n.kind)) out.set(n.id ?? '', [canonical(n.config ?? null)])
  for (const e of graph.edges ?? []) {
    const list = out.get(e.to.node)
    const from = byId.get(e.from.node)
    if (!list || !from || e.to.port === 'in') continue
    list.push(canonical([e.from.node, e.from.port, e.to.port, from.kind, from.ref ?? '', from.config ?? null]))
  }
  return new Map([...out].map(([id, [config, ...inputs]]) => [id, [config, ...[...new Set(inputs)].sort()].join('\n')]))
}

export function changedSendNodes(prev: Graph | null, next: Graph, kinds: string[] | null | undefined): string[] {
  const k = kinds?.length ? kinds : SEND_KINDS
  const after = sendInputs(next, k)
  if (!prev) return [...after.keys()]
  const before = sendInputs(prev, k)
  return [...after].filter(([id, sig]) => before.get(id) !== sig).map(([id]) => id)
}
