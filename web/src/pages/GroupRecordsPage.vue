<script setup lang="ts">
import { computed, nextTick, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter, type LocationQuery } from 'vue-router'
import { NButton, NSpin } from 'naive-ui'
import { getGroupRetention, listBlueprints, listExecutionRecords } from '../api/gen/sdk.gen'
import type { BlueprintItem, ExecutionRecordItem, FailedSummary, RetentionPair } from '../api/gen/types.gen'
import { statusOf, unwrap } from '../api/result'
import { useGroup } from '../composables/useGroup'
import { dateTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import LabelsInput from '../components/LabelsInput.vue'
import ListPager from '../components/ListPager.vue'
import PageHead from '../components/PageHead.vue'
import { summaryText } from '../components/retention/limits'
import { EVENTS, type EventKind } from '../blueprint/config'
import { useTraceText } from '../blueprint/trace'

type Filters = { blueprint: string; event: '' | EventKind; labels: string[]; since: string; until: string }

const PAGE_SIZE = 50
const MAX_LABELS = 10
const LABEL_LENGTH = 32

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const { group } = useGroup()
const text = useTraceText()

function failedAt(f: FailedSummary) {
  return t('records.failedAt', { node: f.node, reason: text.failure({ category: f.category, reason: f.reason }) })
}

const groupId = computed(() => group.value.id)
const canViewBlueprints = computed(() => (group.value.allowed_actions ?? []).includes('group.blueprints.view'))

function str(v: LocationQuery[string]): string {
  return typeof v === 'string' ? v : ''
}

function labelsOf(v: LocationQuery[string]): string[] {
  const all = (Array.isArray(v) ? v : [v]).filter((x): x is string => typeof x === 'string' && x !== '')
  return [...new Set(all)].slice(0, MAX_LABELS)
}

function fromQuery(q: LocationQuery): Filters {
  const event = str(q.event)
  return {
    blueprint: /^\d+$/.test(str(q.blueprint)) ? str(q.blueprint) : '',
    event: (EVENTS as string[]).includes(event) ? (event as EventKind) : '',
    labels: labelsOf(q.label),
    since: str(q.since),
    until: str(q.until),
  }
}

function pageOf(q: LocationQuery): number {
  const n = Number(str(q.page))
  return Number.isSafeInteger(n) && n > 1 ? n : 1
}

const filters = ref<Filters>(fromQuery(route.query))
const pageNo = ref(pageOf(route.query))
const blueprints = ref<BlueprintItem[]>([])

// datetime-local 没有时区，按浏览器本地时间理解，再转成 RFC 3339 发给服务端
function toIso(local: string): string | undefined {
  if (!local) return undefined
  const ms = Date.parse(local)
  return Number.isNaN(ms) ? undefined : new Date(ms).toISOString()
}

const items = shallowRef<ExecutionRecordItem[]>([])
const total = ref(0)
const loading = ref(false)
const loaded = ref(false)
const error = shallowRef<unknown>(null)
const panel = ref<HTMLElement | null>(null)

const errorStatus = computed(() => (error.value ? statusOf(error.value) : null))
const filtered = computed(() => Object.values(filters.value).some((v) => (Array.isArray(v) ? v.length > 0 : v !== '')))

let generation = 0

async function load() {
  const gen = ++generation
  const f = filters.value
  const page = pageNo.value
  loading.value = true
  try {
    const r = unwrap(
      await listExecutionRecords({
        path: { group_id: groupId.value },
        query: {
          page,
          limit: PAGE_SIZE,
          blueprint_id: f.blueprint ? Number(f.blueprint) : undefined,
          event: f.event || undefined,
          label: f.labels.length ? f.labels : undefined,
          since: toIso(f.since),
          until: toIso(f.until),
        },
      }),
    )
    if (gen !== generation) return
    const last = Math.max(1, Math.ceil(r.total / PAGE_SIZE))
    if (!r.items?.length && page > last) {
      pageNo.value = last
      return
    }
    items.value = r.items ?? []
    total.value = r.total
    error.value = null
    loaded.value = true
  } catch (err) {
    if (gen === generation) error.value = err
  } finally {
    if (gen === generation) loading.value = false
  }
}

function setFilter<K extends keyof Filters>(key: K, value: Filters[K]) {
  if (filters.value[key] === value) return
  filters.value = { ...filters.value, [key]: value }
  pageNo.value = 1
}

function clearFilters() {
  filters.value = { blueprint: '', event: '', labels: [], since: '', until: '' }
  pageNo.value = 1
}

async function turnPage(n: number) {
  pageNo.value = n
  await nextTick()
  panel.value?.scrollIntoView?.({ block: 'start', behavior: 'smooth' })
}

watch(
  [filters, pageNo],
  ([f, page]) => {
    const { labels, ...rest } = f
    const query: Record<string, string | string[]> = Object.fromEntries(Object.entries(rest).filter(([, v]) => v !== ''))
    if (labels.length) query.label = labels
    if (page > 1) query.page = String(page)
    void router.replace({ query })
    void load()
  },
  { deep: true },
)

async function loadBlueprints() {
  if (!canViewBlueprints.value) return
  try {
    const layout = unwrap(await listBlueprints({ path: { group_id: groupId.value } }))
    blueprints.value = (layout.folders ?? []).flatMap((f) => f.blueprints ?? [])
  } catch {
    blueprints.value = []
  }
}

const retention = ref<RetentionPair | null>(null)

async function loadRetention() {
  const id = groupId.value
  retention.value = null
  try {
    const r = unwrap(await getGroupRetention({ path: { group_id: id } }))
    if (id === groupId.value) retention.value = r.effective
  } catch {
    retention.value = null
  }
}

watch(
  groupId,
  () => {
    void load()
    void loadBlueprints()
    void loadRetention()
  },
  { immediate: true },
)

function detailLink(r: ExecutionRecordItem) {
  return { path: `/groups/${groupId.value}/records/${r.id}`, query: route.query }
}
</script>

<template>
  <PageHead index="04" :section="group.title || t('groupTerms.untitled')" :title="t('records.title')">
    {{ t('records.desc') }}
  </PageHead>

  <section v-if="errorStatus === 404 || errorStatus === 403" class="rg-state" data-testid="records-not-found">
    <AppIcon name="search" :size="22" />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('group.notFoundDesc') }}</p>
  </section>

  <template v-else>
    <div v-if="errorStatus !== null" class="rg-notice tone-red" role="alert" data-testid="records-load-error">
      <AppIcon name="warn" :size="16" />
      <span>{{ errorStatus === 503 ? t('common.unavailable') : t('records.loadFailed') }}</span>
      <NButton size="small" :loading="loading" @click="load">{{ t('common.retry') }}</NButton>
    </div>

    <section ref="panel" class="rg-panel" :aria-busy="loading">
      <p v-if="retention" class="rec-retention" data-testid="records-retention">
        <AppIcon name="clock" :size="12" /><span>{{ summaryText(t, retention) }}</span>
      </p>
      <form class="rec-filters" role="search" data-testid="filters" @submit.prevent>
        <label v-if="blueprints.length" class="rg-field">
          <span class="label">{{ t('records.filterBlueprint') }}</span>
          <select
            class="rg-input"
            :value="filters.blueprint"
            data-testid="filter-blueprint"
            @change="setFilter('blueprint', ($event.target as HTMLSelectElement).value)"
          >
            <option value="">{{ t('records.allBlueprints') }}</option>
            <option v-for="b in blueprints" :key="b.id" :value="String(b.id)">{{ b.name }}</option>
          </select>
        </label>
        <div class="rg-field">
          <span class="label" id="rec-event">{{ t('records.filterEvent') }}</span>
          <div class="rg-seg" role="group" aria-labelledby="rec-event">
            <button type="button" :aria-pressed="filters.event === ''" data-testid="filter-event-all" @click="setFilter('event', '')">
              {{ t('records.allEvents') }}
            </button>
            <button
              v-for="e in EVENTS"
              :key="e"
              type="button"
              :aria-pressed="filters.event === e"
              :data-testid="`filter-event-${e}`"
              @click="setFilter('event', e)"
            >
              {{ t(`blueprintTerms.event.${e}`) }}
            </button>
          </div>
        </div>
        <div class="rg-field rec-labels">
          <span id="rec-labels" class="label">{{ t('records.filterLabel') }} <span class="muted">· {{ t('records.filterLabelHint', { n: MAX_LABELS }) }}</span></span>
          <LabelsInput
            :value="filters.labels"
            :max="MAX_LABELS"
            :max-length="LABEL_LENGTH"
            trim
            :label="t('records.filterLabel')"
            describedby="rec-labels"
            testid="filter-label"
            @update="(v) => setFilter('labels', v)"
          />
        </div>
        <label class="rg-field">
          <span class="label">{{ t('records.since') }}</span>
          <input
            type="datetime-local"
            class="rg-input mono"
            :value="filters.since"
            data-testid="filter-since"
            @change="setFilter('since', ($event.target as HTMLInputElement).value)"
          />
        </label>
        <label class="rg-field">
          <span class="label">{{ t('records.until') }}</span>
          <input
            type="datetime-local"
            class="rg-input mono"
            :value="filters.until"
            data-testid="filter-until"
            @change="setFilter('until', ($event.target as HTMLInputElement).value)"
          />
        </label>
        <span class="rec-actions">
          <NButton v-if="filtered" size="small" class="rg-subtle" data-testid="clear-filters" @click="clearFilters">
            <AppIcon name="cross" :size="12" />{{ t('records.clear') }}
          </NButton>
          <NButton size="small" class="rg-subtle" :loading="loading" data-testid="records-refresh" @click="load">
            <AppIcon name="refresh" :size="13" />{{ t('records.refresh') }}
          </NButton>
        </span>
      </form>

      <div class="rg-table-wrap">
        <table class="rg-table rec-table">
          <thead>
            <tr>
              <th scope="col">{{ t('records.time') }}</th>
              <th scope="col">{{ t('records.blueprint') }}</th>
              <th scope="col">{{ t('records.subject') }}</th>
              <th scope="col">{{ t('records.excerpt') }}</th>
              <th scope="col">{{ t('records.label') }}</th>
              <th scope="col" class="end"><span class="sr-only">{{ t('llmUpstreams.actions') }}</span></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in items" :key="r.id" :data-testid="`record-${r.id}`">
              <td class="lead rec-when">
                <span class="mono rec-time">{{ dateTime(r.created_at) }}</span>
                <span class="rec-tags">
                  <span class="badge compact">{{ t(`blueprintTerms.event.${r.event}`) }}</span>
                  <span v-if="r.edited" class="badge compact tone-warning">{{ t('records.edited') }}</span>
                  <span
                    v-if="r.summary.failed"
                    class="badge compact tone-red rec-failed"
                    tabindex="0"
                    :title="failedAt(r.summary.failed)"
                    :aria-label="`${t('records.failed')}: ${failedAt(r.summary.failed)}`"
                    :data-testid="`failed-${r.id}`"
                    ><AppIcon name="warn" :size="11" />{{ t('records.failed') }}</span
                  >
                </span>
              </td>
              <td class="rec-blueprint" :data-label="t('records.blueprint')" :data-testid="`blueprint-${r.id}`">
                <span class="rec-blueprint-name" :title="r.blueprint_name">{{ r.blueprint_name }}</span>
                <small class="mono">v{{ r.version }}</small>
              </td>
              <td class="rec-subject" :data-label="t('records.subject')" :data-testid="`subject-${r.id}`">
                <span class="rec-subject-name" :title="r.summary.subject?.name || undefined">{{ r.summary.subject?.name || t('common.unknown') }}</span>
                <small v-if="r.summary.subject?.username" class="mono">@{{ r.summary.subject.username }}</small>
              </td>
              <td class="rec-excerpt" :data-label="t('records.excerpt')">
                <span class="rec-excerpt-text" :data-testid="`excerpt-${r.id}`">{{ r.summary.excerpt }}</span>
              </td>
              <td class="rec-labels-cell" :data-label="t('records.label')">
                <ul v-if="r.labels?.length" class="rec-label-list" :data-testid="`labels-${r.id}`">
                  <li v-for="(l, i) in r.labels" :key="i" class="badge compact tone-accent rec-label" :title="l" :data-testid="`label-${r.id}-${i}`">{{ l }}</li>
                </ul>
                <span v-else class="muted" :data-testid="`labels-${r.id}`">{{ t('records.noLabel') }}</span>
              </td>
              <td class="end">
                <RouterLink :to="detailLink(r)" class="rg-link" :aria-label="t('records.openNamed', { id: r.id })" :data-testid="`open-${r.id}`">
                  {{ t('records.open') }}<AppIcon name="arrow" :size="13" />
                </RouterLink>
              </td>
            </tr>
            <tr v-if="loaded && items.length === 0" class="placeholder" data-testid="records-empty">
              <td colspan="6">
                <template v-if="filtered">{{ t('records.noMatch') }}</template>
                <template v-else>
                  <strong class="rec-empty-title">{{ t('records.empty') }}</strong>
                  <span>{{ t('records.emptyHint') }}</span>
                </template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="!loaded && loading" class="rg-more"><NSpin size="small" />{{ t('common.loading') }}</div>
      <ListPager v-else-if="loaded" :page="pageNo" :total="total" :page-size="PAGE_SIZE" :disabled="loading" @update:page="turnPage" />
    </section>
  </template>
