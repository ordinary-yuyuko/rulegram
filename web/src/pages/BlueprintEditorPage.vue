<script setup lang="ts">
import { computed, h, nextTick, type FunctionalComponent, onBeforeUnmount, onMounted, provide, reactive, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { NButton, NDrawer, NDrawerContent, NSpin, useDialog, useMessage } from 'naive-ui'
import type { Connection } from '@xyflow/vue'
import {
  clearBlueprintTraces,
  exportBlueprint,
  getBlueprintTrace,
  getBlueprintVersion,
  listBlueprintTraces,
  listBlueprintVersions,
  runBlueprintDryRun,
  updateBlueprint,
} from '../api/gen/sdk.gen'
import type {
  BlueprintDetail,
  BlueprintFile,
  BlueprintOptions,
  BlueprintTrace,
  BlueprintProblem,
  BlueprintTraceSummary,
  BlueprintTurnedOff,
  BlueprintVersionMeta,
  DryRunSample,
  Graph,
  RootRef,
  Trace,
  UpdateBlueprintInputBody,
} from '../api/gen/types.gen'
import { HttpError, statusOf, unwrap, type FieldError } from '../api/result'
import { useCursorList } from '../composables/useCursorList'
import { useGroup } from '../composables/useGroup'
import { dateTime, dateTimeSeconds } from '../format'
import AppIcon from '../components/AppIcon.vue'
import ListPager from '../components/ListPager.vue'
import DialogShell from '../components/DialogShell.vue'
import BlueprintCanvas from '../blueprint/BlueprintCanvas.vue'
import TraceView from '../blueprint/TraceView.vue'
import DryRunDialog from '../blueprint/DryRunDialog.vue'
import DryRunDrawer from '../blueprint/DryRunDrawer.vue'
import { saveJson } from '../blueprint/download'
import { formatMs, OUTCOME_TONE, RECORDED_TONE, useTraceText, walkedEdges } from '../blueprint/trace'
import { defaultConfig, type AddLabelsConfig, type ConditionConfig, type DecisionConfig, type EventKind, type KVConfig, type RecordConfig, type SourceConfig } from '../blueprint/config'
import { linkDescriptions } from '../blueprint/describe'
import { canvasHostKey, pendingInputKey, revealKey, type RevealRequest, CATEGORY, ICON, isActionKind, KIND_ORDER, type Category, type NodeWalk } from '../blueprint/context'
import {
  connectionProblem,
  DROP_TYPE,
  flowToGraph,
  graphToFlow,
  newId,
  renameNodeRef,
  replacedEdge,
  uniqueName,
  type CanvasEdge,
  type CanvasNode,
  type NodeKind,
} from '../blueprint/flow'
import { EMPTY_PORTS, kindPorts, mergeConditions, newRef, portLookup, portNames, portTable, renameInputs, type ConditionInputs } from '../blueprint/ports'
import { checkKey, useGraphCheck } from '../blueprint/check'
import { changeKey, GraphHistory } from '../blueprint/history'
import { applySwitch } from '../composables/switchRevert'
import { useConfirm } from '../composables/useConfirm'
import { countIssues, issuesUnder, locate, NO_ISSUES, UNCONNECTED, type GraphIssues, type Issue } from '../blueprint/issues'
import { useIssueText, usePortText } from '../blueprint/text'
import { useUnsavedGuard } from '../blueprint/unsaved'
import { changedSendNodes, checkDraft, createFromDraft, draftDetail, enableNodes, loadDraftContext, loadSaved, saveVersion, type Draft, type EditorSource } from '../blueprint/source'
import { freeName } from '../blueprint/import/names'
import { abandonImport, activeImport, finishImport, recordCreated, recordSkipped, type ImportSession } from '../blueprint/import/session'
import ActionInspector from '../blueprint/inspector/ActionInspector.vue'
import ConditionInspector from '../blueprint/inspector/ConditionInspector.vue'
import DecisionInspector from '../blueprint/inspector/DecisionInspector.vue'
import EventSourceInspector from '../blueprint/inspector/EventSourceInspector.vue'
import KVInspector from '../blueprint/inspector/KVInspector.vue'
import FieldIssues from '../blueprint/inspector/FieldIssues.vue'
import AddLabelsInspector from '../blueprint/inspector/AddLabelsInspector.vue'
import RecordSinkInspector from '../blueprint/inspector/RecordSinkInspector.vue'
import StopInspector from '../blueprint/inspector/StopInspector.vue'
import '../blueprint/editor.css'

type Notice = { tone: 'tone-red' | 'tone-warning' | 'tone-good'; text: string; action?: 'reload' | 'openVersion'; issues?: string }
type Viewing = { version: number; graph: Graph; pending: string[]; nodes: CanvasNode[]; edges: CanvasEdge[] }
type CanvasApi = InstanceType<typeof BlueprintCanvas>

const MANAGE = 'group.blueprints.manage'
const SEND_MANAGE = 'group.send_nodes.manage'
const SEND_ENABLE = 'group.send_nodes.enable'
const CATEGORIES: Category[] = ['trigger', 'condition', 'action', 'data']
const SHORTCUTS = ['marquee', 'multi', 'delete', 'arrows', 'undo', 'redo', 'save', 'help', 'esc'] as const

const { t } = useI18n()
const { confirm } = useConfirm()
const route = useRoute()
const router = useRouter()
const dialog = useDialog()
const message = useMessage()
const { group } = useGroup()
const issueText = useIssueText()
const traceText = useTraceText()

const detail = ref<BlueprintDetail | null>(null)
const options = ref<BlueprintOptions | null>(null)
const loadError = ref<number | null>(null)
const loading = ref(false)
const nodes = ref<CanvasNode[]>([])
const edges = ref<CanvasEdge[]>([])
const baseline = ref('')
const issues = shallowRef<GraphIssues>(NO_ISSUES)
const warnings = ref<BlueprintProblem[]>([])
const pending = ref<string[]>([])
const enabling = ref(false)
const selection = ref<{ node: string | null; edge: string | null }>({ node: null, edge: null })
const notice = ref<Notice | null>(null)
const saving = ref(false)
const patching = ref<keyof UpdateBlueprintInputBody | null>(null)
const viewing = shallowRef<Viewing | null>(null)
const failedRestore = shallowRef<{ version: number; graph: Graph; issues: GraphIssues } | null>(null)
const historyOpen = ref(false)
const settingsOpen = ref(false)
const descDraft = ref('')
const descError = ref<string | null>(null)
const settingError = ref<string | null>(null)
const tracesOpen = ref(false)
const traces = ref<BlueprintTraceSummary[] | null>(null)
const tracesLoading = ref(false)
const tracesRefreshing = ref(false)
const tracesTick = ref(0)
const tracesError = ref<number | null>(null)
const tracesPage = ref(1)
const tracesTotal = ref(0)
const traceNotice = ref<string | null>(null)
const openedTrace = shallowRef<BlueprintTrace | null>(null)
const traceLoading = ref<string | null>(null)
const paletteQuery = ref('')
const canvas = ref<CanvasApi | null>(null)
const work = ref<HTMLElement | null>(null)
const issuesOpen = ref(false)
const now = ref(Date.now())
const dryRunOpen = ref(false)
const dryRunning = ref(false)
const dryRunError = ref<string | null>(null)
const dryRunFields = ref<FieldError[]>([])
const dryResult = shallowRef<{ trace: Trace; graph: Graph; key: string } | null>(null)
const dryDrawerOpen = ref(false)
const dryDialog = ref<InstanceType<typeof DryRunDialog> | null>(null)
const session = shallowRef<ImportSession | null>(null)
const importIndex = ref(0)
const draft = ref<Draft | null>(null)
const takenNames = ref<string[]>([])
const opening = ref(false)
const creating = ref(false)
const nameError = ref<string | null>(null)
const leaving = ref(false)
const downloading = ref(false)
const shortcutsOpen = ref(false)
const history = reactive(new GraphHistory())
let nextKey: string | null = null
let replacing = false

const groupId = computed(() => group.value.id)
const sourceKind = computed<EditorSource>(() => (route.name === 'blueprintImport' ? 'draft' : 'saved'))
const importing = computed(() => sourceKind.value === 'draft')
const importItem = computed(() => session.value?.file.blueprints?.[importIndex.value] ?? null)
const importTotal = computed(() => session.value?.file.blueprints?.length ?? 0)
const blueprintId = computed(() => Number(route.params.blueprintId))
const canManage = computed(() => (group.value.allowed_actions ?? []).includes(MANAGE))
const readonly = computed(() => !canManage.value || !!viewing.value)
const canSendManage = computed(() => (group.value.allowed_actions ?? []).includes(SEND_MANAGE))
const canEnable = computed(() => !importing.value && (group.value.allowed_actions ?? []).includes(SEND_ENABLE))
const graphString = computed(() => JSON.stringify(flowToGraph(nodes.value, edges.value)))
const dirty = computed(() => (importing.value ? !!session.value && !leaving.value : !!detail.value && graphString.value !== baseline.value))
const leaveGuarded = computed(() => dirty.value || (!importing.value && descChanged.value))
const canUndo = computed(() => canManage.value && !viewing.value && history.canUndo)
const canRedo = computed(() => canManage.value && !viewing.value && history.canRedo)
const table = computed(() => portTable(options.value))
const shownNodes = computed(() => viewing.value?.nodes ?? nodes.value)
const conditionInputs = shallowRef<ConditionInputs>(new Map())
const ports = computed(() =>
  portLookup(shownNodes.value, table.value, {
    inputs: viewing.value ? new Map() : conditionInputs.value,
    edges: viewing.value?.edges ?? edges.value,
  }),
)
const source = computed(() => nodes.value.find((n) => n.type === 'event_source'))
const event = computed<EventKind>(() => ((source.value?.data.config as SourceConfig | undefined)?.event ?? detail.value?.event ?? 'message'))
const shownEvent = computed<EventKind>(() => {
  const src = viewing.value?.nodes.find((n) => n.type === 'event_source')
  return src ? ((src.data.config as SourceConfig).event ?? event.value) : event.value
})
const warningMap = computed(() => locate(viewing.value ? [] : warnings.value))
const activeIssues = computed(() => (viewing.value ? NO_ISSUES : issues.value))
const edgeErrors = computed(() => new Set(activeIssues.value.edges.keys()))
const edgeWarnings = computed(() => new Map([...warningMap.value.edges].map(([id, list]) => [id, list.map((w) => issueText.warning(w)).join(' · ')])))
const errorCount = computed(() => countIssues(activeIssues.value))
const nodeLimit = computed(() => options.value?.limits.nodes ?? 50)
const descLimit = computed(() => options.value?.limits.description ?? 200)
const descLength = computed(() => Array.from(importing.value ? (draft.value?.description ?? '') : descDraft.value).length)
const nodeDescLimit = computed(() => options.value?.limits.node_description ?? 120)
const nodeDescLength = computed(() => Array.from(selectedNode.value?.data.description ?? '').length)
const nodeDescIssues = computed(() => selectedIssues.value.filter((i) => i.path === 'description'))
const descChanged = computed(() => !!detail.value && descDraft.value.trim() !== detail.value.description)
const debugLeft = computed(() => {
  const until = detail.value?.debug_until
  const ms = until ? Date.parse(until) - now.value : 0
  return ms > 0 ? ms : 0
})

const selectedNode = computed(() => shownNodes.value.find((n) => n.id === selection.value.node) ?? null)
const shownPending = computed(() => new Set(viewing.value ? viewing.value.pending : pending.value))
const selectedPending = computed(() => !!selectedNode.value && shownPending.value.has(selectedNode.value.id))
const sendHint = computed(() => {
  if (!canManage.value || canSendManage.value || viewing.value || !options.value) return false
  if (!importing.value && !dirty.value) return false
  const prev = importing.value || !baseline.value ? null : (JSON.parse(baseline.value) as Graph)
  return changedSendNodes(prev, JSON.parse(graphString.value) as Graph, options.value.send_kinds).length > 0
})
const selectedEdge = computed(() => (viewing.value?.edges ?? edges.value).find((e) => e.id === selection.value.edge) ?? null)
const selectedPorts = computed(() => portNames((selectedNode.value ? ports.value(selectedNode.value.id) : undefined) ?? EMPTY_PORTS))
const selectedIssues = computed(() => (selectedNode.value ? activeIssues.value.nodes.get(selectedNode.value.id) ?? [] : []))
const selectedWarnings = computed(() => (selectedNode.value ? warningMap.value.nodes.get(selectedNode.value.id) ?? [] : []))
const listedWarnings = computed(() =>
  selectedWarnings.value.filter(
    (w) => w.path !== 'config/expr' && w.path !== 'config/text' && !((selectedNode.value?.type === 'kv_read' || selectedNode.value?.type === 'kv_write') && (w.path === 'config' || w.path.startsWith('config/'))) &&
      !(selectedNode.value?.type === 'event_source' && w.code === 'not_granted') &&
      !(selectedNode.value?.type === 'decision' && w.code === 'images_not_allowed') &&
      !(selectedNode.value?.type === 'add_labels' && w.code === 'labels_not_kept') &&
      !(selectedNode.value?.type === 'record_sink' && w.path === 'config/image_storage' && (w.code === 'not_granted' || w.code === 'image_storage_inactive')),
  ),
)
const nodeLevelIssues = computed(() => selectedIssues.value.filter((i) => i.path === '' || i.path === 'kind').map((i) => i.code))
const flaggedNodes = computed(() =>
  nodes.value.filter((n) => activeIssues.value.nodes.has(n.id) || warningMap.value.nodes.has(n.id)),
)
const issueCount = computed(() => errorCount.value + countIssues(warningMap.value))
const selectedPortIssues = computed(() => issuesUnder(selectedIssues.value, 'ports'))
const inspectorOpen = computed(() => !!selectedNode.value || !!selectedEdge.value || issuesOpen.value)
const liveKey = computed(() => checkKey(JSON.parse(graphString.value) as Graph))
const dryStale = computed(() => !!dryResult.value && dryResult.value.key !== liveKey.value)
const walkedNodeMap = computed(() => {
  const r = dryResult.value
  if (!r || dryStale.value) return undefined
  const m = new Map<string, NodeWalk>()
  ;(r.trace.steps ?? []).forEach((s, i) => {
    if (!m.has(s.node_id)) m.set(s.node_id, { step: i + 1, failed: s.status === 'failed' })
  })
  return m
})
const walkedEdgeSet = computed(() => (dryResult.value && !dryStale.value ? walkedEdges(dryResult.value.graph, dryResult.value.trace.steps ?? []) : undefined))

const palette = computed(() => {
  const q = paletteQuery.value.trim().toLowerCase()
  const kinds = KIND_ORDER.filter((k) => table.value.kinds.has(k))
  return CATEGORIES.map((cat) => ({
    cat,
    kinds: kinds
      .filter((k) => CATEGORY[k] === cat)
      .filter((k) => !q || `${t(`blueprintTerms.kind.${k}`)} ${k}`.toLowerCase().includes(q)),
  })).filter((g) => g.kinds.length)
})

const newPorts = (kind: NodeKind) => kindPorts(table.value, kind, event.value)

const upstreamNames = computed(() => {
  const m = new Map<string, string>()
  for (const p of options.value?.llm_upstreams.platform ?? []) m.set(`platform:${p.id}`, p.name)
  for (const g of options.value?.llm_upstreams.group ?? []) m.set(`group:${g.id}`, g.name)
  return m
})

const canvasHost = {
  errorCount: (id: string) => activeIssues.value.nodes.get(id)?.length ?? 0,
  warningCount: (id: string) => warningMap.value.nodes.get(id)?.length ?? 0,
  nodeWarnings: (id: string) => warningMap.value.nodes.get(id) ?? [],
  portIssues: (id: string, port: string) => (activeIssues.value.nodes.get(id) ?? []).filter((i: Issue) => i.path === `ports/${port}`),
  upstreamName: (r: { kind?: string; id?: number } | undefined) => (r?.kind ? upstreamNames.value.get(`${r.kind}:${r.id}`) ?? null : null),
  pendingSend: (id: string) => shownPending.value.has(id),
}

provide(canvasHostKey, canvasHost)

const pendingInputs = ref(new Map<string, string>())
const reveal = ref<RevealRequest | null>(null)
provide(revealKey, reveal)
provide(pendingInputKey, (key, problem) => {
  const next = new Map(pendingInputs.value)
  if (problem) next.set(key, problem)
  else next.delete(key)
  pendingInputs.value = next
})

function blockedByInput(): boolean {
  const first = [...pendingInputs.value.values()][0]
  if (!first) return false
  notice.value = { tone: 'tone-red', text: t('blueprintEditor.pendingInput', { problem: first }) }
  void focusFirstInvalid()
  return true
}

const check = useGraphCheck({
  groupId: () => groupId.value,
  graph: () => (detail.value && options.value ? flowToGraph(nodes.value, edges.value) : null),
  readonly: () => readonly.value || opening.value,
})

const scope = check.scope

watch(check.result, (r) => {
  if (!r) return
  conditionInputs.value = mergeConditions(conditionInputs.value, r.refInputs)
  issues.value = locate(r.errors)
  warnings.value = r.warnings
})

useUnsavedGuard(leaveGuarded, () => (importing.value ? { title: t('blueprintImport.leaveTitle'), body: t('blueprintImport.leaveBody') } : {}))

const versions = useCursorList<BlueprintVersionMeta>(async (cursor) =>
  unwrap(await listBlueprintVersions({ path: { group_id: groupId.value, blueprint_id: blueprintId.value }, query: { cursor } })),
)
const { sentinel: versionsSentinel } = versions

function rootName(r: RootRef | null | undefined) {
  if (!r) return t('common.unknown')
   
  return r.display_name || String(r.telegram_id)
}

function duration(ms: number) {
  const mins = Math.max(1, Math.ceil(ms / 60_000))
  const hrs = Math.floor(mins / 60)
  return hrs ? t('blueprintTerms.hm', { h: hrs, m: mins % 60 }) : t('blueprintTerms.m', { m: mins })
}

function setDraft(graph: Graph, asBaseline: boolean) {
  const flow = graphToFlow(graph)
  nodes.value = flow.nodes
  edges.value = flow.edges
  if (asBaseline) baseline.value = JSON.stringify(flowToGraph(flow.nodes, flow.edges))
  selection.value = { node: null, edge: null }
  refEdit = null
  nextKey = null
  history.reset(graphString.value)
}

watch(graphString, (next) => {
  const prev = history.present
  const key = nextKey ?? (prev ? changeKey(JSON.parse(prev) as Graph, JSON.parse(next) as Graph) : null)
  nextKey = null
  if (replacing) {
    replacing = false
    history.replace(next)
    return
  }
  history.record(next, key)
})

function applyHistory(state: string | null) {
  if (state === null) return
  const flow = graphToFlow(JSON.parse(state) as Graph)
  const { node, edge } = selection.value
  nodes.value = flow.nodes.map((n) => ({ ...n, selected: n.id === node }))
  edges.value = flow.edges.map((e) => ({ ...e, selected: e.id === edge }))
  if ((node && !flow.nodes.some((n) => n.id === node)) || (edge && !flow.edges.some((e) => e.id === edge))) selection.value = { node: null, edge: null }
  refEdit = null
}

function undo() {
  if (canUndo.value) applyHistory(history.undo())
}

function redo() {
  if (canRedo.value) applyHistory(history.redo())
}

function inTextField(target: EventTarget | null) {
  return target instanceof Element && !!target.closest('input, textarea, select, [contenteditable=""], [contenteditable="true"], .cm-editor')
}

function onKeydown(e: KeyboardEvent) {
  if (e.defaultPrevented || e.isComposing || !detail.value || !options.value) return
  if (e.target instanceof Element && e.target.closest('.n-modal, .n-dialog')) return
  const mod = (e.ctrlKey || e.metaKey) && !e.altKey
  const key = e.key.toLowerCase()
  if (mod && key === 's') {
    if (importing.value || !canManage.value) return
    e.preventDefault()
    if (dirty.value && !viewing.value) void save()
    return
  }
  if (inTextField(e.target)) return
  if (mod && (key === 'z' || (key === 'y' && e.ctrlKey && !e.shiftKey))) {
    if (!canManage.value || viewing.value) return
    e.preventDefault()
    if (key === 'y' || e.shiftKey) redo()
    else undo()
    return
  }
  if (e.key === '?' && !e.ctrlKey && !e.metaKey && !e.altKey) {
    e.preventDefault()
    shortcutsOpen.value = true
  }
}

let generation = 0

async function load() {
  if (importing.value) return loadImport()
  const gen = ++generation
  dryRunGeneration++
  dryRunning.value = false
  clearDryRun()
  if (!Number.isSafeInteger(blueprintId.value) || blueprintId.value <= 0) {
    loadError.value = 404
    return
  }
  loading.value = true
  try {
    const loaded = await loadSaved(groupId.value, blueprintId.value)
    if (gen !== generation) return
    detail.value = loaded.detail
    options.value = loaded.options
    warnings.value = detail.value.warnings ?? []
    pending.value = detail.value.pending_send_nodes ?? []
    issues.value = NO_ISSUES
    conditionInputs.value = new Map()
    check.reset()
    viewing.value = null
    failedRestore.value = null
    notice.value = null
    descDraft.value = detail.value.description
    descError.value = null
    setDraft(detail.value.graph, true)
    loadError.value = null
    if (route.query.traces !== undefined) {
      const query = { ...route.query }
      delete query.traces
      void router.replace({ query })
      openTraces()
    }
  } catch (err) {
    if (gen !== generation) return
    loadError.value = statusOf(err)
  } finally {
    if (gen === generation) loading.value = false
  }
}

async function loadImport() {
  const gen = ++generation
  const s = activeImport(groupId.value)
  if (!s) {
    leaving.value = true
    await router.replace(`/groups/${groupId.value}/blueprints`)
    return
  }
  session.value = s
  importIndex.value = s.index
  loading.value = true
  try {
    const ctx = await loadDraftContext(groupId.value)
    if (gen !== generation) return
    options.value = ctx.options
    takenNames.value = ctx.names
    loadError.value = null
    void openItem()
  } catch (err) {
    if (gen !== generation) return
    loadError.value = statusOf(err)
  } finally {
    if (gen === generation) loading.value = false
  }
}

let openGeneration = 0

async function openItem() {
  const s = session.value
  const item = importItem.value
  if (!s || !item) return
  const gen = ++openGeneration
  draft.value = { name: freeName(item.name, [...takenNames.value, ...s.used]).name, description: item.description ?? '', on_failure: item.on_failure ?? 'continue' }
  draftStart.value = JSON.stringify(draft.value)
  detail.value = draftDetail(draft.value, item.graph, s.folder.id)
  nameError.value = null
  notice.value = null
  warnings.value = []
  pending.value = []
  issues.value = NO_ISSUES
  conditionInputs.value = new Map()
  opening.value = true
  check.reset()
  setDraft(item.graph, true)
  try {
    const r = await checkDraft(groupId.value, item.graph)
    if (gen !== openGeneration) return
    if (r.graph) {
      setDraft(r.graph, true)
      detail.value = { ...detail.value, graph: r.graph }
    }
    conditionInputs.value = mergeConditions(new Map(), r.ref_inputs)
    issues.value = locate(r.errors)
    warnings.value = r.warnings ?? []
  } catch {
    if (gen !== openGeneration) return
  } finally {
    if (gen === openGeneration) opening.value = false
  }
}

const canCreate = computed(() => importing.value && canManage.value && !!draft.value?.name.trim() && !opening.value && !creating.value && errorCount.value === 0)

function blueprintFieldText(code: string) {
  return t(`blueprints.field.${['required', 'too_long', 'invalid_chars', 'unknown_value'].includes(code) ? code : 'invalid'}`)
}

async function createAndNext() {
  const s = session.value
  const d = draft.value
  if (!s || !d || !canCreate.value || blockedByInput()) return
  creating.value = true
  nameError.value = null
  notice.value = null
  try {
    const created = await createFromDraft(groupId.value, s.folder.id, d, flowToGraph(nodes.value, edges.value))
    const held = created.pending_send_nodes?.length ?? 0
    if (held) message.warning(t('sendNodes.createdPending', { name: created.name, k: held }))
    next(recordCreated(d.name))
  } catch (err) {
    const reason = err instanceof HttpError ? err.reason : null
    const nameField = err instanceof HttpError ? err.errors.find((f) => f.location.replace(/^body\./, '') === 'name') : undefined
    if (reason === 'graph_invalid' && err instanceof HttpError) showGraphErrors(err.errors, 'blueprintImport.errorsFound')
    else if (reason === 'name_taken') nameError.value = t('blueprints.reason.name_taken')
    else if (nameField) nameError.value = blueprintFieldText(nameField.message)
    else if (reason === 'limit_reached') notice.value = { tone: 'tone-red', text: t('blueprints.reason.limit_reached') }
    else if (reason === 'folder_not_found') {
      finishImport('folder_gone')
      void leaveImport()
    } else notice.value = errorNotice(err, t('blueprintImport.createFailed'))
  } finally {
    creating.value = false
  }
}

const draftStart = ref('')
const draftChanged = computed(() => importing.value && !!draft.value && (graphString.value !== baseline.value || JSON.stringify(draft.value) !== draftStart.value))

async function skipItem() {
  if (!session.value || creating.value) return
  if (draftChanged.value) {
    try {
      const ok = await confirm({
        tone: 'warning',
        title: t('blueprintImport.skipTitle'),
        content: t('blueprintImport.skipBody'),
        positiveText: t('blueprintImport.skipDiscard'),
        action: () => Promise.resolve(),
      })
      if (!ok) return
    } catch {
      return
    }
  }
  next(recordSkipped())
}

function next(more: boolean) {
  if (!more) {
    finishImport()
    void leaveImport()
    return
  }
  importIndex.value = session.value?.index ?? 0
  void openItem()
}

async function leaveImport() {
  leaving.value = true
  await router.push(`/groups/${groupId.value}/blueprints`)
}

function askAbandon() {
  dialog.warning({
    title: t('blueprintImport.abandonTitle'),
    content: t('blueprintImport.abandonConfirm'),
    positiveText: t('blueprintImport.abandon'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => {
      abandonImport()
      void leaveImport()
    },
  })
}

function setDraftName(name: string) {
  if (!draft.value) return
  draft.value = { ...draft.value, name }
  nameError.value = null
}

function select(id: string | null) {
  nodes.value = nodes.value.map((n) => ({ ...n, selected: n.id === id }))
  edges.value = edges.value.map((e) => ({ ...e, selected: false }))
  selection.value = { node: id, edge: null }
}

function inspectorEl() {
  return work.value?.querySelector<HTMLElement>('.bp-inspector') ?? null
}

function closeInspector() {
  const id = selection.value.node
  const hadFocus = !!inspectorEl()?.contains(document.activeElement)
  issuesOpen.value = false
  const v = viewing.value
  if (v) {
    viewing.value = { ...v, nodes: v.nodes.map((n) => ({ ...n, selected: false })), edges: v.edges.map((e) => ({ ...e, selected: false })) }
    selection.value = { node: null, edge: null }
  } else {
    select(null)
  }
  if (!hadFocus) return
  const back = [...(work.value?.querySelectorAll<HTMLElement>('.vue-flow__node') ?? [])].find((el) => el.dataset.id === id)
  ;(back ?? work.value?.querySelector<HTMLElement>('.bp-canvas'))?.focus({ preventScroll: true })
}

function onWorkKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape' || e.isComposing || e.defaultPrevented || !inspectorOpen.value) return
  e.preventDefault()
  closeInspector()
}

function openIssues() {
  if (viewing.value) return
  select(null)
  issuesOpen.value = true
}

async function focusFirstInvalid() {
  await nextTick()
  const root = inspectorEl()
  if (!root) return
  for (const d of root.querySelectorAll<HTMLDetailsElement>('details:not([open])')) if (d.querySelector('[aria-invalid="true"], .error')) d.open = true
  for (const b of root.querySelectorAll<HTMLElement>('[aria-expanded="false"]')) if (b.querySelector('.bp-question-flag')) b.click()
  await nextTick()
  const field =
    root.querySelector<HTMLElement>('[aria-invalid="true"]') ??
    root.querySelector<HTMLElement>('.error')?.closest('.rg-field')?.querySelector<HTMLElement>('input, select, textarea, [contenteditable="true"], button') ??
    null
  if (!field) return
  field.scrollIntoView?.({ block: 'center' })
  field.focus({ preventScroll: true })
}

watch(
  () => selection.value.node,
  async (id) => {
    if (!id) return
    await nextTick()
    canvas.value?.keepVisible?.(id, inspectorEl()?.offsetWidth ?? 0)
  },
)
watch(
  () => selection.value.node ?? selection.value.edge,
  (picked) => {
    if (picked) issuesOpen.value = false
  },
)
watch(issueCount, (n) => {
  if (!n) issuesOpen.value = false
})
watch(errorCount, (n) => {
  if (!n && notice.value?.issues) notice.value = null
})
const noticeText = computed(() => (notice.value?.issues ? t(notice.value.issues, { n: errorCount.value }) : (notice.value?.text ?? '')))

function updateNode(id: string, patch: { name?: string; description?: string; config?: Record<string, unknown> }) {
  nextKey = `node:${id}:${Object.keys(patch).join(',')}`
  nodes.value = nodes.value.map((n) => (n.id === id ? { ...n, data: { ...n.data, ...patch } } : n))
}

let refEdit: { id: string; old: string; nodes: CanvasNode[]; edges: CanvasEdge[]; inputs: ConditionInputs } | null = null

function editRef(id: string, value: string) {
  if (readonly.value) return
  if (refEdit?.id !== id) {
    const old = nodes.value.find((n) => n.id === id)?.data.ref ?? ''
    refEdit = { id, old, nodes: nodes.value, edges: edges.value, inputs: conditionInputs.value }
  }
  nextKey = `ref:${id}`
  const r = renameNodeRef(refEdit.nodes, refEdit.edges, id, value)
  nodes.value = r.nodes
  edges.value = r.edges
  conditionInputs.value = renameInputs(refEdit.inputs, refEdit.old, value)
}

function endRefEdit() {
  refEdit = null
}

watch(() => selection.value.node, endRefEdit)

const ONE_ONLY: Partial<Record<NodeKind, string>> = { event_source: 'blueprintEditor.sourceOnlyOne', record_sink: 'blueprintEditor.recordOnlyOne' }

function onlyOne(kind: NodeKind) {
  return !!ONE_ONLY[kind] && nodes.value.some((n) => n.type === kind)
}

function canAdd(kind: NodeKind) {
  if (readonly.value || nodes.value.length >= nodeLimit.value) return false
  return !onlyOne(kind)
}

function paletteTitle(kind: NodeKind) {
  const only = ONE_ONLY[kind]
  if (only && onlyOne(kind)) return t(only)
  if (nodes.value.length >= nodeLimit.value) return t('blueprintEditor.tooManyNodes', { n: nodeLimit.value })
  return t(`blueprintTerms.kindDesc.${kind}`)
}

function addNode(kind: NodeKind, position?: { x: number; y: number }) {
  if (!canAdd(kind)) return
  const at = position ?? spread(canvas.value?.centerPosition?.(kind) ?? { x: 0, y: 0 })
  const node: CanvasNode = {
    id: newId(nodes.value.map((n) => n.id)),
    type: kind,
    position: { x: Math.round(at.x / 4) * 4, y: Math.round(at.y / 4) * 4 },
    data: {
      name: uniqueName(t(`blueprintTerms.kind.${kind}`), nodes.value.map((n) => n.data.name)),
      ref: newRef(table.value, kind, nodes.value.map((n) => n.data.ref)),
      config: defaultConfig(kind, event.value, options.value?.events),
    },
    deletable: kind !== 'event_source',
  }
  nodes.value = [...nodes.value.map((n) => ({ ...n, selected: false })), { ...node, selected: true }]
  selection.value = { node: node.id, edge: null }
  void focusInInspector('[data-testid="node-name"]')
}

async function focusInInspector(selector: string) {
  await nextTick()
  await nextTick()
  inspectorEl()?.querySelector<HTMLElement>(selector)?.focus({ preventScroll: true })
}

function focusCanvas() {
  void nextTick(() => work.value?.querySelector<HTMLElement>('.bp-canvas')?.focus({ preventScroll: true }))
}

function spread(p: { x: number; y: number }) {
  const taken = (q: { x: number; y: number }) => nodes.value.some((n) => Math.abs(n.position.x - q.x) < 40 && Math.abs(n.position.y - q.y) < 40)
  let q = p
  for (let i = 1; i < 30 && taken(q); i++) q = { x: p.x + i * 28, y: p.y + i * 28 }
  return q
}

function onPaletteDrag(e: DragEvent, kind: NodeKind) {
  if (!canAdd(kind) || !e.dataTransfer) { e.preventDefault(); return; }
  e.dataTransfer.setData(DROP_TYPE, kind)
  e.dataTransfer.effectAllowed = 'copy'
}

function onConnect(c: Connection) {
  if (readonly.value || !c.sourceHandle || !c.targetHandle) return
  const old = replacedEdge(c, edges.value, ports.value)
  if (old) message.info(t('blueprintEditor.connectReplaced', { from: nodeName(old.source), to: nodeName(old.target) }))
  edges.value = [
    ...edges.value.filter((e) => e !== old),
    { id: newId(edges.value.map((e) => e.id), 'e'), source: c.source, sourceHandle: c.sourceHandle, target: c.target, targetHandle: c.targetHandle },
  ]
}

function deleteNode(id: string) {
  if (readonly.value) return
  nodes.value = nodes.value.filter((n) => n.id !== id || n.type === 'event_source')
  edges.value = edges.value.filter((e) => e.source !== id && e.target !== id)
  selection.value = { node: null, edge: null }
  focusCanvas()
}

function deleteEdge(id: string) {
  if (readonly.value) return
  edges.value = edges.value.filter((e) => e.id !== id)
  selection.value = { node: null, edge: null }
  focusCanvas()
}

const picked = computed(() => nodes.value.filter((n) => n.selected && n.type !== 'event_source'))

function deletePicked() {
  if (readonly.value || viewing.value) return
  const ids = new Set(picked.value.map((n) => n.id))
  if (!ids.size) return
  nodes.value = nodes.value.filter((n) => !ids.has(n.id))
  edges.value = edges.value.filter((e) => !ids.has(e.source) && !ids.has(e.target))
  selection.value = { node: null, edge: null }
  focusCanvas()
}

function nodeName(id: string) {
  return shownNodes.value.find((n) => n.id === id)?.data.name ?? id
}

const portText = usePortText()

const PortLabel: FunctionalComponent<{ name: string }> = (p) =>
  p.name === 'in' || p.name === 'out' || portText.translated(p.name)
    ? h('span', { class: 'bp-port-name' }, [portText.name(p.name), h('code', { class: 'mono bp-raw' }, p.name)])
    : h('code', { class: 'mono' }, p.name)
PortLabel.props = ['name']

function endName(node: string, port: string | null | undefined) {
  return port ? t('blueprintEditor.edit.end', { node: nodeName(node), port: portText.name(port) }) : nodeName(node)
}

function edgeTitle(id: string) {
  const e = (viewing.value?.edges ?? edges.value).find((x) => x.id === id)
  return e ? t('blueprintEditor.edgeFrom', { from: endName(e.source, e.sourceHandle), to: endName(e.target, e.targetHandle) }) : id
}

function selectEdge(id: string) {
  nodes.value = nodes.value.map((n) => (n.selected ? { ...n, selected: false } : n))
  edges.value = edges.value.map((e) => ({ ...e, selected: e.id === id }))
  selection.value = { node: null, edge: id }
}

function nodeIssueLine(id: string) {
  const errs = activeIssues.value.nodes.get(id) ?? []
  if (errs.length) return errs.map((i) => (i.code === UNCONNECTED ? t('blueprintNode.unconnected') : issueText.error(i))).join(' · ')
  return (warningMap.value.nodes.get(id) ?? []).map((w) => issueText.warning(w)).join(' · ')
}

const connectTargets = computed(() => {
  const from = selectedNode.value
  if (!from || readonly.value) return []
  const out = ports.value(from.id)?.outputs ?? []
  const list: { value: string; label: string }[] = []
  for (const o of out) {
    for (const n of nodes.value) {
      if (n.id === from.id) continue
      for (const i of ports.value(n.id)?.inputs ?? []) {
        const conn = { source: from.id, sourceHandle: o.name, target: n.id, targetHandle: i.name }
        if (edges.value.some((e) => e.source === conn.source && e.sourceHandle === conn.sourceHandle && e.target === conn.target && e.targetHandle === conn.targetHandle)) continue
        if (connectionProblem(conn, edges.value, ports.value, table.value.typeGroups, { replace: true })) continue
        list.push({ value: JSON.stringify(conn), label: `${portText.name(o.name)} → ${endName(n.id, i.name)}` })
      }
    }
  }
  return list
})

function connectFromInspector(e: Event) {
  const el = e.target as HTMLSelectElement
  if (el.value) onConnect(JSON.parse(el.value) as Connection)
  el.value = ''
}

function conflictText(err: HttpError) {
  const n = err.detail?.match(/\d+/)?.[0]
  return n ? t('blueprintEditor.conflict', { n }) : t('blueprintEditor.conflictUnknown')
}

function nodeDescError(i: Issue): string {
  if (i.code === 'too_long') return t('blueprintEditor.nodeDescriptionTooLong', { n: nodeDescLimit.value })
  if (i.code === 'invalid_chars') return t('blueprintEditor.nodeDescriptionInvalidChars')
  return issueText.error(i)
}

function errorNotice(err: unknown, fallback: string): Notice {
  if (err instanceof HttpError && err.reason === 'version_conflict') return { tone: 'tone-warning', text: conflictText(err), action: 'reload' }
  if (statusOf(err) === 404) return { tone: 'tone-red', text: t('blueprints.reason.gone') }
  if (statusOf(err) === 503) return { tone: 'tone-red', text: t('common.unavailable') }
  return { tone: 'tone-red', text: fallback }
}

async function postVersion(graph: Graph) {
  const d = detail.value
  if (!d) throw new Error('blueprint not loaded')
  return saveVersion(groupId.value, d, graph)
}

function applySaved(saved: Awaited<ReturnType<typeof postVersion>>, graph: Graph) {
  const d = detail.value
  if (!d) throw new Error('blueprint not loaded')
  detail.value = { ...d, current_version: saved.version.version, version: saved.version, graph }
  warnings.value = saved.warnings ?? []
  pending.value = saved.pending_send_nodes ?? []
  issues.value = NO_ISSUES
  failedRestore.value = null
  if (historyOpen.value) void versions.reset()
}

function turnOffConfig(config: Record<string, unknown>, fields: BlueprintTurnedOff['field'][]) {
  const next = { ...config }
  for (const f of fields) next[f] = f === 'image_storage' ? 'metadata' : false
  return next
}

function turnOff(list: BlueprintTurnedOff[], graph: Graph): Graph {
  const byNode = new Map<string, BlueprintTurnedOff['field'][]>()
  for (const x of list) byNode.set(x.node_id, [...(byNode.get(x.node_id) ?? []), x.field])
  replacing = !dirtySince.value
  nodes.value = nodes.value.map((n) => {
    const fields = byNode.get(n.id)
    return fields ? { ...n, data: { ...n.data, config: turnOffConfig(n.data.config, fields) } } : n
  })
  return {
    ...graph,
    nodes: (graph.nodes ?? []).map((n) => {
      const fields = byNode.get(n.id ?? '')
      return fields ? ({ ...n, config: turnOffConfig((n.config ?? {}), fields) } as typeof n) : n
    }),
  }
}

function turnedOffText(list: BlueprintTurnedOff[]) {
  const items = list.map((x) =>
    t(x.field === 'image_storage' ? 'blueprintEditor.turnedOffStorage' : 'blueprintEditor.turnedOffItem', { item: t(`blueprintTerms.grant.${x.field}`) }),
  )
  return t('blueprintEditor.turnedOff', { items: [...new Set(items)].join(t('blueprintTerms.listSep')) })
}

async function focusPath(path: string): Promise<boolean> {
  await nextTick()
  await nextTick()
  const root = inspectorEl()
  if (!root) return false
  const marks = [...root.querySelectorAll<HTMLElement>('[data-issue-path]')]
  const mark =
    marks.find((m) => m.dataset.issuePath === path) ??
    marks
      .filter((m) => path.startsWith(`${m.dataset.issuePath}/`))
      .sort((a, b) => (b.dataset.issuePath ?? '').length - (a.dataset.issuePath ?? '').length)[0]
  if (!mark) return false
  const field = mark.tabIndex === -1 && mark.tagName === 'LI'
    ? mark
    : mark.closest('.rg-field, fieldset, .bp-question, .bp-switch-row, .bp-group')?.querySelector<HTMLElement>('input, select, textarea, [contenteditable="true"], button')
  if (!field) return false
  field.scrollIntoView?.({ block: 'center' })
  field.focus({ preventScroll: true })
  return true
}

async function revealFirst(errors: FieldError[]): Promise<boolean> {
  const loc = errors[0]?.location ?? ''
  const edge = /^edges\/([^/]+)$/.exec(loc)
  if (edge && edges.value.some((e) => e.id === edge[1])) {
    selectEdge(edge[1])
    return true
  }
  const node = /^nodes\/([^/]+)\/(.+)$/.exec(loc)
  if (!node || !nodes.value.some((n) => n.id === node[1])) return false
  select(node[1])
  reveal.value = { path: node[2], n: (reveal.value?.n ?? 0) + 1 }
  if (!(await focusPath(node[2]))) await focusFirstInvalid()
  return true
}

function showGraphErrors(errors: FieldError[], key: string) {
  issues.value = locate(errors)
  notice.value = { tone: 'tone-red', text: '', issues: key }
  void revealFirst(errors).then((done) => {
    if (!done) fallbackGraphErrors()
  })
}

function fallbackGraphErrors() {
  const first = nodes.value.find((n) => issues.value.nodes.has(n.id))
  if (first) {
    select(first.id)
    void focusFirstInvalid()
  } else if (issues.value.graph.length || issues.value.edges.size) {
    openIssues()
  }
}

let sentGraph = ''
const dirtySince = computed(() => saving.value && graphString.value !== sentGraph)

async function save(): Promise<boolean> {
  if (!detail.value || readonly.value || saving.value) return false
  if (blockedByInput()) return false
  let graph = flowToGraph(nodes.value, edges.value)
  sentGraph = JSON.stringify(graph)
  notice.value = null
  saving.value = true
  try {
    const saved = await postVersion(graph)
    const off = saved.turned_off ?? []
    if (off.length) graph = turnOff(off, graph)
    applySaved(saved, graph)
    baseline.value = JSON.stringify(graph)
    if (pending.value.length) message.warning(t('sendNodes.savedPending', { n: saved.version.version, k: pending.value.length }))
    else message.success(t('blueprintEditor.savedAs', { n: saved.version.version }))
    const notes = [
      ...(off.length ? [turnedOffText(off)] : []),
      ...(warnings.value.length ? [t('blueprintEditor.warningsFound', { n: warnings.value.length })] : []),
    ]
    if (notes.length) notice.value = { tone: 'tone-warning', text: notes.join(' ') }
    return true
  } catch (err) {
    if (err instanceof HttpError && err.reason === 'graph_invalid') {
      showGraphErrors(err.errors, 'blueprintEditor.errorsFound')
    } else {
      notice.value = errorNotice(err, t('blueprintEditor.saveFailed'))
    }
    return false
  } finally {
    saving.value = false
  }
}

async function enable(ids: string[]) {
  const d = detail.value
  const list = ids.filter((id) => pending.value.includes(id))
  if (!d || !list.length || enabling.value || !canEnable.value) return
  notice.value = null
  enabling.value = true
  try {
    const saved = await enableNodes(groupId.value, d, list)
    applySaved(saved, d.graph)
    message.success(t('sendNodes.enabled', { n: list.length }))
  } catch (err) {
    notice.value = errorNotice(err, t('sendNodes.enableFailed'))
  } finally {
    enabling.value = false
  }
}

function askEnable(ids: string[]) {
  if (!dirty.value) {
    void enable(ids)
    return
  }
  dialog.warning({
    title: t('sendNodes.saveFirstTitle'),
    content: t('sendNodes.saveFirstBody'),
    positiveText: t('sendNodes.saveAndEnable'),
    negativeText: t('common.cancel'),
    onPositiveClick: async () => {
      if (await save()) await enable(ids)
    },
  })
}

async function download() {
  const d = detail.value
  if (!d || downloading.value) return
  if (dirty.value) message.warning(t('blueprintEditor.downloadSavedOnly'))
  notice.value = null
  downloading.value = true
  try {
    const file = unwrap(await exportBlueprint({ path: { group_id: groupId.value, blueprint_id: d.id } }))
    saveJson(d.name, file)
  } catch (err) {
    notice.value = errorNotice(err, t('blueprintEditor.downloadFailed'))
  } finally {
    downloading.value = false
  }
}

async function patch(body: UpdateBlueprintInputBody): Promise<unknown> {
  const d = detail.value
  if (!d || !canManage.value) return null
  const key = Object.keys(body)[0] as keyof UpdateBlueprintInputBody
  patching.value = key
  notice.value = null
  settingError.value = null
  try {
    const next = unwrap(await updateBlueprint({ path: { group_id: groupId.value, blueprint_id: d.id }, body }))
    detail.value = { ...d, ...next, graph: d.graph, current_version: d.current_version, version: d.version }
    now.value = Date.now()
    return null
  } catch (err) {
    if (key !== 'description') {
      notice.value = errorNotice(err, t('blueprintEditor.settingFailed'))
      settingError.value = notice.value.text
    }
    return err
  } finally {
    patching.value = null
  }
}

const TRACE_PAGE_SIZE = 50

let dryRunGeneration = 0

function openDryRun() {
  if (!dryRunning.value) {
    dryRunError.value = null
    dryRunFields.value = []
  }
  dryRunOpen.value = true
}

function clearDryRun() {
  dryResult.value = null
  dryDrawerOpen.value = false
  highlighted.value = null
}

let dryAbort: AbortController | null = null

function cancelDryRun() {
  if (!dryRunning.value) return
  dryAbort?.abort()
  dryAbort = null
  dryRunGeneration++
  dryRunning.value = false
}

function dryRunErrorText(err: unknown): string {
  const reason = err instanceof HttpError ? err.reason : null
  const status = statusOf(err)
  if (reason === 'sample_event_mismatch') return t('blueprintEditor.dryRun.error.mismatch')
  if (reason === 'sample_not_found') return t('blueprintEditor.dryRun.error.notFound')
  if (reason === 'sample_invalid' || (status === 422 && reason === 'invalid_input')) return t('blueprintEditor.dryRun.error.invalid')
  if (status === 413) return t('blueprintEditor.dryRun.error.tooLarge')
  if (reason === 'dry_run_rate_limited' || status === 429) {
    const n = err instanceof HttpError ? err.retryAfter : null
    return n ? t('blueprintEditor.dryRun.error.rateLimited', { n }) : t('blueprintEditor.dryRun.error.rateLimitedSoon')
  }
  if (reason === 'dry_run_unavailable' || status === 503) return t('blueprintEditor.dryRun.error.unavailable')
  if (status === 404) return t('blueprints.reason.gone')
  return t('blueprintEditor.dryRun.error.failed')
}

async function runDryRun(sample: DryRunSample, images: string[], runAt?: number) {
  if (!detail.value || dryRunning.value || viewing.value) return
  const gen = ++dryRunGeneration
  const abort = new AbortController()
  dryAbort = abort
  const graph = flowToGraph(nodes.value, edges.value)
  const sent = checkKey(graph)
  dryRunning.value = true
  dryRunError.value = null
  dryRunFields.value = []
  try {
    const r = unwrap(
      await runBlueprintDryRun({
        path: { group_id: groupId.value, blueprint_id: blueprintId.value },
        body: { graph, sample, ...(images.length ? { images } : {}), ...(runAt ? { run_at: runAt } : {}) },
        signal: abort.signal,
      }),
    )
    if (gen !== dryRunGeneration) return
    if (liveKey.value !== sent) {
      notice.value = { tone: 'tone-warning', text: t('blueprintEditor.dryRun.stale') }
      return
    }
    dryResult.value = { trace: r.trace, graph, key: sent }
    highlighted.value = null
    dryRunOpen.value = false
    dryDrawerOpen.value = true
    message.success(t('blueprintEditor.dryRun.done'))
  } catch (err) {
    if (gen !== dryRunGeneration) return
    if (err instanceof HttpError && err.reason === 'graph_invalid') {
      dryRunOpen.value = false
      if (liveKey.value !== sent) notice.value = { tone: 'tone-warning', text: t('blueprintEditor.dryRun.stale') }
      else showGraphErrors(err.errors, 'blueprintEditor.dryRun.error.graphInvalid')
      return
    }
    const text = dryRunErrorText(err)
    if (err instanceof HttpError && err.status === 422 && err.reason !== 'sample_event_mismatch') {
      dryRunFields.value = err.errors
      dryRunOpen.value = true
    }
    if (err instanceof HttpError && err.reason === 'sample_not_found') dryDialog.value?.refresh()
    if (dryRunOpen.value) dryRunError.value = text
    else notice.value = { tone: statusOf(err) === 429 ? 'tone-warning' : 'tone-red', text }
  } finally {
    if (gen === dryRunGeneration) {
      dryRunning.value = false
      dryAbort = null
    }
  }
}

const highlighted = ref<string | null>(null)

function canvasCover() {
  const stage = work.value?.querySelector<HTMLElement>('.bp-canvas')
  if (!stage) return 0
  const right = stage.getBoundingClientRect().right
  const over = (el: Element | null | undefined) => (el ? Math.max(0, right - el.getBoundingClientRect().left) : 0)
  return Math.max(inspectorOpen.value ? over(inspectorEl()) : 0, dryDrawerOpen.value ? over(document.querySelector('.dr-drawer')) : 0)
}

function locateStep(id: string) {
  highlighted.value = id
  canvas.value?.keepVisible?.(id, canvasCover())
}

let tracesGeneration = 0

function openSettings() {
  if (importing.value) {
    settingsOpen.value = true
    return
  }
  settingError.value = null
  settingsOpen.value = true
}

function descriptionError(err: unknown) {
  for (const f of err instanceof HttpError ? err.errors : []) {
    if (f.location.replace(/^body\./, '') !== 'description') continue
    if (f.message === 'too_long') return t('blueprintEditor.descriptionTooLong', { n: descLimit.value })
    if (f.message === 'invalid_chars') return t('blueprintEditor.descriptionInvalid')
    return t('blueprints.field.invalid')
  }
  return errorNotice(err, t('blueprintEditor.settingFailed')).text
}

async function saveDescription() {
  if (!descChanged.value || patching.value === 'description') return
  descError.value = null
  const err = await patch({ description: descDraft.value.trim() })
  if (err) {
    descError.value = descriptionError(err)
    return
  }
  descDraft.value = detail.value?.description ?? ''
  message.success(t('blueprintEditor.descriptionSaved'))
}

function revertDescription() {
  descDraft.value = detail.value?.description ?? ''
  descError.value = null
}

async function loadTraces(opts?: { silent?: boolean }) {
  const gen = ++tracesGeneration
  const page = tracesPage.value
  if (opts?.silent) tracesRefreshing.value = true
  else tracesLoading.value = true
  try {
    const r = unwrap(
      await listBlueprintTraces({ path: { group_id: groupId.value, blueprint_id: blueprintId.value }, query: { page, limit: TRACE_PAGE_SIZE } }),
    )
    if (gen !== tracesGeneration) return
    const last = Math.max(1, Math.ceil(r.total / TRACE_PAGE_SIZE))
    if (!r.items?.length && page > last) {
      tracesPage.value = last
      void loadTraces()
      return
    }
    traces.value = r.items ?? []
    tracesTotal.value = r.total
    tracesError.value = null
  } catch (err) {
    if (gen === tracesGeneration) tracesError.value = statusOf(err)
  } finally {
    if (gen === tracesGeneration) {
      tracesLoading.value = false
      tracesRefreshing.value = false
    }
  }
}

function openTraces() {
  tracesOpen.value = true
  openedTrace.value = null
  traceNotice.value = null
  tracesPage.value = 1
  void loadTraces()
}

function turnTracesPage(n: number) {
  tracesPage.value = n
  void loadTraces()
}

async function openTrace(id: string) {
  traceNotice.value = null
  traceLoading.value = id
  try {
    openedTrace.value = unwrap(await getBlueprintTrace({ path: { group_id: groupId.value, blueprint_id: blueprintId.value, trace_id: id } }))
  } catch (err) {
    traceNotice.value = statusOf(err) === 404 ? t('blueprintEditor.traceExpired') : t('common.loadFailed')
    if (statusOf(err) === 404) void loadTraces()
  } finally {
    traceLoading.value = null
  }
}

const TRACE_POLL_MS = 5_000
let tracesPoll: ReturnType<typeof setInterval> | undefined

function pollTraces() {
  tracesTick.value++
  if (document.hidden || tracesLoading.value) return
  void loadTraces({ silent: true })
}

function restartTracesPoll() {
  clearInterval(tracesPoll)
  tracesTick.value++
  tracesPoll = setInterval(pollTraces, TRACE_POLL_MS)
}

function refreshTracesNow() {
  if (tracesLoading.value) return
  void loadTraces({ silent: true })
  restartTracesPoll()
}

async function askClearTraces() {
  try {
    const ok = await confirm({
      tone: 'danger',
      title: t('blueprintEditor.tracesClearTitle'),
      content: t('blueprintEditor.tracesClearConfirm'),
      positiveText: t('blueprintEditor.tracesClear'),
      action: async () => {
        const { response } = await clearBlueprintTraces({ path: { group_id: groupId.value, blueprint_id: blueprintId.value } })
        if (response?.status !== 204) throw new HttpError(response?.status ?? 0)
      },
    })
    if (!ok) return
  } catch (err) {
    traceNotice.value = errorNotice(err, t('common.actionFailed')).text
    return
  }
  message.success(t('blueprintEditor.tracesCleared'))
  tracesPage.value = 1
  void loadTraces()
  restartTracesPoll()
}

watch([tracesOpen, openedTrace], ([open, opened], [, wasOpened]) => {
  clearInterval(tracesPoll)
  tracesPoll = undefined
  if (!open || opened) return
  if (wasOpened) void loadTraces({ silent: true })
  restartTracesPoll()
})

function traceNodeName(id: string | null) {
  if (!id) return null
  return nodes.value.find((n) => n.id === id)?.data.name ?? id
}

function openHistory() {
  historyOpen.value = true
  void versions.reset()
}

const viewLoading = ref<number | null>(null)
const viewError = ref<{ version: number; text: string } | null>(null)

async function fetchVersion(version: number, inRow = false): Promise<{ graph: Graph; pending: string[] } | null> {
  try {
    const v = unwrap(await getBlueprintVersion({ path: { group_id: groupId.value, blueprint_id: blueprintId.value, version } }))
    return { graph: v.graph, pending: v.pending_send_nodes ?? [] }
  } catch (err) {
    const n = errorNotice(err, t('common.loadFailed'))
    if (inRow) viewError.value = { version, text: n.text }
    else notice.value = n
    return null
  }
}

async function view(version: number) {
  if (version === detail.value?.current_version) {
    viewing.value = null
    historyOpen.value = false
    return
  }
  viewError.value = null
  viewLoading.value = version
  const fetched = await fetchVersion(version, true).finally(() => (viewLoading.value = null))
  if (!fetched) return
  const flow = graphToFlow(fetched.graph)
  viewing.value = { version, graph: fetched.graph, pending: fetched.pending, nodes: flow.nodes, edges: flow.edges }
  selection.value = { node: null, edge: null }
  historyOpen.value = false
}

function backToCurrent() {
  viewing.value = null
  selection.value = { node: null, edge: null }
}

function askRestore(version: number) {
  dialog.warning({
    title: t('blueprintEditor.restoreTitle', { n: version }),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('blueprintEditor.restoreConfirm', { n: version })),
        dirty.value ? h('p', { class: 'dialog-warn' }, t('blueprintEditor.restoreDirty')) : null,
      ]),
    positiveText: t('blueprintEditor.restore'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => {
      void restore(version)
    },
  })
}

