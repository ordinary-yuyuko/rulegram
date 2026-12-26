<script setup lang="ts">
import { computed, markRaw, onBeforeUnmount, provide, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Background, VueFlow, type Connection, type ConnectionState, type FinalConnectionState, type OnConnectStartParams, type VueFlowInstance } from '@xyflow/vue'
import '@xyflow/vue/style.css'
import AppIcon from '../components/AppIcon.vue'
import ArcaneSigil from '../components/ArcaneSigil.vue'
import { usePrefsStore } from '../stores/prefs'
import ConnectionWatch from './ConnectionWatch.vue'
import ExecEdge from './ExecEdge.vue'
import { canvasKey, useCanvasHost, type CanvasPort, type CanvasPorts, type DragState, type NodeWalk, type PortLink } from './context'
import {
  connectionProblem,
  DROP_TYPE,
  nodeHeight,
  NODE_WIDTH,
  type CanvasEdge,
  type ConnectionLike,
  type ConnectionProblem,
  type CanvasNode,
  type NodeKind,
} from './flow'
import { EMPTY_PORTS, isExec, type NodePorts, type PortLookup, type PortTable } from './ports'
import { nodeTypes } from './nodes'

const props = defineProps<{
  readonly?: boolean
  ports: PortLookup
  kindPorts?: (kind: NodeKind) => NodePorts
  typeGroups?: PortTable['typeGroups']
  edgeErrors?: Set<string>
  edgeWarnings?: Map<string, string>
  walkedEdges?: Set<string>
  walkedNodes?: Map<string, NodeWalk>
  label?: string
  highlight?: string | null
  cover?: () => number
}>()
const emit = defineEmits<{
  connect: [conn: Connection]
  select: [sel: { node: string | null; edge: string | null }]
  dropKind: [kind: NodeKind, position: { x: number; y: number }]
  dragEnd: []
}>()
const MIN_ZOOM = 0.28
const edgeTypes = { default: markRaw(ExecEdge) }
const MAX_ZOOM = 1.65
// @xyflow/system 1.x 把数字 padding 当像素（0.2 会被取整成 0），不是比例
const FIT = { maxZoom: 1, padding: 28 }

const nodes = defineModel<CanvasNode[]>('nodes', { required: true })
const edges = defineModel<CanvasEdge[]>('edges', { required: true })
const i18n = useI18n()
const { t } = i18n
const te = (key: string) => i18n.te(key)
const prefs = usePrefsStore()
const root = ref<HTMLElement | null>(null)
const instance = ref<VueFlowInstance | null>(null)
const zoom = ref(1)

const dotSize = computed(() => (prefs.effectiveTheme === 'light' ? 0.75 : 1))

const ariaLabels = computed(() => ({
  'node.a11yDescription.default': t('blueprintEditor.flow.nodeA11yDescription'),
  'node.a11yDescription.keyboardDisabled': t('blueprintEditor.flow.nodeKeyboardDisabled'),
  'node.a11yDescription.ariaLiveMessage': ({ x, y }: { x: number; y: number }) => t('blueprintEditor.flow.a11yMoved', { x: Math.round(x), y: Math.round(y) }),
  'edge.a11yDescription.default': t('blueprintEditor.flow.edgeA11yDescription'),
  'controls.ariaLabel': t('blueprintEditor.flow.controls'),
  'controls.zoomIn.ariaLabel': t('blueprintEditor.zoomIn'),
  'controls.zoomOut.ariaLabel': t('blueprintEditor.zoomOut'),
  'controls.fitView.ariaLabel': t('blueprintEditor.fit'),
  'controls.interactive.ariaLabel': t('blueprintEditor.flow.interactive'),
  'minimap.ariaLabel': t('blueprintEditor.flow.minimap'),
  'handle.ariaLabel': t('blueprintEditor.flow.handle'),
}))

const ANNOUNCE_MS = 600
const spoken = ref('')
let announceTimer: ReturnType<typeof setTimeout> | undefined
watch(zoom, (z) => {
  clearTimeout(announceTimer)
  announceTimer = setTimeout(() => (spoken.value = t('blueprintEditor.flow.zoomed', { n: Math.round(z * 100) })), ANNOUNCE_MS)
})
onBeforeUnmount(() => { clearTimeout(announceTimer); })

