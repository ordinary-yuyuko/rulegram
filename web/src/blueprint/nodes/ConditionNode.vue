<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { NodeProps } from '@xyflow/vue'
import type { ConditionConfig } from '../config'
import type { CanvasNode } from '../flow'
import NodeShell from './NodeShell.vue'

const props = defineProps<NodeProps<CanvasNode>>()
const { t } = useI18n()
const expr = computed(() => (props.data.config as ConditionConfig).expr ?? '')
</script>

<template>
  <NodeShell
    :id="id"
    kind="condition"
    :name="data.name"
    :ref-name="data.ref"
    :description="data.description"
    :selected="selected"
  >
    <code
      v-if="expr.trim()"
      class="bp-node-expr mono"
      :title="expr"
      :data-testid="`node-expr-${id}`"
    >{{ expr }}</code>
    <span
      v-else
      class="bp-node-empty"
      :data-testid="`node-expr-${id}`"
    >{{ t('blueprintNode.noExpr') }}</span>
  </NodeShell>
</template>

<style scoped>
.bp-node-expr {
  color: var(--ink);
  font-size: 11px;
}
.bp-node-empty {
  color: var(--muted);
}
</style>
