<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Handle, Position } from '@xyflow/vue'
import AppIcon from '../../components/AppIcon.vue'
import type { IconName } from '../../components/icons'
import { CATEGORY, useCanvas } from '../context'
import type { NodeKind } from '../flow'

const props = defineProps<{ id: string; kind: NodeKind; name: string; selected?: boolean }>()

const ICON: Record<NodeKind, IconName> = {
  event_source: 'bolt',
  decision: 'decision',
  record_sink: 'record',
  stop: 'stop',
}

const FIRST_PORT = 70
const PORT_GAP = 22

const { t, te } = useI18n()
const canvas = useCanvas()
const ports = computed(() => canvas.ports(props.kind))
const errors = computed(() => canvas.errorCount(props.id))
const warnings = computed(() => canvas.warningCount(props.id))
const category = computed(() => CATEGORY[props.kind])

const portName = (p: string) => (te(`blueprintTerms.port.${p}`) ? t(`blueprintTerms.port.${p}`) : p)
const top = (i: number) => `${FIRST_PORT + i * PORT_GAP}px`
</script>

<template>
  <div
    class="bp-node"
    :class="[`cat-${category}`, { selected, 'has-error': errors > 0, 'has-warning': !errors && warnings > 0 }]"
    :data-testid="`node-${id}`"
  >
    <header class="bp-node-head">
      <AppIcon :name="ICON[kind]" :size="14" />
      <span class="bp-node-name" :title="name">{{ name || t(`blueprintTerms.kind.${kind}`) }}</span>
      <span v-if="errors" class="bp-node-mark tone-red" :title="t('blueprintEditor.issueErrors', { n: errors })" :data-testid="`node-errors-${id}`">
        <AppIcon name="cross" :size="10" />{{ errors }}
        <span class="sr-only">{{ t('blueprintEditor.issueErrors', { n: errors }) }}</span>
      </span>
      <span v-else-if="warnings" class="bp-node-mark tone-warning" :title="t('blueprintEditor.issueWarnings', { n: warnings })" :data-testid="`node-warnings-${id}`">
        <AppIcon name="warn" :size="10" />{{ warnings }}
        <span class="sr-only">{{ t('blueprintEditor.issueWarnings', { n: warnings }) }}</span>
      </span>
    </header>
    <div class="bp-node-body">
      <span class="bp-node-op mono">{{ kind }}</span>
      <div class="bp-node-summary"><slot /></div>
    </div>
    <template v-for="(p, i) in ports.inputs" :key="`in-${p}`">
      <Handle :id="p" type="target" :position="Position.Left" class="bp-port in" :style="{ top: top(i) }" :aria-label="portName(p)" />
      <span class="bp-port-label in mono" :style="{ top: top(i) }">{{ portName(p) }}</span>
    </template>
    <template v-for="(p, i) in ports.outputs" :key="`out-${p}`">
      <Handle :id="p" type="source" :position="Position.Right" :is-connectable="'single'" class="bp-port out" :style="{ top: top(i) }" :aria-label="portName(p)" />
      <span class="bp-port-label out mono" :style="{ top: top(i) }">{{ portName(p) }}</span>
    </template>
  </div>
</template>

<style scoped>
.bp-node {
  --cat: var(--accent);
  position: relative;
  width: 168px;
  height: 107px;
  border: 1px solid color-mix(in srgb, var(--cat) 34%, var(--edge));
  border-radius: 7px;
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
.bp-node:hover {
  border-color: var(--cat);
}
.bp-node.selected {
  border-color: var(--cat);
  box-shadow:
    var(--node-shadow-selected),
    0 0 0 2px color-mix(in srgb, var(--cat) 22%, transparent);
}
.bp-node.has-error {
  border-color: var(--red);
}
.bp-node.has-warning {
  border-color: color-mix(in srgb, var(--warning) 70%, var(--edge));
}
.bp-node-head {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 33px;
  padding: 0 9px;
  border-bottom: 1px solid color-mix(in srgb, var(--cat) 24%, var(--edge));
  border-radius: 6px 6px 0 0;
  background: color-mix(in srgb, var(--cat) 15%, var(--surface));
  color: var(--cat);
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
.bp-node-mark {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 0 4px;
  border: 1px solid color-mix(in srgb, var(--tone) 40%, var(--edge));
  border-radius: 4px;
  background: color-mix(in srgb, var(--tone) 12%, var(--surface));
  color: var(--tone);
  font: 600 10px / 1.5 var(--mono);
}
.bp-node-body {
  display: grid;
  padding: 4px 9px 0;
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
.bp-port {
  width: 8px;
  height: 8px;
  min-width: 8px;
  min-height: 8px;
  border: 1.5px solid var(--cat);
  background: var(--surface);
  transform: translateY(-50%);
}
.bp-port.in {
  left: -5px;
}
.bp-port.out {
  right: -5px;
  background: var(--cat);
}
.bp-port-label {
  position: absolute;
  transform: translateY(-50%);
  color: var(--muted);
  font-size: 9px;
  line-height: 1;
  pointer-events: none;
}
.bp-port-label.in {
  left: 8px;
}
.bp-port-label.out {
  right: 8px;
}
</style>