async function restore(version: number) {
  const graph = viewing.value?.version === version ? viewing.value.graph : (await fetchVersion(version))?.graph
  if (!graph || !detail.value) return
  notice.value = null
  saving.value = true
  try {
    const saved = await postVersion(graph)
    applySaved(saved, graph)
    setDraft(graph, true)
    viewing.value = null
    historyOpen.value = false
    message.success(t('blueprintEditor.restored', { n: saved.version.version }))
  } catch (err) {
    if (err instanceof HttpError && err.reason === 'graph_invalid') {
      failedRestore.value = { version, graph, issues: locate(err.errors) }
      notice.value = { tone: 'tone-red', text: t('blueprintEditor.restoreFailed', { n: version }), action: 'openVersion' }
    } else {
      notice.value = errorNotice(err, t('blueprintEditor.saveFailed'))
    }
  } finally {
    saving.value = false
  }
}

function openFailedVersion() {
  const f = failedRestore.value
  if (!f) return
  viewing.value = null
  setDraft(f.graph, false)
  issues.value = f.issues
  historyOpen.value = false
  notice.value = { tone: 'tone-red', text: '', issues: 'blueprintEditor.errorsFound' }
  failedRestore.value = null
}

function downloadDraft() {
  const d = detail.value
  if (!d) return
  const file: BlueprintFile = {
    format: 'madoumaki.blueprints',
    version: 1,
    blueprints: [{ name: d.name, description: d.description, on_failure: d.on_failure, graph: flowToGraph(nodes.value, edges.value) }],
  }
  saveJson(d.name, file)
}

