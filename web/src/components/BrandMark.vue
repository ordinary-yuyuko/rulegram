<script setup lang="ts">
import { RouterLink } from 'vue-router'

withDefaults(defineProps<{ to?: string }>(), { to: '/' })
</script>

<template>
  <RouterLink class="brand" :to="to" aria-label="madoumaki">
    <span class="brand-mark">
      <svg class="glyph" viewBox="72 72 368 368" aria-hidden="true">
        <path class="glyph-block" d="M80 176 176 92H336L363 116 208 224H80Z M80 288H208L363 396 336 420H176L80 336Z" />
        <path class="glyph-wedge" d="M270 256 411 157 432 176V336L411 355Z" />
      </svg>
    </span>
    <span>madoumaki<small> /</small></span>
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
}
.glyph {
  width: 20px;
  height: 20px;
}
.glyph-block {
  fill: var(--ink);
}
.glyph-wedge {
  fill: var(--accent);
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
  .glyph {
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
