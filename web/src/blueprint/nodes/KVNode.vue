<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { NodeProps } from '@xyflow/vue'
import type { CanvasNode } from '../flow'
import NodeShell from './NodeShell.vue'

const props = defineProps<NodeProps<CanvasNode>>()
const { t } = useI18n()
const command = computed(() => {
  const v = (props.data.config as { command?: unknown } | undefined)?.command
  return typeof v === 'string' ? v : ''
})
const line = computed(() => command.value.replace(/\r?\n/g, ' ').trim())
</script>

<template>
  <NodeShell :id="id" :kind="type" :name="data.name" :ref-name="data.ref" :description="data.description" :selected="selected">
    <code v-if="line" class="bp-node-cmd mono" :title="command" :data-testid="`node-command-${id}`">{{ line }}</code>
    <span v-else class="muted" :data-testid="`node-command-empty-${id}`">{{ t('blueprintNode.noCommand') }}</span>
  </NodeShell>
</template>

<style scoped>
.bp-node-cmd {
  color: var(--ink);
  font-size: 11px;
  white-space: pre;
}
</style>