async function askReload() {
  if (!dirty.value) return load()
  try {
    await confirm({
      tone: 'warning',
      title: t('blueprintEditor.reloadTitle'),
      content: () =>
        h('div', { class: 'dialog-body' }, [
          h('p', t('blueprintEditor.reloadBody')),
          h('p', [
            h(NButton, { size: 'small', class: 'rg-subtle', 'data-testid': 'download-draft', onClick: downloadDraft }, () => [h(AppIcon, { name: 'download', size: 14 }), t('blueprintEditor.downloadDraft')]),
          ]),
        ]),
      positiveText: t('blueprintEditor.reloadDiscard'),
      action: load,
    })
  } catch {
    return
  }
}

function onNoticeAction() {
  if (notice.value?.action === 'reload') void askReload()
  else if (notice.value?.action === 'openVersion') openFailedVersion()
}

const narrowQuery = typeof window !== 'undefined' && window.matchMedia ? window.matchMedia('(max-width: 650px)') : null
const narrow = ref(!!narrowQuery?.matches)
const onNarrow = (e: MediaQueryListEvent) => (narrow.value = e.matches)
narrowQuery?.addEventListener?.('change', onNarrow)
onBeforeUnmount(() => narrowQuery?.removeEventListener?.('change', onNarrow))

let describer: MutationObserver | null = null
watch(
  () => work.value,
  (el) => {
    describer?.disconnect()
    describer = null
    if (!el || typeof MutationObserver === 'undefined') return
    linkDescriptions(el)
    describer = new MutationObserver(() => { linkDescriptions(el); })
    describer.observe(el, { childList: true, subtree: true, characterData: true })
  },
  { flush: 'post' },
)
onBeforeUnmount(() => describer?.disconnect())

