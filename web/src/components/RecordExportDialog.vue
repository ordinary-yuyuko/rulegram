<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NModal, NSpin, useMessage } from 'naive-ui'
import { createRecordExport, listRecordExports, previewRecordExport } from '../api/gen/sdk.gen'
import type { BlueprintItem, RecordExportBody, RecordExportLimit, RecordExportPreviewBody, RecordExportQuota } from '../api/gen/types.gen'
import { HttpError, unwrap } from '../api/result'
import { EVENTS } from '../blueprint/config'
import { dateTime } from '../format'
import { emptyFilters, filterOf, LABEL_LENGTH, MAX_LABELS, type Filters } from '../recordFilter'
import AppIcon from './AppIcon.vue'
import LabelsInput from './LabelsInput.vue'

type Mode = RecordExportLimit['mode']
type Preview = { state: 'idle' | 'loading' | 'failed' } | { state: 'done'; body: RecordExportPreviewBody }

const REDACTIONS = ['group', 'user_ids', 'names', 'profiles', 'contacts', 'links'] as const
const MODES: Mode[] = ['all', 'newest', 'oldest']
const MODE_LABEL: Record<Mode, string> = { all: 'limitAll', newest: 'limitNewest', oldest: 'limitOldest' }
const PREVIEW_TEXT: Record<Mode, string> = { all: 'previewAll', newest: 'previewNewest', oldest: 'previewOldest' }
const DEBOUNCE_MS = 300
const GB = 1024 ** 3
const MB = 1024 ** 2

const props = withDefaults(defineProps<{ groupId: number; filters: Filters; blueprints?: BlueprintItem[] }>(), { blueprints: () => [] })
const show = defineModel<boolean>('show', { required: true })
const emit = defineEmits<{ submitted: [exp: RecordExportBody] }>()

const { t } = useI18n()
const message = useMessage()

const filters = ref<Filters>(emptyFilters())
const mode = ref<Mode>('all')
const nText = ref('')
const withImages = ref(false)
const redact = ref(true)
const picked = ref<string[]>(['group'])

const quota = ref<RecordExportQuota | null>(null)
const maxBytes = ref<number | null>(null)
const loadFailed = ref(false)
const preview = ref<Preview>({ state: 'idle' })
const submitting = ref(false)
const submitError = ref<unknown>(null)

let previewGen = 0
let loadGen = 0
let timer: ReturnType<typeof setTimeout> | undefined

const nValue = computed(() => (/^\d+$/.test(nText.value.trim()) ? Number(nText.value.trim()) : 0))
const nInvalid = computed(() => mode.value !== 'all' && !(Number.isSafeInteger(nValue.value) && nValue.value >= 1))
const limit = computed<RecordExportLimit>(() => (mode.value === 'all' ? { mode: 'all' } : { mode: mode.value, n: nValue.value }))
const redaction = computed(() => (redact.value ? REDACTIONS.filter((r) => picked.value.includes(r)) : null))
const onlyGroup = computed(() => redact.value && picked.value.length === 1 && picked.value[0] === 'group')

const quotaBlocked = computed(() => !!quota.value && quota.value.limit !== -1 && quota.value.used >= quota.value.limit)
const quotaText = computed(() => {
  const q = quota.value
  if (!q) return null
  if (q.limit === -1) return t('recordExportTerms.quotaUnlimited')
  if (q.limit === 0) return t('recordExportTerms.quotaOff')
  if (q.used >= q.limit) return t('recordExportTerms.quotaUsedUp', { time: dateTime(q.resets_at) })
  return t('recordExportTerms.quotaLeft', { n: q.limit - q.used })
})

const previewText = computed(() => {
  const p = preview.value
  if (p.state === 'loading') return t('recordExportDialog.previewing')
  if (p.state === 'failed') return t('recordExportDialog.previewFailed')
  if (p.state !== 'done') return ''
  if (p.body.matched === 0) return t('recordExportDialog.previewEmpty')
  return t(`recordExportDialog.${PREVIEW_TEXT[mode.value]}`, { matched: p.body.matched, n: p.body.will_export })
})
const previewEmpty = computed(() => preview.value.state === 'done' && preview.value.body.matched === 0)

const canSubmit = computed(
  () => !submitting.value && !nInvalid.value && !quotaBlocked.value && preview.value.state !== 'loading' && preview.value.state !== 'idle' && !previewEmpty.value,
)

