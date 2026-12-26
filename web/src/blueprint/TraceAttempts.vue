<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Attempt } from '../api/gen/types.gen'
import AppIcon from '../components/AppIcon.vue'
import { dateTimeSeconds } from '../format'
import { formatMs, useTraceText } from './trace'

const props = withDefaults(defineProps<{ attempts: Attempt[]; requests?: boolean; category?: string }>(), { requests: false, category: 'upstream' })

const { t } = useI18n()
const text = useTraceText()

const folded = computed(() => props.attempts.length === 1 && props.attempts[0].outcome === 'ok')
const open = ref(false)
const shown = computed(() => !folded.value || open.value)
const waited = computed(() => props.attempts.some((a) => !!a.waited_ms))
const stop = computed(() => props.attempts[props.attempts.length - 1]?.stop)

const clock = (iso: string) => dateTimeSeconds(iso).slice(11)
const ms = (v: number | undefined) => (v ? formatMs(v) : '—')

const foldedText = computed(() => {
  const w = props.attempts[0]?.waited_ms
  return w ? `${t('trace.attempt.one')} · ${t('trace.attempt.waitedFor', { d: formatMs(w) })}` : t('trace.attempt.one')
})
</script>

<template>
  <div class="ta">
    <button
      v-if="folded"
      type="button"
      class="ta-toggle"
      :aria-expanded="open"
      data-testid="attempts-toggle"
      @click="open = !open"
    >
      <AppIcon
        name="chevron"
        :size="11"
      />{{ foldedText }}
    </button>
    <span
      v-else
      class="ta-label"
    >{{ t('trace.attempt.label') }} <span class="mono">{{ attempts.length }}</span></span>
    <div
      v-if="shown"
      class="ta-scroll"
    >
      <table class="ta-table">
        <thead>
          <tr>
            <th
              scope="col"
              class="num"
            >
              {{ t('trace.attempt.no') }}
            </th>
            <th scope="col">
              {{ t('trace.attempt.startedAt') }}
            </th>
            <th
              scope="col"
              class="num"
            >
              {{ t('trace.attempt.duration') }}
            </th>
            <th
              v-if="waited"
              scope="col"
              class="num"
            >
              {{ t('trace.attempt.waited') }}
            </th>
            <th scope="col">
              {{ t('trace.attempt.outcome') }}
            </th>
            <th
              v-if="requests"
              scope="col"
              class="num"
            >
              {{ t('trace.attempt.requests') }}
            </th>
            <th
              scope="col"
              class="num"
            >
              {{ t('trace.attempt.retryAfter') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="(a, i) in attempts"
            :key="i"
          >
            <td class="num">
              {{ i + 1 }}
            </td>
            <td
              class="mono"
              :title="dateTimeSeconds(a.started_at)"
            >
              {{ clock(a.started_at) }}
            </td>
            <td class="num">
              {{ formatMs(a.duration_ms) }}
            </td>
            <td
              v-if="waited"
              class="num"
            >
              {{ ms(a.waited_ms) }}
            </td>
            <td
              class="ta-outcome"
              :class="a.outcome === 'ok' ? 'ok' : 'bad'"
            >
              <i aria-hidden="true" />{{ text.attemptOutcome(a.outcome, category) }}
            </td>
            <td
              v-if="requests"
              class="num"
            >
              {{ a.requests ?? '—' }}
            </td>
            <td class="num">
              {{ ms(a.retry_after_ms) }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p
      v-if="shown && stop"
      class="ta-stop"
      data-testid="attempts-stop"
    >
      {{ text.attemptStop(stop) }}
    </p>
  </div>
</template>

<style scoped>
.ta {
  display: grid;
  gap: 5px;
  min-width: 0;
}
.ta-label {
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.03em;
}
.ta-toggle {
  display: inline-flex;
  align-items: center;
  justify-self: start;
  gap: 5px;
  padding: 0;
  border: 0;
  background: none;
  color: var(--soft);
  font-size: 11px;
  cursor: pointer;
}
.ta-toggle .icon {
  color: var(--muted);
  transition: transform 0.15s ease-out;
}
.ta-toggle[aria-expanded='true'] .icon {
  transform: rotate(90deg);
}
.ta-toggle:hover {
  color: var(--ink);
}
.ta-toggle:focus-visible {
  border-radius: 3px;
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.ta-scroll {
  overflow-x: auto;
  border: 1px solid var(--edge);
  border-radius: 5px;
  background: var(--surface);
}
.ta-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 11px;
  line-height: 1.45;
  white-space: nowrap;
}
.ta-table th {
  padding: 4px 9px;
  color: var(--muted);
  font-size: 10px;
  font-weight: 500;
  letter-spacing: 0.03em;
  text-align: left;
}
.ta-table td {
  padding: 4px 9px;
  border-top: 1px solid var(--edge);
  color: var(--soft);
}
.ta-table .num {
  font-family: var(--mono);
  font-variant-numeric: tabular-nums;
  text-align: right;
}
.ta-table td.mono {
  font-variant-numeric: tabular-nums;
}
.ta-table td:first-child {
  color: var(--muted);
}
.ta-outcome {
  font-weight: 550;
}
.ta-outcome i {
  display: inline-block;
  width: 6px;
  height: 6px;
  margin-right: 6px;
  border-radius: 50%;
  background: currentColor;
  vertical-align: 1px;
}
.ta-outcome.ok {
  color: var(--good);
}
.ta-outcome.bad {
  color: var(--warning);
}
.ta-stop {
  margin: 0;
  color: var(--muted);
  font-size: 11px;
}
@media (prefers-reduced-motion: reduce) {
  .ta-toggle .icon {
    transition: none;
  }
}
</style>
