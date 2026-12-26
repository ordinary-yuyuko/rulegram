<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'

const src = ref('')
const alt = ref('')

function onClick(e: MouseEvent) {
  const img = (e.target as HTMLElement | null)?.closest<HTMLImageElement>('.shot img')
  if (!img) return
  src.value = img.currentSrc || img.src
  alt.value = img.alt
}
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') src.value = ''
}
onMounted(() => {
  document.addEventListener('click', onClick)
  document.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  document.removeEventListener('click', onClick)
  document.removeEventListener('keydown', onKey)
})
</script>

<template>
  <Teleport to="body">
    <div v-if="src" class="shot-zoom" role="dialog" :aria-label="alt" @click="src = ''">
      <img :src="src" :alt="alt">
    </div>
  </Teleport>
</template>
