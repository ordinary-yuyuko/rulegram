<script lang="ts">
export type UsageRange = { from: string; to: string }
</script>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin } from 'naive-ui'
import { queryString, useQueryState, type QueryField } from '../../composables/useQueryState'
import type { UsageBody, UsageRow } from '../../api/gen/types.gen'
import { statusOf } from '../../api/result'
import { tokenCountToString } from '../../format'
import AppIcon from '../AppIcon.vue'

const props = withDefaults(defineProps<{ load: (range: UsageRange) => Promise<UsageBody>; showGroup?: boolean }>(), { showGroup: false })
const emit = defineEmits<{ loaded: [body: UsageBody] }>()
const MAX_DAYS = 92
const DAY_MS = 86_400_000

const { t, locale } = useI18n()

const pad = (n: number) => String(n).padStart(2, '0')
const isoDay = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
const today = new Date()
const DAY = /^\d{4}-\d{2}-\d{2}$/

function dayField(def: string): QueryField<string> {
  return {
    ...queryString(def),
    parse: (raw) => {
      const v = queryString(def).parse(raw)
      return DAY.test(v) ? v : def
    },
  }
}

const { values: q, set } = useQueryState({
  from: dayField(isoDay(new Date(today.getFullYear(), today.getMonth(), today.getDate() - 6))),
  to: dayField(isoDay(today)),
})
const from = ref(q.from)
const to = ref(q.to)
watch(
  () => q.from,
  (v) => (from.value = v),
)
watch(
  () => q.to,
  (v) => (to.value = v),
)
watch([from, to], ([a, b]) => {
  const patch: { from?: string; to?: string } = {}
  if (DAY.test(a) && a !== q.from) patch.from = a
  if (DAY.test(b) && b !== q.to) patch.to = b
  if (Object.keys(patch).length) set(patch)
})

const data = ref<UsageBody | null>(null)
const timezone = ref('')
const errorStatus = ref<number | null>(null)
const loading = ref(false)
const loadedFrom = ref<string | null>(null)
let generation = 0

function utcDay(s: string): number | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s)
  return m ? Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])) : null
}

const rangeError = computed(() => {
  const a = utcDay(from.value)
  const b = utcDay(to.value)
  if (a === null || b === null) return t('usage.pickRange')
  if (b < a) return t('usage.badRange')
  if ((b - a) / DAY_MS + 1 > MAX_DAYS) return t('usage.tooLong', { n: MAX_DAYS })
  return null
})

async function fetch() {
  if (rangeError.value) return
  const gen = ++generation
  const range = { from: from.value, to: to.value }
  loading.value = true
  try {
    const body = await props.load(range)
    if (gen !== generation) return
    data.value = body
    loadedFrom.value = range.from
    timezone.value = body.timezone
    errorStatus.value = null
    emit('loaded', body)
  } catch (err) {
    if (gen !== generation) return
    data.value = null
    errorStatus.value = statusOf(err)
  } finally {
    if (gen === generation) loading.value = false
  }
}

const retained = computed(() => {
  const d = data.value
  if (!d?.retained_from || d.retention_days === null || d.retention_days === undefined || loadedFrom.value === null) return null
  return loadedFrom.value < d.retained_from ? { days: d.retention_days, from: d.retained_from } : null
})

watch([from, to, () => props.load], () => void fetch(), { immediate: true })

const notFound = computed(() => errorStatus.value === 404 || errorStatus.value === 403)

const groupNames = computed(() => new Map((data.value?.groups ?? []).map((g) => [g.id, g.title])))
const upstreamNames = computed(() => new Map((data.value?.llm_upstreams ?? []).map((u) => [`${u.kind}:${u.id}`, u.name])))
const rows = computed(() => [...(data.value?.rows ?? [])].sort((a, b) => (a.day < b.day ? 1 : a.day > b.day ? -1 : 0)))
const total = computed(() =>
  rows.value.reduce(
    (s, r) => ({ requests: s.requests + r.requests, ok: s.ok + r.ok, input: s.input + r.input_tokens, output: s.output + r.output_tokens, cache: s.cache + r.cache_tokens }),
    { requests: 0, ok: 0, input: 0, output: 0, cache: 0 },
  ),
)
const columns = computed(() => (props.showGroup ? 9 : 8))

