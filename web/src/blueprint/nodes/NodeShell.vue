<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Handle, Position } from '@xyflow/vue'
import AppIcon from '../../components/AppIcon.vue'
import { CATEGORY, ICON, useCanvas, type CanvasPort } from '../context'
import { NODE_DESCRIPTION, PORT_ROW, type NodeKind } from '../flow'
import { UNCONNECTED } from '../issues'
import { isExec } from '../ports'
import { useIssueText } from '../text'

const props = defineProps<{ id: string; kind: NodeKind; name: string; refName?: string; description?: string; selected?: boolean }>()

const UNNAMED_EXEC = ['in', 'out']

const i18n = useI18n()

const { t } = i18n

const te = (key: string) => i18n.te(key)
const canvas = useCanvas()
const issueText = useIssueText()
const ports = computed(() => canvas.ports(props.id))
const hasPorts = computed(() => ports.value.inputs.length + ports.value.outputs.length > 0)
const errors = computed(() => canvas.errorCount(props.id))
const warnings = computed(() => canvas.warningCount(props.id))
const category = computed(() => CATEGORY[props.kind])
const pending = computed(() => !!canvas.pendingSend?.(props.id))
const walk = computed(() => canvas.walk(props.id))
const walkClass = computed(() => {
  const w = walk.value
  if (!w) return null
  if (w === 'dim') return 'trace-dim'
  return w.failed ? 'trace-walked trace-failed' : 'trace-walked'
})

const portKey = (p: string) => `blueprintTerms.port.${p.startsWith('@') ? p.slice(1) : p}`
const translated = (p: string) => te(portKey(p))
const portName = (p: string) => (translated(p) ? t(portKey(p)) : p)
const shownName = (p: CanvasPort) => (p.ref ? p.name : portName(p.name))
const literal = (p: CanvasPort) => !!p.stray || !!p.ref || !translated(p.name)
const typeName = (type: string | undefined) => (type && te(`blueprintTerms.type.${type}`) ? t(`blueprintTerms.type.${type}`) : (type ?? ''))

function optional(p: CanvasPort): boolean {
  return p.kind === 'data_in' && !p.required && !p.stray && !p.ref && !canvas.link(props.id, p.name, true)
}

function label(p: CanvasPort): string | null {
  if (p.stray) return p.name
  return isExec(p) && UNNAMED_EXEC.includes(p.name) ? null : shownName(p)
}

function issueOf(p: CanvasPort) {
  return canvas.portIssues(props.id, p.name)[0]
}

function issueLine(p: CanvasPort): string | null {
  const i = issueOf(p)
  if (!i) return null
  return i.code === UNCONNECTED ? t('blueprintNode.unconnected') : issueText.error(i)
}

function describe(p: CanvasPort): string {
  const base = describePort(p)
  const line = issueLine(p)
  return line ? t('blueprintNode.portIssue', { name: base, issue: line }) : base
}

function describePort(p: CanvasPort): string {
  if (p.stray) return t('blueprintNode.strayPort', { name: p.name })
  if (!isExec(p)) return t('blueprintNode.dataPort', { name: shownName(p), type: typeName(p.type) })
  const name = p.name === 'in' ? t('blueprintNode.execIn') : p.name === 'out' ? t('blueprintNode.execOut') : portName(p.name)
  return t('blueprintNode.execPort', { name })
}

function portClass(p: CanvasPort, input: boolean) {
  const link = canvas.link(props.id, p.name, input)
  const state = { linked: !!link, stray: !!p.stray, 'has-issue': !!issueOf(p), optional: input && optional(p) }
  if (isExec(p)) return ['exec', state]
   
  return ['data', `bp-type-${(input && link?.type) || p.type}`, state]
}

function dragClass(p: CanvasPort, input: boolean) {
  const s = canvas.dragState(props.id, p.name, input)
  return s ? `drag-${s}` : null
}

function connectable(p: CanvasPort, input: boolean) {
  if (p.stray || canvas.readonly()) return false
  return (input ? p.kind === 'data_in' : isExec(p)) ? 'single' : undefined
}
</script>

