import type { BlueprintFile, BlueprintFileItem, Graph } from '../api/gen/types.gen'
import { FILE_FORMAT, FILE_VERSION } from '../blueprint/import/file'
import { BLUEPRINT_OPTIONS, BLUEPRINTS, blueprint } from './fixtures'

type Config = Record<string, unknown>
type GraphNode = NonNullable<Graph['nodes']>[number]

// 和服务端 nodes.ExportConfig 一样清掉和群绑定的配置：决策节点的LLM上游和模型（改记协议），私聊管理员的收件人，发送消息里 @ 的具体的人
function exportNode(n: GraphNode): GraphNode {
  const cfg = { ...(n.config as Config) }
  if (n.kind === 'decision') {
    const ref = cfg.llm_upstream as { kind: 'platform' | 'group'; id: number } | undefined
    const up = ref && BLUEPRINT_OPTIONS.llm_upstreams?.[ref.kind]?.find((u) => u.id === ref.id)
    delete cfg.llm_upstream
    delete cfg.model
    if (up) cfg.protocol = up.protocol
  } else if (n.kind === 'dm_admins' && 'selected' in cfg) {
    cfg.selected = []
  } else if (n.kind === 'send_message' && Array.isArray(cfg.mentions)) {
    cfg.mentions = (cfg.mentions as unknown[]).filter((m) => !(m && typeof m === 'object' && 'id' in m))
  }
  return { ...n, config: cfg } as GraphNode
}

function fileItem(id: number): BlueprintFileItem {
  const b = blueprint(id)
  return { name: b.name, description: b.description, on_failure: b.on_failure, graph: { ...b.graph, nodes: (b.graph.nodes ?? []).map(exportNode) } }
}

export function blueprintFile(id: number): BlueprintFile {
  return { format: FILE_FORMAT, version: FILE_VERSION, blueprints: [fileItem(id)] }
}

export function folderFile(folderId: number): BlueprintFile | null {
  const f = BLUEPRINTS.folders?.find((x) => x.id === folderId)
  if (!f?.blueprints?.length) return null
  return { format: FILE_FORMAT, version: FILE_VERSION, folder: { name: f.name }, blueprints: f.blueprints.map((b) => fileItem(b.id)) }
}
