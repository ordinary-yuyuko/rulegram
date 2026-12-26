<script setup lang="ts">
import { computed, useAttrs } from 'vue'
import { BaseEdge, getBezierPath, type Position } from '@xyflow/vue'

const props = defineProps<{
  id: string
  source: string
  target: string
  sourceX: number
  sourceY: number
  targetX: number
  targetY: number
  sourcePosition: Position
  targetPosition: Position
  markerStart?: string
  markerEnd?: string
  interactionWidth?: number
  curvature?: number
}>()

defineOptions({ inheritAttrs: false })

const attrs = useAttrs()

const RUNE = 3.6

const geometry = computed(() => {
  const [path, x, y] = getBezierPath({
    sourceX: props.sourceX,
    sourceY: props.sourceY,
    targetX: props.targetX,
    targetY: props.targetY,
    sourcePosition: props.sourcePosition,
    targetPosition: props.targetPosition,
    curvature: props.curvature,
  })
  return { path, x, y, rune: `M${x} ${y - RUNE}L${x + RUNE} ${y}L${x} ${y + RUNE}L${x - RUNE} ${y}Z` }
})
</script>

<template>
  <BaseEdge
    :id="id"
    :path="geometry.path"
    :label-x="geometry.x"
    :label-y="geometry.y"
    :marker-start="markerStart"
    :marker-end="markerEnd"
    :interaction-width="interactionWidth"
    :style="attrs.style"
    :class="attrs.class"
  />
  <path
    class="bp-edge-rune"
    :d="geometry.rune"
  />
</template>
