<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { NodeProps } from '@xyflow/vue'
import { duration, type MuteConfig } from '../config'
import type { CanvasNode } from '../flow'
import NodeShell from './NodeShell.vue'

const props = defineProps<NodeProps<CanvasNode>>()
const { t } = useI18n()

const summary = computed(() => {
  if (props.type !== 'mute') return ''
  const seconds = (props.data.config as MuteConfig | undefined)?.seconds
  if (typeof seconds !== 'number') return ''
  const d = duration(seconds)
  return t(`blueprintEditor.action.duration.${d.unit}`, { n: d.n })
})
</script>

<template>
  <NodeShell :id="id" :kind="type" :name="data.name" :ref-name="data.ref" :selected="selected">
    <span v-if="summary" :data-testid="`action-summary-${id}`">{{ summary }}</span>
  </NodeShell>
</template>
