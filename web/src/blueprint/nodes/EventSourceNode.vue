<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { NodeProps } from '@xyflow/vue'
import type { CanvasNode } from '../flow'
import NodeShell from './NodeShell.vue'

const props = defineProps<NodeProps<CanvasNode>>()
const { t } = useI18n()
const event = computed(() => (props.data.config as { event?: string }).event)
</script>

<template>
  <NodeShell
    :id="id"
    kind="event_source"
    :name="data.name"
    :ref-name="data.ref"
    :description="data.description"
    :selected="selected"
  >
    {{ event ? t(`blueprintTerms.event.${event}`) : '' }}
  </NodeShell>
</template>
