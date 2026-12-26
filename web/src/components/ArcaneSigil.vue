<script setup lang="ts">
import { useId } from 'vue'

const id = useId()
</script>

<template>
  <svg
    class="arcane-sigil"
    viewBox="0 0 400 400"
    fill="none"
    stroke="currentColor"
    stroke-width="1"
    aria-hidden="true"
    focusable="false"
  >
    <defs>
      <path
        :id="`${id}-ring`"
        d="M200 200m-158 0a158 158 0 1 1 316 0a158 158 0 1 1-316 0"
      />
    </defs>
    <circle
      cx="200"
      cy="200"
      r="190"
    />
    <circle
      cx="200"
      cy="200"
      r="176"
      stroke-dasharray="1 5"
    />
    <circle
      cx="200"
      cy="200"
      r="146"
    />
    <circle
      cx="200"
      cy="200"
      r="104"
    />
    <circle
      cx="200"
      cy="200"
      r="40"
    />
    <text
      class="ring-text"
      font-size="12"
      letter-spacing="6"
      fill="currentColor"
      stroke="none"
    >
      <!-- eslint-disable-next-line vue/no-bare-strings-in-template -- decorative Latin/Japanese lettering around the login sigil, not UI copy -->
      <textPath :href="`#${id}-ring`">MADOUMAKI · 魔導巻 · GRIMOIRE · SCRIPTUM · 魔導書 · BLUEPRINT · RULE · NODE · LINK ·</textPath>
    </text>
    <path d="M200 54 326.4 273 73.6 273Z" />
    <path d="M200 346 73.6 127 326.4 127Z" />
    <path
      d="M200 96 224 176 304 200 224 224 200 304 176 224 96 200 176 176Z"
      stroke-width="1.2"
    />
    <path d="M200 10V54M200 346V390M10 200H54M346 200H390M65.6 65.6 96.5 96.5M303.5 303.5 334.4 334.4M334.4 65.6 303.5 96.5M96.5 303.5 65.6 334.4" />
    <g
      fill="currentColor"
      stroke="none"
    >
      <circle
        cx="200"
        cy="54"
        r="3.4"
      />
      <circle
        cx="326.4"
        cy="273"
        r="3.4"
      />
      <circle
        cx="73.6"
        cy="273"
        r="3.4"
      />
      <circle
        cx="200"
        cy="346"
        r="3.4"
      />
      <circle
        cx="73.6"
        cy="127"
        r="3.4"
      />
      <circle
        cx="326.4"
        cy="127"
        r="3.4"
      />
    </g>
  </svg>
</template>

<style scoped>
.ring-text {
  font-family: var(--display);
}
.arcane-sigil.spin {
  animation: arcane-turn 360s linear infinite;
}
@keyframes arcane-turn {
  to {
    transform: rotate(360deg);
  }
}
@media (prefers-reduced-motion: reduce) {
  .arcane-sigil.spin {
    animation: none;
  }
}
</style>
