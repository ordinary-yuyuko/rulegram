<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Read } from '../api/gen/types.gen'
import { readShown } from './trace'

defineProps<{ reads: Read[] | null | undefined; step: number }>()
const { t } = useI18n()
</script>

<template>
  <div class="tv-reads">
    <span class="tv-cond-label">{{ t('trace.condition.reads') }}</span>
    <ul v-if="reads?.length">
      <li
        v-for="r in reads.map((x) => ({ path: x.path, ...readShown(x) }))"
        :key="r.path"
        :data-testid="`read-${step}-${r.path}`"
      >
        <code class="mono tv-read-path">{{ r.path }}</code>
        <span
          class="tv-read-sep"
          aria-hidden="true"
        />
        <code
          v-if="r.kind === 'value'"
          class="tv-read-value mono"
        >{{ r.text }}</code>
        <span
          v-else
          class="tv-read-value"
          :class="r.kind === 'nilAt' ? 'nil' : r.kind"
        >{{ t(`trace.condition.${r.kind}`, { path: r.text }) }}</span>
      </li>
    </ul>
    <p
      v-else
      class="muted tv-note"
    >
      {{ t('trace.condition.noReads') }}
    </p>
  </div>
</template>

<style scoped>
.tv-cond-label {
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.03em;
}
.tv-note {
  margin: 0;
  font-size: 12px;
}
.tv-reads {
  display: grid;
  gap: 5px;
}
.tv-reads ul {
  display: grid;
  gap: 3px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.tv-reads li {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
  font-size: 12px;
}
.tv-read-path {
  color: var(--soft);
  font-size: 11px;
  overflow-wrap: anywhere;
}
.tv-read-sep {
  flex: 1;
  min-width: 12px;
  border-bottom: 1px dotted var(--edge-strong);
}
.tv-read-value {
  flex: none;
  max-width: 60%;
  color: var(--ink);
  font-weight: 600;
  overflow-wrap: anywhere;
}
.tv-read-value.mono {
  font-size: 11px;
}
.tv-read-value.nil,
.tv-read-value.present {
  color: var(--muted);
  font-style: italic;
  font-weight: 500;
}
</style>
