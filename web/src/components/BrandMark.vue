<script setup lang="ts">
import { RouterLink } from 'vue-router'
import AppIcon from './AppIcon.vue'

withDefaults(defineProps<{ to?: string }>(), { to: '/' })
</script>

<template>
  <RouterLink class="brand" :to="to" aria-label="rulegram">
    <span class="brand-mark"><AppIcon name="logo" :size="20" /></span>
    <span>rulegram<small> /</small></span>
  </RouterLink>
</template>

<style scoped>
.brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  width: max-content;
  font-family: var(--mono);
  font-size: 19px;
  letter-spacing: -0.06em;
  font-weight: 700;
  line-height: 1.2;
  color: var(--ink);
}
.brand small {
  color: var(--accent);
  font: inherit;
  opacity: 0.8;
}
.brand-mark {
  display: grid;
  place-items: center;
  width: 33px;
  height: 33px;
  border: 1px solid color-mix(in srgb, var(--accent) 52%, var(--edge));
  border-radius: 7px;
  background: var(--accent-soft);
  color: var(--accent);
}
@media (max-width: 650px) {
  .brand {
    gap: 6px;
    font-size: 15px;
  }
  .brand-mark {
    width: 26px;
    height: 26px;
    border-radius: 5px;
  }
  .brand-mark :deep(.icon) {
    width: 17px;
    height: 17px;
  }
  .brand small {
    display: none;
  }
}
@media (max-width: 350px) {
  .brand {
    font-size: 13px;
  }
}
</style>