let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => (now.value = Date.now()), 60_000)
  document.addEventListener('keydown', onKeydown)
})
onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKeydown)
  dryAbort?.abort()
  clearInterval(timer)
  clearInterval(tracesPoll)
  if (session.value && activeImport(session.value.groupId) === session.value) abandonImport()
})

watch([groupId, blueprintId, sourceKind], () => void load(), { immediate: true })
</script>

<template>
  <div class="bp-page">
    <section
      v-if="loadError === 404 || loadError === 403"
      class="rg-state"
      data-testid="editor-not-found"
    >
      <AppIcon
        name="search"
        :size="22"
      />
      <h2>{{ t('common.notFound') }}</h2>
      <p>{{ t('blueprintEditor.notFoundDesc') }}</p>
      <RouterLink
        :to="`/groups/${groupId}/blueprints`"
        class="rg-link"
      >{{ t('blueprintEditor.back') }}<AppIcon
        name="arrow"
        :size="13"
      /></RouterLink>
    </section>

    <section
      v-else-if="loadError !== null"
      class="rg-state tone-red"
      role="alert"
      data-testid="editor-load-error"
    >
      <AppIcon
        name="warn"
        :size="22"
      />
      <h2>{{ loadError === 503 ? t('common.unavailable') : t('blueprintEditor.loadFailed') }}</h2>
      <NButton
        size="small"
        :loading="loading"
        @click="load"
      >
        {{ t('common.retry') }}
      </NButton>
    </section>

    <section
      v-else-if="!detail || !options"
      class="rg-state"
      :aria-busy="true"
    >
      <NSpin size="small" />
    </section>

    <template v-else>
      <header
        v-if="importing && draft && importItem"
        class="bp-head bp-import-head"
        data-testid="import-head"
      >
        <div class="bp-title">
          <p class="bp-eyebrow mono">
            <span>04</span><i
              class="sep"
              aria-hidden="true"
            >◆</i>
            <RouterLink
              :to="`/groups/${groupId}/blueprints`"
              class="bp-crumb"
            >{{ t('blueprintEditor.section') }}</RouterLink>
            <i
              class="sep"
              aria-hidden="true"
            >◆</i><span>{{ t('blueprintImport.crumb') }}</span>
          </p>
          <div class="bp-title-row">
            <h1
              class="bp-import-progress"
              data-testid="import-progress"
            >
              {{ t('blueprintImport.progress', { i: importIndex + 1, n: importTotal, name: importItem.name }) }}
            </h1>
            <span
              class="badge"
              data-testid="import-folder"
            >
              <AppIcon
                name="folder"
                :size="11"
              />{{ session?.folder.name }}
            </span>
          </div>
          <ol
            class="bp-import-steps"
            :aria-label="t('blueprintImport.stepsLabel')"
          >
            <li
              v-for="(r, i) in session?.results ?? []"
              :key="i"
              :class="[r, { current: i === importIndex }]"
              :title="`${i + 1} · ${session?.file.blueprints?.[i]?.name ?? ''} · ${t(`blueprintImport.result.${i === importIndex ? 'current' : r}`)}`"
            >
              <span class="sr-only">{{ i + 1 }} · {{ t(`blueprintImport.result.${i === importIndex ? 'current' : r}`) }}</span>
            </li>
          </ol>
          <div class="rg-field bp-import-name">
            <label
              for="bp-import-name"
              class="label"
            >{{ t('blueprints.name') }}</label>
            <input
              id="bp-import-name"
              class="rg-input"
              :value="draft.name"
              maxlength="32"
              autocomplete="off"
              :disabled="!canManage"
              :aria-invalid="!!nameError"
              aria-describedby="bp-import-name-help"
              data-testid="import-name"
              @input="setDraftName(($event.target as HTMLInputElement).value)"
            >
            <span
              v-if="nameError"
              id="bp-import-name-help"
              class="error"
              role="alert"
              data-testid="import-name-error"
            >{{ nameError }}</span>
            <span
              v-else
              id="bp-import-name-help"
              class="hint"
            >{{ t('blueprintImport.nameHint') }}</span>
          </div>
        </div>

        <div class="bp-bar">
          <div class="bp-settings">
            <span
              class="badge"
              data-testid="editor-event"
            >{{ t(`blueprintTerms.event.${shownEvent}`) }}</span>
            <NButton
              size="small"
              class="rg-subtle"
              data-testid="open-settings"
              @click="openSettings"
            >
              <AppIcon
                name="settings"
                :size="14"
              />{{ t('blueprintEditor.settings') }}
            </NButton>
            <NButton
              size="small"
              class="rg-subtle rg-danger"
              :disabled="creating"
              data-testid="import-abandon"
              @click="askAbandon"
            >
              {{ t('blueprintImport.abandon') }}
            </NButton>
            <span
              v-if="sendHint"
              class="bp-send-hint"
              role="note"
              data-testid="send-nodes-hint"
            ><AppIcon
              name="clock"
              :size="13"
            />{{ t('sendNodes.saveHint') }}</span>
            <NButton
              size="small"
              class="rg-subtle"
              :disabled="creating"
              data-testid="import-skip"
              @click="skipItem"
            >
              {{ t('blueprintImport.skip') }}
            </NButton>
            <NButton
              size="small"
              type="primary"
              :loading="creating || opening"
              :disabled="!canCreate"
              :title="opening ? t('blueprintImport.checking') : errorCount ? t('blueprintImport.fixFirst') : undefined"
              data-testid="import-create"
              @click="createAndNext"
            >
              {{ t('blueprintImport.create') }}
            </NButton>
          </div>
        </div>
      </header>
      <header
        v-else
        class="bp-head"
      >
        <div class="bp-title">
          <p class="bp-eyebrow mono">
            <span>04</span><i
              class="sep"
              aria-hidden="true"
            >◆</i>
            <RouterLink
              :to="`/groups/${groupId}/blueprints`"
              class="bp-crumb"
            >{{ t('blueprintEditor.section') }}</RouterLink>
          </p>
          <div class="bp-title-row">
            <h1 data-testid="editor-title">
              {{ detail.name }}
            </h1>
            <div
              class="bp-version"
              data-testid="version-strip"
            >
              <span class="mono">v{{ viewing ? viewing.version : detail.current_version }}</span>
              <span
                class="bp-version-sep"
                aria-hidden="true"
              />
              <span
                v-if="viewing"
                class="badge tone-accent"
                data-testid="version-state"
              >{{ t('blueprintEditor.viewing') }}</span>
              <span
                v-else-if="dirty"
                class="badge tone-warning"
                data-testid="version-state"
              >{{ t('blueprintEditor.unsaved') }}</span>
              <span
                v-else
                class="badge tone-good"
                data-testid="version-state"
              ><i class="dot" />{{ t('blueprintEditor.applied') }}</span>
            </div>
          </div>
          <p
            v-if="detail.description"
            class="bp-summary"
            :title="detail.description"
            data-testid="editor-description"
          >
            {{ detail.description }}
          </p>
          <p class="bp-meta">
            <span
              class="badge"
              data-testid="editor-event"
            >{{ t(`blueprintTerms.event.${shownEvent}`) }}</span>
            <span class="muted">{{ t('blueprintEditor.savedBy', { name: rootName(detail.version.saved_by), time: dateTime(detail.version.saved_at) }) }}</span>
          </p>
        </div>

        <div class="bp-bar">
          <div class="bp-settings">
            <span
              v-if="!detail.enabled"
              class="badge"
              data-testid="disabled-badge"
            >{{ t('blueprintEditor.disabled') }}</span>
            <span
              v-if="debugLeft > 0"
              class="badge tone-warning mono"
              data-testid="debug-badge"
            >{{ t('blueprintEditor.debugBadge', { time: duration(debugLeft) }) }}</span>
            <span
              v-if="canManage"
              class="bp-tool-group"
              role="group"
              :aria-label="t('blueprintEditor.edit.group')"
            >
              <button
                type="button"
                class="bp-tool"
                :disabled="!canUndo"
                :aria-label="t('blueprintEditor.edit.undo')"
                :title="t('blueprintEditor.edit.undoKey')"
                data-testid="undo"
                @click="undo"
              >
                <AppIcon
                  name="undo"
                  :size="14"
                />
              </button>
              <button
                type="button"
                class="bp-tool"
                :disabled="!canRedo"
                :aria-label="t('blueprintEditor.edit.redo')"
                :title="t('blueprintEditor.edit.redoKey')"
                data-testid="redo"
                @click="redo"
              >
                <AppIcon
                  name="redo"
                  :size="14"
                />
              </button>
            </span>
            <button
              type="button"
              class="bp-tool"
              :aria-label="t('blueprintEditor.edit.shortcuts')"
              :title="t('blueprintEditor.edit.shortcuts')"
              data-testid="open-shortcuts"
              @click="shortcutsOpen = true"
            >
              <AppIcon
                name="keyboard"
                :size="14"
              />
            </button>
            <NButton
              size="small"
              class="rg-subtle"
              data-testid="open-settings"
              @click="openSettings"
            >
              <AppIcon
                name="settings"
                :size="14"
              />{{ t('blueprintEditor.settings') }}
            </NButton>
            <NButton
              size="small"
              class="rg-subtle"
              data-testid="open-traces"
              @click="openTraces"
            >
              <AppIcon
                name="lines"
                :size="14"
              />{{ t('blueprintEditor.traces') }}
            </NButton>
            <NButton
              size="small"
              class="rg-subtle"
              data-testid="open-history"
              @click="openHistory"
            >
              <AppIcon
                name="history"
                :size="14"
              />{{ t('blueprintEditor.history') }}
            </NButton>
            <NButton
              size="small"
              class="rg-subtle"
              :loading="downloading"
              :disabled="downloading"
              data-testid="download"
              @click="download"
            >
              <AppIcon
                name="download"
                :size="14"
              />{{ t('blueprintEditor.download') }}
            </NButton>
            <NButton
              v-if="canManage"
              size="small"
              class="rg-subtle bp-dry-open"
              :class="{ busy: dryRunning }"
              :disabled="!!viewing"
              :aria-busy="dryRunning"
              data-testid="open-dry-run"
              @click="openDryRun"
            >
              <NSpin
                v-if="dryRunning"
                :size="12"
                class="bp-dry-spin"
              /><AppIcon
                v-else
                name="bolt"
                :size="14"
              />{{
                dryRunning ? t('blueprintEditor.dryRun.running') : t('blueprintEditor.dryRun.open')
              }}
            </NButton>
            <template v-if="dryResult">
              <NButton
                size="small"
                class="rg-subtle"
                data-testid="dry-run-result"
                @click="dryDrawerOpen = true"
              >
                <AppIcon
                  name="bolt"
                  :size="14"
                />{{ t('blueprintEditor.edit.dryResult') }}
                <span
                  v-if="dryStale"
                  class="badge compact tone-warning"
                  data-testid="dry-run-result-stale"
                >{{ t('blueprintEditor.dryRun.staleBadge') }}</span>
              </NButton>
              <NButton
                size="small"
                class="rg-subtle"
                data-testid="dry-run-clear-marks"
                @click="clearDryRun"
              >
                <AppIcon
                  name="cross"
                  :size="12"
                />{{ t('blueprintEditor.dryRun.clear') }}
              </NButton>
            </template>
            <span
              v-if="sendHint"
              class="bp-send-hint"
              role="note"
              data-testid="send-nodes-hint"
            ><AppIcon
              name="clock"
              :size="13"
            />{{ t('sendNodes.saveHint') }}</span>
            <NButton
              v-if="canManage"
              size="small"
              type="primary"
              :loading="saving"
              :disabled="!dirty || !!viewing || saving"
              data-testid="save"
              @click="save"
            >
              {{ t('blueprintEditor.save') }}
            </NButton>
          </div>
        </div>
      </header>

      <div
        v-if="!canManage"
        class="rg-notice"
        role="status"
        data-testid="readonly-notice"
      >
        <AppIcon
          name="lock"
          :size="16"
        /><span>{{ t('blueprintEditor.readonly') }}</span>
      </div>
      <div
        v-if="notice"
        class="rg-notice"
        :class="notice.tone"
        role="alert"
        data-testid="editor-notice"
      >
        <AppIcon
          :name="notice.tone === 'tone-good' ? 'check' : 'warn'"
          :size="16"
        />
        <span>{{ noticeText }}</span>
        <NButton
          v-if="notice.action === 'reload'"
          size="small"
          data-testid="reload"
          @click="onNoticeAction"
        >
          {{ t('blueprintEditor.reload') }}
        </NButton>
        <NButton
          v-else-if="notice.action === 'openVersion'"
          size="small"
          data-testid="open-failed-version"
          @click="onNoticeAction"
        >
          {{ t('blueprintEditor.openInEditor') }}
        </NButton>
        <button
          type="button"
          class="bp-notice-close"
          :aria-label="t('common.close')"
          data-testid="notice-close"
          @click="notice = null"
        >
          <AppIcon
            name="cross"
            :size="13"
          />
        </button>
      </div>
      <div
        v-if="viewing"
        class="rg-notice tone-accent"
        role="status"
        data-testid="viewing-banner"
      >
        <AppIcon
          name="eye"
          :size="16"
        />
        <span>{{ t('blueprintEditor.viewingBanner', { n: viewing.version }) }}</span>
        <span class="bp-banner-actions">
          <NButton
            size="small"
            class="rg-subtle"
            data-testid="back-to-current"
            @click="backToCurrent"
          >{{ t('blueprintEditor.backToCurrent') }}</NButton>
          <NButton
            v-if="canManage"
            size="small"
            type="primary"
            :loading="saving"
            data-testid="restore-viewing"
            @click="askRestore(viewing.version)"
          >
            {{ t('blueprintEditor.restore') }}
          </NButton>
        </span>
      </div>

      <div
        ref="work"
        class="bp-work"
        :class="{ inspecting: inspectorOpen, 'no-palette': readonly }"
        @keydown="onWorkKeydown"
        @focusout="history.seal()"
      >
        <aside
          v-if="!readonly"
          class="bp-palette"
          :aria-label="t('blueprintEditor.palette')"
        >
          <div class="bp-panel-head">
            <h2>{{ t('blueprintEditor.palette') }}</h2>
          </div>
          <div class="bp-palette-body">
            <label class="rg-search bp-palette-search">
              <AppIcon
                name="search"
                :size="13"
              />
              <input
                v-model="paletteQuery"
                :aria-label="t('blueprintEditor.paletteSearch')"
                :placeholder="t('blueprintEditor.paletteSearch')"
              >
            </label>
            <p class="bp-hint bp-palette-hint-wide">
              {{ t('blueprintEditor.paletteHint') }}
            </p>
            <p class="bp-hint bp-palette-hint-touch">
              {{ t('blueprintEditor.paletteHintTouch') }}
            </p>
            <div class="bp-palette-groups">
              <section
                v-for="g in palette"
                :key="g.cat"
                class="bp-palette-group"
              >
                <h3>{{ t(`blueprintTerms.category.${g.cat}`) }}</h3>
                <button
                  v-for="k in g.kinds"
                  :key="k"
                  type="button"
                  class="bp-palette-item"
                  :class="`cat-${g.cat}`"
                  :draggable="canAdd(k)"
                  :disabled="!canAdd(k)"
                  :title="paletteTitle(k)"
                  :aria-label="t('blueprintEditor.add', { kind: t(`blueprintTerms.kind.${k}`) })"
                  :data-testid="`palette-${k}`"
                  @click="addNode(k)"
                  @dragstart="onPaletteDrag($event, k)"
                >
                  <AppIcon
                    :name="ICON[k]"
                    :size="13"
                  />
                  <span class="bp-palette-name">{{ t(`blueprintTerms.kind.${k}`) }}</span>
                  <code class="mono">{{ k }}</code>
                </button>
              </section>
              <p
                v-if="!palette.length"
                class="bp-hint"
              >
                {{ t('blueprintEditor.paletteNoMatch') }}
              </p>
            </div>
          </div>
        </aside>

        <div class="bp-stage">
          <BlueprintCanvas
            v-if="viewing"
            :key="`v${viewing.version}`"
            ref="canvas"
            v-model:nodes="viewing.nodes"
            v-model:edges="viewing.edges"
            readonly
            :ports="ports"
            :label="`${detail.name} · v${viewing.version}`"
            @select="(s) => (selection = s)"
          />
          <BlueprintCanvas
            v-else
            ref="canvas"
            v-model:nodes="nodes"
            v-model:edges="edges"
            :readonly="readonly"
            :ports="ports"
            :kind-ports="newPorts"
            :type-groups="table.typeGroups"
            :edge-errors="edgeErrors"
            :edge-warnings="edgeWarnings"
            :walked-nodes="walkedNodeMap"
            :walked-edges="walkedEdgeSet"
            :label="importing ? (draft?.name ?? '') : `${detail.name} · v${detail.current_version}`"
            :highlight="highlighted"
            :cover="canvasCover"
            @connect="onConnect"
            @drag-end="history.seal()"
            @select="(s) => (selection = s)"
            @drop-kind="(k, p) => addNode(k, p)"
          />
          <div
            v-if="picked.length > 1 && !readonly"
            class="bp-multi"
            role="toolbar"
            :aria-label="t('blueprintEditor.edit.picked', { n: picked.length })"
            data-testid="multi-bar"
          >
            <span>{{ t('blueprintEditor.edit.picked', { n: picked.length }) }}</span>
            <NButton
              size="tiny"
              class="rg-danger"
              data-testid="delete-picked"
              @click="deletePicked"
            >
              <AppIcon
                name="trash"
                :size="12"
              />{{ t('blueprintEditor.edit.deletePicked') }}
            </NButton>
          </div>
          <p
            v-if="check.failed.value && !readonly && !opening"
            class="bp-check-failed"
            role="alert"
            data-testid="check-failed"
          >
            <AppIcon
              name="warn"
              :size="12"
            />{{ t('blueprintEditor.checkFailed') }}
            <button
              type="button"
              class="rg-link"
              data-testid="check-retry"
              @click="check.retry()"
            >
              {{ t('blueprintEditor.checkRetry') }}
            </button>
          </p>
          <button
            v-if="issueCount && !issuesOpen"
            type="button"
            class="bp-issues-chip"
            :class="errorCount ? 'tone-red' : 'tone-warning'"
            data-testid="open-issues"
            @click="openIssues"
          >
            <AppIcon
              :name="errorCount ? 'cross' : 'warn'"
              :size="12"
            />{{ t('blueprintEditor.issuesOpen', { n: issueCount }) }}
          </button>
        </div>

        <NDrawer
          :show="inspectorOpen"
          :to="work ?? undefined"
          :width="narrow ? undefined : 'var(--bp-drawer-w)'"
          :height="narrow ? '55%' : undefined"
          :placement="narrow ? 'bottom' : 'right'"
          class="bp-inspector"
          :aria-label="t('blueprintEditor.inspector')"
          data-testid="inspector"
          :show-mask="false"
          :mask-closable="false"
          :block-scroll="false"
          :trap-focus="false"
          :auto-focus="false"
          :close-on-esc="false"
          @update:show="(v: boolean) => !v && closeInspector()"
        >
          <NDrawerContent
            closable
            :body-content-style="{ padding: 0 }"
          >
            <template #header>
              <span class="bp-traces-title">
                {{ t('blueprintEditor.inspector') }}
                <span
                  v-if="readonly && (selectedNode || selectedEdge)"
                  class="badge compact"
                >{{ t('blueprintEditor.readonlyField') }}</span>
              </span>
            </template>
            <div
              v-if="selectedNode"
              :key="selectedNode.id"
              class="bp-inspector-body"
              :data-testid="`inspector-${selectedNode.id}`"
            >
              <section
                v-if="selectedPending"
                class="bp-section bp-pending"
                role="status"
                data-testid="pending-note"
              >
                <p class="bp-pending-text">
                  <AppIcon
                    name="clock"
                    :size="14"
                  />
                  <span>{{ t('sendNodes.note') }} <span class="bp-pending-who">{{ canEnable ? t('sendNodes.noteOwner') : t('sendNodes.noteAdmin') }}</span></span>
                </p>
                <span
                  v-if="canEnable && !viewing"
                  class="bp-pending-actions"
                >
                  <NButton
                    size="small"
                    type="primary"
                    :loading="enabling"
                    :disabled="saving"
                    data-testid="enable-node"
                    @click="askEnable([selectedNode.id])"
                  >
                    {{ t('sendNodes.enable') }}
                  </NButton>
                  <NButton
                    v-if="pending.length > 1"
                    size="small"
                    class="rg-subtle"
                    :disabled="enabling || saving"
                    data-testid="enable-all"
                    @click="askEnable(pending)"
                  >
                    {{ t('sendNodes.enableAll', { n: pending.length }) }}
                  </NButton>
                </span>
              </section>
              <section class="bp-section">
                <p
                  class="bp-kind"
                  :class="`cat-${CATEGORY[selectedNode.type!]}`"
                >
                  <AppIcon
                    :name="ICON[selectedNode.type!]"
                    :size="13"
                  />
                  {{ t(`blueprintTerms.category.${CATEGORY[selectedNode.type!]}`) }} · {{ t(`blueprintTerms.kind.${selectedNode.type}`) }}
                </p>
                <h3 class="bp-node-title">
                  {{ selectedNode.data.name }}
                </h3>
                <p class="bp-desc">
                  {{ t(`blueprintTerms.kindDesc.${selectedNode.type}`) }}
                </p>
                <FieldIssues :codes="nodeLevelIssues" />
                <ul
                  v-if="listedWarnings.length"
                  class="bp-warnings"
                  data-testid="inspector-warnings"
                >
                  <li
                    v-for="(w, i) in listedWarnings"
                    :key="i"
                  >
                    <AppIcon
                      name="warn"
                      :size="12"
                    />{{ issueText.warning(w) }}
                  </li>
                </ul>
              </section>
              <section class="bp-section">
                <h4>{{ t('blueprintEditor.nodeInfo') }}</h4>
                <dl class="bp-info">
                  <dt>{{ t('blueprintEditor.nodeId') }}</dt>
                  <dd class="mono">
                    {{ selectedNode.id }}
                  </dd>
                </dl>
                <label class="rg-field">
                  <span class="label">{{ t('blueprintEditor.nodeName') }}</span>
                  <input
                    class="rg-input"
                    :value="selectedNode.data.name"
                    :maxlength="options.limits.name"
                    :disabled="readonly"
                    :aria-invalid="selectedIssues.some((i) => i.path === 'name')"
                    data-testid="node-name"
                    @input="updateNode(selectedNode.id, { name: ($event.target as HTMLInputElement).value })"
                  >
                  <FieldIssues :codes="selectedIssues.filter((i) => i.path === 'name' || i.path === 'position')" />
                </label>
                <div class="rg-field">
                  <span class="bp-config-label">
                    <label
                      for="bp-node-description"
                      class="label"
                    >{{ t('blueprintEditor.nodeDescription') }}</label>
                    <span
                      class="mono bp-config-count"
                      :class="{ full: nodeDescLength >= nodeDescLimit }"
                      data-testid="node-description-count"
                    >{{
                      t('blueprintEditor.descriptionCount', { n: nodeDescLength, limit: nodeDescLimit })
                    }}</span>
                  </span>
                  <input
                    id="bp-node-description"
                    class="rg-input"
                    :value="selectedNode.data.description ?? ''"
                    :maxlength="nodeDescLimit"
                    :disabled="readonly"
                    :placeholder="readonly ? undefined : t('blueprintEditor.nodeDescriptionPlaceholder')"
                    :aria-invalid="nodeDescIssues.length > 0"
                    :aria-describedby="nodeDescIssues.length ? 'bp-node-description-issues' : undefined"
                    autocomplete="off"
                    data-testid="node-description"
                    @input="updateNode(selectedNode.id, { description: ($event.target as HTMLInputElement).value })"
                  >
                  <p
                    v-if="nodeDescIssues.length"
                    id="bp-node-description-issues"
                    class="error"
                    role="alert"
                    data-testid="node-description-issues"
                  >
                    {{ nodeDescIssues.map(nodeDescError).join(' · ') }}
                  </p>
                </div>
                <label class="rg-field">
                  <span class="label">{{ t('blueprintEditor.nodeRef') }}</span>
                  <input
                    class="rg-input mono"
                    :value="selectedNode.data.ref"
                    :maxlength="options.limits.ref"
                    :disabled="readonly"
                    :aria-invalid="selectedIssues.some((i) => i.path === 'ref')"
                    aria-describedby="bp-node-ref-hint"
                    spellcheck="false"
                    autocapitalize="off"
                    autocomplete="off"
                    data-testid="node-ref"
                    @input="editRef(selectedNode.id, ($event.target as HTMLInputElement).value)"
                    @change="endRefEdit"
                  >
                  <span
                    id="bp-node-ref-hint"
                    class="hint"
                  >{{ t('blueprintEditor.nodeRefHint') }}</span>
                  <FieldIssues
                    :codes="selectedIssues.filter((i) => i.path === 'ref')"
                    data-testid="node-ref-issues"
                  />
                </label>
              </section>
              <section class="bp-section">
                <h4>{{ t('blueprintEditor.params') }}</h4>
                <EventSourceInspector
                  v-if="selectedNode.type === 'event_source'"
                  :config="selectedNode.data.config as SourceConfig"
                  :events="options?.events"
                  :grants="options?.grants"
                  :issues="selectedIssues"
                  :warnings="selectedWarnings"
                  :readonly="readonly"
                  @update="(c) => updateNode(selectedNode!.id, { config: c })"
                />
                <DecisionInspector
                  v-else-if="selectedNode.type === 'decision'"
                  :config="selectedNode.data.config as DecisionConfig"
                  :options="options"
                  :event="event"
                  :issues="selectedIssues"
                  :warnings="selectedWarnings"
                  :readonly="readonly"
                  :importing="importing"
                  @update="(c) => updateNode(selectedNode!.id, { config: c })"
                />
                <ConditionInspector
                  v-else-if="selectedNode.type === 'condition'"
                  :config="selectedNode.data.config as ConditionConfig"
                  :issues="selectedIssues"
                  :warnings="selectedWarnings.filter((w) => w.path === 'config/expr')"
                  :scope="scope"
                  :readonly="readonly"
                  @update="(c) => updateNode(selectedNode!.id, { config: c })"
                />
                <RecordSinkInspector
                  v-else-if="selectedNode.type === 'record_sink'"
                  :config="selectedNode.data.config as RecordConfig"
                  :grants="options?.grants"
                  :issues="selectedIssues"
                  :warnings="selectedWarnings"
                  :readonly="readonly"
                  @update="(c) => updateNode(selectedNode!.id, { config: c })"
                />
                <AddLabelsInspector
                  v-else-if="selectedNode.type === 'add_labels'"
                  :config="selectedNode.data.config as AddLabelsConfig"
                  :issues="selectedIssues"
                  :warnings="selectedWarnings"
                  :readonly="readonly"
                  :max-labels="options.limits.labels_per_node"
                  :max-length="options.limits.label"
                  @update="(c) => updateNode(selectedNode!.id, { config: c })"
                />
                <ActionInspector
                  v-else-if="isActionKind(selectedNode.type)"
                  :kind="selectedNode.type"
                  :config="selectedNode.data.config"
                  :issues="selectedIssues"
                  :warnings="selectedWarnings"
                  :scope="scope"
                  :readonly="readonly"
                  :max-seconds="options.limits.mute_seconds"
                  :limits="options.limits"
                  :admins="group.admins ?? []"
                  @update="(c) => updateNode(selectedNode!.id, { config: c })"
                />
                <KVInspector
                  v-else-if="selectedNode.type === 'kv_read' || selectedNode.type === 'kv_write'"
                  :kind="selectedNode.type"
                  :config="selectedNode.data.config as Partial<KVConfig>"
                  :issues="selectedIssues"
                  :warnings="selectedWarnings"
                  :scope="scope"
                  :readonly="readonly"
                  :limits="options.limits"
                  @update="(c) => updateNode(selectedNode!.id, { config: c })"
                />
                <StopInspector
                  v-else
                  :issues="selectedIssues"
                />
              </section>
              <section class="bp-section">
                <h4>{{ t('blueprintEditor.ports') }}</h4>
                <dl class="bp-info">
                  <dt>{{ t('blueprintTerms.port.in') }}</dt>
                  <dd>
                    <template
                      v-for="(p, n) in selectedPorts.inputs"
                      :key="p"
                    >
                      {{ n ? ', ' : '' }}<PortLabel :name="p" />
                    </template>
                    <template v-if="!selectedPorts.inputs.length">
                      {{ t('blueprintEditor.noPorts') }}
                    </template>
                  </dd>
                  <dt>{{ t('blueprintTerms.port.out') }}</dt>
                  <dd>
                    <template
                      v-for="(p, n) in selectedPorts.outputs"
                      :key="p"
                    >
                      {{ n ? ', ' : '' }}<PortLabel :name="p" />
                    </template>
                    <template v-if="!selectedPorts.outputs.length">
                      {{ t('blueprintEditor.noPorts') }}
                    </template>
                  </dd>
                </dl>
                <ul
                  v-if="selectedPortIssues.length"
                  class="bp-port-issues"
                  role="alert"
                  data-testid="port-issues"
                >
                  <li
                    v-for="(i, n) in selectedPortIssues"
                    :key="n"
                    tabindex="-1"
                    :data-issue-path="i.path"
                  >
                    <PortLabel :name="i.path.slice('ports/'.length)" />
                    <span>{{ i.code === UNCONNECTED ? t('blueprintNode.unconnected') : issueText.error(i) }}</span>
                  </li>
                </ul>
                <label
                  v-if="!readonly && connectTargets.length"
                  class="rg-field"
                >
                  <span class="label">{{ t('blueprintEditor.edit.connectTo') }}</span>
                  <select
                    class="rg-input"
                    value=""
                    data-testid="connect-to"
                    @change="connectFromInspector($event)"
                  >
                    <option
                      value=""
                      disabled
                    >{{ t('blueprintEditor.edit.connectPick') }}</option>
                    <option
                      v-for="c in connectTargets"
                      :key="c.value"
                      :value="c.value"
                    >{{ c.label }}</option>
                  </select>
                  <span class="hint">{{ t('blueprintEditor.edit.connectHint') }}</span>
                </label>
              </section>
              <section
                v-if="!readonly && selectedNode.type !== 'event_source'"
                class="bp-section"
              >
                <NButton
                  size="small"
                  class="rg-danger"
                  data-testid="delete-node"
                  @click="deleteNode(selectedNode.id)"
                >
                  <AppIcon
                    name="trash"
                    :size="13"
                  />{{ t('blueprintEditor.deleteNode') }}
                </NButton>
              </section>
            </div>

            <div
              v-else-if="selectedEdge"
              class="bp-inspector-body"
              data-testid="inspector-edge"
            >
              <section class="bp-section">
                <p class="bp-kind">
                  {{ t('blueprintEditor.edgeSelected') }}
                </p>
                <p class="bp-desc">
                  {{ t('blueprintEditor.edgeFrom', { from: endName(selectedEdge.source, selectedEdge.sourceHandle), to: endName(selectedEdge.target, selectedEdge.targetHandle) }) }}
                </p>
                <dl class="bp-info">
                  <dt>ID</dt>
                  <dd class="mono">
                    {{ selectedEdge.id }}
                  </dd>
                </dl>
                <FieldIssues :codes="activeIssues.edges.get(selectedEdge.id) ?? []" />
                <ul
                  v-if="warningMap.edges.get(selectedEdge.id)?.length"
                  class="bp-warnings"
                  data-testid="edge-warnings"
                >
                  <li
                    v-for="(w, i) in warningMap.edges.get(selectedEdge.id)"
                    :key="i"
                  >
                    <AppIcon
                      name="warn"
                      :size="12"
                    />{{ issueText.warning(w) }}
                  </li>
                </ul>
              </section>
              <section
                v-if="!readonly"
                class="bp-section"
              >
                <NButton
                  size="small"
                  class="rg-danger"
                  data-testid="delete-edge"
                  @click="deleteEdge(selectedEdge.id)"
                >
                  <AppIcon
                    name="trash"
                    :size="13"
                  />{{ t('blueprintEditor.deleteEdge') }}
                </NButton>
              </section>
            </div>

            <div
              v-else
              class="bp-inspector-body"
              data-testid="inspector-overview"
            >
              <section
                v-if="activeIssues.graph.length || flaggedNodes.length || activeIssues.edges.size || warningMap.edges.size || warningMap.graph.length"
                class="bp-section"
                data-testid="graph-issues"
              >
                <h4>{{ t('blueprintEditor.graphIssues') }}</h4>
                <p
                  v-if="errorCount"
                  class="bp-count-line tone-red"
                >
                  {{ t('blueprintEditor.issueErrors', { n: errorCount }) }}
                </p>
                <FieldIssues :codes="activeIssues.graph" />
                <ul class="bp-flagged">
                  <li
                    v-for="n in flaggedNodes"
                    :key="n.id"
                  >
                    <button
                      type="button"
                      class="bp-flagged-node"
                      :data-testid="`flagged-${n.id}`"
                      @click="select(n.id)"
                    >
                      <AppIcon
                        :name="activeIssues.nodes.has(n.id) ? 'cross' : 'warn'"
                        :size="12"
                      />
                      <span>{{ n.data.name }}</span>
                      <em>{{ nodeIssueLine(n.id) }}</em>
                    </button>
                  </li>
                  <li
                    v-for="[id, list] in activeIssues.edges"
                    :key="`e-${id}`"
                  >
                    <button
                      type="button"
                      class="bp-flagged-node bp-flagged-edge"
                      :data-testid="`flagged-edge-${id}`"
                      @click="selectEdge(id)"
                    >
                      <AppIcon
                        name="cross"
                        :size="12"
                      />
                      <span>{{ edgeTitle(id) }}</span>
                      <em>{{ list.map((c) => issueText.error(c)).join(' · ') }}</em>
                    </button>
                  </li>
                  <li
                    v-for="[id, list] in warningMap.edges"
                    :key="`w-${id}`"
                  >
                    <button
                      type="button"
                      class="bp-flagged-node bp-flagged-edge warning"
                      :data-testid="`flagged-edge-warning-${id}`"
                      @click="selectEdge(id)"
                    >
                      <AppIcon
                        name="warn"
                        :size="12"
                      />
                      <span>{{ edgeTitle(id) }}</span>
                      <em>{{ list.map((c) => issueText.warning(c)).join(' · ') }}</em>
                    </button>
                  </li>
                  <li
                    v-for="(w, n) in warningMap.graph"
                    :key="`g-${n}`"
                    class="bp-flagged-edge warning"
                  >
                    <span>{{ issueText.warning(w) }}</span>
                  </li>
                </ul>
              </section>
            </div>
          </NDrawerContent>
        </NDrawer>
      </div>

      <NDrawer
        v-model:show="tracesOpen"
        width="max(70vw, min(100vw, 760px))"
        placement="right"
        :auto-focus="false"
      >
        <NDrawerContent
          closable
          :body-content-style="{ padding: '14px 16px' }"
        >
          <template #header>
            <span class="bp-traces-title">
              <NButton
                v-if="openedTrace"
                size="tiny"
                class="rg-subtle"
                data-testid="traces-back"
                @click="openedTrace = null"
              >
                <AppIcon
                  name="arrow"
                  :size="12"
                  class="bp-flip"
                />{{ t('blueprintEditor.tracesBack') }}
              </NButton>
              {{ t('blueprintEditor.traces') }}
            </span>
          </template>
          <div
            v-if="traceNotice"
            class="rg-notice tone-warning"
            role="alert"
            data-testid="trace-notice"
          >
            <AppIcon
              name="warn"
              :size="16"
            /><span>{{ traceNotice }}</span>
          </div>
          <TraceView
            v-if="openedTrace"
            :trace="openedTrace.trace"
            :graph="openedTrace.graph ?? null"
            :node-kinds="options.node_kinds"
            :events="options.events"
          />
          <template v-else>
            <div class="bp-traces-head">
              <p class="muted">
                {{ t('blueprintEditor.tracesDesc') }}
              </p>
              <label
                class="rg-toggle bp-traces-debug"
                :title="t('blueprintEditor.debugHint')"
              >
                <input
                  type="checkbox"
                  role="switch"
                  class="rg-switch"
                  :checked="debugLeft > 0"
                  :disabled="!canManage || patching === 'debug'"
                  data-testid="traces-toggle-debug"
                  @change="applySwitch($event, () => debugLeft > 0, (v) => patch({ debug: v }))"
                >
                <span>{{ t('blueprintEditor.debug') }}</span>
                <span
                  v-if="debugLeft > 0"
                  class="badge compact tone-warning mono"
                >{{ t('blueprintEditor.debugRemaining', { time: duration(debugLeft) }) }}</span>
              </label>
              <NButton
                size="small"
                class="rg-subtle bp-traces-auto"
                :title="t('blueprintEditor.tracesAuto')"
                :aria-busy="tracesLoading || tracesRefreshing"
                data-testid="traces-refresh"
                @click="refreshTracesNow"
              >
                <span
                  :key="tracesTick"
                  class="bp-traces-auto-fill"
                  aria-hidden="true"
                />
                <AppIcon
                  name="refresh"
                  :size="13"
                  class="bp-traces-auto-icon"
                  :class="{ spinning: tracesLoading || tracesRefreshing }"
                />{{ t('blueprintEditor.tracesRefresh') }}
              </NButton>
              <NButton
                v-if="canManage"
                size="small"
                class="rg-danger"
                :disabled="!traces?.length"
                data-testid="traces-clear"
                @click="askClearTraces"
              >
                <AppIcon
                  name="trash"
                  :size="13"
                />{{ t('blueprintEditor.tracesClear') }}
              </NButton>
            </div>
            <div
              v-if="tracesError !== null"
              class="rg-notice tone-red"
              role="alert"
            >
              <AppIcon
                name="warn"
                :size="16"
              /><span>{{ tracesError === 503 ? t('common.unavailable') : t('common.loadFailed') }}</span>
              <NButton
                size="small"
                @click="loadTraces()"
              >
                {{ t('common.retry') }}
              </NButton>
            </div>
            <div
              v-else-if="!traces"
              class="rg-more"
            >
              <NSpin size="small" />{{ t('common.loading') }}
            </div>
            <p
              v-else-if="!traces.length"
              class="bp-traces-empty"
              data-testid="traces-empty"
            >
              <AppIcon
                name="lines"
                :size="18"
              />
              <span>{{ t('blueprintEditor.tracesEmpty') }}</span>
            </p>
            <ol
              v-else
              class="bp-traces"
              data-testid="traces"
            >
              <li
                v-for="s in traces"
                :key="s.id"
              >
                <button
                  type="button"
                  class="bp-trace"
                  :class="{ failed: s.outcome === 'failed' }"
                  :aria-busy="traceLoading === s.id"
                  :data-testid="`trace-${s.id}`"
                  @click="openTrace(s.id)"
                >
                  <span class="mono bp-trace-time">{{ dateTimeSeconds(s.started_at) }}</span>
                  <span
                    v-if="s.outcome !== 'expired'"
                    class="badge compact"
                    :class="OUTCOME_TONE[s.outcome]"
                  >{{ traceText.outcome(s.outcome) }}</span>
                  <span
                    v-if="s.recorded"
                    class="badge compact"
                    :class="RECORDED_TONE"
                    :data-testid="`trace-recorded-${s.id}`"
                  >{{ t('trace.recorded') }}</span>
                  <span
                    v-if="s.kept_for === 'expired'"
                    class="badge compact"
                    data-testid="trace-kept-expired"
                  >{{ traceText.keptFor(s.kept_for) }} · {{ t('trace.queuedFor', { time: formatMs(s.queued_ms ?? 0) }) }}</span>
                  <span
                    v-else
                    class="badge compact"
                    :class="s.kept_for === 'failed' ? 'tone-red' : 'tone-warning'"
                  >{{ traceText.keptFor(s.kept_for) }}</span>
                  <span
                    v-if="s.edited"
                    class="badge compact"
                  >{{ t('trace.edited') }}</span>
                  <span
                    v-if="s.error"
                    class="bp-trace-error"
                    :data-testid="`trace-error-${s.id}`"
                  >
                    <template v-if="s.failed_node"><b>{{ traceNodeName(s.failed_node) }}</b> · </template>{{ traceText.failure(s.error) }}
                  </span>
                  <NSpin
                    v-if="traceLoading === s.id"
                    size="small"
                    class="bp-trace-spin"
                  />
                  <AppIcon
                    v-else
                    name="chevron"
                    :size="13"
                    class="bp-trace-go"
                  />
                </button>
              </li>
            </ol>
            <ListPager
              v-if="traces?.length"
              class="bp-traces-pager"
              :page="tracesPage"
              :total="tracesTotal"
              :page-size="TRACE_PAGE_SIZE"
              :disabled="tracesLoading"
              @update:page="turnTracesPage"
            />
          </template>
        </NDrawerContent>
      </NDrawer>

      <DryRunDialog
        v-if="canManage && !importing"
        ref="dryDialog"
        v-model:show="dryRunOpen"
        :group-id="groupId"
        :blueprint-id="blueprintId"
        :event="event"
        :running="dryRunning"
        :error="dryRunError"
        :field-errors="dryRunFields"
        @run="runDryRun"
        @cancel="cancelDryRun"
      />
      <DryRunDrawer
        v-if="dryResult"
        v-model:show="dryDrawerOpen"
        :trace="dryResult.trace"
        :graph="dryResult.graph"
        :stale="dryStale"
        @locate="locateStep"
        @clear="clearDryRun"
      />

      <NDrawer
        v-model:show="settingsOpen"
        width="min(360px, 100vw)"
        placement="right"
        :auto-focus="false"
      >
        <NDrawerContent
          :title="t('blueprintEditor.settings')"
          closable
        >
          <div
            class="bp-config"
            data-testid="settings"
          >
            <template v-if="importing && draft">
              <p class="bp-config-desc">
                {{ t('blueprintImport.settingsDesc') }}
              </p>
              <section class="bp-config-section">
                <div class="rg-field">
                  <span class="bp-config-label">
                    <label
                      for="bp-description"
                      class="label"
                    >{{ t('blueprintEditor.description') }}</label>
                    <span
                      class="mono bp-config-count"
                      :class="{ full: descLength >= descLimit }"
                      data-testid="description-count"
                    >{{ t('blueprintEditor.descriptionCount', { n: descLength, limit: descLimit }) }}</span>
                  </span>
                  <input
                    id="bp-description"
                    v-model="draft.description"
                    class="rg-input"
                    :maxlength="descLimit"
                    autocomplete="off"
                    :disabled="!canManage"
                    data-testid="description-input"
                  >
                  <span class="hint">{{ t('blueprintEditor.descriptionHint') }}</span>
                </div>
              </section>
              <section class="bp-config-section">
                <h3>{{ t('blueprintEditor.settingsRun') }}</h3>
                <div class="bp-config-row">
                  <label class="rg-field">
                    <span class="label">{{ t('blueprintEditor.onFailure') }}</span>
                    <select
                      v-model="draft.on_failure"
                      class="rg-input"
                      :disabled="!canManage"
                      aria-describedby="bp-on-failure-hint"
                      data-testid="on-failure"
                    >
                      <option value="continue">{{ t('blueprintTerms.onFailure.continue') }}</option>
                      <option value="stop">{{ t('blueprintTerms.onFailure.stop') }}</option>
                    </select>
                  </label>
                  <p
                    id="bp-on-failure-hint"
                    class="hint"
                  >
                    {{ t('blueprintEditor.onFailureHint') }}
                  </p>
                </div>
                <p class="hint">
                  {{ t('blueprintImport.disabledHint') }}
                </p>
              </section>
            </template>
            <template v-else>
              <p class="bp-config-desc">
                {{ t('blueprintEditor.settingsDesc') }}
              </p>
              <section class="bp-config-section">
                <form
                  v-if="canManage"
                  class="rg-field"
                  data-testid="description-form"
                  @submit.prevent="saveDescription"
                >
                  <span class="bp-config-label">
                    <label
                      for="bp-description"
                      class="label"
                    >{{ t('blueprintEditor.description') }}</label>
                    <span
                      v-if="descChanged"
                      class="badge compact tone-warning"
                      data-testid="description-unsaved"
                    >{{ t('blueprintEditor.unsaved') }}</span>
                    <span
                      class="mono bp-config-count"
                      :class="{ full: descLength >= descLimit }"
                      data-testid="description-count"
                    >{{ t('blueprintEditor.descriptionCount', { n: descLength, limit: descLimit }) }}</span>
                  </span>
                  <input
                    id="bp-description"
                    v-model="descDraft"
                    class="rg-input"
                    :maxlength="descLimit"
                    autocomplete="off"
                    :aria-invalid="!!descError"
                    aria-describedby="bp-description-help"
                    data-testid="description-input"
                    @keydown.esc.stop="revertDescription"
                  >
                  <span
                    v-if="descError"
                    id="bp-description-help"
                    class="error"
                    role="alert"
                    data-testid="description-error"
                  >{{ descError }}</span>
                  <span
                    v-else
                    id="bp-description-help"
                    class="hint"
                  >{{ t('blueprintEditor.descriptionHint') }}</span>
                  <span class="bp-config-actions">
                    <NButton
                      v-if="descChanged"
                      size="small"
                      class="rg-subtle"
                      :disabled="patching === 'description'"
                      data-testid="description-revert"
                      @click="revertDescription"
                    >
                      {{ t('blueprintEditor.descriptionRevert') }}
                    </NButton>
                    <NButton
                      size="small"
                      type="primary"
                      attr-type="submit"
                      :loading="patching === 'description'"
                      :disabled="!descChanged"
                      data-testid="description-save"
                    >
                      {{ t('blueprintEditor.descriptionSave') }}
                    </NButton>
                  </span>
                </form>
                <div
                  v-else
                  class="rg-field"
                >
                  <span class="label">{{ t('blueprintEditor.description') }}</span>
                  <p
                    v-if="detail.description"
                    class="bp-config-text"
                    data-testid="description-text"
                  >
                    {{ detail.description }}
                  </p>
                  <p
                    v-else
                    class="bp-config-text muted"
                    data-testid="description-text"
                  >
                    {{ t('blueprintEditor.descriptionNone') }}
                  </p>
                </div>
              </section>
              <section class="bp-config-section">
                <h3>{{ t('blueprintEditor.settingsRun') }}</h3>
                <div class="bp-config-row">
                  <label class="rg-toggle bp-config-switch">
                    <input
                      type="checkbox"
                      role="switch"
                      class="rg-switch"
                      :checked="detail.enabled"
                      :disabled="!canManage || patching === 'enabled'"
                      aria-describedby="bp-enabled-hint"
                      data-testid="toggle-enabled"
                      @change="applySwitch($event, () => detail!.enabled, (v) => patch({ enabled: v }))"
                    >
                    <span>{{ t('blueprintEditor.enabled') }}</span>
                  </label>
                  <p
                    id="bp-enabled-hint"
                    class="hint"
                  >
                    {{ t('blueprintEditor.enabledHint') }}
                  </p>
                </div>
                <div class="bp-config-row">
                  <label class="rg-toggle bp-config-switch">
                    <input
                      type="checkbox"
                      role="switch"
                      class="rg-switch"
                      :checked="debugLeft > 0"
                      :disabled="!canManage || patching === 'debug'"
                      aria-describedby="bp-debug-hint"
                      data-testid="toggle-debug"
                      @change="applySwitch($event, () => debugLeft > 0, (v) => patch({ debug: v }))"
                    >
                    <span>
                      {{ t('blueprintEditor.debug') }}
                      <span
                        v-if="debugLeft > 0"
                        class="badge compact tone-warning mono"
                        data-testid="debug-left"
                      >{{ t('blueprintEditor.debugRemaining', { time: duration(debugLeft) }) }}</span>
                    </span>
                  </label>
                  <p
                    id="bp-debug-hint"
                    class="hint"
                  >
                    {{ t('blueprintEditor.debugHint') }}
                  </p>
                </div>
                <div class="bp-config-row">
                  <label class="rg-field">
                    <span class="label">{{ t('blueprintEditor.onFailure') }}</span>
                    <select
                      class="rg-input"
                      :value="detail.on_failure"
                      :disabled="!canManage || patching === 'on_failure'"
                      aria-describedby="bp-on-failure-hint"
                      data-testid="on-failure"
                      @change="patch({ on_failure: ($event.target as HTMLSelectElement).value })"
                    >
                      <option value="continue">{{ t('blueprintTerms.onFailure.continue') }}</option>
                      <option value="stop">{{ t('blueprintTerms.onFailure.stop') }}</option>
                    </select>
                  </label>
                  <p
                    id="bp-on-failure-hint"
                    class="hint"
                  >
                    {{ t('blueprintEditor.onFailureHint') }}
                  </p>
                </div>
              </section>
              <div
                v-if="settingError"
                class="rg-notice tone-red"
                role="alert"
                data-testid="settings-notice"
              >
                <AppIcon
                  name="warn"
                  :size="16"
                /><span>{{ settingError }}</span>
              </div>
            </template>
          </div>
        </NDrawerContent>
      </NDrawer>

      <NDrawer
        v-model:show="historyOpen"
        width="min(340px, 100vw)"
        placement="right"
        :auto-focus="false"
      >
        <NDrawerContent
          :title="t('blueprintEditor.history')"
          closable
        >
          <ol
            class="bp-history"
            data-testid="history"
          >
            <li
              v-for="v in versions.items.value"
              :key="v.version"
              :data-testid="`version-${v.version}`"
            >
              <div class="bp-history-main">
                <span class="mono bp-history-v">v{{ v.version }}</span>
                <span
                  v-if="v.version === detail.current_version"
                  class="badge compact tone-good"
                >{{ t('blueprintEditor.historyCurrent') }}</span>
                <span class="bp-history-who">{{ rootName(v.saved_by) }}</span>
                <span class="mono muted bp-history-time">{{ dateTime(v.saved_at) }}</span>
              </div>
              <div class="bp-history-actions">
                <NButton
                  size="tiny"
                  class="rg-subtle"
                  :loading="viewLoading === v.version"
                  :disabled="viewLoading !== null"
                  :data-testid="`view-${v.version}`"
                  @click="view(v.version)"
                >
                  <AppIcon
                    name="eye"
                    :size="12"
                  />{{ t('blueprintEditor.view') }}
                </NButton>
                <NButton
                  v-if="canManage && v.version !== detail.current_version"
                  size="tiny"
                  :data-testid="`restore-${v.version}`"
                  @click="askRestore(v.version)"
                >
                  {{ t('blueprintEditor.restore') }}
                </NButton>
              </div>
              <p
                v-if="viewError?.version === v.version"
                class="bp-history-error"
                role="alert"
                :data-testid="`view-error-${v.version}`"
              >
                {{ viewError.text }}
              </p>
            </li>
            <li
              v-if="versions.done.value && !versions.items.value.length"
              class="muted"
            >
              {{ t('blueprintEditor.historyEmpty') }}
            </li>
          </ol>
          <div
            v-if="versions.error.value"
            class="rg-notice tone-red"
            role="alert"
          >
            <AppIcon
              name="warn"
              :size="16"
            /><span>{{ t('common.loadFailed') }}</span>
            <NButton
              size="small"
              @click="versions.retry()"
            >
              {{ t('common.retry') }}
            </NButton>
          </div>
          <div
            v-else-if="!versions.done.value"
            ref="versionsSentinel"
            class="rg-more"
          >
            <template v-if="versions.loading.value">
              <NSpin size="small" />{{ t('common.loading') }}
            </template>
            <NButton
              v-else
              size="small"
              class="rg-subtle"
              @click="versions.loadMore()"
            >
              {{ t('common.loadMore') }}
            </NButton>
          </div>
        </NDrawerContent>
      </NDrawer>

      <DialogShell
        v-model:show="shortcutsOpen"
        :title="t('blueprintEditor.edit.shortcuts')"
        width="min(460px, calc(100vw - 30px))"
      >
        <dl
          class="bp-keys"
          data-testid="shortcuts"
        >
          <template
            v-for="k in SHORTCUTS"
            :key="k"
          >
            <dt>
              <kbd
                v-for="(part, i) in t(`blueprintEditor.keys.${k}.keys`).split(' + ')"
                :key="i"
              >{{ part }}</kbd>
            </dt>
            <dd>{{ t(`blueprintEditor.keys.${k}.does`) }}</dd>
          </template>
        </dl>
      </DialogShell>
    </template>
  </div>
