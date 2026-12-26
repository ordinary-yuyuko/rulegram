<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { NodeProps } from '@xyflow/vue'
import type { CanvasNode } from '../flow'
import NodeShell from './NodeShell.vue'

const props = defineProps<NodeProps<CanvasNode>>()
const { t } = useI18n()
const stored = computed(() => (props.data.config as { image_storage?: unknown } | undefined)?.image_storage === 'stored')
</script>

<template>
  <NodeShell
    :id="id"
    kind="record_sink"
    :name="data.name"
    :ref-name="data.ref"
    :description="data.description"
    :selected="selected"
  >
    <span
      class="bp-node-storage"
      :class="{ stored }"
      :data-testid="`record-summary-${id}`"
    >{{ t(`blueprintNode.imageStorage.${stored ? 'stored' : 'metadata'}`) }}</span>
  </NodeShell>
</template>

<style scoped>
.bp-node-storage.stored {
  color: var(--ink);
}
</style>