function size(bytes: number) {
  const fmt = (v: number) => String(Math.round(v * 100) / 100)
  return bytes >= GB ? `${fmt(bytes / GB)} GB` : `${fmt(bytes / MB)} MB`
}

function setFilter<K extends keyof Filters>(key: K, value: Filters[K]) {
  if (filters.value[key] === value) return
  filters.value = { ...filters.value, [key]: value }
}

function togglePick(r: string, on: boolean) {
  picked.value = on ? [...new Set([...picked.value, r])] : picked.value.filter((x) => x !== r)
}

async function runPreview() {
  clearTimeout(timer)
  const gen = ++previewGen
  if (nInvalid.value) {
    preview.value = { state: 'idle' }
    return
  }
  preview.value = { state: 'loading' }
  try {
    const body = unwrap(await previewRecordExport({ path: { group_id: props.groupId }, body: { filter: filterOf(filters.value), limit: limit.value } }))
    if (gen === previewGen) preview.value = { state: 'done', body }
  } catch {
    if (gen === previewGen) preview.value = { state: 'failed' }
  }
}

function schedulePreview() {
  clearTimeout(timer)
  previewGen++
  preview.value = nInvalid.value ? { state: 'idle' } : { state: 'loading' }
  if (nInvalid.value) return
  timer = setTimeout(() => void runPreview(), DEBOUNCE_MS)
}

async function loadQuota() {
  const gen = ++loadGen
  loadFailed.value = false
  try {
    const r = unwrap(await listRecordExports({ path: { group_id: props.groupId }, query: { page: 1, limit: 1 } }))
    if (gen !== loadGen) return
    quota.value = r.quota
    maxBytes.value = r.max_bytes
  } catch {
    if (gen === loadGen) loadFailed.value = true
  }
}

function reset() {
  filters.value = { ...props.filters, labels: [...props.filters.labels] }
  mode.value = 'all'
  nText.value = ''
  withImages.value = false
  redact.value = true
  picked.value = ['group']
  quota.value = null
  maxBytes.value = null
  submitError.value = null
  submitting.value = false
}

watch(
  show,
  (on) => {
    if (!on) {
      clearTimeout(timer)
      previewGen++
      loadGen++
      return
    }
    reset()
    void loadQuota()
    void runPreview()
  },
  { immediate: true },
)

watch([filters, mode, nText], () => {
  if (show.value) schedulePreview()
})

function errorText(err: unknown) {
  if (!(err instanceof HttpError)) return t('recordExportDialog.submitFailed')
  if (err.status === 429) {
    const at = err.retryAfter !== null ? new Date(Date.now() + err.retryAfter * 1000).toISOString() : quota.value?.resets_at
    return at ? t('recordExportDialog.rateLimited', { time: dateTime(at) }) : t('recordExportDialog.submitFailed')
  }
  if (err.status === 409 && err.reason === 'exports_disabled') return t('recordExportDialog.disabled')
  if (err.status === 422 && err.reason === 'nothing_to_export') return t('recordExportDialog.nothingToExport')
  if (err.status === 422) return t('recordExportDialog.invalid')
  return t('recordExportDialog.submitFailed')
}

const errorShown = computed(() => (submitError.value === null ? null : errorText(submitError.value)))

async function submit() {
  if (!canSubmit.value) return
  submitting.value = true
  submitError.value = null
  try {
    const exp = unwrap(
      await createRecordExport({
        path: { group_id: props.groupId },
        body: { filter: filterOf(filters.value), limit: limit.value, with_images: withImages.value, redaction: redaction.value },
      }),
    )
    message.success(t('recordExportDialog.submitted'))
    emit('submitted', exp)
    show.value = false
  } catch (err) {
    submitError.value = err
  } finally {
    submitting.value = false
  }
}

onBeforeUnmount(() => {
  clearTimeout(timer)
  previewGen++
  loadGen++
})
</script>