<template>
  <div
    class="bp-node"
    :class="[`cat-${category}`, walkClass, { selected, 'has-error': errors > 0, 'has-warning': !errors && warnings > 0 }]"
    :data-step="walk && walk !== 'dim' ? walk.step : undefined"
    :data-testid="`node-${id}`"
  >
    <header class="bp-node-head">
      <AppIcon
        :name="ICON[kind]"
        :size="14"
      />
      <span
        class="bp-node-name"
        :title="name"
      >{{ name || t(`blueprintTerms.kind.${kind}`) }}</span>
      <code
        v-if="refName"
        class="bp-node-ref mono"
        :title="refName"
      >{{ refName }}</code>
      <span
        v-if="pending"
        class="bp-node-pending"
        :title="t('sendNodes.badgeTitle')"
        :data-testid="`node-pending-${id}`"
      >
        <AppIcon
          name="clock"
          :size="10"
        />
        <span
          class="bp-node-pending-text"
          aria-hidden="true"
        >{{ t('sendNodes.badge') }}</span>
        <span class="sr-only">{{ t('sendNodes.badgeTitle') }}</span>
      </span>
      <span
        v-if="errors"
        class="bp-node-error"
        :title="t('blueprintEditor.issueErrors', { n: errors })"
        :data-testid="`node-errors-${id}`"
      >
        <svg
          class="bp-node-error-dot"
          viewBox="0 0 14 14"
          aria-hidden="true"
        ><circle
          cx="7"
          cy="7"
          r="7"
        /><path d="M4.75 4.75 9.25 9.25M9.25 4.75 4.75 9.25" /></svg>
        <span
          v-if="errors > 1"
          class="bp-node-error-count mono"
          aria-hidden="true"
        >{{ errors }}</span>
        <span class="sr-only">{{ t('blueprintEditor.issueErrors', { n: errors }) }}</span>
      </span>
      <span
        v-else-if="warnings"
        class="bp-node-mark tone-warning"
        :title="t('blueprintEditor.issueWarnings', { n: warnings })"
        :data-testid="`node-warnings-${id}`"
      >
        <AppIcon
          name="warn"
          :size="10"
        />{{ warnings }}
        <span class="sr-only">{{ t('blueprintEditor.issueWarnings', { n: warnings }) }}</span>
      </span>
    </header>
    <p
      v-if="description"
      class="bp-node-desc"
      :style="{ height: `${NODE_DESCRIPTION}px` }"
      :title="description"
      :data-testid="`node-description-${id}`"
    >
      <span>{{ description }}</span>
    </p>
    <div class="bp-node-body">
      <span class="bp-node-op mono">{{ kind }}</span>
      <div class="bp-node-summary">
        <slot />
      </div>
    </div>
    <div
      v-if="hasPorts"
      class="bp-ports"
      :style="{ gridAutoRows: `${PORT_ROW}px` }"
    >
      <div
        v-for="(p, i) in ports.inputs"
        :key="`in-${p.name}`"
        class="bp-port-cell in"
        :class="dragClass(p, true)"
        :style="{ gridRow: i + 1 }"
      >
        <Handle
          :id="p.name"
          type="target"
          :position="Position.Left"
          :is-connectable="connectable(p, true)"
          :is-valid-connection="canvas.isValidConnection"
          class="bp-port"
          :class="portClass(p, true)"
          :title="describe(p)"
          :aria-label="describe(p)"
        >
          <svg
            v-if="isExec(p)"
            viewBox="0 0 8 10"
            aria-hidden="true"
          ><path d="M1.25 1.25 6.9 5 1.25 8.75Z" /></svg>
        </Handle>
        <span
          v-if="label(p)"
          class="bp-port-label"
          :class="{ mono: literal(p), stray: p.stray, 'has-issue': !!issueOf(p) }"
          :title="label(p) ?? undefined"
        >{{ label(p) }}<span
          v-if="optional(p)"
          class="bp-port-optional"
          :data-testid="`port-optional-${id}-${p.name}`"
        >{{ t('blueprintNode.optional') }}</span></span>
        <span
          v-if="issueOf(p)?.code === UNCONNECTED && !optional(p)"
          class="bp-port-flag"
          :data-testid="`port-unconnected-${id}-${p.name}`"
        >{{ t('blueprintNode.unconnected') }}</span>
      </div>
      <div
        v-for="(p, i) in ports.outputs"
        :key="`out-${p.name}`"
        class="bp-port-cell out"
        :class="dragClass(p, false)"
        :style="{ gridRow: i + 1 }"
      >
        <span
          v-if="label(p)"
          class="bp-port-label"
          :class="{ mono: literal(p), stray: p.stray, 'has-issue': !!issueOf(p) }"
          :title="label(p) ?? undefined"
        >{{ label(p) }}</span>
        <Handle
          :id="p.name"
          type="source"
          :position="Position.Right"
          :is-connectable="connectable(p, false)"
          :is-valid-connection="canvas.isValidConnection"
          class="bp-port"
          :class="portClass(p, false)"
          :title="describe(p)"
          :aria-label="describe(p)"
        >
          <svg
            v-if="isExec(p)"
            viewBox="0 0 8 10"
            aria-hidden="true"
          ><path d="M1.25 1.25 6.9 5 1.25 8.75Z" /></svg>
        </Handle>
      </div>
    </div>
  </div>
