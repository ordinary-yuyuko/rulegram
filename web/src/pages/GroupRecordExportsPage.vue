<script setup lang="ts">
import { computed, h, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'
import { NButton, NSpin, useMessage } from 'naive-ui'
import { cancelRecordExport, deleteRecordExport, listBlueprints, listRecordExports } from '../api/gen/sdk.gen'
import type { RecordExportBody, RecordExportQuota, RecordExportWindow } from '../api/gen/types.gen'
import { HttpError, REASON_HEADER, statusOf, unwrap } from '../api/result'
import { useConfirm } from '../composables/useConfirm'
import { useGroup } from '../composables/useGroup'
import { queryInt, useQueryState } from '../composables/useQueryState'
import { dateTime } from '../format'
import { filterTags, queryOfFilter } from '../recordFilter'
import AppIcon from '../components/AppIcon.vue'
import ListPager from '../components/ListPager.vue'
import PageHead from '../components/PageHead.vue'

const PAGE_SIZE = 20
const REFRESH_MS = 10_000
const MB = 1024 ** 2
const GB = 1024 ** 3

const { t } = useI18n()
const route = useRoute()
const { group } = useGroup()
const { confirm } = useConfirm()
const message = useMessage()

const groupId = computed(() => group.value.id)
const actions = computed(() => group.value.allowed_actions ?? [])
const allowed = computed(() => actions.value.includes('group.records.export') && (group.value.record_exports?.available))
const canViewBlueprints = computed(() => actions.value.includes('group.blueprints.view'))
const recordsLink = computed(() => {
  const { page: _page, ...query } = route.query
  return { name: 'groupRecords', params: { groupId: String(groupId.value) }, query }
})

function resubmitLink(e: RecordExportBody) {
  return { name: 'groupRecords', params: { groupId: String(groupId.value) }, query: { ...queryOfFilter(e.filter ?? {}), export: '1' } }
}

const { values: q, set } = useQueryState({ page: queryInt(1, 1) })
const items = shallowRef<RecordExportBody[]>([])
const total = ref(0)
const quota = shallowRef<RecordExportQuota | null>(null)
const windowInfo = shallowRef<RecordExportWindow | null>(null)
const loading = ref(false)
const loaded = ref(false)
const error = shallowRef<unknown>(null)
const actionError = ref<string | null>(null)
const busyId = ref<number | null>(null)
const panel = ref<HTMLElement | null>(null)
const blueprintNames = shallowRef(new Map<number, string>())

const errorStatus = computed(() => (error.value ? statusOf(error.value) : null))
const notFound = computed(() => !allowed.value || errorStatus.value === 404 || errorStatus.value === 403)
const unfinished = computed(() => items.value.some((e) => e.status === 'queued' || e.status === 'running'))

let generation = 0
let alive = true
let timer: ReturnType<typeof setInterval> | undefined

async function load() {
  if (!alive || !allowed.value) return
  const gen = ++generation
  const page = q.page
  loading.value = true
  try {
    const r = unwrap(await listRecordExports({ path: { group_id: groupId.value }, query: { page, limit: PAGE_SIZE } }))
    if (gen !== generation || !alive) return
    const last = Math.max(1, Math.ceil(r.total / PAGE_SIZE))
    if (!r.items?.length && page > last) {
      set({ page: last })
      return
    }
    items.value = r.items ?? []
    total.value = r.total
    quota.value = r.quota
    windowInfo.value = r.window
    error.value = null
    loaded.value = true
  } catch (err) {
    if (gen === generation && alive) error.value = err
  } finally {
    if (gen === generation && alive) loading.value = false
  }
}

async function loadBlueprints() {
  if (!canViewBlueprints.value || !allowed.value) return
  try {
    const layout = unwrap(await listBlueprints({ path: { group_id: groupId.value } }))
    blueprintNames.value = new Map((layout.folders ?? []).flatMap((f) => f.blueprints ?? []).map((b) => [b.id, b.name]))
  } catch {
    blueprintNames.value = new Map()
  }
}

function visible() {
  return document.visibilityState === 'visible'
}

function tick() {
  if (!visible() || loading.value) return
  void load()
}

function startTimer() {
  if (timer !== undefined || !alive) return
  timer = setInterval(tick, REFRESH_MS)
}

function stopTimer() {
  if (timer === undefined) return
  clearInterval(timer)
  timer = undefined
}

function onVisibilityChange() {
  if (alive && visible() && unfinished.value && !loading.value) void load()
}

watch(unfinished, (on) => {
  if (on) startTimer()
  else stopTimer()
})

watch(
  () => q.page,
  () => void load(),
)

watch(
  groupId,
  () => {
    void load()
    void loadBlueprints()
  },
  { immediate: true },
)

onMounted(() => { document.addEventListener('visibilitychange', onVisibilityChange); })
onBeforeUnmount(() => {
  alive = false
  generation++
  stopTimer()
  document.removeEventListener('visibilitychange', onVisibilityChange)
})

async function turnPage(n: number) {
  set({ page: n })
  await nextTick()
  panel.value?.scrollIntoView?.({ block: 'start', behavior: 'smooth' })
}

const quotaText = computed(() => {
  const q = quota.value
  if (!q) return ''
  if (q.limit < 0) return t('recordExportTerms.quotaUnlimited')
  if (q.limit === 0) return t('recordExportTerms.quotaOff')
  if (q.used >= q.limit) return t('recordExportTerms.quotaUsedUp', { time: dateTime(q.resets_at) })
  return t('recordExportTerms.quotaLeft', { n: q.limit - q.used })
})
const quotaTone = computed(() => {
  const q = quota.value
  if (!q || q.limit < 0) return ''
  return q.limit === 0 || q.used >= q.limit ? 'tone-warning' : ''
})

const windowText = computed(() => {
  const w = windowInfo.value
  if (!w) return ''
  return w.start === w.end
    ? t('recordExportList.windowAllDay', { timezone: w.timezone })
    : t('recordExportList.window', { start: w.start, end: w.end, timezone: w.timezone })
})

function tagsOf(e: RecordExportBody): string[] {
  return filterTags((key, named) => t(key, named ?? {}), e.filter ?? {}, (id) => blueprintNames.value.get(id))
}

function limitText(e: RecordExportBody): string {
  return t(`recordExportTerms.limit.${e.limit.mode}`, { n: e.limit.n ?? 0 })
}

function statusTone(e: RecordExportBody): string {
  switch (e.status) {
    case 'queued':
    case 'running':
      return 'tone-accent'
    case 'ready':
      return 'tone-good'
    case 'failed':
      return 'tone-red'
    default:
      return ''
  }
}

function sizeText(bytes: number | null): string {
  if (bytes === null) return '—'
  if (bytes >= GB) return `${Number((bytes / GB).toFixed(2))} GB`
  const mb = bytes / MB
  return `${Number((bytes > 0 ? Math.max(mb, 0.1) : 0).toFixed(1))} MB`
}

function downloadHref(e: RecordExportBody): string {
  return `/api/groups/${groupId.value}/record-exports/${e.id}/download`
}

async function call(run: () => Promise<{ response?: Response }>) {
  const { response } = await run()
  if (!response?.ok) throw new HttpError(response?.status ?? 0, response?.headers.get(REASON_HEADER) ?? null)
}

function reasonText(err: unknown, fallback: string): string {
  const reason = err instanceof HttpError ? err.reason : null
  if (reason === 'not_queued') return t('recordExportList.notQueued')
  if (reason === 'not_ready') return t('recordExportList.notReady')
  if (reason === 'backend_unavailable') return t('recordExportList.backendUnavailable')
  return fallback
}

function target(e: RecordExportBody) {
  return h('div', { class: 'dialog-target mono' }, `#${e.id} · ${dateTime(e.submitted_at)}`)
}

async function runConfirmed(open: () => Promise<boolean>) {
  try {
    await open()
  } catch {
    return
  }
}

async function cancel(e: RecordExportBody) {
  actionError.value = null
  busyId.value = e.id
  try {
    await call(() => cancelRecordExport({ path: { group_id: groupId.value, export_id: e.id } }))
    message.success(t('recordExportList.canceled'))
  } catch (err) {
    actionError.value = reasonText(err, t('recordExportList.cancelFailed'))
  } finally {
    busyId.value = null
  }
  await load()
}

function askCancel(e: RecordExportBody) {
  return confirm({
    tone: 'warning',
    title: t('recordExportList.cancelTitle'),
    content: () => h('div', { class: 'dialog-body' }, [h('p', t('recordExportList.cancelConfirm')), target(e)]),
    positiveText: t('recordExportList.cancelRun'),
    negativeText: t('recordExportList.cancelKeep'),
    action: () => cancel(e),
  })
}

async function remove(e: RecordExportBody) {
  actionError.value = null
  busyId.value = e.id
  try {
    await call(() => deleteRecordExport({ path: { group_id: groupId.value, export_id: e.id } }))
    message.success(t('recordExportList.deleted'))
  } catch (err) {
    actionError.value = reasonText(err, t('recordExportList.deleteFailed'))
  } finally {
    busyId.value = null
  }
  await load()
}

function askDelete(e: RecordExportBody) {
  return confirm({
    tone: 'danger',
    title: t('recordExportList.deleteTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('recordExportList.deleteConfirm')),
        h('p', { class: 'dialog-warn' }, t('recordExportList.deleteIrreversible')),
        target(e),
      ]),
    positiveText: t('recordExportList.deleteRun'),
    action: () => remove(e),
  })
}
</script>