</template>

<style scoped>
.rec-retention {
  display: flex;
  align-items: center;
  gap: 7px;
  margin: 0;
  padding: 8px 15px;
  border-bottom: 1px solid var(--edge);
  border-radius: var(--radius) var(--radius) 0 0;
  background: var(--surface-2);
  color: var(--muted);
  font-size: 11px;
}
.rec-retention > .icon {
  flex: none;
}
.rec-filters {
  display: flex;
  flex-wrap: wrap;
  align-items: end;
  gap: 11px 14px;
  padding: 12px 15px;
  border-bottom: 1px solid var(--edge);
}
.rec-filters .rg-field {
  flex: 0 1 auto;
}
.rec-filters select.rg-input {
  min-width: 150px;
}
.rec-filters input[type='datetime-local'] {
  width: 196px;
  font-size: 11px;
}
.rec-labels {
  width: 300px;
  max-width: 100%;
}
.rec-labels-cell {
  max-width: 220px;
}
.rec-label-list {
  display: flex;
  flex-wrap: wrap;
  gap: 3px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.rec-actions {
  display: flex;
  gap: 6px;
  margin-left: auto;
}
.rec-when {
  white-space: nowrap;
}
.rec-time {
  display: block;
  color: var(--ink);
  font-size: 12px;
}
.rec-tags {
  display: flex;
  gap: 4px;
  margin-top: 4px;
}
.rec-failed {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  cursor: help;
}
.rec-blueprint-name {
  display: block;
  max-width: 180px;
  overflow: hidden;
  color: var(--ink);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rec-subject-name {
  display: block;
  max-width: 240px;
  overflow: hidden;
  color: var(--ink);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rec-excerpt {
  width: 36%;
}
.rec-table td.end {
  white-space: nowrap;
}
.rec-excerpt-text {
  display: -webkit-box;
  overflow: hidden;
  color: var(--ink);
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  line-clamp: 2;
  overflow-wrap: anywhere;
}
.rec-label {
  max-width: 140px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rec-empty-title {
  display: block;
  margin-bottom: 4px;
  color: var(--ink);
}
@media (max-width: 1150px) {
  .rec-blueprint-name {
    max-width: 110px;
  }
  .rec-subject-name {
    max-width: 140px;
    white-space: normal;
  }
}
@media (max-width: 650px) {
  .rec-filters,
  .rec-retention {
    padding: 10px 9px;
  }
  .rec-filters .rg-field,
  .rec-filters select.rg-input,
  .rec-filters input[type='datetime-local'],
  .rec-filters .rec-labels {
    width: 100%;
    flex-basis: 100%;
  }
  .rec-filters .rg-seg {
    justify-self: start;
  }
  .rec-actions {
    margin-left: 0;
  }
  .rec-when {
    white-space: normal;
  }
  .rec-excerpt {
    width: auto;
    grid-column: 1 / -1;
  }
  .rec-blueprint-name,
  .rec-subject-name {
    max-width: 100%;
  }
}
</style>
