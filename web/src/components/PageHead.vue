<script setup lang="ts">
defineProps<{ index: string; section: string; title: string }>()
</script>

<template>
  <div class="page-head">
    <div class="head-text">
      <p class="eyebrow">
        <span>{{ index }}</span><i
          class="sep"
          aria-hidden="true"
        >◆</i>{{ section }}
      </p>
      <h1 tabindex="-1">
        {{ title }}
      </h1>
      <p
        v-if="$slots.default"
        class="desc"
      >
        <slot />
      </p>
    </div>
    <div
      v-if="$slots.actions"
      class="actions"
    >
      <slot name="actions" />
    </div>
  </div>
</template>

<style scoped>
.page-head {
  position: relative;
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 23px;
  padding-bottom: 14px;
}
.page-head::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  height: 1px;
  background: linear-gradient(90deg, color-mix(in srgb, var(--accent) 70%, transparent), var(--edge) 34%, transparent);
  pointer-events: none;
}
.page-head::before {
  content: '';
  position: absolute;
  left: 0;
  bottom: -3px;
  width: 7px;
  height: 7px;
  background: var(--bg);
  border: 1px solid var(--accent);
  transform: rotate(45deg);
  z-index: 1;
  pointer-events: none;
}
.head-text {
  min-width: 0;
}
h1 {
  overflow-wrap: anywhere;
}
h1:focus {
  outline: none;
}
.eyebrow {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--muted);
  font: 11px var(--mono);
  letter-spacing: 0.08em;
  margin-bottom: 8px;
}
.eyebrow .sep {
  font-style: normal;
  font-size: 7px;
  color: color-mix(in srgb, var(--accent) 65%, var(--muted));
}
.eyebrow span {
  color: var(--accent);
  font-weight: 650;
}
.desc {
  margin-top: 8px;
  color: var(--muted);
  font-size: 13px;
}
.actions :deep(.rg-link) {
  font-size: 12.5px;
}
@media (max-width: 650px) {
  .page-head {
    align-items: flex-start;
    flex-direction: column;
    gap: 12px;
    margin-bottom: 16px;
    padding-bottom: 12px;
  }
  .page-head h1 {
    font-size: 25px;
  }
  .desc {
    margin-top: 6px;
    font-size: 12px;
  }
}
</style>
