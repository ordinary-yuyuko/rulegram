<script setup lang="ts">
import { computed, h, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { NButton, NSpin, useMessage } from 'naive-ui'
import { deleteExecutionRecords, getGroupRetention, listBlueprints, listExecutionRecords } from '../api/gen/sdk.gen'
import type { BlueprintItem, DeleteExecutionRecordsFilter, ExecutionRecordItem, FailedSummary, RetentionPair } from '../api/gen/types.gen'
import { statusOf, unwrap } from '../api/result'
import { useConfirm } from '../composables/useConfirm'
import { useGroup } from '../composables/useGroup'
import { queryInt, queryList, queryString, useQueryState, type QueryField } from '../composables/useQueryState'
import { useRowLink } from '../composables/useRowLink'
import { dateTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import ExecBotLabel from '../components/ExecBotLabel.vue'
import LabelsInput from '../components/LabelsInput.vue'
import ListPager from '../components/ListPager.vue'
import RecordExportDialog from '../components/RecordExportDialog.vue'
import PageHead from '../components/PageHead.vue'
import { summaryText } from '../components/retention/limits'
import { EVENTS, type EventKind } from '../blueprint/config'
import { useTraceText } from '../blueprint/trace'
import { badRange, filterOf, filterTags, LABEL_LENGTH, MAX_LABELS, type Filters } from '../recordFilter'

type Notice = { tone: 'tone-red' | 'tone-warning'; text: string; id: 'delete-error' | 'delete-result' }
type Bulk = { total: number; deleted: number; stopping: boolean }

const PAGE_SIZE = 50

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const openRow = useRowLink()
const { group } = useGroup()
const text = useTraceText()
const { confirm } = useConfirm()
const message = useMessage()

function failedAt(f: FailedSummary) {
  return t('records.failedAt', { node: f.node, reason: text.failure({ category: f.category, reason: f.reason }) })
}

const groupId = computed(() => group.value.id)
const canViewBlueprints = computed(() => (group.value.allowed_actions ?? []).includes('group.blueprints.view'))
const canDelete = computed(() => (group.value.allowed_actions ?? []).includes('group.records.delete'))
const exportsAvailable = computed(() => group.value.record_exports?.available)
const canExport = computed(() => exportsAvailable.value && (group.value.allowed_actions ?? []).includes('group.records.export'))
const exportOpen = ref(false)
const exportListLink = computed(() => ({ name: 'groupRecordExports', params: { groupId: String(groupId.value) }, query: listQuery.value }))

function exported() {
  void router.push(exportListLink.value)
}

const labelsField: QueryField<string[]> = {
  ...queryList(),
  parse: (raw) => [...new Set(queryList().parse(raw))].slice(0, MAX_LABELS),
}
const eventField: QueryField<'' | EventKind> = {
  default: '',
  parse: (raw) => {
    const v = queryString().parse(raw)
    return (EVENTS as string[]).includes(v) ? (v as EventKind) : ''
  },
  format: (v) => v,
}
const blueprintField: QueryField<string> = {
  ...queryString(),
  parse: (raw) => {
    const v = queryString().parse(raw)
    return /^\d+$/.test(v) ? v : ''
  },
}

const { values: q, set } = useQueryState({
  blueprint: blueprintField,
  event: eventField,
  label: labelsField,
  since: queryString(),
  until: queryString(),
  page: queryInt(1, 1),
})
const filters = computed<Filters>(() => ({ blueprint: q.blueprint, event: q.event, labels: q.label, since: q.since, until: q.until }))
const rangeBad = computed(() => badRange(filters.value))
const labelProblem = ref<string | null>(null)
const blueprints = ref<BlueprintItem[]>([])

const items = shallowRef<ExecutionRecordItem[]>([])
const total = ref(0)
const loading = ref(false)
const loaded = ref(false)
const error = shallowRef<unknown>(null)
const panel = ref<HTMLElement | null>(null)
const wrap = ref<HTMLElement | null>(null)

const errorStatus = computed(() => (error.value ? statusOf(error.value) : null))
const filtered = computed(() => Object.values(filters.value).some((v) => (Array.isArray(v) ? v.length > 0 : v !== '')))

function queryOf(f: Filters, page: number, limit: number) {
  const { labels, ...rest } = filterOf(f)
  return { page, limit, ...rest, ...(labels ? { label: labels } : {}) }
}

let generation = 0

async function load() {
  const gen = ++generation
  const f = filters.value
  const page = q.page
  if (labelProblem.value !== null) return
  selected.value = []
  if (rangeBad.value) {
    loading.value = false
    items.value = []
    total.value = 0
    loaded.value = false
    error.value = null
    return
  }
  loading.value = true
  try {
    const r = unwrap(await listExecutionRecords({ path: { group_id: groupId.value }, query: queryOf(f, page, PAGE_SIZE) }))
    if (gen !== generation) return
    const last = Math.max(1, Math.ceil(r.total / PAGE_SIZE))
    if (!r.items?.length && page > last) {
      set({ page: last })
      return
    }
    items.value = r.items ?? []
    total.value = r.total
    error.value = null
    loaded.value = true
  } catch (err) {
    if (gen !== generation) return
    error.value = err
    items.value = []
    total.value = 0
    loaded.value = false
  } finally {
    if (gen === generation) loading.value = false
  }
}

function onLabelProblem(p: string | null) {
  const was = labelProblem.value
  labelProblem.value = p
  if (was !== null && p === null) void load()
}

function setFilter<K extends keyof Filters>(key: K, value: Filters[K]) {
  if (filters.value[key] === value) return
  set({ [key === 'labels' ? 'label' : key]: value, page: 1 })
}

function clearFilters() {
  set({ blueprint: '', event: '', label: [], since: '', until: '', page: 1 })
}

async function turnPage(n: number) {
  set({ page: n })
  await nextTick()
  panel.value?.scrollIntoView?.({ block: 'start', behavior: 'smooth' })
}

const listQuery = computed(() => {
  const { page: _page, from: _from, export: _export, ...rest } = route.query
  return rest
})

watch(
  () => JSON.stringify([filters.value, q.page]),
  () => void load().then(() => wrap.value?.scrollTo?.({ top: 0 })),
)

if (route.query.export !== undefined) {
  const { export: _export, ...rest } = route.query
  exportOpen.value = canExport.value
  void router.replace({ query: rest })
}

async function loadBlueprints() {
  if (!canViewBlueprints.value) return
  try {
    const layout = unwrap(await listBlueprints({ path: { group_id: groupId.value } }))
    blueprints.value = (layout.folders ?? []).flatMap((f) => f.blueprints ?? [])
  } catch {
    blueprints.value = []
  }
}

const selected = ref<number[]>([])
const bulk = ref<Bulk | null>(null)
const counting = ref(false)
const deletingIds = ref(false)
const notice = ref<Notice | null>(null)
let stopped = false
let alive = true

const busy = computed(() => bulk.value !== null || counting.value || deletingIds.value)
const allPicked = computed(() => items.value.length > 0 && items.value.every((r) => selected.value.includes(r.id)))
const somePicked = computed(() => selected.value.length > 0 && !allPicked.value)
const progress = computed(() => (bulk.value && bulk.value.total > 0 ? Math.min(100, (bulk.value.deleted / bulk.value.total) * 100) : 0))

function pick(id: number, on: boolean) {
  const rest = selected.value.filter((x) => x !== id)
  selected.value = on ? items.value.map((r) => r.id).filter((x) => x === id || rest.includes(x)) : rest
}

function pickAll(on: boolean) {
  selected.value = on ? items.value.map((r) => r.id) : []
}

function confirmBody(lines: string[], tags: string[] = []) {
  const all = exportsAvailable.value ? [...lines, t('records.deleteExported')] : lines
  const list = tags.length ? [h('ul', tags.map((x) => h('li', x)))] : []
  return () => h('div', { class: 'dialog-body' }, [...list, ...all.map((l) => h('p', l)), h('p', { class: 'dialog-warn' }, t('records.deleteIrreversible'))])
}

function blueprintName(id: number) {
  return blueprints.value.find((b) => b.id === id)?.name
}

async function askDeleteSelected() {
  const ids = [...selected.value]
  if (!ids.length || busy.value) return
  await confirm({
    tone: 'danger',
    title: t('records.deleteTitle'),
    content: confirmBody([t('records.deleteSelectedConfirm', { n: ids.length })]),
    positiveText: t('records.delete'),
    action: () => deleteSelected(ids),
  })
}

async function deleteSelected(ids: number[]) {
  notice.value = null
  deletingIds.value = true
  try {
    const r = unwrap(await deleteExecutionRecords({ path: { group_id: groupId.value }, body: { ids } }))
    message.success(t('records.deletedN', { n: r.deleted }))
  } catch {
    notice.value = { tone: 'tone-red', text: t('records.deleteFailed'), id: 'delete-result' }
  } finally {
    deletingIds.value = false
  }
  await load()
}

async function askDeleteFiltered() {
  if (busy.value) return
  const id = groupId.value
  const f = filters.value
  const hasFilter = filtered.value
  notice.value = null
  counting.value = true
  let total = 0
  let maxId = 0
  try {
    const r = unwrap(await listExecutionRecords({ path: { group_id: id }, query: queryOf(f, 1, 1) }))
    total = r.total
    maxId = r.items?.[0]?.id ?? 0
  } catch {
    notice.value = { tone: 'tone-red', text: t('records.countFailed'), id: 'delete-error' }
    return
  } finally {
    counting.value = false
  }
  if (total === 0 || maxId === 0) {
    message.info(t('records.nothingToDelete'))
    return
  }
  const filter = filterOf(f)
  await confirm({
    tone: 'danger',
    title: t('records.deleteTitle'),
    content: confirmBody(
      [hasFilter ? t('records.deleteFilteredConfirm', { n: total }) : t('records.deleteAllConfirm', { n: total }), t('records.deleteInRounds')],
      hasFilter ? filterTags(t, filter, blueprintName) : [],
    ),
    positiveText: t('records.delete'),
    action: () => {
      void deleteFiltered(id, filter, maxId, total)
      return Promise.resolve()
    },
  })
}

async function deleteFiltered(id: number, filter: DeleteExecutionRecordsFilter, maxId: number, total: number) {
  stopped = false
  const run: Bulk = { total, deleted: 0, stopping: false }
  bulk.value = run
  let outcome: 'done' | 'stopped' | 'failed' = 'done'
  try {
    for (;;) {
      if (stopped) {
        outcome = 'stopped'
        break
      }
      const r = unwrap(await deleteExecutionRecords({ path: { group_id: id }, body: { filter, max_id: maxId } }))
      run.deleted += r.deleted
      bulk.value = { ...run, stopping: stopped }
      if (r.remaining === 0) break
      if (r.deleted === 0) {
        outcome = 'stopped'
        break
      }
    }
  } catch {
    outcome = 'failed'
  }
  bulk.value = null
  if (!alive) return
  if (outcome === 'done') message.success(t('records.deletedN', { n: run.deleted }))
  else if (outcome === 'stopped') notice.value = { tone: 'tone-warning', text: t('records.stopped', { n: run.deleted }), id: 'delete-result' }
  else notice.value = { tone: 'tone-red', text: t('records.partFailed', { n: run.deleted }), id: 'delete-result' }
  if (id === groupId.value) await load()
}

function stop() {
  stopped = true
  if (bulk.value) bulk.value = { ...bulk.value, stopping: true }
}

onBeforeUnmount(() => {
  stopped = true
  alive = false
})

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
  <PageHead
    index="04"
    :section="group.title || t('groupTerms.untitled')"
    :title="t('records.title')"
  >
    {{ t('records.desc') }}
  </PageHead>

  <section
    v-if="errorStatus === 404 || errorStatus === 403"
    class="rg-state"
    data-testid="records-not-found"
  >
    <AppIcon
      name="search"
      :size="22"
    />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('records.noAccessDesc') }}</p>
    <RouterLink
      :to="`/groups/${groupId}`"
      class="rg-link"
    >{{ t('records.backToGroupHome') }}<AppIcon
      name="arrow"
      :size="13"
    /></RouterLink>
  </section>

  <template v-else>
    <div
      v-if="errorStatus !== null"
      class="rg-notice tone-red"
      role="alert"
      data-testid="records-load-error"
    >
      <AppIcon
        name="warn"
        :size="16"
      />
      <span>{{ errorStatus === 503 ? t('common.unavailable') : t('records.loadFailed') }}</span>
      <NButton
        size="small"
        :loading="loading"
        @click="load"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>

    <section
      ref="panel"
      class="rg-panel rg-fill"
      :aria-busy="loading"
    >
      <p
        v-if="retention"
        class="rec-retention"
        data-testid="records-retention"
      >
        <AppIcon
          name="clock"
          :size="12"
        /><span>{{ summaryText(t, retention) }}</span>
      </p>
      <form
        class="rec-filters"
        role="search"
        data-testid="filters"
        @submit.prevent
      >
        <label
          v-if="blueprints.length"
          class="rg-field"
        >
          <span class="label">{{ t('records.filterBlueprint') }}</span>
          <select
            class="rg-input"
            :value="filters.blueprint"
            data-testid="filter-blueprint"
            @change="setFilter('blueprint', ($event.target as HTMLSelectElement).value)"
          >
            <option value="">{{ t('records.allBlueprints') }}</option>
            <option
              v-for="b in blueprints"
              :key="b.id"
              :value="String(b.id)"
            >{{ b.name }}</option>
          </select>
        </label>
        <div class="rg-field">
          <span
            id="rec-event"
            class="label"
          >{{ t('records.filterEvent') }}</span>
          <div
            class="rg-seg"
            role="group"
            aria-labelledby="rec-event"
          >
            <button
              type="button"
              :aria-pressed="filters.event === ''"
              data-testid="filter-event-all"
              @click="setFilter('event', '')"
            >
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
          <span
            id="rec-labels"
            class="label"
          >{{ t('records.filterLabel') }} <span class="muted">· {{ t('records.filterLabelHint', { n: MAX_LABELS }) }}</span></span>
          <LabelsInput
            :value="filters.labels"
            :max="MAX_LABELS"
            :max-length="LABEL_LENGTH"
            trim
            :label="t('records.filterLabel')"
            describedby="rec-labels"
            testid="filter-label"
            @update="(v) => setFilter('labels', v)"
            @problem="onLabelProblem"
          />
        </div>
        <span
          class="rec-break"
          aria-hidden="true"
        />
        <label class="rg-field">
          <span class="label">{{ t('records.since') }}</span>
          <input
            type="datetime-local"
            class="rg-input mono"
            :value="filters.since"
            :aria-invalid="rangeBad || undefined"
            :aria-describedby="rangeBad ? 'rec-range-error' : undefined"
            data-testid="filter-since"
            @change="setFilter('since', ($event.target as HTMLInputElement).value)"
          >
        </label>
        <label class="rg-field">
          <span class="label">{{ t('records.until') }}</span>
          <input
            type="datetime-local"
            class="rg-input mono"
            :value="filters.until"
            :aria-invalid="rangeBad || undefined"
            :aria-describedby="rangeBad ? 'rec-range-error' : undefined"
            data-testid="filter-until"
            @change="setFilter('until', ($event.target as HTMLInputElement).value)"
          >
        </label>
        <p
          v-if="rangeBad"
          id="rec-range-error"
          class="rec-range-error"
          role="alert"
          data-testid="filter-range-error"
        >
          <AppIcon
            name="warn"
            :size="12"
          />{{ t('records.badRange') }}
        </p>
        <span class="rec-actions">
          <template v-if="canExport">
            <NButton
              size="small"
              class="rg-subtle"
              data-testid="records-export"
              @click="exportOpen = true"
            >
              <AppIcon
                name="box"
                :size="13"
              />{{ t('records.export') }}
            </NButton>
            <RouterLink
              v-slot="{ href, navigate }"
              :to="exportListLink"
              custom
            >
              <NButton
                tag="a"
                :href="href"
                size="small"
                class="rg-subtle"
                data-testid="records-export-list"
                @click="navigate"
              >
                <AppIcon
                  name="lines"
                  :size="13"
                />{{ t('records.exportList') }}
              </NButton>
            </RouterLink>
          </template>
          <NButton
            v-if="filtered"
            size="small"
            class="rg-subtle"
            data-testid="clear-filters"
            @click="clearFilters"
          >
            <AppIcon
              name="cross"
              :size="12"
            />{{ t('records.clear') }}
          </NButton>
          <NButton
            size="small"
            class="rg-subtle"
            :loading="loading"
            data-testid="records-refresh"
            @click="load"
          >
            <AppIcon
              name="refresh"
              :size="13"
            />{{ t('records.refresh') }}
          </NButton>
        </span>
      </form>

      <div
        v-if="canDelete"
        class="rec-bulk"
        :class="{ running: bulk }"
        data-testid="records-bulk"
      >
        <template v-if="bulk">
          <div
            class="rec-progress"
            role="status"
            data-testid="delete-progress"
          >
            <span class="rec-progress-label">
              <NSpin :size="12" />{{ bulk.stopping ? t('records.stopping') : t('records.deleting') }}
              <b class="mono">{{ t('records.progress', { done: bulk.deleted, total: bulk.total }) }}</b>
            </span>
            <span
              class="rec-progress-bar"
              aria-hidden="true"
            ><i :style="{ width: `${progress}%` }" /></span>
          </div>
          <NButton
            size="small"
            class="rg-subtle"
            :disabled="bulk.stopping"
            data-testid="delete-stop"
            @click="stop"
          >
            <AppIcon
              name="stop"
              :size="13"
            />{{ t('records.stop') }}
          </NButton>
        </template>
        <template v-else>
          <span
            class="rec-picked"
            :class="{ on: selected.length }"
            data-testid="picked-count"
          >
            {{ selected.length ? t('records.selectedN', { n: selected.length }) : t('records.selectHint') }}
          </span>
          <span class="rec-bulk-actions">
            <NButton
              v-if="selected.length"
              size="small"
              class="rg-danger"
              :loading="deletingIds"
              :disabled="busy"
              data-testid="delete-selected"
              @click="askDeleteSelected"
            >
              <AppIcon
                name="trash"
                :size="13"
              />{{ t('records.deleteSelected', { n: selected.length }) }}
            </NButton>
            <NButton
              size="small"
              class="rg-danger rec-delete-all"
              :loading="counting"
              :disabled="busy"
              data-testid="delete-filtered"
              @click="askDeleteFiltered"
            >
              {{ filtered ? t('records.deleteFiltered') : t('records.deleteAll') }}
            </NButton>
          </span>
        </template>
      </div>
      <div
        v-if="notice"
        class="rg-notice"
        :class="notice.tone"
        role="alert"
        :data-testid="notice.id"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ notice.text }}</span>
        <NButton
          size="tiny"
          quaternary
          :aria-label="t('records.dismiss')"
          @click="notice = null"
        >
          <AppIcon
            name="cross"
            :size="12"
          />
        </NButton>
      </div>

      <div
        ref="wrap"
        class="rg-table-wrap"
      >
        <table class="rg-table rec-table">
          <thead>
            <tr>
              <th
                v-if="canDelete"
                scope="col"
                class="rec-pick"
              >
                <input
                  type="checkbox"
                  class="rg-check"
                  :checked="allPicked"
                  :indeterminate="somePicked"
                  :disabled="busy || items.length === 0"
                  :aria-label="t('records.selectAll')"
                  data-testid="select-all"
                  @change="pickAll(($event.target as HTMLInputElement).checked)"
                >
              </th>
              <th scope="col">
                {{ t('records.time') }}
              </th>
              <th scope="col">
                {{ t('records.blueprint') }}
              </th>
              <th scope="col">
                {{ t('execBot.title') }}
              </th>
              <th scope="col">
                {{ t('records.subject') }}
              </th>
              <th scope="col">
                {{ t('records.excerpt') }}
              </th>
              <th scope="col">
                {{ t('records.label') }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="r in items"
              :key="r.id"
              class="rg-row-link"
              :class="{ picked: selected.includes(r.id) }"
              :data-testid="`record-${r.id}`"
              @click="openRow($event, detailLink(r))"
            >
              <td
                v-if="canDelete"
                class="rec-pick"
                @click.stop
              >
                <input
                  type="checkbox"
                  class="rg-check"
                  :checked="selected.includes(r.id)"
                  :disabled="busy"
                  :aria-label="t('records.selectOne', { id: r.id })"
                  :data-testid="`select-${r.id}`"
                  @change="pick(r.id, ($event.target as HTMLInputElement).checked)"
                >
              </td>
              <td class="lead rec-when">
                <RouterLink
                  :to="detailLink(r)"
                  class="mono rec-time"
                  :aria-label="t('records.openNamed', { id: r.id })"
                  :data-testid="`open-${r.id}`"
                >{{
                  dateTime(r.created_at)
                }}</RouterLink>
                <span class="rec-tags">
                  <span class="badge compact">{{ t(`blueprintTerms.event.${r.event}`) }}</span>
                  <span
                    v-if="r.edited"
                    class="badge compact tone-warning"
                  >{{ t('records.edited') }}</span>
                  <span
                    v-if="r.summary.failed"
                    class="badge compact tone-red rec-failed"
                    tabindex="0"
                    :title="failedAt(r.summary.failed)"
                    :aria-label="`${t('records.failed')}: ${failedAt(r.summary.failed)}`"
                    :data-testid="`failed-${r.id}`"
                  ><AppIcon
                    name="warn"
                    :size="11"
                  />{{ t('records.failed') }}</span>
                </span>
              </td>
              <td
                class="rec-blueprint"
                :data-label="t('records.blueprint')"
                :data-testid="`blueprint-${r.id}`"
              >
                <span
                  class="rec-blueprint-name"
                  :title="r.blueprint_name"
                >{{ r.blueprint_name }}</span>
                <small class="mono">v{{ r.version }}</small>
              </td>
              <td
                class="rec-bot"
                :data-label="t('execBot.title')"
              >
                <ExecBotLabel
                  :bot="r.bot"
                  :testid="`bot-${r.id}`"
                />
              </td>
              <td
                class="rec-subject"
                :data-label="t('records.subject')"
                :data-testid="`subject-${r.id}`"
              >
                <span
                  class="rec-subject-name"
                  :title="r.summary.subject?.name || undefined"
                >{{ r.summary.subject?.name || t('common.unknown') }}</span>
                <small
                  v-if="r.summary.subject?.username"
                  class="mono"
                >@{{ r.summary.subject.username }}</small>
              </td>
              <td
                class="rec-excerpt"
                :data-label="t('records.excerpt')"
              >
                <span
                  class="rec-excerpt-text"
                  :data-testid="`excerpt-${r.id}`"
                >{{ r.summary.excerpt }}</span>
              </td>
              <td
                class="rec-labels-cell"
                :data-label="t('records.label')"
              >
                <ul
                  v-if="r.labels?.length"
                  class="rec-label-list"
                  :data-testid="`labels-${r.id}`"
                >
                  <li
                    v-for="(l, i) in r.labels"
                    :key="i"
                    class="badge compact tone-accent rec-label"
                    :title="l"
                    :data-testid="`label-${r.id}-${i}`"
                  >
                    {{ l }}
                  </li>
                </ul>
                <span
                  v-else
                  class="muted"
                  :data-testid="`labels-${r.id}`"
                >{{ t('records.noLabel') }}</span>
              </td>
            </tr>
            <tr
              v-if="loaded && items.length === 0"
              class="placeholder"
              data-testid="records-empty"
            >
              <td :colspan="canDelete ? 7 : 6">
                <template v-if="filtered">
                  {{ t('records.noMatch') }}
                </template>
                <template v-else>
                  <strong class="rec-empty-title">{{ t('records.empty') }}</strong>
                  <span>{{ t('records.emptyHint') }}</span>
                </template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div
        v-if="!loaded && loading"
        class="rg-more"
      >
        <NSpin size="small" />{{ t('common.loading') }}
      </div>
      <ListPager
        v-else-if="loaded"
        :page="q.page"
        :total="total"
        :page-size="PAGE_SIZE"
        :disabled="loading"
        @update:page="turnPage"
      />
    </section>
  </template>

  <RecordExportDialog
    v-if="canExport"
    v-model:show="exportOpen"
    :group-id="groupId"
    :filters="filters"
    :blueprints="blueprints"
    @submitted="exported"
  />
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
.rec-bulk {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 14px;
  min-height: 43px;
  padding: 6px 15px;
  border-bottom: 1px solid var(--edge);
}
.rec-bulk.running {
  background: color-mix(in srgb, var(--red) 5%, var(--surface));
}
.rec-picked {
  color: var(--muted);
  font-size: 11px;
}
.rec-picked.on {
  color: var(--ink);
  font-weight: 600;
}
.rec-bulk-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-left: auto;
}
.rec-progress {
  display: grid;
  flex: 1 1 260px;
  gap: 6px;
  max-width: 520px;
}
.rec-progress-label {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  color: var(--soft);
  font-size: 11.5px;
}
.rec-progress-label b {
  color: var(--ink);
  font-size: 12px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.rec-progress-bar {
  display: block;
  height: 4px;
  overflow: hidden;
  border: 1px solid var(--edge);
  border-radius: 3px;
  background: var(--surface-2);
}
.rec-progress-bar i {
  display: block;
  height: 100%;
  background: var(--red);
  transition: width 0.3s ease-out;
}
.rec-bulk.running .n-button {
  margin-left: auto;
}
.rec-table .rec-pick {
  width: 38px;
  padding-right: 0;
}
.rec-table tbody tr.picked {
  background: color-mix(in srgb, var(--accent-soft) 58%, var(--surface));
  box-shadow: inset 2px 0 var(--accent);
}
.rec-table tbody tr.picked:hover {
  background: var(--accent-soft);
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
.rec-filters .rec-labels {
  flex: 1 1 300px;
  width: 300px;
  max-width: 100%;
}
.rec-break {
  flex-basis: 100%;
  height: 0;
  margin-top: -11px;
}
.rec-range-error {
  display: flex;
  align-items: center;
  gap: 5px;
  margin: 0;
  color: var(--red);
  font-size: 11px;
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
  text-decoration: none;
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
@media (prefers-reduced-motion: reduce) {
  .rec-progress-bar i {
    transition: none;
  }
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
  .rec-break {
    display: none;
  }
  .rec-bulk {
    padding: 6px 9px;
  }
  .rec-bulk-actions {
    margin-left: 0;
  }
  .rec-table tr {
    position: relative;
  }
  .rec-table td.rec-pick {
    position: absolute;
    top: 10px;
    right: 9px;
    width: auto;
  }
  .rec-table td.rec-pick + td.lead {
    padding-right: 26px;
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