watch(
  [nodes, () => props.highlight],
  () => {
    const want = (n: CanvasNode) => (n.id === props.highlight ? 'bp-highlight' : undefined)
    if (nodes.value.every((n) => n.class === want(n))) return
    nodes.value = nodes.value.map((n) => ({ ...n, class: want(n) }))
  },
  { immediate: true },
)

const sourcePort = (e: CanvasEdge) => props.ports(e.source)?.outputs.find((p) => p.name === e.sourceHandle)
const targetPort = (e: CanvasEdge) => props.ports(e.target)?.inputs.find((p) => p.name === e.targetHandle)

const strays = computed(() => {
  const m = new Map<string, CanvasPorts>()
  const add = (id: string, side: keyof CanvasPorts, port: CanvasPort) => {
    if (!props.ports(id)) return
    let entry = m.get(id)
    if (!entry) m.set(id, (entry = { inputs: [], outputs: [] }))
    if (!entry[side].some((p) => p.name === port.name)) entry[side].push(port)
  }
  for (const e of edges.value) {
    const out = sourcePort(e)
    const inp = targetPort(e)
    const known = out ?? inp
    const exec = !!known && isExec(known)
    if (!out && e.sourceHandle) add(e.source, 'outputs', { name: e.sourceHandle, kind: exec ? 'exec_out' : 'var', stray: true })
    if (!inp && e.targetHandle) add(e.target, 'inputs', { name: e.targetHandle, kind: exec ? 'exec_in' : 'data_in', type: out?.type, stray: true })
  }
  return m
})

function canvasPorts(id: string): CanvasPorts {
  const base = props.ports(id) ?? EMPTY_PORTS
  const extra = strays.value.get(id)
  return extra ? { inputs: [...base.inputs, ...extra.inputs], outputs: [...base.outputs, ...extra.outputs] } : base
}

const links = computed(() => {
  const m = new Map<string, PortLink>()
  for (const e of edges.value) {
    const link = { type: sourcePort(e)?.type }
    m.set(`out:${e.source}:${e.sourceHandle ?? ''}`, link)
    m.set(`in:${e.target}:${e.targetHandle ?? ''}`, link)
  }
  return m
})

type Drag = { node: string; port: string; fromInput: boolean }
type Hint = { x: number; y: number; text: string; dropped: boolean }

const HINT_MS = 2400
const drag = ref<Drag | null>(null)
const hint = ref<Hint | null>(null)
let hintTimer: ReturnType<typeof setTimeout> | undefined

function connOf(d: Drag, node: string, port: string): ConnectionLike {
  return d.fromInput
    ? { source: node, sourceHandle: port, target: d.node, targetHandle: d.port }
    : { source: d.node, sourceHandle: d.port, target: node, targetHandle: port }
}

function problem(c: ConnectionLike) {
  return connectionProblem(c, edges.value, canvasPorts, props.typeGroups ?? {}, { replace: true })
}

const dragStates = computed(() => {
  const d = drag.value
  if (!d) return null
  const m = new Map<string, DragState>()
  for (const n of nodes.value) {
    const p = canvasPorts(n.id)
    for (const port of d.fromInput ? p.outputs : p.inputs) m.set(`${n.id}:${port.name}`, problem(connOf(d, n.id, port.name)) ? 'blocked' : 'ok')
  }
  return m
})

function dragState(id: string, port: string, input: boolean): DragState | null {
  const d = drag.value
  if (!d) return null
  if (id === d.node && port === d.port && input === d.fromInput) return 'from'
  if (input === d.fromInput) return 'blocked'
  return dragStates.value?.get(`${id}:${port}`) ?? 'blocked'
}

const typeLabel = (type: string | undefined) => (type && te(`blueprintTerms.type.${type}`) ? t(`blueprintTerms.type.${type}`) : (type ?? ''))

function wantLabel(type: string | undefined) {
  const members = (type ? props.typeGroups?.[type] : undefined) ?? []
  if (!members.length) return typeLabel(type)
  return t('blueprintEditor.connect.typeGroup', { name: typeLabel(type), members: members.map(typeLabel).join(t('blueprintEditor.connect.typeSep')) })
}

