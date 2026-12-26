<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { NodeProps } from '@xyflow/vue'
import type { DecisionConfig } from '../config'
import { useCanvas } from '../context'
import type { CanvasNode } from '../flow'
import NodeShell from './NodeShell.vue'

const props = defineProps<NodeProps<CanvasNode>>()
const { t } = useI18n()
const canvas = useCanvas()
const config = computed(() => props.data.config as DecisionConfig)
const upstream = computed(() => canvas.upstreamName(config.value.llm_upstream))
const questions = computed(() => config.value.questions?.length ?? 0)
const summary = computed(() => `${t('blueprintNode.questions', { n: questions.value })} · ${upstream.value ?? t('blueprintNode.noUpstream')}`)
</script>

<template>
  <NodeShell
    :id="id"
    kind="decision"
    :name="data.name"
    :ref-name="data.ref"
    :description="data.description"
    :selected="selected"
  >
    <span
      :title="summary"
      :data-testid="`decision-summary-${id}`"
    >{{ t('blueprintNode.questions', { n: questions }) }} · <template v-if="upstream">{{ upstream }}</template><span
      v-else
      class="bp-node-empty"
    >{{ t('blueprintNode.noUpstream') }}</span></span>
  </NodeShell>
</template>

<style scoped>
.bp-node-empty {
  color: var(--muted);
}
</style>