<template>
  <NModal v-model:show="show" :auto-focus="false">
    <div class="rx" role="dialog" aria-modal="true" aria-labelledby="rx-title" data-testid="export-dialog">
      <header class="rx-head">
        <div class="rx-head-text">
          <h2 id="rx-title">{{ t('recordExportDialog.title') }}</h2>
          <p class="rx-desc">{{ t('recordExportDialog.desc') }}</p>
        </div>
        <button type="button" class="rx-close" :aria-label="t('common.cancel')" data-testid="export-close" @click="show = false">
          <AppIcon name="cross" :size="14" />
        </button>
      </header>

      <form class="rx-body" @submit.prevent="submit">
        <div v-if="loadFailed" class="rg-notice tone-red" role="alert" data-testid="export-load-error">
          <AppIcon name="warn" :size="16" /><span>{{ t('recordExportDialog.loadFailed') }}</span>
          <NButton size="small" @click="loadQuota">{{ t('common.retry') }}</NButton>
        </div>

        <fieldset class="rg-fieldset">
          <legend>{{ t('recordExportDialog.filter') }}</legend>
          <div class="rx-filters">
            <label v-if="blueprints.length" class="rg-field">
              <span class="label">{{ t('records.filterBlueprint') }}</span>
              <select
                class="rg-input"
                :value="filters.blueprint"
                data-testid="export-filter-blueprint"
                @change="setFilter('blueprint', ($event.target as HTMLSelectElement).value)"
              >
                <option value="">{{ t('records.allBlueprints') }}</option>
                <option v-for="b in blueprints" :key="b.id" :value="String(b.id)">{{ b.name }}</option>
              </select>
            </label>
            <div class="rg-field">
              <span id="rx-event" class="label">{{ t('records.filterEvent') }}</span>
              <div class="rg-seg" role="group" aria-labelledby="rx-event">
                <button type="button" :aria-pressed="filters.event === ''" data-testid="export-filter-event-all" @click="setFilter('event', '')">
                  {{ t('records.allEvents') }}
                </button>
                <button
                  v-for="e in EVENTS"
                  :key="e"
                  type="button"
                  :aria-pressed="filters.event === e"
                  :data-testid="`export-filter-event-${e}`"
                  @click="setFilter('event', e)"
                >
                  {{ t(`blueprintTerms.event.${e}`) }}
                </button>
              </div>
            </div>
            <div class="rg-field rx-labels">
              <span id="rx-labels" class="label">{{ t('records.filterLabel') }} <span class="muted">· {{ t('records.filterLabelHint', { n: MAX_LABELS }) }}</span></span>
              <LabelsInput
                :value="filters.labels"
                :max="MAX_LABELS"
                :max-length="LABEL_LENGTH"
                trim
                :label="t('records.filterLabel')"
                describedby="rx-labels"
                testid="export-filter-label"
                @update="(v) => setFilter('labels', v)"
              />
            </div>
            <div class="rx-times">
              <label class="rg-field">
                <span class="label">{{ t('records.since') }}</span>
                <input
                  type="datetime-local"
                  class="rg-input mono"
                  :value="filters.since"
                  data-testid="export-filter-since"
                  @change="setFilter('since', ($event.target as HTMLInputElement).value)"
                />
              </label>
              <label class="rg-field">
                <span class="label">{{ t('records.until') }}</span>
                <input
                  type="datetime-local"
                  class="rg-input mono"
                  :value="filters.until"
                  data-testid="export-filter-until"
                  @change="setFilter('until', ($event.target as HTMLInputElement).value)"
                />
              </label>
            </div>
          </div>
        </fieldset>

        <fieldset class="rg-fieldset">
          <legend>{{ t('recordExportDialog.limit') }}</legend>
          <div class="rx-limit">
            <div class="rg-seg" role="group" :aria-label="t('recordExportDialog.limit')">
              <button v-for="m in MODES" :key="m" type="button" :aria-pressed="mode === m" :data-testid="`export-limit-${m}`" @click="mode = m">
                {{ t(`recordExportDialog.${MODE_LABEL[m]}`) }}
              </button>
            </div>
            <label v-if="mode !== 'all'" class="rg-field rx-n">
              <span class="label">{{ t('recordExportDialog.limitN') }}</span>
              <span class="rx-n-row">
                <input
                  v-model="nText"
                  type="text"
                  inputmode="numeric"
                  class="rg-input mono"
                  :aria-invalid="nInvalid"
                  :aria-describedby="nInvalid ? 'rx-n-error' : undefined"
                  data-testid="export-limit-n"
                />
                <span class="muted">{{ t('recordExportDialog.limitNUnit') }}</span>
              </span>
            </label>
          </div>
          <p v-if="nInvalid" id="rx-n-error" class="rx-error" role="alert" data-testid="export-limit-n-error">{{ t('recordExportDialog.limitNInvalid') }}</p>
        </fieldset>

        <div class="rx-options">
          <label class="rx-switch">
            <input v-model="withImages" type="checkbox" role="switch" class="rg-switch" data-testid="export-images" />
            <span class="rx-switch-text">
              <b>{{ t('recordExportDialog.withImages') }}</b>
              <small v-if="withImages && maxBytes !== null" class="rx-warn" data-testid="export-images-hint">
                <AppIcon name="warn" :size="12" />{{ t('recordExportDialog.withImagesHint', { max: size(maxBytes) }) }}
              </small>
            </span>
          </label>

          <label class="rx-switch">
            <input v-model="redact" type="checkbox" role="switch" class="rg-switch" data-testid="export-redact" />
            <span class="rx-switch-text">
              <b>{{ t('recordExportDialog.redact') }}</b>
              <small class="muted">{{ t('recordExportDialog.redactDesc') }}</small>
            </span>
          </label>
          <ul v-if="redact" class="rx-redactions" data-testid="export-redactions">
            <li v-for="r in REDACTIONS" :key="r">
              <label>
                <input
                  type="checkbox"
                  class="rg-check"
                  :checked="picked.includes(r)"
                  :data-testid="`export-redact-${r}`"
                  @change="togglePick(r, ($event.target as HTMLInputElement).checked)"
                />
                <span>{{ t(`recordExportTerms.redaction.${r}`) }}</span>
                <span v-if="!picked.includes(r)" class="badge compact tone-warning" :data-testid="`export-kept-${r}`">{{ t('recordExportDialog.keptAsIs') }}</span>
              </label>
            </li>
          </ul>
        </div>

        <section class="rx-notes" :aria-label="t('recordExportDialog.notes')" data-testid="export-notes">
          <p class="rx-notes-title">{{ t('recordExportDialog.cannotTitle') }}</p>
          <ul>
            <li>{{ t('recordExportDialog.cannotText') }}</li>
            <li>{{ t('recordExportDialog.cannotOldName') }}</li>
            <li>{{ t('recordExportDialog.cannotGuess') }}</li>
            <li v-if="withImages && redact" class="tone-warning" data-testid="export-images-not-redacted">{{ t('recordExportDialog.imagesNotRedacted') }}</li>
            <li v-if="onlyGroup" class="tone-warning" data-testid="export-only-group">{{ t('recordExportDialog.onlyGroup') }}</li>
          </ul>
          <p>{{ t('recordExportDialog.notAnonymous') }}</p>
          <p>{{ t('recordExportDialog.deletedBefore') }}</p>
          <p class="rx-strong">{{ t('recordExportDialog.outOfReach') }}</p>
        </section>

        <div v-if="errorShown" class="rg-notice tone-red rx-submit-error" role="alert">
          <AppIcon name="warn" :size="16" /><span data-testid="export-error">{{ errorShown }}</span>
        </div>
      </form>

      <footer class="rx-foot">
        <div class="rx-status">
          <p v-if="previewText" class="rx-preview" :class="{ empty: previewEmpty }" role="status" data-testid="export-preview">
            <NSpin v-if="preview.state === 'loading'" :size="12" />{{ previewText }}
          </p>
          <p v-if="quotaText" class="rx-quota" :class="{ blocked: quotaBlocked || quota?.limit === 0 }" data-testid="export-quota">{{ quotaText }}</p>
        </div>
        <span class="rx-actions">
          <NButton class="rg-subtle" @click="show = false">{{ t('common.cancel') }}</NButton>
          <NButton type="primary" :loading="submitting" :disabled="!canSubmit" data-testid="export-submit" @click="submit">
            {{ t('recordExportDialog.submit') }}
          </NButton>
        </span>
      </footer>
    </div>
  </NModal>