function reasonText(p: ConnectionProblem) {
  return t(`blueprintEditor.connect.${p.code}`, { ref: p.ref ?? '', want: wantLabel(p.want), have: typeLabel(p.have) })
}

function setHint(next: Hint | null) {
  clearTimeout(hintTimer)
  hint.value = next
  if (next?.dropped) hintTimer = setTimeout(() => (hint.value = null), HINT_MS)
}

function onConnectStart(e: OnConnectStartParams) {
  if (props.readonly || !e.nodeId || !e.handleId) return
  drag.value = { node: e.nodeId, port: e.handleId, fromInput: e.handleType === 'target' }
  setHint(null)
}

function onConnection(s: ConnectionState) {
  const d = drag.value
  if (!s.inProgress || !d) {
    if (!hint.value?.dropped) setHint(null)
    return
  }
  const to = s.toHandle
  const p = to?.id && !(to.nodeId === d.node && to.id === d.port) ? problem(connOf(d, to.nodeId, to.id)) : null
  setHint(p ? { x: s.pointer.x, y: s.pointer.y, text: reasonText(p), dropped: false } : null)
}

function pointOf(event: MouseEvent | TouchEvent) {
  const touch = 'changedTouches' in event ? event.changedTouches[0] : undefined
  const r = root.value?.getBoundingClientRect()
  const x = touch ? touch.clientX : (event as MouseEvent).clientX
  const y = touch ? touch.clientY : (event as MouseEvent).clientY
  return { x: x - (r?.left ?? 0), y: y - (r?.top ?? 0) }
}

function onConnectEnd(e: { event: MouseEvent | TouchEvent; connectionState: FinalConnectionState }) {
  const d = drag.value
  drag.value = null
  const to = e.connectionState.toHandle
  const p = d && to?.id && !e.connectionState.isValid ? problem(connOf(d, to.nodeId, to.id)) : null
  setHint(p ? { ...pointOf(e.event), text: reasonText(p), dropped: true } : null)
}

onBeforeUnmount(() => { clearTimeout(hintTimer); })

provide(canvasKey, {
  ...useCanvasHost(),
  ports: canvasPorts,
  isValidConnection: validate,
  dragState,
  link: (id, port, input) => links.value.get(`${input ? 'in' : 'out'}:${id}:${port}`),
  readonly: () => props.readonly,
  walk: (id) => (props.walkedNodes ? (props.walkedNodes.get(id) ?? 'dim') : null),
})

function edgeClass(e: CanvasEdge) {
  const out = sourcePort(e)
  const inp = targetPort(e)
  const known = out ?? inp
  const exec = !known || isExec(known)
  const line = exec ? `exec${e.sourceHandle === 'no' ? ' branch-no' : ''}` : `data bp-type-${out?.type ?? inp?.type}`
  const trail = exec && props.walkedEdges ? (props.walkedEdges.has(e.id) ? ' walked' : ' dim') : ''
  const error = !out || !inp || !!out.stray || !!inp.stray || props.edgeErrors?.has(e.id)
  const warning = !error && props.edgeWarnings?.has(e.id)
  return `bp-edge ${line}${error ? ' has-error' : warning ? ' has-warning' : ''}${trail}`
}

const edgeHint = ref<{ x: number; y: number; text: string } | null>(null)

function onEdgeHover(e: { event: MouseEvent | TouchEvent; edge: { id: string } }) {
  const text = props.edgeWarnings?.get(e.edge.id)
  edgeHint.value = text && !props.edgeErrors?.has(e.edge.id) ? { ...pointOf(e.event), text } : null
}

function sizeOf(id: string): { width: number; height: number } {
  const m = instance.value?.getInternalNode(id)?.measured
  if (m?.width && m.height) return { width: m.width, height: m.height }
  const description = nodes.value.find((n) => n.id === id)?.data.description
  return { width: NODE_WIDTH, height: nodeHeight(props.ports(id) ?? EMPTY_PORTS, description) }
}

function newHeight(kind: NodeKind | undefined): number {
  return nodeHeight(kind && props.kindPorts ? props.kindPorts(kind) : EMPTY_PORTS)
}