const number = computed(() => new Intl.NumberFormat(locale.value))
const n = (v: number) => number.value.format(v)
const tokens = (v: number) => tokenCountToString(v, locale.value)
const fullTokens = (v: number) => (Math.abs(v) >= 1000 ? n(v) : undefined)
const rate = (requests: number, ok: number) => (requests > 0 ? `${(((requests - ok) / requests) * 100).toFixed(1)}%` : '—')
const groupName = (r: UsageRow) => groupNames.value.get(r.group_id)
const upstreamName = (r: UsageRow) => upstreamNames.value.get(`${r.llm_upstream.kind}:${r.llm_upstream.id}`)
const noTokens = (r: UsageRow) => r.quota_unit === 'tokens' && r.no_token_requests > 0
</script>

<template>
  <section
    v-if="notFound"
    class="rg-state"
    data-testid="usage-not-found"
  >
    <AppIcon
      name="search"
      :size="22"
    />
    <h2>{{ t('common.notFound') }}</h2>
    <slot name="not-found">
      <p>{{ t('common.notFoundDesc') }}</p>
    </slot>
  </section>
  <section
    v-else
    class="rg-panel usage"
    :aria-busy="loading"
    data-testid="usage"
  >
    <div
      class="usage-filters"
      role="search"
    >
      <label class="rg-field">
        <span class="label">{{ t('usage.from') }}</span>
        <input
          v-model="from"
          type="date"
          class="rg-input mono"
          :max="to"
          :aria-invalid="!!rangeError"
          data-testid="usage-from"
        >
      </label>
      <span
        class="usage-dash"
        aria-hidden="true"
      >–</span>
      <label class="rg-field">
        <span class="label">{{ t('usage.to') }}</span>
        <input
          v-model="to"
          type="date"
          class="rg-input mono"
          :min="from"
          :aria-invalid="!!rangeError"
          data-testid="usage-to"
        >
      </label>
      <slot name="filters" />
      <NButton
        size="small"
        class="rg-subtle usage-refresh"
        :loading="loading"
        :disabled="!!rangeError"
        data-testid="usage-refresh"
        @click="fetch"
      >
        <AppIcon
          name="refresh"
          :size="13"
        />{{ t('actionLogs.refresh') }}
      </NButton>
      <p
        v-if="rangeError"
        class="usage-range-error"
        role="alert"
        data-testid="usage-range-error"
      >
        <AppIcon
          name="warn"
          :size="12"
        />{{ rangeError }}
      </p>
      <p
        v-else-if="retained"
        class="usage-retained"
        role="status"
        data-testid="usage-retained"
      >
        <AppIcon
          name="history"
          :size="12"
        />{{ t('usage.retained', { n: retained.days, from: retained.from }) }}
      </p>
    </div>

    <p
      v-if="timezone"
      class="usage-note"
      data-testid="usage-note"
    >
      <AppIcon
        name="clock"
        :size="12"
      />
      <span>{{ t('usage.note', { tz: timezone }) }}</span>
    </p>

    <div
      v-if="errorStatus !== null"
      class="rg-notice tone-red usage-error"
      role="alert"
      data-testid="usage-error"
    >
      <AppIcon
        name="warn"
        :size="16"
      />
      <span>{{ errorStatus === 503 ? t('common.unavailable') : t('usage.loadFailed') }}</span>
      <NButton
        size="small"
        :loading="loading"
        data-testid="usage-retry"
        @click="fetch"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>

    <div
      v-else
      class="rg-table-wrap"
    >
      <table class="rg-table usage-table">
        <thead>
          <tr>
            <th scope="col">
              {{ t('usage.day') }}
            </th>
            <th
              v-if="showGroup"
              scope="col"
              data-testid="usage-th-group"
            >
              {{ t('usage.group') }}
            </th>
            <th scope="col">
              {{ t('usage.llmUpstream') }}
            </th>
            <th
              scope="col"
              class="end"
            >
              {{ t('usage.requests') }}
            </th>
            <th
              scope="col"
              class="end"
            >
              {{ t('usage.ok') }}
            </th>
            <th
              scope="col"
              class="end"
            >
              {{ t('usage.failRate') }}
            </th>
            <th
              scope="col"
              class="end"
            >
              {{ t('usage.inputTokens') }}
            </th>
            <th
              scope="col"
              class="end"
            >
              {{ t('usage.outputTokens') }}
            </th>
            <th
              scope="col"
              class="end"
            >
              {{ t('usage.cacheTokens') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="(r, i) in rows"
            :key="`${r.day}-${r.group_id}-${r.llm_upstream.kind}-${r.llm_upstream.id}-${r.source}`"
            :data-testid="`usage-row-${i}`"
          >
            <td class="lead mono usage-day">
              {{ r.day }}
            </td>
            <td
              v-if="showGroup"
              :data-label="t('usage.group')"
            >
              <span
                :class="groupName(r) === undefined ? 'muted' : 'usage-name'"
                :data-testid="`usage-group-${i}`"
              >{{ groupName(r) ?? t('usage.deleted') }}</span>
            </td>
            <td :data-label="t('usage.llmUpstream')">
              <span class="usage-upstream">
                <span
                  :class="upstreamName(r) === undefined ? 'muted' : 'usage-name'"
                  :data-testid="`usage-upstream-${i}`"
                >{{ upstreamName(r) ?? t('usage.deleted') }}</span>
                <span
                  v-if="r.llm_upstream.kind === 'group'"
                  class="badge compact tone-accent"
                >BYOK</span>
                <span
                  v-if="r.source === 'dry_run'"
                  class="badge compact tone-dry"
                  :data-testid="`usage-dry-${i}`"
                >{{ t('usage.dryRun') }}</span>
              </span>
            </td>
            <td
              class="end num"
              :data-label="t('usage.requests')"
            >
              {{ n(r.requests) }}
            </td>
            <td
              class="end num"
              :data-label="t('usage.ok')"
            >
              {{ n(r.ok) }}
            </td>
            <td
              class="end num"
              :class="{ 'usage-zero': r.requests > 0 && r.requests === r.ok }"
              :data-label="t('usage.failRate')"
              :data-testid="`usage-rate-${i}`"
            >
              {{ rate(r.requests, r.ok) }}
            </td>
            <td
              class="end num"
              :data-label="t('usage.inputTokens')"
            >
              <span
                :title="fullTokens(r.input_tokens)"
                :data-testid="`usage-input-${i}`"
              >{{ tokens(r.input_tokens) }}</span>
              <small
                v-if="noTokens(r)"
                class="usage-notoken"
                :data-testid="`usage-notoken-${i}`"
              >{{ t('usage.noTokens', { n: r.no_token_requests }) }}</small>
            </td>
            <td
              class="end num"
              :data-label="t('usage.outputTokens')"
              :title="fullTokens(r.output_tokens)"
            >
              {{ tokens(r.output_tokens) }}
            </td>
            <td
              class="end num"
              :data-label="t('usage.cacheTokens')"
              :title="fullTokens(r.cache_tokens)"
              :data-testid="`usage-cache-${i}`"
            >
              {{ tokens(r.cache_tokens) }}
            </td>
          </tr>
          <tr
            v-if="!data && loading"
            class="placeholder"
          >
            <td :colspan="columns">
              <NSpin size="small" />
            </td>
          </tr>
          <tr
            v-else-if="data && rows.length === 0"
            class="placeholder"
            data-testid="usage-empty"
          >
            <td :colspan="columns">
              {{ t('usage.empty') }}
            </td>
          </tr>
        </tbody>
        <tfoot v-if="rows.length">
          <tr
            class="usage-total"
            data-testid="usage-total"
          >
            <th
              scope="row"
              :colspan="showGroup ? 3 : 2"
              class="lead"
            >
              {{ t('usage.total') }}
            </th>
            <td
              class="end num"
              :data-label="t('usage.requests')"
              data-testid="usage-total-requests"
            >
              {{ n(total.requests) }}
            </td>
            <td
              class="end num"
              :data-label="t('usage.ok')"
              data-testid="usage-total-ok"
            >
              {{ n(total.ok) }}
            </td>
            <td
              class="end num"
              :data-label="t('usage.failRate')"
              data-testid="usage-total-rate"
            >
              {{ rate(total.requests, total.ok) }}
            </td>
            <td
              class="end num"
              :data-label="t('usage.inputTokens')"
              :title="fullTokens(total.input)"
              data-testid="usage-total-input"
            >
              {{ tokens(total.input) }}
            </td>
            <td
              class="end num"
              :data-label="t('usage.outputTokens')"
              :title="fullTokens(total.output)"
              data-testid="usage-total-output"
            >
              {{ tokens(total.output) }}
            </td>
            <td
              class="end num"
              :data-label="t('usage.cacheTokens')"
              :title="fullTokens(total.cache)"
              data-testid="usage-total-cache"
            >
              {{ tokens(total.cache) }}
            </td>
          </tr>
        </tfoot>
      </table>
    </div>
  </section>
</template>

<style scoped>
.usage-filters {
  display: flex;
  flex-wrap: wrap;
  align-items: end;
  gap: 11px 14px;
  padding: 12px 15px;
  border-bottom: 1px solid var(--edge);
}
.usage-filters input[type='date'] {
  width: 150px;
}
.usage-filters :deep(select.rg-input) {
  min-width: 170px;
}
.usage-dash {
  align-self: end;
  padding-bottom: 7px;
  margin: 0 -6px;
  color: var(--muted);
}
.usage-refresh {
  margin-left: auto;
}
.usage-range-error {
  display: flex;
  align-items: center;
  flex-basis: 100%;
  gap: 5px;
  margin: -3px 0 0;
  color: var(--warning);
  font-size: 11.5px;
}
.usage-retained {
  display: flex;
  align-items: center;
  flex-basis: 100%;
  gap: 5px;
  margin: -3px 0 0;
  color: var(--soft);
  font-size: 11.5px;
}
.usage-retained .icon {
  flex: none;
  color: var(--muted);
}
.usage-note {
  display: flex;
  align-items: center;
  gap: 7px;
  margin: 0;
  padding: 8px 15px;
  border-bottom: 1px solid var(--edge);
  background: var(--surface-2);
  color: var(--muted);
  font-size: 11px;
}
.usage-note .icon {
  flex: none;
}
.usage-error {
  margin: 12px 15px;
}
.usage-table td {
  height: 44px;
}
.usage-day {
  white-space: nowrap;
  color: var(--soft);
  font-size: 12px;
}
.usage-name {
  color: var(--ink);
  font-weight: 550;
}
.usage-upstream {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
}
.num {
  font-family: var(--mono);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
.usage-zero {
  color: var(--muted);
}
.rg-table td small.usage-notoken {
  font-family: var(--sans);
  font-size: 10.5px;
  white-space: nowrap;
}
.usage-total th,
.usage-total td {
  height: 40px;
  padding: 8px 15px;
  border-top: 1px solid var(--edge-strong);
  background: var(--surface-2);
  color: var(--ink);
  font-weight: 600;
}
.usage-total th {
  text-align: left;
  color: var(--soft);
  font-weight: 600;
}
.tone-dry {
  --tone: var(--soft);
  border-style: dashed;
}
@media (max-width: 650px) {
  .usage-filters {
    padding: 10px 9px;
  }
  .usage-filters .rg-field,
  .usage-filters input[type='date'],
  .usage-filters :deep(.rg-field),
  .usage-filters :deep(select.rg-input) {
    width: 100%;
    flex-basis: 100%;
  }
  .usage-dash {
    display: none;
  }
  .usage-refresh {
    margin-left: 0;
  }
  .usage-note {
    padding-inline: 9px;
  }
  .usage-table tfoot {
    display: block;
  }
  .usage-total {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 7px 12px;
    padding: 10px 9px;
    background: var(--surface-2);
  }
  .usage-total th,
  .usage-total td {
    display: block;
    height: auto;
    padding: 0;
    border: 0;
    text-align: left;
  }
  .usage-total th {
    grid-column: 1 / -1;
  }
  .usage-total td[data-label]::before {
    content: attr(data-label);
    display: block;
    margin-bottom: 2px;
    color: var(--muted);
    font: 10px var(--sans);
  }
}
</style>