<template>
  <PageHead
    index="04"
    :section="group.title || t('groupTerms.untitled')"
    :title="t('recordExportList.title')"
  >
    {{ t('recordExportList.desc') }}
    <template
      v-if="!notFound"
      #actions
    >
      <RouterLink
        :to="recordsLink"
        class="rg-link exp-back"
        data-testid="exports-back"
      ><AppIcon
        name="arrow"
        :size="13"
        class="flip"
      />{{ t('recordExportList.backToRecords') }}</RouterLink>
    </template>
  </PageHead>

  <section
    v-if="notFound"
    class="rg-state"
    data-testid="exports-not-found"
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
      data-testid="exports-load-error"
    >
      <AppIcon
        name="warn"
        :size="16"
      />
      <span>{{ errorStatus === 503 ? t('common.unavailable') : t('recordExportList.loadFailed') }}</span>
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
      class="rg-panel"
      :aria-busy="loading"
    >
      <div class="exp-meta">
        <p
          v-if="quota"
          class="exp-quota"
          :class="quotaTone"
          data-testid="exports-quota"
        >
          <span class="badge">{{ t(`recordExportTerms.period.${quota.period}`) }}</span>
          <span class="exp-quota-text">{{ quotaText }}</span>
        </p>
        <p
          v-if="windowInfo"
          class="exp-window"
          data-testid="exports-window"
        >
          <AppIcon
            name="clock"
            :size="12"
          />
          <span>{{ windowText }}</span>
          <span
            class="exp-sep"
            aria-hidden="true"
          >·</span>
          <span
            v-if="windowInfo.open"
            class="exp-open"
          ><i class="dot" />{{ t('recordExportList.windowOpen') }}</span>
          <span v-else-if="windowInfo.next_open_at">{{ t('recordExportList.nextOpen', { time: dateTime(windowInfo.next_open_at) }) }}</span>
        </p>
        <NButton
          size="small"
          class="rg-subtle exp-refresh"
          :loading="loading"
          data-testid="exports-refresh"
          @click="load"
        >
          <AppIcon
            name="refresh"
            :size="13"
          />{{ t('records.refresh') }}
        </NButton>
      </div>

      <div
        v-if="actionError"
        class="rg-notice tone-red"
        role="alert"
        data-testid="exports-action-error"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ actionError }}</span>
        <NButton
          size="tiny"
          quaternary
          :aria-label="t('common.close')"
          @click="actionError = null"
        >
          <AppIcon
            name="cross"
            :size="12"
          />
        </NButton>
      </div>

      <div class="rg-table-wrap exp-wrap">
        <table class="rg-table exp-table">
          <thead>
            <tr>
              <th scope="col">
                {{ t('recordExportList.submittedAt') }}
              </th>
              <th scope="col">
                {{ t('recordExportList.submittedBy') }}
              </th>
              <th scope="col">
                {{ t('recordExportList.filter') }}
              </th>
              <th scope="col">
                {{ t('recordExportList.limit') }}
              </th>
              <th scope="col">
                {{ t('recordExportList.images') }}
              </th>
              <th scope="col">
                {{ t('recordExportList.redaction') }}
              </th>
              <th scope="col">
                {{ t('recordExportList.status') }}
              </th>
              <th
                scope="col"
                class="end"
              >
                {{ t('recordExportList.records') }}
              </th>
              <th
                scope="col"
                class="end"
              >
                {{ t('recordExportList.size') }}
              </th>
              <th scope="col">
                {{ t('recordExportList.expiresAt') }}
              </th>
              <th
                scope="col"
                class="end"
              >
                {{ t('recordExportList.actions') }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="e in items"
              :key="e.id"
              :class="{ 'exp-raw': e.redaction === null }"
              :data-testid="`export-${e.id}`"
            >
              <td class="lead">
                <span
                  class="mono exp-time"
                  :data-testid="`submitted-${e.id}`"
                >{{ dateTime(e.submitted_at) }}</span>
                <small class="mono">#{{ e.id }}</small>
              </td>
              <td
                :data-label="t('recordExportList.submittedBy')"
                :data-testid="`submitter-${e.id}`"
              >
                <span
                  v-if="e.submitted_by"
                  class="exp-name"
                  :title="e.submitted_by.name"
                >{{ e.submitted_by.name }}</span>
                <span
                  v-else
                  class="muted"
                >{{ t('common.unknown') }}</span>
              </td>
              <td
                :data-label="t('recordExportList.filter')"
                :data-testid="`filter-${e.id}`"
              >
                <span
                  v-if="tagsOf(e).length"
                  class="exp-tags"
                >
                  <span
                    v-for="(tag, i) in tagsOf(e)"
                    :key="i"
                    class="badge compact exp-tag"
                    :title="tag"
                  >{{ tag }}</span>
                </span>
                <span
                  v-else
                  class="muted"
                >{{ t('recordExportList.noFilter') }}</span>
              </td>
              <td
                :data-label="t('recordExportList.limit')"
                :data-testid="`limit-${e.id}`"
                class="exp-nowrap"
              >
                {{ limitText(e) }}
              </td>
              <td
                :data-label="t('recordExportList.images')"
                :data-testid="`images-${e.id}`"
                class="exp-nowrap"
              >
                <span :class="{ muted: !e.with_images }">{{ e.with_images ? t('recordExportList.withImages') : t('recordExportList.withoutImages') }}</span>
              </td>
              <td
                :data-label="t('recordExportList.redaction')"
                :data-testid="`redaction-${e.id}`"
              >
                <span
                  v-if="e.redaction === null"
                  class="badge tone-warning exp-loud"
                ><AppIcon
                  name="warn"
                  :size="11"
                />{{ t('recordExportList.notRedacted') }}</span>
                <span
                  v-else-if="e.redaction.length === 0"
                  class="muted"
                >{{ t('recordExportList.redactionNone') }}</span>
                <span
                  v-else
                  class="exp-tags"
                >
                  <span
                    v-for="r in e.redaction"
                    :key="r"
                    class="badge compact"
                  >{{ t(`recordExportTerms.redaction.${r}`) }}</span>
                </span>
              </td>
              <td
                :data-label="t('recordExportList.status')"
                :data-testid="`status-${e.id}`"
              >
                <span class="exp-status">
                  <span
                    class="badge compact"
                    :class="statusTone(e)"
                  >
                    <NSpin
                      v-if="e.status === 'running'"
                      :size="9"
                      class="exp-spin"
                    />{{ t(`recordExportTerms.status.${e.status}`) }}
                  </span>
                  <span
                    v-if="!e.counts_toward_limit"
                    class="badge compact"
                  >{{ t('recordExportList.notCounted') }}</span>
                </span>
                <small
                  v-if="e.status === 'queued'"
                  class="mono"
                >{{ t('recordExportList.ahead', { n: e.ahead ?? 0 }) }}</small>
                <small
                  v-else-if="e.status === 'running'"
                  class="mono"
                >{{ t('recordExportList.progress', { n: e.progress }) }}</small>
                <template v-else-if="e.status === 'failed' && e.fail_reason">
                  <small class="exp-fail">{{ t(`recordExportTerms.failReason.${e.fail_reason}`) }}</small>
                  <small v-if="e.fail_reason === 'too_large'">{{ t('recordExportList.tooLargeHint') }}</small>
                </template>
              </td>
              <td
                class="end"
                :data-label="t('recordExportList.records')"
                :data-testid="`records-${e.id}`"
              >
                <template v-if="e.records !== null">
                  <span class="mono">{{
                    e.records !== e.matched ? t('recordExportList.recordsOfMatched', { records: e.records, matched: e.matched }) : t('recordExportList.recordsN', { n: e.records })
                  }}</span>
                  <small
                    v-if="e.with_images && e.images !== null"
                    class="mono"
                  >{{ t('recordExportList.imagesN', { n: e.images }) }}</small>
                  <small
                    v-if="e.skipped_records"
                    class="mono exp-skip"
                  >{{ t('recordExportList.skippedRecords', { n: e.skipped_records }) }}</small>
                  <small
                    v-if="e.skipped_images"
                    class="mono exp-skip"
                  >{{ t('recordExportList.skippedImages', { n: e.skipped_images }) }}</small>
                </template>
                <span
                  v-else
                  class="muted mono"
                >—</span>
              </td>
              <td
                class="end mono exp-nowrap"
                :data-label="t('recordExportList.size')"
                :data-testid="`size-${e.id}`"
              >
                <span :class="{ muted: e.size_bytes === null }">{{ sizeText(e.size_bytes) }}</span>
              </td>
              <td
                :data-label="t('recordExportList.expiresAt')"
                :data-testid="`expires-${e.id}`"
                class="mono exp-nowrap"
              >
                <span v-if="e.expires_at">{{ dateTime(e.expires_at) }}</span>
                <span
                  v-else
                  class="muted"
                >—</span>
              </td>
              <td
                class="end"
                :data-testid="`actions-${e.id}`"
              >
                <span class="rg-actions">
                  <NButton
                    v-if="e.status === 'queued'"
                    size="small"
                    class="rg-subtle"
                    :loading="busyId === e.id"
                    :disabled="busyId !== null"
                    :data-testid="`cancel-${e.id}`"
                    @click="runConfirmed(() => askCancel(e))"
                  >
                    {{ t('recordExportList.cancel') }}
                  </NButton>
                  <template v-else-if="e.status === 'ready'">
                    <NButton
                      tag="a"
                      size="small"
                      type="primary"
                      :href="downloadHref(e)"
                      :data-testid="`download-${e.id}`"
                    >
                      {{ t('recordExportList.download') }}
                    </NButton>
                    <NButton
                      size="small"
                      class="rg-danger"
                      :loading="busyId === e.id"
                      :disabled="busyId !== null"
                      :data-testid="`delete-${e.id}`"
                      @click="runConfirmed(() => askDelete(e))"
                    >
                      <AppIcon
                        name="trash"
                        :size="13"
                      />{{ t('recordExportList.delete') }}
                    </NButton>
                  </template>
                  <RouterLink
                    v-else-if="e.status === 'failed'"
                    :to="resubmitLink(e)"
                    class="rg-link exp-resubmit"
                    :data-testid="`resubmit-${e.id}`"
                  >{{
                    t('recordExportList.resubmit')
                  }}</RouterLink>
                </span>
              </td>
            </tr>
            <tr
              v-if="loaded && items.length === 0"
              class="placeholder"
              data-testid="exports-empty"
            >
              <td colspan="11">
                <strong class="exp-empty">{{ t('recordExportList.empty') }}</strong>
                <span>{{ t('recordExportList.emptyHint') }}</span>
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
</template>

<style scoped>
.exp-back {
  font-size: 12px;
}
.flip {
  transform: scaleX(-1);
}
.exp-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 9px 20px;
  padding: 12px 15px;
  border-bottom: 1px solid var(--edge);
}
.exp-refresh {
  margin-left: auto;
}
.exp-quota {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--ink);
  font-size: 12px;
  font-weight: 550;
}
.exp-quota.tone-warning .exp-quota-text {
  color: var(--warning);
}
.exp-window {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
  color: var(--muted);
  font-size: 11.5px;
}
.exp-sep {
  color: var(--edge-strong);
}
.exp-open {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--good);
  font-weight: 550;
}
.exp-wrap {
  overflow-x: auto;
}
.exp-time {
  white-space: nowrap;
  font-size: 12px;
  color: var(--ink);
}
.exp-name {
  display: block;
  max-width: 160px;
  overflow: hidden;
  color: var(--ink);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.exp-nowrap {
  white-space: nowrap;
}
.exp-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  max-width: 280px;
}
.exp-tag {
  max-width: 220px;
  overflow: hidden;
  text-overflow: ellipsis;
  display: inline-block;
}
.exp-loud {
  font-weight: 650;
}
.exp-raw td.lead {
  box-shadow: inset 2px 0 0 var(--warning);
}
.exp-status {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
.exp-spin {
  margin-right: 1px;
}
.exp-fail {
  color: var(--red) !important;
}
.exp-skip {
  color: var(--warning) !important;
}
.exp-resubmit {
  font-size: 12px;
  white-space: nowrap;
}
.exp-empty {
  display: block;
  margin-bottom: 3px;
  color: var(--ink);
  font-weight: 550;
}
@media (max-width: 650px) {
  .exp-meta {
    padding: 10px 9px;
  }
  .exp-tags,
  .exp-name {
    max-width: 100%;
  }
  .exp-nowrap {
    white-space: normal;
  }
}
</style>