watch(
  [edges, () => props.ports, () => props.edgeErrors, () => props.edgeWarnings, () => props.walkedEdges],
  () => {
    if (edges.value.every((e) => e.class === edgeClass(e))) return
    edges.value = edges.value.map((e) => ({ ...e, class: edgeClass(e) }))
  },
  { immediate: true },
)

function validate(c: ConnectionLike) {
  return problem(c) === null
}

function onInit(vf: VueFlowInstance) {
  instance.value = vf
  void vf.fitView(FIT).then(() => (zoom.value = vf.getViewport().zoom))
}

function onSelection(e: { nodes: CanvasNode[]; edges: CanvasEdge[] }) {
  emit('select', { node: e.nodes.length === 1 ? e.nodes[0].id : null, edge: e.nodes.length ? null : (e.edges[0]?.id ?? null) })
}

type Marquee = { x0: number; y0: number; x1: number; y1: number; active: boolean }

const MARQUEE_THRESHOLD = 4
const marquee = ref<Marquee | null>(null)

const marqueeStyle = computed(() => {
  const m = marquee.value
  if (!m?.active) return null
  return {
    left: `${Math.min(m.x0, m.x1)}px`,
    top: `${Math.min(m.y0, m.y1)}px`,
    width: `${Math.abs(m.x1 - m.x0)}px`,
    height: `${Math.abs(m.y1 - m.y0)}px`,
  }
})

function onPanePointerDown(e: PointerEvent) {
  if (props.readonly || e.button !== 2 || !instance.value) return
  const target = e.target as Element | null
  if (!target?.closest('.vue-flow__pane') || target.closest('.vue-flow__node')) return
  const p = pointOf(e)
  marquee.value = { x0: p.x, y0: p.y, x1: p.x, y1: p.y, active: false }
  window.addEventListener('pointermove', onMarqueeMove)
  window.addEventListener('pointerup', onMarqueeEnd)
  window.addEventListener('pointercancel', stopMarquee)
}

function onMarqueeMove(e: PointerEvent) {
  const m = marquee.value
  if (!m) return
  const p = pointOf(e)
  const active = m.active || Math.hypot(p.x - m.x0, p.y - m.y0) > MARQUEE_THRESHOLD
  marquee.value = { ...m, x1: p.x, y1: p.y, active }
}

function onMarqueeEnd() {
  const m = marquee.value
  stopMarquee()
  const vf = instance.value
  const r = root.value?.getBoundingClientRect()
  if (!m?.active || !vf || !r) return
  const a = vf.screenToFlowPosition({ x: r.left + Math.min(m.x0, m.x1), y: r.top + Math.min(m.y0, m.y1) })
  const b = vf.screenToFlowPosition({ x: r.left + Math.max(m.x0, m.x1), y: r.top + Math.max(m.y0, m.y1) })
  const picked = new Set(
    nodes.value
      .filter((n) => {
        const s = sizeOf(n.id)
        return n.position.x < b.x && n.position.x + s.width > a.x && n.position.y < b.y && n.position.y + s.height > a.y
      })
      .map((n) => n.id),
  )
  nodes.value = nodes.value.map((n) => (!!n.selected === picked.has(n.id) ? n : { ...n, selected: picked.has(n.id) }))
  if (edges.value.some((x) => x.selected)) edges.value = edges.value.map((x) => (x.selected ? { ...x, selected: false } : x))
  emit('select', { node: picked.size === 1 ? [...picked][0] : null, edge: null })
}

function stopMarquee() {
  marquee.value = null
  window.removeEventListener('pointermove', onMarqueeMove)
  window.removeEventListener('pointerup', onMarqueeEnd)
  window.removeEventListener('pointercancel', stopMarquee)
}

function onContextMenu(e: MouseEvent) {
  const target = e.target as Element | null
  if (!props.readonly && target?.closest('.vue-flow__pane') && !target.closest('.vue-flow__node')) e.preventDefault()
}

onBeforeUnmount(stopMarquee)

function onDragOver(e: DragEvent) {
  if (props.readonly || !e.dataTransfer?.types.includes(DROP_TYPE)) return
  e.preventDefault()
  e.dataTransfer.dropEffect = 'copy'
}

