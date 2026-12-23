import { checkBlueprintGraph, createBlueprint, getBlueprint, getBlueprintOptions, listBlueprints, saveBlueprintVersion } from '../api/gen/sdk.gen'
import type { BlueprintCheck, BlueprintDetail, BlueprintOptions, Graph } from '../api/gen/types.gen'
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

export async function loadDraftContext(groupId: number): Promise<{ options: BlueprintOptions; names: string[] }> {
  const [o, l] = await Promise.all([getBlueprintOptions({ path: { group_id: groupId } }), listBlueprints({ path: { group_id: groupId } })])
  const layout = unwrap(l)
  return { options: unwrap(o), names: (layout.folders ?? []).flatMap((f) => (f.blueprints ?? []).map((b) => b.name)) }
}

export async function checkDraft(groupId: number, graph: Graph): Promise<BlueprintCheck> {
  return unwrap(await checkBlueprintGraph({ path: { group_id: groupId }, body: { graph } }))
}

export async function createFromDraft(groupId: number, folderId: number, draft: Draft, graph: Graph): Promise<BlueprintDetail> {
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