</template>

<style scoped>
.bp-node {
  --cat: var(--accent);
  position: relative;
  width: max-content;
  min-width: 168px;
  max-width: 280px;
  border: 1px solid color-mix(in srgb, var(--cat) 38%, var(--edge));
  border-radius: 4px;
  background: var(--surface);
  color: var(--ink);
  box-shadow: var(--node-shadow);
  transition: border-color 0.16s, box-shadow 0.16s;
}
.cat-condition {
  --cat: var(--violet);
}
.cat-action {
  --cat: var(--coral);
}
.cat-data {
  --cat: var(--kv);
}
.bp-node:hover {
  border-color: var(--cat);
}
.bp-node.selected {
  border-color: var(--cat);
  box-shadow:
    var(--node-shadow-selected),
    0 0 0 2px color-mix(in srgb, var(--cat) 26%, transparent),
    0 0 22px color-mix(in srgb, var(--cat) 22%, transparent);
}
.bp-node.has-error {
  border-color: var(--red);
}
.bp-node.has-warning {
  border-color: color-mix(in srgb, var(--warning) 70%, var(--edge));
}
.bp-node-head {
  position: relative;
  display: flex;
  align-items: center;
  gap: 6px;
  height: 33px;
  padding: 0 9px;
  border-bottom: 1px solid color-mix(in srgb, var(--cat) 26%, var(--edge));
  border-radius: 3px 3px 0 0;
  background: linear-gradient(180deg, color-mix(in srgb, var(--cat) 20%, var(--surface)), color-mix(in srgb, var(--cat) 10%, var(--surface)));
  color: var(--cat);
  contain: inline-size;
  container-type: inline-size;
}
.bp-node-head::before {
  content: '';
  position: absolute;
  left: 8px;
  right: 8px;
  top: -1px;
  height: 1px;
  background: var(--cat);
  pointer-events: none;
}
.bp-node-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  color: var(--ink);
  font-size: 12px;
  font-weight: 650;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.bp-node-ref {
  flex: none;
  max-width: 64px;
  overflow: hidden;
  color: var(--soft);
  padding: 0 4px;
  border: 1px solid color-mix(in srgb, var(--cat) 30%, var(--edge));
  border-radius: 2px;
  font-size: 10px;
  line-height: 1.5;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.bp-node-mark {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 0 4px;
  border: 1px solid color-mix(in srgb, var(--tone) 40%, var(--edge));
  border-radius: 3px;
  background: color-mix(in srgb, var(--tone) 12%, var(--surface));
  color: var(--tone);
  font: 600 10px / 1.5 var(--mono);
}
.bp-node-pending {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 3px;
  height: 16px;
  padding: 0 5px;
  border: 1px dashed color-mix(in srgb, var(--warning) 60%, var(--edge));
  border-radius: 8px;
  background: color-mix(in srgb, var(--warning) 12%, var(--surface));
  color: var(--warning);
  font-size: 10px;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
}
@container (max-width: 210px) {
  .bp-node-pending-text {
    display: none;
  }
  .bp-node-pending {
    padding: 0 3px;
  }
}
.bp-node-error {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 3px;
  color: var(--red);
}
.bp-node-error-dot {
  display: block;
  width: 14px;
  height: 14px;
}
.bp-node-error-dot circle {
  fill: var(--red);
}
.bp-node-error-dot path {
  fill: none;
  stroke: var(--on-red);
  stroke-width: 1.8;
  stroke-linecap: round;
}
.bp-node-error-count {
  font-size: 10px;
  font-weight: 650;
  line-height: 1;
  font-variant-numeric: tabular-nums;
}
.bp-node-desc {
  box-sizing: border-box;
  margin: 0;
  padding: 5px 9px 0;
  contain: inline-size;
}
.bp-node-desc span {
  display: -webkit-box;
  overflow: hidden;
  padding-left: 6px;
  border-left: 2px solid color-mix(in srgb, var(--cat) 45%, transparent);
  color: var(--soft);
  font-size: 11px;
  line-height: 14px;
  overflow-wrap: anywhere;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  line-clamp: 2;
}
.bp-node-body {
  display: grid;
  padding: 4px 9px 0;
  contain: inline-size;
}
.bp-node-op {
  color: var(--muted);
  font-size: 10px;
  line-height: 13px;
}
.bp-node-summary {
  overflow: hidden;
  color: var(--soft);
  font-size: 11px;
  line-height: 14px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.bp-ports {
  display: grid;
  grid-template-columns: auto auto;
  justify-content: space-between;
  column-gap: 14px;
  padding: 4px 0 6px;
}
.bp-port-cell {
  position: relative;
  display: flex;
  align-items: center;
  min-width: 0;
  transition: opacity 0.12s;
}
.bp-port-cell.in {
  grid-column: 1;
  padding-left: 10px;
}
.bp-port-cell.out {
  grid-column: 2;
  justify-content: flex-end;
  padding-right: 10px;
}
.bp-port-label {
  max-width: 132px;
  overflow: hidden;
  color: var(--soft);
  font-size: 10px;
  line-height: 1.2;
  text-overflow: ellipsis;
  white-space: nowrap;
  pointer-events: none;
}
.bp-port-label.mono {
  font-family: var(--mono);
}
.bp-port {
  display: grid;
  place-items: center;
}
@media (max-width: 650px), (pointer: coarse) {
  .bp-port::before {
    content: '';
    position: absolute;
    inset: -9px;
  }
}
.bp-port.data {
  width: 8px;
  height: 8px;
  min-width: 8px;
  min-height: 8px;
  border: 0;
  border-radius: 0;
  background: transparent;
}
/* Handle 靠 transform: translate 贴在节点边上，本体一旋转端口和连线端点就会跑位，所以菱形只画在 ::after 上；::before 是窄屏的扩大命中区 */
.bp-port.data::after {
  content: '';
  position: absolute;
  left: 50%;
  top: 50%;
  width: 8px;
  height: 8px;
  border: 1.5px solid var(--type, var(--edge-strong));
  border-radius: 1px;
  background: var(--surface);
  transform: translate(-50%, -50%) rotate(45deg);
  pointer-events: none;
}
.bp-port.data.optional::after {
  border-style: dashed;
}
.bp-port-optional {
  color: var(--muted);
  font-family: var(--sans);
}
.bp-port.data.linked::after {
  background: var(--type, var(--edge-strong));
  box-shadow: 0 0 6px color-mix(in srgb, var(--type) 55%, transparent);
}
.bp-port.exec {
  width: 10px;
  height: 12px;
  min-width: 10px;
  min-height: 12px;
  border: 0;
  border-radius: 0;
  background: transparent;
}
.bp-port.exec svg {
  width: 8px;
  height: 10px;
  overflow: visible;
  pointer-events: none;
}
.bp-port.exec path {
  fill: var(--surface);
  stroke: var(--accent);
  stroke-width: 1.5;
  stroke-linejoin: round;
}
.bp-port.exec.linked path {
  fill: var(--accent);
}
.bp-port.data.stray::after {
  border-color: var(--red);
  border-style: dashed;
  background: var(--surface);
}
.bp-port.exec.stray path {
  fill: var(--surface);
  stroke: var(--red);
  stroke-dasharray: 2 1.5;
}
.bp-port-cell.drag-blocked {
  opacity: 0.28;
}
.bp-port-cell.drag-ok .bp-port,
.bp-port-cell.drag-from .bp-port {
  filter: drop-shadow(0 0 3px color-mix(in srgb, var(--accent) 80%, transparent));
}
.bp-port-cell.drag-ok .bp-port.data::after {
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--type, var(--accent)) 32%, transparent);
}
.bp-port-cell.drag-ok .bp-port.exec path {
  fill: color-mix(in srgb, var(--accent) 45%, var(--surface));
  stroke: var(--accent);
}
.bp-port-cell.drag-ok .bp-port-label {
  color: var(--ink);
}
@media (prefers-reduced-motion: reduce) {
  .bp-port-cell {
    transition: none;
  }
}
.bp-port.data.has-issue::after {
  border-color: var(--red);
  border-style: dashed;
}
.bp-port.exec.has-issue path {
  stroke: var(--red);
  stroke-dasharray: 2 1.5;
}
.bp-port-label.has-issue {
  color: var(--red);
}
.bp-port-flag {
  margin-left: 5px;
  padding: 0 4px;
  border-radius: 3px;
  background: color-mix(in srgb, var(--red) 12%, var(--surface));
  color: var(--red);
  font-size: 9px;
  font-weight: 600;
  line-height: 13px;
  white-space: nowrap;
  pointer-events: none;
}
.bp-port-label.stray {
  color: var(--red);
  text-decoration: line-through;
}
</style>