function onDrop(e: DragEvent) {
  const kind = e.dataTransfer?.getData(DROP_TYPE) as NodeKind | ''
  if (props.readonly || !kind || !instance.value) return
  e.preventDefault()
  const p = instance.value.screenToFlowPosition({ x: e.clientX, y: e.clientY })
  emit('dropKind', kind, { x: Math.round(p.x - NODE_WIDTH / 2), y: Math.round(p.y - newHeight(kind) / 2) })
}

function centerPosition(kind?: NodeKind): { x: number; y: number } {
  const vf = instance.value
  const el = root.value
  if (!vf || !el) return { x: 0, y: 0 }
  const r = el.getBoundingClientRect()
  const p = vf.screenToFlowPosition({ x: r.left + r.width / 2, y: r.top + r.height / 2 })
  return { x: Math.round(p.x - NODE_WIDTH / 2), y: Math.round(p.y - newHeight(kind) / 2) }
}

async function zoomBy(factor: number) {
  const vf = instance.value
  if (!vf) return
  const next = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, vf.getViewport().zoom * factor))
  await vf.zoomTo(next)
  zoom.value = vf.getViewport().zoom
}

async function fit() {
  const vf = instance.value
  const el = root.value
  if (!vf) return
  const cover = props.cover?.() ?? 0
  if (!cover || !el || !nodes.value.length) {
    await vf.fitView(FIT)
    zoom.value = vf.getViewport().zoom
    return
  }
  const { width, height } = el.getBoundingClientRect()
  const boxes = nodes.value.map((n) => ({ ...n.position, ...sizeOf(n.id) }))
  const x0 = Math.min(...boxes.map((b) => b.x))
  const y0 = Math.min(...boxes.map((b) => b.y))
  const x1 = Math.max(...boxes.map((b) => b.x + b.width))
  const y1 = Math.max(...boxes.map((b) => b.y + b.height))
  const room = Math.max(width - cover, width / 3) - 2 * FIT.padding
  const z = Math.min(FIT.maxZoom, MAX_ZOOM, Math.max(MIN_ZOOM, Math.min(room / (x1 - x0 || 1), (height - 2 * FIT.padding) / (y1 - y0 || 1))))
  await vf.setViewport({ x: FIT.padding + (room - (x1 - x0) * z) / 2 - x0 * z, y: (height - (y1 - y0) * z) / 2 - y0 * z, zoom: z })
  zoom.value = z
}

function reveal(id: string) {
  const vf = instance.value
  const n = nodes.value.find((x) => x.id === id)
  if (!vf || !n) return
  const size = sizeOf(id)
  void vf.setCenter(n.position.x + size.width / 2, n.position.y + size.height / 2, { zoom: vf.getViewport().zoom })
}

function keepVisible(id: string, coverRight = 0) {
  const vf = instance.value
  const el = root.value
  const n = nodes.value.find((x) => x.id === id)
  if (!vf || !el || !n) return
  const { x, y, zoom: z } = vf.getViewport()
  const { width, height } = el.getBoundingClientRect()
  const margin = 24
  const size = sizeOf(id)
  const w = size.width * z
  const h = size.height * z
  const right = Math.max(width - coverRight, w + 2 * margin)
  const left = n.position.x * z + x
  const top = n.position.y * z + y
  const dx = left < margin ? margin - left : left + w > right - margin ? right - margin - (left + w) : 0
  const dy = top < margin ? margin - top : top + h > height - margin ? height - margin - (top + h) : 0
  if (!dx && !dy) return
  const still = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  void vf.setViewport({ x: x + dx, y: y + dy, zoom: z }, { duration: still ? 0 : 220 })
}

defineExpose({ fit, reveal, keepVisible, centerPosition })
</script>