</template>

<style scoped>
.rx {
  display: grid;
  grid-template-rows: auto minmax(0, 1fr) auto;
  width: min(640px, calc(100vw - 30px));
  max-height: min(820px, calc(100svh - 40px));
  border: 1px solid var(--edge-strong);
  border-radius: 11px;
  background: var(--surface);
  box-shadow: var(--shadow);
  overflow: hidden;
}
.rx-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 17px 19px 0;
}
.rx-head-text {
  flex: 1;
  min-width: 0;
}
.rx-head h2 {
  margin: 0;
  font-size: 18px;
}
.rx-desc {
  margin: 3px 0 0;
  color: var(--soft);
  font-size: 12px;
}
.rx-close {
  display: grid;
  flex: none;
  place-items: center;
  width: 30px;
  height: 30px;
  padding: 0;
  border: 0;
  border-radius: 5px;
  background: none;
  color: var(--muted);
  cursor: pointer;
  transition: background-color 0.16s;
}
.rx-close:hover {
  background: var(--hover);
  color: var(--ink);
}
.rx-close:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.rx-body {
  display: grid;
  align-content: start;
  gap: 12px;
  min-height: 0;
  padding: 14px 19px 14px;
  overflow-y: auto;
  overscroll-behavior: contain;
}
.rx-body > .rg-notice {
  margin: 0;
}
.rx-filters {
  display: flex;
  flex-wrap: wrap;
  align-items: end;
  gap: 11px 14px;
}
.rx-filters select.rg-input {
  min-width: 150px;
}
.rx-labels {
  flex: 1 1 260px;
  min-width: 0;
}
.rx-times {
  display: flex;
  flex-wrap: wrap;
  gap: 11px 14px;
}
.rx-times input[type='datetime-local'] {
  width: 196px;
  font-size: 11px;
}
.rx-limit {
  display: flex;
  flex-wrap: wrap;
  align-items: end;
  gap: 11px 14px;
}
.rx-n-row {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
}
.rx-n-row .rg-input {
  width: 110px;
}
.rx-error {
  margin: 0;
  color: var(--red);
  font-size: 11px;
}
.rx-options {
  display: grid;
  gap: 10px;
}
.rx-switch {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  cursor: pointer;
}
.rx-switch .rg-switch {
  margin-top: 2px;
}
.rx-switch-text {
  display: grid;
  gap: 2px;
  min-width: 0;
  font-size: 12px;
}
.rx-switch-text b {
  font-weight: 600;
}
.rx-switch-text small {
  font-size: 11px;
}
.rx-warn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--warning);
}
.rx-redactions {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 7px 16px;
  margin: 0 0 0 39px;
  padding: 0;
  list-style: none;
}
.rx-redactions label {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  min-height: 22px;
  font-size: 12px;
  cursor: pointer;
}
.rx-notes {
  display: grid;
  gap: 5px;
  padding: 8px 10px;
  border: 1px dashed var(--edge-strong);
  border-radius: 6px;
  background: var(--surface-2);
  color: var(--soft);
  font-size: 11.5px;
  line-height: 1.45;
}
.rx-notes p,
.rx-notes ul {
  margin: 0;
}
.rx-notes ul {
  display: grid;
  gap: 3px;
  padding-left: 17px;
}
.rx-notes-title {
  color: var(--ink);
  font-weight: 600;
}
.rx-notes li.tone-warning {
  color: var(--warning);
}
.rx-strong {
  color: var(--ink);
}
.rx-foot {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px 14px;
  padding: 12px 19px 15px;
  border-top: 1px solid var(--edge);
}
.rx-status {
  display: grid;
  flex: 1 1 220px;
  gap: 2px;
  min-width: 0;
}
.rx-preview,
.rx-quota {
  display: flex;
  align-items: center;
  gap: 7px;
  margin: 0;
  font-size: 12px;
}
.rx-preview {
  color: var(--ink);
  font-variant-numeric: tabular-nums;
}
.rx-preview.empty,
.rx-quota.blocked {
  color: var(--warning);
}
.rx-quota {
  color: var(--muted);
  font-size: 11px;
}
.rx-actions {
  display: flex;
  gap: 8px;
  margin-left: auto;
}
@media (max-width: 650px) {
  .rx-head {
    padding: 15px 13px 0;
  }
  .rx-body {
    padding: 12px 13px;
  }
  .rx-foot {
    padding: 12px 13px 14px;
  }
  .rx-redactions {
    margin-left: 0;
  }
  .rx-times input[type='datetime-local'],
  .rx-filters select.rg-input {
    width: 100%;
  }
  .rx-times,
  .rx-times .rg-field,
  .rx-filters > .rg-field {
    flex: 1 1 100%;
  }
}
@media (prefers-reduced-motion: reduce) {
  .rx-close {
    transition: none;
  }
}
</style>
