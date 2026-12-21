<script setup lang="ts">
import { computed } from 'vue'
import type { NodeProps } from '@xyflow/vue'
import type { ConditionConfig } from '../config'
import type { CanvasNode } from '../flow'
import NodeShell from './NodeShell.vue'

const props = defineProps<NodeProps<CanvasNode>>()
const expr = computed(() => (props.data.config as ConditionConfig).expr ?? '')
</script>

<template>
  <NodeShell :id="id" kind="condition" :name="data.name" :ref-name="data.ref" :description="data.description" :selected="selected">
    <code class="bp-node-expr mono" :title="expr" :data-testid="`node-expr-${id}`">{{ expr }}</code>
  </NodeShell>
</template>

<style scoped>
.bp-node-expr {
  color: var(--ink);
  font-size: 11px;
}
</style>