<template>
  <div
    ref="root"
    class="bp-canvas"
    :aria-label="t('blueprintEditor.canvas')"
    role="region"
    tabindex="-1"
    @dragover="onDragOver"
    @drop="onDrop"
    @pointerdown="onPanePointerDown"
    @contextmenu="onContextMenu"
  >
    <ArcaneSigil class="bp-sigil" />
    <VueFlow
      v-model:nodes="nodes"
      v-model:edges="edges"
      :node-types="nodeTypes"
      :edge-types="edgeTypes"
      :nodes-draggable="!readonly"
      :nodes-connectable="!readonly"
      elements-selectable
      :edges-reconnectable="false"
      :delete-key-code="readonly ? null : ['Backspace', 'Delete']"
      snap-to-grid
      :snap-grid="[4, 4]"
      :min-zoom="MIN_ZOOM"
      :max-zoom="MAX_ZOOM"
      :zoom-on-double-click="false"
      :aria-label-config="ariaLabels"
      attribution-position="top-right"
      @init="onInit"
      @connect="(c) => emit('connect', c)"
      @connect-start="onConnectStart"
      @connect-end="onConnectEnd"
      @node-drag-stop="emit('dragEnd')"
      @selection-change="onSelection"
      @edge-mouse-enter="onEdgeHover"
      @edge-mouse-move="onEdgeHover"
      @edge-mouse-leave="edgeHint = null"
      @viewport-change="(v) => (zoom = v.zoom)"
    >
      <Background
        variant="dots"
        :gap="17"
        :size="dotSize"
        :offset="[2, 2]"
        color="var(--grid)"
      />
      <ConnectionWatch @change="onConnection" />
    </VueFlow>
    <div
      v-if="marqueeStyle"
      class="bp-marquee"
      :style="marqueeStyle"
      data-testid="marquee"
    />
    <div
      v-if="hint"
      class="bp-connect-hint"
      :class="{ dropped: hint.dropped }"
      role="status"
      :style="{ left: `${hint.x + 14}px`, top: `${hint.y + 16}px` }"
      data-testid="connect-hint"
    >
      <AppIcon
        name="cross"
        :size="11"
      />{{ hint.text }}
    </div>
    <div
      v-if="edgeHint && !hint"
      class="bp-connect-hint bp-edge-hint"
      role="tooltip"
      :style="{ left: `${edgeHint.x + 14}px`, top: `${edgeHint.y + 16}px` }"
      data-testid="edge-hint"
    >
      <AppIcon
        name="warn"
        :size="11"
      />{{ edgeHint.text }}
    </div>
    <div class="bp-canvas-label mono">
      <AppIcon
        name="blueprint"
        :size="12"
      />
      <span>{{ label }}</span>
    </div>
    <div
      class="bp-canvas-counts mono"
      data-testid="canvas-counts"
    >
      {{ t('blueprintEditor.counts', { nodes: nodes.length, edges: edges.length }) }}
    </div>
    <span
      class="sr-only"
      aria-live="polite"
      data-testid="zoom-spoken"
    >{{ spoken }}</span>
    <div
      class="bp-zoom"
      role="group"
      :aria-label="t('blueprintEditor.flow.zoomGroup')"
    >
      <button
        type="button"
        :aria-label="t('blueprintEditor.zoomOut')"
        :title="t('blueprintEditor.zoomOut')"
        @click="zoomBy(1 / 1.2)"
      >
        <AppIcon
          name="minus"
          :size="12"
        />
      </button>
      <span
        class="bp-zoom-value mono"
        aria-hidden="true"
      >{{ Math.round(zoom * 100) }}%</span>
      <button
        type="button"
        :aria-label="t('blueprintEditor.zoomIn')"
        :title="t('blueprintEditor.zoomIn')"
        @click="zoomBy(1.2)"
      >
        <AppIcon
          name="plus"
          :size="12"
        />
      </button>
      <button
        type="button"
        :aria-label="t('blueprintEditor.fit')"
        :title="t('blueprintEditor.fit')"
        @click="fit"
      >
        <AppIcon
          name="fit"
          :size="12"
        />
      </button>
    </div>
  </div>
</template>