</template>

<style scoped>
.bp-import-progress {
  overflow-wrap: anywhere;
}
.bp-import-steps {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  margin: 8px 0 0;
  padding: 0;
  list-style: none;
}
.bp-import-steps li {
  width: 18px;
  height: 5px;
  border-radius: 3px;
  background: var(--edge);
}
.bp-import-steps li.created {
  background: var(--good);
}
.bp-import-steps li.skipped {
  background: color-mix(in srgb, var(--muted) 45%, var(--edge));
}
.bp-import-steps li.current {
  width: 30px;
  background: var(--accent);
}
.bp-import-name {
  max-width: 360px;
  margin-top: 10px;
}
.bp-send-hint {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 320px;
  color: var(--warning);
  font-size: 12px;
  line-height: 1.35;
}
.bp-send-hint .icon {
  flex: none;
}
.bp-pending {
  gap: 10px;
  background: color-mix(in srgb, var(--warning) 8%, var(--surface));
  box-shadow: inset 3px 0 var(--warning);
}
.bp-pending-text {
  display: flex;
  gap: 8px;
  margin: 0;
  color: var(--ink);
  font-size: 12px;
  line-height: 1.5;
}
.bp-pending-text .icon {
  flex: none;
  margin-top: 2px;
  color: var(--warning);
}
.bp-pending-who {
  color: var(--soft);
}
.bp-pending-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding-left: 22px;
}
</style>
