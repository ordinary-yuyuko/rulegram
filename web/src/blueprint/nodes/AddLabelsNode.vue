<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { NodeProps } from '@xyflow/vue'
import type { CanvasNode } from '../flow'
import NodeShell from './NodeShell.vue'

const props = defineProps<NodeProps<CanvasNode>>()

const SHOWN = 2

const { t } = useI18n()
const labels = computed(() => {
  const v = (props.data.config as { labels?: unknown } | undefined)?.labels
  return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []
})
const shown = computed(() => labels.value.slice(0, SHOWN))
const more = computed(() => labels.value.length - shown.value.length)
</script>

<template>
  <NodeShell
    :id="id"
    kind="add_labels"
    :name="data.name"
    :ref-name="data.ref"
    :description="data.description"
    :selected="selected"
  >
    <span
      v-if="labels.length"
      class="bp-node-labels"
      :title="labels.join('\n')"
      :data-testid="`labels-summary-${id}`"
    >
      <span
        v-for="(l, i) in shown"
        :key="i"
        class="bp-node-label"
      >{{ l }}</span>
      <span
        v-if="more > 0"
        class="bp-node-more mono"
        :data-testid="`labels-more-${id}`"
      >+{{ more }}</span>
    </span>
    <span
      v-else
      class="muted"
      :data-testid="`labels-summary-${id}`"
    >{{ t('blueprintNode.noLabels') }}</span>
  </NodeShell>
</template>

<style scoped>
.bp-node-labels {
  display: flex;
  align-items: center;
  gap: 3px;
  min-width: 0;
}
.bp-node-label {
  min-width: 0;
  max-width: 96px;
  overflow: hidden;
  padding: 0 4px;
  border: 1px solid color-mix(in srgb, var(--accent) 30%, var(--edge));
  border-radius: 3px;
  background: color-mix(in srgb, var(--accent) 10%, var(--surface));
  color: var(--accent);
  font-size: 10px;
  font-weight: 550;
  line-height: 12px;
  text-overflow: ellipsis;
  white-space: pre;
}
.bp-node-more {
  flex: none;
  color: var(--soft);
  font-size: 10px;
}
</style>
