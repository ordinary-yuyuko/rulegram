<script setup lang="ts">
import { RouterLink } from 'vue-router'

withDefaults(defineProps<{ to?: string }>(), { to: '/' })
</script>

<template>
  <RouterLink
    class="brand"
    :to="to"
    aria-label="Madoumaki"
  >
    <span class="brand-mark">
      <svg
        class="glyph"
        viewBox="0 0 48 48"
        aria-hidden="true"
        focusable="false"
      >
        <rect
          class="bm-rod"
          x="5.2"
          y="8.2"
          width="7"
          height="31.6"
          rx="3.5"
        />
        <rect
          class="bm-rod"
          x="35.8"
          y="8.2"
          width="7"
          height="31.6"
          rx="3.5"
        />
        <path
          class="bm-sheet"
          d="M12.2 12.6H35.8M12.2 35.4H35.8"
        />
        <circle
          class="bm-ring"
          cx="24"
          cy="24"
          r="8.6"
        />
        <path
          class="bm-star"
          d="M24 15.4 26 22 32.6 24 26 26 24 32.6 22 26 15.4 24 22 22Z"
        />
      </svg>
    </span>
    <span class="brand-word">Madoumaki</span>
  </RouterLink>
</template>

<style scoped>
.brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  width: max-content;
  line-height: 1.1;
  color: var(--ink);
}
.brand-word {
  display: grid;
  font-family: var(--display);
  font-size: 19px;
  font-weight: 600;
  letter-spacing: 0.02em;
}
.brand-mark {
  display: grid;
  place-items: center;
  flex: none;
  width: 34px;
  height: 34px;
  border: 1px solid color-mix(in srgb, var(--accent) 60%, var(--edge));
  border-radius: 50%;
  background: radial-gradient(circle at 50% 40%, color-mix(in srgb, var(--accent) 16%, var(--side)), var(--side) 72%);
  box-shadow:
    inset 0 0 0 2px var(--side),
    inset 0 0 0 3px color-mix(in srgb, var(--accent) 28%, transparent);
}
.glyph {
  width: 24px;
  height: 24px;
}
.bm-rod {
  fill: var(--side);
  stroke: var(--ink);
  stroke-width: 2.4;
}
.bm-sheet {
  fill: none;
  stroke: var(--ink);
  stroke-width: 2;
  stroke-linecap: round;
}
.bm-ring {
  fill: none;
  stroke: var(--accent);
  stroke-width: 1.8;
}
.bm-star {
  fill: var(--accent);
}
@media (max-width: 650px) {
  .brand {
    gap: 7px;
  }
  .brand-word {
    font-size: 15px;
  }
  .brand-mark {
    width: 28px;
    height: 28px;
  }
  .glyph {
    width: 20px;
    height: 20px;
  }
}
@media (max-width: 350px) {
  .brand-word {
    font-size: 13px;
  }
}
</style>
