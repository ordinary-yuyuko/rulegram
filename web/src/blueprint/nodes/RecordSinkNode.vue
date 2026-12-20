<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { NodeProps } from '@xyflow/vue'
import type { CanvasNode } from '../flow'
import NodeShell from './NodeShell.vue'

const props = defineProps<NodeProps<CanvasNode>>()
const { t } = useI18n()
const label = computed(() => (props.data.config as { label?: string | null }).label)
</script>

<template>
  <NodeShell :id="id" kind="record_sink" :name="data.name" :ref-name="data.ref" :selected="selected">
    {{ label ? t('blueprintNode.label', { label }) : t('blueprintNode.noLabel') }}
  </NodeShell>
</template>