<style scoped>
.bp-canvas {
  position: relative;
  min-width: 0;
  min-height: 0;
  height: 100%;
  background: radial-gradient(ellipse 70% 60% at 42% 42%, var(--canvas-from), var(--canvas) 78%);
  --xy-edge-stroke: var(--edge-strong);
  --xy-edge-stroke-width: 2;
  --xy-edge-stroke-selected: var(--ink);
  --xy-connectionline-stroke: var(--accent);
  --xy-connectionline-stroke-width: 2;
  --xy-selection-background-color: color-mix(in srgb, var(--accent) 8%, transparent);
  --xy-selection-border: 1px dotted var(--accent);
  --xy-attribution-background-color: transparent;
  --bp-exec-glow: 45%;
}
:root[data-theme='light'] .bp-canvas {
  --bp-exec-glow: 30%;
  background: var(--paper-grain), linear-gradient(var(--canvas-from), var(--canvas));
}
.bp-sigil {
  position: absolute;
  left: 38%;
  top: 50%;
  width: 620px;
  height: 620px;
  margin: -310px 0 0 -310px;
  color: var(--accent);
  opacity: 0.085;
  pointer-events: none;
  z-index: 0;
}
:root[data-theme='light'] .bp-sigil {
  opacity: 0.13;
}
.bp-canvas :deep(.vue-flow) {
  --xy-background-color: transparent;
  color-scheme: inherit;
}
.bp-canvas :deep(.vue-flow__node) {
  border: 0;
  padding: 0;
  background: transparent;
  box-shadow: none;
}
.bp-canvas:focus {
  outline: none;
}
.bp-canvas :deep(.vue-flow__node.bp-highlight .bp-node) {
  box-shadow:
    var(--node-shadow),
    0 0 0 3px color-mix(in srgb, var(--accent) 45%, transparent);
}
.bp-canvas :deep(.vue-flow__node:focus-visible) {
  outline: 2px solid var(--accent);
  outline-offset: 3px;
  border-radius: 4px;
}
.bp-canvas :deep(.vue-flow__attribution) {
  color: var(--muted);
  font-size: 9px;
}
.bp-canvas :deep(.vue-flow__attribution a) {
  color: var(--muted);
}
.bp-canvas :deep(.bp-edge .vue-flow__edge-path) {
  stroke-width: 2;
  fill: none;
}
.bp-canvas :deep(.bp-type-message),
.bp-canvas :deep(.bp-type-event) {
  --type: var(--accent);
}
.bp-canvas :deep(.bp-type-member_join) {
  --type: var(--good);
}
.bp-canvas :deep(.bp-type-participant) {
  --type: var(--warning);
}
.bp-canvas :deep(.bp-type-join_request) {
  --type: var(--violet);
}
.bp-canvas :deep(.bp-type-decision) {
  --type: var(--coral);
}
.bp-canvas :deep(.bp-type-kv) {
  --type: var(--kv);
}
.bp-canvas :deep(.bp-edge.exec .vue-flow__edge-path) {
  stroke: var(--accent);
  filter: drop-shadow(0 0 3px color-mix(in srgb, var(--accent) var(--bp-exec-glow), transparent));
}
.bp-canvas :deep(.bp-edge-rune) {
  fill: var(--canvas);
  stroke: var(--accent);
  stroke-width: 1.3;
  pointer-events: none;
}
.bp-canvas :deep(.bp-edge.data .bp-edge-rune) {
  display: none;
}
.bp-canvas :deep(.bp-edge.has-error .bp-edge-rune) {
  stroke: var(--red);
}
.bp-canvas :deep(.bp-edge.dim .bp-edge-rune) {
  stroke: var(--edge-strong);
  opacity: 0.55;
}
.bp-canvas :deep(.bp-edge.exec.branch-no .vue-flow__edge-path) {
  stroke-dasharray: 4 4;
}
.bp-canvas :deep(.bp-edge.data .vue-flow__edge-path) {
  stroke: var(--type, var(--edge-strong));
}
.bp-canvas :deep(.bp-edge.has-error .vue-flow__edge-path) {
  stroke: var(--red);
  stroke-dasharray: 4 4;
  stroke-opacity: 1;
  filter: none;
}
.bp-canvas :deep(.bp-edge.has-warning .vue-flow__edge-path) {
  stroke: var(--warning);
  stroke-dasharray: 1 5;
  stroke-linecap: round;
  stroke-width: 2.6;
  filter: drop-shadow(0 0 2px color-mix(in srgb, var(--warning) 45%, transparent));
}
.bp-canvas :deep(.bp-edge.dim .vue-flow__edge-path) {
  stroke: var(--edge-strong);
  stroke-opacity: 0.55;
  stroke-dasharray: 3 4;
  filter: none;
}
.bp-canvas :deep(.bp-edge.walked .vue-flow__edge-path) {
  stroke-width: 2.6;
}
.bp-canvas :deep(.vue-flow__node.trace-dim),
.bp-canvas :deep(.bp-node.trace-dim) {
  opacity: 0.42;
  filter: saturate(0.4);
}
.bp-canvas :deep(.vue-flow__node[data-step]::before),
.bp-canvas :deep(.bp-node[data-step]::before) {
  content: attr(data-step);
  position: absolute;
  z-index: 1;
  top: -9px;
  left: -9px;
  display: grid;
  place-items: center;
  min-width: 19px;
  height: 19px;
  padding: 0 4px;
  border: 2px solid var(--canvas);
  border-radius: 10px;
  background: var(--ink);
  color: var(--surface);
  font: 700 10px / 1 var(--mono);
}
.bp-canvas :deep(.vue-flow__node.trace-failed[data-step]::before),
.bp-canvas :deep(.bp-node.trace-failed[data-step]::before) {
  background: var(--red);
}
.bp-canvas :deep(.vue-flow__node.trace-failed .bp-node),
.bp-canvas :deep(.bp-node.trace-failed) {
  border-color: var(--red);
  box-shadow:
    var(--node-shadow),
    0 0 0 2px color-mix(in srgb, var(--red) 24%, transparent);
}
.bp-canvas :deep(.bp-edge.selected .vue-flow__edge-path) {
  stroke-width: 3;
  filter: drop-shadow(0 0 3px color-mix(in srgb, var(--ink) 40%, transparent));
}
.bp-marquee {
  position: absolute;
  z-index: 5;
  border: var(--xy-selection-border);
  background: var(--xy-selection-background-color);
  pointer-events: none;
}
.bp-connect-hint {
  position: absolute;
  z-index: 6;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: min(320px, calc(100% - 24px));
  padding: 5px 9px;
  border: 1px solid color-mix(in srgb, var(--red) 55%, var(--edge));
  border-radius: 4px;
  background: color-mix(in srgb, var(--red) 9%, var(--surface));
  box-shadow: var(--node-shadow);
  color: var(--red);
  font-size: 11px;
  font-weight: 600;
  line-height: 1.35;
  pointer-events: none;
}
.bp-edge-hint {
  border-color: color-mix(in srgb, var(--warning) 55%, var(--edge));
  background: color-mix(in srgb, var(--warning) 10%, var(--surface));
  color: var(--warning);
}
.bp-connect-hint.dropped {
  animation: bp-hint-out 0.24s ease-out 2.16s forwards;
}
@keyframes bp-hint-out {
  to {
    opacity: 0;
    transform: translateY(-3px);
  }
}
@media (prefers-reduced-motion: reduce) {
  .bp-connect-hint.dropped {
    animation: none;
  }
}
.bp-canvas-label,
.bp-canvas-counts {
  position: absolute;
  z-index: 4;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 7px;
  border: 1px solid var(--edge);
  border-radius: 4px;
  background: color-mix(in srgb, var(--surface) 88%, transparent);
  color: var(--muted);
  font-size: 10px;
  pointer-events: none;
}
.bp-canvas-label {
  top: 10px;
  left: 10px;
  max-width: calc(100% - 140px);
}
.bp-canvas-label span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.bp-canvas-counts {
  bottom: 10px;
  left: 10px;
}
.bp-zoom {
  position: absolute;
  z-index: 4;
  right: calc(10px + var(--bp-cover-right, 0px));
  bottom: 10px;
  display: flex;
  align-items: center;
  border: 1px solid var(--edge-strong);
  border-radius: 4px;
  background: var(--surface);
  overflow: hidden;
}
.bp-zoom button {
  display: grid;
  place-items: center;
  width: 26px;
  height: 25px;
  padding: 0;
  border: 0;
  border-left: 1px solid var(--edge);
  background: transparent;
  color: var(--soft);
  cursor: pointer;
  transition: background-color 0.16s;
}
.bp-zoom button:first-child {
  border-left: 0;
}
.bp-zoom button:hover {
  background: var(--hover);
  color: var(--ink);
}
.bp-zoom button:focus-visible {
  outline-offset: -2px;
}
.bp-zoom-value {
  min-width: 42px;
  border-left: 1px solid var(--edge);
  color: var(--soft);
  font-size: 10px;
  line-height: 25px;
  text-align: center;
}
</style>
