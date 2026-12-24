<script setup lang="ts">
defineProps<{ index: string; section: string; title: string }>()
</script>

<template>
  <div class="page-head">
    <div class="head-text">
      <p class="eyebrow"><span>{{ index }}</span> / {{ section }}</p>
      <h1 tabindex="-1">{{ title }}</h1>
      <p v-if="$slots.default" class="desc"><slot /></p>
    </div>
    <div v-if="$slots.actions" class="actions"><slot name="actions" /></div>
  </div>
</template>

<style scoped>
.page-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 23px;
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
  gap: 7px;
  color: var(--muted);
  font: 11px var(--mono);
  letter-spacing: 0.04em;
  margin-bottom: 9px;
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
  }
  .page-head h1 {
    font-size: 27px;
  }
  .desc {
    margin-top: 6px;
    font-size: 12px;
  }
}
</style>
