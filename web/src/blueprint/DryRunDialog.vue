<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NModal, NSpin } from 'naive-ui'
import { listBlueprintTraces, listExecutionRecords } from '../api/gen/sdk.gen'
import type { BlueprintTraceSummary, DryRunForm, DryRunSample, ExecutionRecordItem } from '../api/gen/types.gen'
import { unwrap, type FieldError } from '../api/result'
import { dateTimeSeconds } from '../format'
import AppIcon from '../components/AppIcon.vue'
import SegControl from '../components/SegControl.vue'
import type { EventKind } from './config'
import { formatMs, OUTCOME_TONE, useTraceText } from './trace'

type Tab = 'records' | 'traces' | 'form'
type Upload = { key: number; name: string; size: number; url: string; base64: string }
type Person = { name: string; username: string; is_bot: boolean; is_premium: boolean; bio: string }
type JoinMethod = NonNullable<DryRunForm['method']>

const props = defineProps<{
  groupId: number
  blueprintId: number
  event: EventKind
  running: boolean
  error: string | null
  fieldErrors: FieldError[]
}>()
const emit = defineEmits<{ run: [sample: DryRunSample, images: string[], runAt: number | undefined]; cancel: [] }>()
const MAX_IMAGES = 4
const MAX_IMAGE_BYTES = 4 << 20
const MAX_TEXT = 4096
const MAX_BUTTONS = 20
const PAGE = 20
const TRACE_PAGE = 50
const METHODS: JoinMethod[] = ['self', 'invite_link', 'join_request', 'added']
const TABS: Tab[] = ['records', 'traces', 'form']

const show = defineModel<boolean>('show', { required: true })
const { t } = useI18n()
const traceText = useTraceText()

const tab = ref<Tab>('records')
const picked = ref<{ tab: Tab; id: string } | null>(null)
const remembered = new Map<string, { tab: Tab; id: string }>()
const memoKey = () => `${props.blueprintId}:${props.event}`
const formEl = ref<HTMLFormElement | null>(null)

const records = ref<ExecutionRecordItem[] | null>(null)
const recordsTotal = ref(0)
const recordsPage = ref(1)
const recordsLoading = ref(false)
const recordsError = ref<'refresh' | 'more' | null>(null)
let recordsGen = 0

const traces = ref<BlueprintTraceSummary[] | null>(null)
const tracesTotal = ref(0)
const tracesPage = ref(1)
const tracesLoading = ref(false)
const tracesError = ref<'refresh' | 'more' | null>(null)
let tracesGen = 0

const person = (): Person => ({ name: '', username: '', is_bot: false, is_premium: false, bio: '' })
const form = reactive({
  text: '',
  buttons: [] as { text: string; url: string }[],
  forwarded: false,
  sender: person(),
  replyOn: false,
  replyText: '',
  replySender: person(),
  member: person(),
  // eslint-disable-next-line @typescript-eslint/no-unnecessary-type-assertion -- vue-tsc needs this assertion
  method: 'self' as JoinMethod,
  applicant: person(),
  requestBio: '',
  inviteLink: '',
})
const uploads = ref<Upload[]>([])
const uploadNotes = ref<string[]>([])
const localErrors = ref<Record<string, string>>({})
let uploadKey = 0

const eventName = computed(() => traceText.event(props.event))
const shownTraces = computed(() => traces.value ?? [])
const canMoreRecords = computed(() => !!records.value && records.value.length < recordsTotal.value)
const canMoreTraces = computed(() => !!traces.value && traces.value.length < tracesTotal.value)
const runAtText = ref('')
const runAt = computed(() => {
  const v = runAtText.value.trim()
  if (!v) return undefined
  return /^[1-9]\d{0,11}$/.test(v) ? Number(v) : null
})
const canSubmit = computed(() => !props.running && runAt.value !== null && (tab.value === 'form' || picked.value?.tab === tab.value))
const mb = MAX_IMAGE_BYTES / (1 << 20)
const methodOptions = computed(() => METHODS.map((m) => ({ value: m, label: t(`blueprintEditor.dryRun.form.methods.${m}`), testid: `form-method-${m}` })))

const serverErrors = computed(() => {
  const m: Record<string, string> = {}
  for (const f of props.fieldErrors) {
    const key = f.location.replace(/^body\.sample\.form\./, '').replace(/^body\./, '')
    if (!m[key]) m[key] = fieldText(f.message)
  }
  return m
})

function fieldText(code: string) {
  const known = ['required', 'too_long', 'too_many', 'too_large', 'not_allowed', 'invalid_value']
  return known.includes(code) ? t(`blueprintEditor.dryRun.field.${code}`) : t('blueprintEditor.dryRun.field.invalid')
}

function errorOf(key: string): string | null {
  return localErrors.value[key] ?? serverErrors.value[key] ?? null
}

async function loadRecords(more = false) {
  const gen = ++recordsGen
  const page = more ? recordsPage.value + 1 : 1
  recordsLoading.value = true
  try {
    const r = unwrap(
      await listExecutionRecords({
        path: { group_id: props.groupId },
        query: { blueprint_id: props.blueprintId, event: props.event, page, limit: PAGE },
      }),
    )
    if (gen !== recordsGen) return
    records.value = more ? [...(records.value ?? []), ...(r.items ?? [])] : (r.items ?? [])
    recordsTotal.value = r.total
    recordsPage.value = page
    recordsError.value = null
  } catch {
    if (gen === recordsGen) recordsError.value = more ? 'more' : 'refresh'
  } finally {
    if (gen === recordsGen) recordsLoading.value = false
  }
}

async function loadTraces(more = false) {
  const gen = ++tracesGen
  const page = more ? tracesPage.value + 1 : 1
  tracesLoading.value = true
  try {
    const r = unwrap(
      await listBlueprintTraces({ path: { group_id: props.groupId, blueprint_id: props.blueprintId }, query: { event: props.event, page, limit: TRACE_PAGE } }),
    )
    if (gen !== tracesGen) return
    traces.value = more ? [...(traces.value ?? []), ...(r.items ?? [])] : (r.items ?? [])
    tracesTotal.value = r.total
    tracesPage.value = page
    tracesError.value = null
  } catch {
    if (gen === tracesGen) tracesError.value = more ? 'more' : 'refresh'
  } finally {
    if (gen === tracesGen) tracesLoading.value = false
  }
}

function refresh() {
  const memo = remembered.get(memoKey()) ?? null
  picked.value = memo
  if (memo) tab.value = memo.tab
  void loadRecords()
  void loadTraces()
}

defineExpose({ refresh })

watch(
  show,
  (open) => {
    if (open) refresh()
  },
  { immediate: true },
)
watch(
  () => props.event,
  () => {
    if (show.value) refresh()
  },
)
watch(
  () => props.fieldErrors,
  (list) => {
    if (!list.length) return
    tab.value = 'form'
    void focusFirstError()
  },
)

async function focusFirstError() {
  await nextTick()
  formEl.value?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
}

function pick(kind: Tab, id: string | number) {
  picked.value = { tab: kind, id: String(id) }
  remembered.set(memoKey(), picked.value)
}

function isPicked(kind: Tab, id: string | number) {
  return picked.value?.tab === kind && picked.value.id === String(id)
}

function onTabKey(e: KeyboardEvent) {
  const i = TABS.indexOf(tab.value)
  const next = e.key === 'ArrowRight' ? TABS[(i + 1) % TABS.length] : e.key === 'ArrowLeft' ? TABS[(i + TABS.length - 1) % TABS.length] : null
  if (!next) return
  e.preventDefault()
  tab.value = next
  ;(e.currentTarget as HTMLElement).parentElement?.querySelector<HTMLElement>(`[data-tab="${next}"]`)?.focus()
}

function readBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => { resolve(reader.result as string); }
    reader.onerror = () => { reject(reader.error ?? new Error('FileReader failed')); }
    reader.readAsDataURL(file)
  })
}

async function onFiles(e: Event) {
  const input = e.target as HTMLInputElement
  const files = [...(input.files ?? [])]
  input.value = ''
  const notes: string[] = []
  let room = MAX_IMAGES - uploads.value.length
  let overflow = false
  for (const file of files) {
    if (!file.type.startsWith('image/')) {
      notes.push(t('blueprintEditor.dryRun.form.notImage', { name: file.name }))
      continue
    }
    if (file.size > MAX_IMAGE_BYTES) {
      notes.push(t('blueprintEditor.dryRun.form.imageTooLarge', { name: file.name, mb }))
      continue
    }
    if (room <= 0) {
      overflow = true
      continue
    }
    room--
    try {
      const url = await readBase64(file)
      uploads.value = [...uploads.value, { key: ++uploadKey, name: file.name, size: file.size, url, base64: url.slice(url.indexOf(',') + 1) }]
    } catch {
      room++
      notes.push(t('blueprintEditor.dryRun.form.readFailed', { name: file.name }))
    }
  }
  if (overflow) notes.unshift(t('blueprintEditor.dryRun.form.tooManyImages', { n: MAX_IMAGES }))
  uploadNotes.value = notes
}

function removeUpload(key: number) {
  uploads.value = uploads.value.filter((u) => u.key !== key)
  uploadNotes.value = []
}

function addButton() {
  if (form.buttons.length < MAX_BUTTONS) form.buttons.push({ text: '', url: '' })
}

function people(p: Person, withBio: boolean) {
  const out: { name: string; username?: string; is_bot?: boolean; is_premium?: boolean; bio?: string } = { name: p.name.trim() }
  if (p.username.trim()) out.username = p.username.trim()
  if (p.is_bot) out.is_bot = true
  if (p.is_premium) out.is_premium = true
  if (withBio && p.bio.trim()) out.bio = p.bio
  return out
}

function buildForm(): DryRunForm | null {
  const errs: Record<string, string> = {}
  const need = (key: string, p: Person) => {
    if (!p.name.trim()) errs[key] = t('blueprintEditor.dryRun.field.required')
  }
  let f: DryRunForm
  if (props.event === 'message') {
    need('sender.name', form.sender)
    if (form.replyOn && form.replySender.name.trim() === '' && (form.replySender.username.trim() || form.replySender.is_bot || form.replySender.is_premium)) {
      errs['reply.sender.name'] = t('blueprintEditor.dryRun.field.required')
    }
    f = {
      event: 'message',
      message: {
        text: form.text,
        ...(form.buttons.length ? { buttons: form.buttons.map((b) => (b.url.trim() ? { text: b.text, url: b.url.trim() } : { text: b.text })) } : {}),
        ...(form.forwarded ? { forwarded: true } : {}),
      },
      sender: people(form.sender, true),
      ...(form.replyOn
        ? { reply: { text: form.replyText, ...(form.replySender.name.trim() ? { sender: people(form.replySender, false) } : {}) } }
        : {}),
    }
  } else if (props.event === 'member_join') {
    need('member.name', form.member)
    f = {
      event: 'member_join',
      member: people(form.member, true),
      method: form.method,
      ...(form.method === 'invite_link' || form.method === 'join_request' ? (form.inviteLink.trim() ? { invite_link_name: form.inviteLink.trim() } : {}) : {}),
    }
  } else {
    need('applicant.name', form.applicant)
    f = {
      event: 'join_request',
      applicant: people(form.applicant, false),
      ...(form.requestBio.trim() ? { bio: form.requestBio } : {}),
      ...(form.inviteLink.trim() ? { invite_link_name: form.inviteLink.trim() } : {}),
    }
  }
  localErrors.value = errs
  return Object.keys(errs).length ? null : f
}

function submit() {
  if (!canSubmit.value) return
  if (tab.value === 'form') {
    const f = buildForm()
    if (!f) {
      void focusFirstError()
      return
    }
    emit('run', { form: f }, props.event === 'message' ? uploads.value.map((u) => u.base64) : [], runAt.value ?? undefined)
    return
  }
  const p = picked.value
  if (!p) return
  emit('run', p.tab === 'records' ? { record_id: Number(p.id) } : { trace_id: p.id }, [], runAt.value ?? undefined)
}

function size(n: number) {
  return n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MiB` : `${Math.max(1, Math.round(n / 1024))} KiB`
}

watch(
  () => [form.sender.name, form.member.name, form.applicant.name, form.replySender.name],
  () => {
    if (Object.keys(localErrors.value).length) localErrors.value = {}
  },
)
</script>

<template>
  <NModal
    v-model:show="show"
    :auto-focus="false"
  >
    <div
      class="dr"
      role="dialog"
      aria-modal="true"
      aria-labelledby="dr-title"
      data-testid="dry-run-dialog"
    >
      <header class="dr-head">
        <div class="dr-head-text">
          <h2 id="dr-title">
            {{ t('blueprintEditor.dryRun.title') }} <span class="badge compact">{{ eventName }}</span>
          </h2>
          <p class="dr-desc">
            {{ t('blueprintEditor.dryRun.desc') }}
          </p>
        </div>
        <button
          type="button"
          class="dr-close"
          :aria-label="t('common.close')"
          data-testid="dry-run-close"
          @click="show = false"
        >
          <AppIcon
            name="cross"
            :size="14"
          />
        </button>
      </header>

      <ul
        class="dr-caveats"
        data-testid="dry-run-caveats"
      >
        <li>
          <AppIcon
            name="eye"
            :size="13"
          /><span>{{ t('blueprintEditor.dryRun.warnActions') }}</span>
        </li>
        <li class="tone-warning">
          <AppIcon
            name="bolt"
            :size="13"
          /><span>{{ t('blueprintEditor.dryRun.warnDecision') }}</span>
        </li>
        <li>
          <AppIcon
            name="lock"
            :size="13"
          /><span>{{ t('blueprintEditor.dryRun.warnRights') }}</span>
        </li>
      </ul>

      <div
        class="rg-seg dr-tabs"
        role="tablist"
        :aria-label="t('blueprintEditor.dryRun.title')"
      >
        <button
          v-for="k in TABS"
          :key="k"
          type="button"
          role="tab"
          :data-tab="k"
          :aria-selected="tab === k"
          :aria-pressed="tab === k"
          :tabindex="tab === k ? 0 : -1"
          aria-controls="dr-panel"
          :data-testid="`dry-run-tab-${k}`"
          @click="tab = k"
          @keydown="onTabKey"
        >
          {{ t(`blueprintEditor.dryRun.tab${k === 'records' ? 'Records' : k === 'traces' ? 'Traces' : 'Form'}`) }}
        </button>
      </div>

      <div
        v-if="error"
        class="rg-notice tone-red dr-error"
        role="alert"
        data-testid="dry-run-error"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ error }}</span>
      </div>

      <div
        id="dr-panel"
        class="dr-panel"
        role="tabpanel"
      >
        <template v-if="tab === 'records'">
          <p class="dr-filter muted">
            {{ t('blueprintEditor.dryRun.eventOnly', { event: eventName }) }}
          </p>
          <div
            v-if="recordsError && !records"
            class="rg-notice tone-red"
            role="alert"
          >
            <AppIcon
              name="warn"
              :size="16"
            /><span>{{ t('blueprintEditor.dryRun.error.loadFailed') }}</span>
            <NButton
              size="small"
              @click="loadRecords()"
            >
              {{ t('common.retry') }}
            </NButton>
          </div>
          <div
            v-if="recordsError === 'refresh' && records"
            class="rg-notice tone-red dr-inline-error"
            role="alert"
          >
            <AppIcon
              name="warn"
              :size="16"
            /><span>{{ t('blueprintEditor.dryRun.error.loadFailed') }}</span>
            <NButton
              size="small"
              data-testid="dry-run-records-retry"
              @click="loadRecords()"
            >
              {{ t('common.retry') }}
            </NButton>
          </div>
          <div
            v-if="!records && !recordsError"
            class="dr-loading"
          >
            <NSpin size="small" />{{ t('common.loading') }}
          </div>
          <p
            v-else-if="records && !records.length"
            class="dr-empty"
            data-testid="dry-run-records-empty"
          >
            <AppIcon
              name="record"
              :size="18"
            /><span>{{ t('blueprintEditor.dryRun.recordsEmpty', { event: eventName }) }}</span>
          </p>
          <p
            v-if="records?.length"
            class="dr-filter muted"
            data-testid="dry-run-dblclick-hint"
          >
            {{ t('blueprintEditor.dryRun.dblclickHint') }}
          </p>
          <ul
            v-if="records?.length"
            class="dr-list"
            role="radiogroup"
            :aria-label="t('blueprintEditor.dryRun.tabRecords')"
            data-testid="dry-run-records"
          >
            <li
              v-for="r in records"
              :key="r.id"
            >
              <button
                type="button"
                role="radio"
                class="dr-pick"
                :aria-checked="isPicked('records', r.id)"
                :data-testid="`dry-run-record-${r.id}`"
                @click="pick('records', r.id)"
                @dblclick="submit"
              >
                <span
                  class="dr-radio"
                  aria-hidden="true"
                />
                <span class="mono dr-time">{{ dateTimeSeconds(r.created_at) }}</span>
                <span class="dr-main">
                  <span class="dr-who">{{ r.summary.subject?.name || t('common.unknown') }}<small
                    v-if="r.summary.subject?.username"
                    class="mono muted"
                  > @{{ r.summary.subject.username }}</small></span>
                  <span class="dr-excerpt">{{ r.summary.excerpt || '—' }}</span>
                </span>
                <span class="dr-labels">
                  <span
                    v-for="(l, i) in (r.labels ?? []).slice(0, 3)"
                    :key="i"
                    class="dr-label"
                  >{{ l }}</span>
                  <span
                    v-if="(r.labels ?? []).length > 3"
                    class="dr-label more mono"
                  >+{{ (r.labels ?? []).length - 3 }}</span>
                  <span
                    v-if="!(r.labels ?? []).length"
                    class="muted dr-nolabel"
                  >{{ t('blueprintEditor.dryRun.noLabels') }}</span>
                </span>
                <span class="mono muted dr-ver">v{{ r.version }}</span>
              </button>
            </li>
          </ul>
          <div
            v-if="recordsError === 'more'"
            class="rg-notice tone-red dr-inline-error"
            role="alert"
          >
            <AppIcon
              name="warn"
              :size="16"
            /><span>{{ t('blueprintEditor.dryRun.error.loadFailed') }}</span>
            <NButton
              size="small"
              data-testid="dry-run-records-retry"
              @click="loadRecords(true)"
            >
              {{ t('common.retry') }}
            </NButton>
          </div>
          <NButton
            v-else-if="canMoreRecords"
            size="small"
            class="rg-subtle dr-more"
            :loading="recordsLoading"
            data-testid="dry-run-records-more"
            @click="loadRecords(true)"
          >
            {{ t('blueprintEditor.dryRun.more') }}
          </NButton>
        </template>

        <template v-else-if="tab === 'traces'">
          <p class="dr-filter muted">
            {{ t('blueprintEditor.dryRun.eventOnly', { event: eventName }) }}
          </p>
          <div
            v-if="tracesError && !traces"
            class="rg-notice tone-red"
            role="alert"
          >
            <AppIcon
              name="warn"
              :size="16"
            /><span>{{ t('blueprintEditor.dryRun.error.loadFailed') }}</span>
            <NButton
              size="small"
              @click="loadTraces()"
            >
              {{ t('common.retry') }}
            </NButton>
          </div>
          <div
            v-if="tracesError === 'refresh' && traces"
            class="rg-notice tone-red dr-inline-error"
            role="alert"
          >
            <AppIcon
              name="warn"
              :size="16"
            /><span>{{ t('blueprintEditor.dryRun.error.loadFailed') }}</span>
            <NButton
              size="small"
              data-testid="dry-run-traces-retry"
              @click="loadTraces()"
            >
              {{ t('common.retry') }}
            </NButton>
          </div>
          <div
            v-if="!traces && !tracesError"
            class="dr-loading"
          >
            <NSpin size="small" />{{ t('common.loading') }}
          </div>
          <p
            v-else-if="traces && !shownTraces.length && !canMoreTraces"
            class="dr-empty"
            data-testid="dry-run-traces-empty"
          >
            <AppIcon
              name="lines"
              :size="18"
            /><span>{{ t('blueprintEditor.dryRun.tracesEmpty', { event: eventName }) }}</span>
          </p>
          <p
            v-if="shownTraces.length"
            class="dr-filter muted"
            data-testid="dry-run-dblclick-hint"
          >
            {{ t('blueprintEditor.dryRun.dblclickHint') }}
          </p>
          <ul
            v-if="traces && (shownTraces.length || canMoreTraces)"
            class="dr-list"
            role="radiogroup"
            :aria-label="t('blueprintEditor.dryRun.tabTraces')"
            data-testid="dry-run-traces"
          >
            <li
              v-for="s in shownTraces"
              :key="s.id"
            >
              <button
                type="button"
                role="radio"
                class="dr-pick"
                :aria-checked="isPicked('traces', s.id)"
                :data-testid="`dry-run-trace-${s.id}`"
                @click="pick('traces', s.id)"
                @dblclick="submit"
              >
                <span
                  class="dr-radio"
                  aria-hidden="true"
                />
                <span class="mono dr-time">{{ dateTimeSeconds(s.started_at) }}</span>
                <span class="dr-main">
                  <span class="dr-badges">
                    <span
                      v-if="s.outcome !== 'expired'"
                      class="badge compact"
                      :class="OUTCOME_TONE[s.outcome]"
                    >{{ traceText.outcome(s.outcome) }}</span>
                    <span
                      v-if="s.kept_for === 'expired'"
                      class="badge compact"
                      data-testid="trace-kept-expired"
                    >{{ traceText.keptFor(s.kept_for) }} · {{ t('trace.queuedFor', { time: formatMs(s.queued_ms ?? 0) }) }}</span>
                    <span
                      v-else
                      class="badge compact"
                      :class="s.kept_for === 'failed' ? 'tone-red' : 'tone-warning'"
                    >{{ traceText.keptFor(s.kept_for) }}</span>
                    <span
                      v-if="s.edited"
                      class="badge compact"
                    >{{ t('trace.edited') }}</span>
                  </span>
                  <span
                    v-if="s.error"
                    class="dr-excerpt tone-red"
                  >{{ traceText.failure(s.error) }}</span>
                </span>
                <code class="mono muted dr-ver">{{ s.id }}</code>
              </button>
            </li>
          </ul>
          <div
            v-if="tracesError === 'more'"
            class="rg-notice tone-red dr-inline-error"
            role="alert"
          >
            <AppIcon
              name="warn"
              :size="16"
            /><span>{{ t('blueprintEditor.dryRun.error.loadFailed') }}</span>
            <NButton
              size="small"
              data-testid="dry-run-traces-retry"
              @click="loadTraces(true)"
            >
              {{ t('common.retry') }}
            </NButton>
          </div>
          <NButton
            v-else-if="canMoreTraces"
            size="small"
            class="rg-subtle dr-more"
            :loading="tracesLoading"
            data-testid="dry-run-traces-more"
            @click="loadTraces(true)"
          >
            {{ t('blueprintEditor.dryRun.more') }}
          </NButton>
        </template>

        <form
          v-else
          ref="formEl"
          class="dr-form"
          data-testid="dry-run-form"
          novalidate
          @submit.prevent="submit"
        >
          <p class="dr-filter muted">
            <AppIcon
              name="user"
              :size="12"
            />{{ t('blueprintEditor.dryRun.form.idZero') }}
          </p>

          <template v-if="event === 'message'">
            <fieldset class="rg-fieldset">
              <legend>{{ t('blueprintEditor.dryRun.form.message') }}</legend>
              <label class="rg-field wide">
                <span class="label">{{ t('blueprintEditor.dryRun.form.text') }}</span>
                <textarea
                  v-model="form.text"
                  class="rg-input dr-text"
                  :maxlength="MAX_TEXT"
                  rows="4"
                  :aria-invalid="!!errorOf('message.text')"
                  aria-describedby="dr-text-note"
                  data-testid="form-text"
                />
                <span
                  v-if="errorOf('message.text')"
                  id="dr-text-note"
                  class="error"
                  role="alert"
                >{{ errorOf('message.text') }}</span>
                <span
                  v-else
                  id="dr-text-note"
                  class="hint"
                >{{ t('blueprintEditor.dryRun.form.textHint', { n: MAX_TEXT }) }}</span>
              </label>
              <div class="rg-field wide">
                <span class="label">{{ t('blueprintEditor.dryRun.form.buttons') }} <span class="mono muted">{{ form.buttons.length }}/{{ MAX_BUTTONS }}</span></span>
                <ul
                  v-if="form.buttons.length"
                  class="dr-buttons"
                >
                  <li
                    v-for="(b, i) in form.buttons"
                    :key="i"
                  >
                    <input
                      v-model="b.text"
                      class="rg-input"
                      :placeholder="t('blueprintEditor.dryRun.form.buttonText')"
                      :aria-label="t('blueprintEditor.dryRun.form.buttonText')"
                      :data-testid="`form-button-text-${i}`"
                    >
                    <input
                      v-model="b.url"
                      class="rg-input mono"
                      :placeholder="t('blueprintEditor.dryRun.form.buttonUrl')"
                      :aria-label="t('blueprintEditor.dryRun.form.buttonUrl')"
                      spellcheck="false"
                    >
                    <button
                      type="button"
                      class="dr-icon"
                      :aria-label="t('blueprintEditor.dryRun.form.removeButton')"
                      @click="form.buttons.splice(i, 1)"
                    >
                      <AppIcon
                        name="minus"
                        :size="12"
                      />
                    </button>
                  </li>
                </ul>
                <span
                  v-if="errorOf('message.buttons')"
                  class="error"
                  role="alert"
                >{{ errorOf('message.buttons') }}</span>
                <NButton
                  size="tiny"
                  class="rg-subtle dr-add"
                  :disabled="form.buttons.length >= MAX_BUTTONS"
                  data-testid="form-add-button"
                  @click="addButton"
                >
                  <AppIcon
                    name="plus"
                    :size="12"
                  />{{ t('blueprintEditor.dryRun.form.addButton') }}
                </NButton>
              </div>
              <label class="rg-toggle">
                <input
                  v-model="form.forwarded"
                  type="checkbox"
                  class="rg-switch"
                  role="switch"
                  data-testid="form-forwarded"
                >
                <span>{{ t('blueprintEditor.dryRun.form.forwarded') }}</span>
              </label>
            </fieldset>

            <fieldset class="rg-fieldset">
              <legend>{{ t('blueprintEditor.dryRun.form.images') }} <span class="mono muted">{{ uploads.length }}/{{ MAX_IMAGES }}</span></legend>
              <p class="hint dr-hint">
                {{ t('blueprintEditor.dryRun.form.imagesHint', { n: MAX_IMAGES, mb }) }}
              </p>
              <ul
                v-if="uploads.length"
                class="dr-uploads"
                data-testid="form-uploads"
              >
                <li
                  v-for="(u, i) in uploads"
                  :key="u.key"
                  :class="{ invalid: !!errorOf(`images[${i}]`) }"
                  :data-testid="`form-upload-${i}`"
                >
                  <img
                    :src="u.url"
                    :alt="u.name"
                  >
                  <span
                    class="dr-upload-name"
                    :title="u.name"
                  >{{ u.name }}</span>
                  <span class="mono muted dr-upload-size">{{ size(u.size) }}</span>
                  <span
                    v-if="errorOf(`images[${i}]`)"
                    class="error"
                  >{{ errorOf(`images[${i}]`) }}</span>
                  <button
                    type="button"
                    class="dr-icon dr-upload-remove"
                    :aria-label="t('blueprintEditor.dryRun.form.removeImage')"
                    @click="removeUpload(u.key)"
                  >
                    <AppIcon
                      name="cross"
                      :size="11"
                    />
                  </button>
                </li>
              </ul>
              <label
                class="dr-file"
                :class="{ disabled: uploads.length >= MAX_IMAGES }"
              >
                <input
                  type="file"
                  accept="image/*"
                  multiple
                  class="sr-only"
                  :disabled="uploads.length >= MAX_IMAGES"
                  data-testid="form-images"
                  @change="onFiles"
                >
                <AppIcon
                  name="plus"
                  :size="13"
                /><span>{{ t('blueprintEditor.dryRun.form.addImages') }}</span>
              </label>
              <ul
                v-if="uploadNotes.length"
                class="dr-notes"
                role="alert"
                data-testid="form-upload-notes"
              >
                <li
                  v-for="(n, i) in uploadNotes"
                  :key="i"
                >
                  <AppIcon
                    name="warn"
                    :size="12"
                  />{{ n }}
                </li>
              </ul>
              <span
                v-if="errorOf('images')"
                class="error"
                role="alert"
                data-testid="form-images-error"
              >{{ errorOf('images') }}</span>
            </fieldset>

            <fieldset class="rg-fieldset">
              <legend>{{ t('blueprintEditor.dryRun.form.sender') }}</legend>
              <div class="dr-person">
                <label class="rg-field">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.nameRequired') }}</span>
                  <input
                    v-model="form.sender.name"
                    class="rg-input"
                    aria-required="true"
                    :aria-invalid="!!errorOf('sender.name')"
                    :aria-describedby="errorOf('sender.name') ? 'dr-err-sender-name' : undefined"
                    data-testid="form-sender-name"
                  >
                  <span
                    v-if="errorOf('sender.name')"
                    id="dr-err-sender-name"
                    class="error"
                    role="alert"
                    data-testid="form-sender-name-error"
                  >{{ errorOf('sender.name') }}</span>
                </label>
                <label class="rg-field">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.username') }}</span>
                  <input
                    v-model="form.sender.username"
                    class="rg-input mono"
                    spellcheck="false"
                    autocapitalize="off"
                    data-testid="form-sender-username"
                  >
                </label>
                <label class="rg-field wide">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.bio') }}</span>
                  <input
                    v-model="form.sender.bio"
                    class="rg-input"
                    data-testid="form-sender-bio"
                  >
                </label>
                <label class="rg-toggle"><input
                  v-model="form.sender.is_bot"
                  type="checkbox"
                  class="rg-switch"
                  role="switch"
                ><span>{{ t('blueprintEditor.dryRun.form.isBot') }}</span></label>
                <label class="rg-toggle"><input
                  v-model="form.sender.is_premium"
                  type="checkbox"
                  class="rg-switch"
                  role="switch"
                ><span>{{ t('blueprintEditor.dryRun.form.isPremium') }}</span></label>
              </div>
            </fieldset>

            <fieldset class="rg-fieldset">
              <legend class="dr-legend-toggle">
                <label class="rg-toggle">
                  <input
                    v-model="form.replyOn"
                    type="checkbox"
                    class="rg-switch"
                    role="switch"
                    data-testid="form-reply"
                  >
                  <span>{{ t('blueprintEditor.dryRun.form.reply') }}</span>
                </label>
              </legend>
              <div
                v-if="form.replyOn"
                class="dr-person"
              >
                <label class="rg-field wide">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.replyText') }}</span>
                  <textarea
                    v-model="form.replyText"
                    class="rg-input dr-text"
                    rows="2"
                    :maxlength="MAX_TEXT"
                    data-testid="form-reply-text"
                  />
                </label>
                <label class="rg-field">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.replySender') }} · {{ t('blueprintEditor.dryRun.form.name') }}</span>
                  <input
                    v-model="form.replySender.name"
                    class="rg-input"
                    :aria-invalid="!!errorOf('reply.sender.name')"
                    :aria-describedby="errorOf('reply.sender.name') ? 'dr-err-reply-name' : undefined"
                    data-testid="form-reply-name"
                  >
                  <span
                    v-if="errorOf('reply.sender.name')"
                    id="dr-err-reply-name"
                    class="error"
                    role="alert"
                  >{{ errorOf('reply.sender.name') }}</span>
                </label>
                <label class="rg-field">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.username') }}</span>
                  <input
                    v-model="form.replySender.username"
                    class="rg-input mono"
                    spellcheck="false"
                    autocapitalize="off"
                  >
                </label>
                <label class="rg-toggle"><input
                  v-model="form.replySender.is_bot"
                  type="checkbox"
                  class="rg-switch"
                  role="switch"
                ><span>{{ t('blueprintEditor.dryRun.form.isBot') }}</span></label>
                <label class="rg-toggle"><input
                  v-model="form.replySender.is_premium"
                  type="checkbox"
                  class="rg-switch"
                  role="switch"
                ><span>{{ t('blueprintEditor.dryRun.form.isPremium') }}</span></label>
              </div>
            </fieldset>
          </template>

          <template v-else-if="event === 'member_join'">
            <fieldset class="rg-fieldset">
              <legend>{{ t('blueprintEditor.dryRun.form.member') }}</legend>
              <div class="dr-person">
                <label class="rg-field">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.nameRequired') }}</span>
                  <input
                    v-model="form.member.name"
                    class="rg-input"
                    aria-required="true"
                    :aria-invalid="!!errorOf('member.name')"
                    :aria-describedby="errorOf('member.name') ? 'dr-err-member-name' : undefined"
                    data-testid="form-member-name"
                  >
                  <span
                    v-if="errorOf('member.name')"
                    id="dr-err-member-name"
                    class="error"
                    role="alert"
                    data-testid="form-member-name-error"
                  >{{ errorOf('member.name') }}</span>
                </label>
                <label class="rg-field">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.username') }}</span>
                  <input
                    v-model="form.member.username"
                    class="rg-input mono"
                    spellcheck="false"
                    autocapitalize="off"
                  >
                </label>
                <label class="rg-field wide">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.bio') }}</span>
                  <input
                    v-model="form.member.bio"
                    class="rg-input"
                    data-testid="form-member-bio"
                  >
                </label>
                <label class="rg-toggle"><input
                  v-model="form.member.is_bot"
                  type="checkbox"
                  class="rg-switch"
                  role="switch"
                ><span>{{ t('blueprintEditor.dryRun.form.isBot') }}</span></label>
                <label class="rg-toggle"><input
                  v-model="form.member.is_premium"
                  type="checkbox"
                  class="rg-switch"
                  role="switch"
                ><span>{{ t('blueprintEditor.dryRun.form.isPremium') }}</span></label>
              </div>
            </fieldset>
            <fieldset class="rg-fieldset">
              <legend>{{ t('blueprintEditor.dryRun.form.method') }}</legend>
              <SegControl
                v-model="form.method"
                class="dr-methods"
                :options="methodOptions"
                :aria-label="t('blueprintEditor.dryRun.form.method')"
              />
              <span
                v-if="errorOf('method')"
                class="error"
                role="alert"
              >{{ errorOf('method') }}</span>
              <label
                v-if="form.method === 'invite_link' || form.method === 'join_request'"
                class="rg-field"
              >
                <span class="label">{{ t('blueprintEditor.dryRun.form.inviteLink') }}</span>
                <input
                  v-model="form.inviteLink"
                  class="rg-input"
                  data-testid="form-invite-link"
                >
              </label>
            </fieldset>
          </template>

          <template v-else>
            <fieldset class="rg-fieldset">
              <legend>{{ t('blueprintEditor.dryRun.form.applicant') }}</legend>
              <div class="dr-person">
                <label class="rg-field">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.nameRequired') }}</span>
                  <input
                    v-model="form.applicant.name"
                    class="rg-input"
                    aria-required="true"
                    :aria-invalid="!!errorOf('applicant.name')"
                    :aria-describedby="errorOf('applicant.name') ? 'dr-err-applicant-name' : undefined"
                    data-testid="form-applicant-name"
                  >
                  <span
                    v-if="errorOf('applicant.name')"
                    id="dr-err-applicant-name"
                    class="error"
                    role="alert"
                    data-testid="form-applicant-name-error"
                  >{{ errorOf('applicant.name') }}</span>
                </label>
                <label class="rg-field">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.username') }}</span>
                  <input
                    v-model="form.applicant.username"
                    class="rg-input mono"
                    spellcheck="false"
                    autocapitalize="off"
                  >
                </label>
                <label class="rg-field wide">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.requestBio') }}</span>
                  <input
                    v-model="form.requestBio"
                    class="rg-input"
                    data-testid="form-request-bio"
                  >
                </label>
                <label class="rg-field wide">
                  <span class="label">{{ t('blueprintEditor.dryRun.form.inviteLink') }}</span>
                  <input
                    v-model="form.inviteLink"
                    class="rg-input"
                    data-testid="form-invite-link"
                  >
                </label>
                <label class="rg-toggle"><input
                  v-model="form.applicant.is_bot"
                  type="checkbox"
                  class="rg-switch"
                  role="switch"
                ><span>{{ t('blueprintEditor.dryRun.form.isBot') }}</span></label>
                <label class="rg-toggle"><input
                  v-model="form.applicant.is_premium"
                  type="checkbox"
                  class="rg-switch"
                  role="switch"
                ><span>{{ t('blueprintEditor.dryRun.form.isPremium') }}</span></label>
              </div>
            </fieldset>
          </template>
        </form>
      </div>

      <footer class="dr-foot">
        <p
          v-if="running"
          class="dr-wait"
          role="status"
          data-testid="dry-run-waiting"
        >
          <NSpin size="small" /><span>{{ t('blueprintEditor.dryRun.waiting') }}</span>
        </p>
        <p
          v-else-if="tab !== 'form' && !picked"
          class="dr-wait muted"
        >
          {{ t('blueprintEditor.dryRun.pickFirst') }}
        </p>
        <label class="dr-runat">
          <span class="mono">{{ t('blueprintEditor.dryRun.runAtLabel') }}</span>
          <input
            v-model="runAtText"
            class="rg-input mono"
            inputmode="numeric"
            :placeholder="t('blueprintEditor.dryRun.runAtPlaceholder')"
            :title="t('blueprintEditor.dryRun.runAtHint')"
            :aria-invalid="runAt === null"
            data-testid="dry-run-run-at"
          >
        </label>
        <span class="dr-actions">
          <NButton
            v-if="running"
            class="rg-subtle"
            data-testid="dry-run-cancel"
            @click="emit('cancel')"
          >{{ t('blueprintEditor.dryRun.cancel') }}</NButton>
          <NButton
            class="rg-subtle"
            @click="show = false"
          >{{ t('blueprintEditor.dryRun.close') }}</NButton>
          <NButton
            type="primary"
            :loading="running"
            :disabled="!canSubmit"
            data-testid="dry-run-submit"
            @click="submit"
          >
            {{ running ? t('blueprintEditor.dryRun.running') : tab === 'form' ? t('blueprintEditor.dryRun.submitForm') : t('blueprintEditor.dryRun.submit') }}
          </NButton>
        </span>
      </footer>
    </div>
  </NModal>
</template>

<style scoped>
.dr {
  display: grid;
  grid-template-rows: auto auto auto auto minmax(0, 1fr) auto;
  width: min(680px, calc(100vw - 30px));
  max-height: min(820px, calc(100svh - 40px));
  border: 1px solid var(--edge-strong);
  border-radius: 11px;
  background: var(--surface);
  box-shadow: var(--shadow);
  overflow: hidden;
}
.dr-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 17px 19px 0;
}
.dr-head-text {
  flex: 1;
  min-width: 0;
}
.dr-head h2 {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  font-size: 18px;
}
.dr-desc {
  margin: 3px 0 0;
  color: var(--soft);
  font-size: 12px;
}
.dr-close,
.dr-icon {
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
.dr-icon {
  width: 26px;
  height: 26px;
}
.dr-close:hover,
.dr-icon:hover {
  background: var(--hover);
  color: var(--ink);
}
.dr-close:focus-visible,
.dr-icon:focus-visible,
.dr-pick:focus-visible,
.dr-file:focus-within {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.dr-caveats {
  display: grid;
  gap: 4px;
  margin: 12px 19px 0;
  padding: 8px 10px;
  border: 1px dashed var(--edge-strong);
  border-radius: 6px;
  background: var(--surface-2);
  list-style: none;
}
.dr-caveats li {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  color: var(--soft);
  font-size: 11.5px;
  line-height: 1.45;
}
.dr-caveats li > .icon {
  margin-top: 2px;
  color: var(--muted);
}
.dr-caveats li.tone-warning,
.dr-caveats li.tone-warning > .icon {
  color: var(--warning);
}
.dr-tabs {
  justify-self: start;
  margin: 14px 19px 0;
}
.dr-error {
  margin: 12px 19px 0;
}
.dr-panel {
  min-height: 260px;
  margin-top: 12px;
  padding: 0 19px 14px;
  overflow-y: auto;
  overscroll-behavior: contain;
}
.dr-filter {
  display: flex;
  align-items: center;
  gap: 5px;
  margin: 0 0 8px;
  font-size: 11px;
}
.dr-loading,
.dr-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 160px;
  margin: 0;
  color: var(--muted);
  font-size: 12px;
}
.dr-list {
  display: grid;
  margin: 0;
  padding: 0;
  border: 1px solid var(--edge);
  border-radius: var(--radius);
  list-style: none;
  overflow: hidden;
}
.dr-list li + li {
  border-top: 1px solid var(--edge);
}
.dr-pick {
  display: grid;
  grid-template-columns: 14px auto minmax(0, 1fr) auto auto;
  align-items: center;
  gap: 4px 11px;
  width: 100%;
  min-height: 46px;
  padding: 7px 12px;
  border: 0;
  background: var(--surface);
  color: var(--ink);
  font: inherit;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.16s;
}
.dr-pick:hover {
  background: var(--surface-2);
}
.dr-pick[aria-checked='true'] {
  background: color-mix(in srgb, var(--accent-soft) 58%, var(--surface));
  box-shadow: inset 2px 0 0 var(--accent);
}
.dr-radio {
  width: 14px;
  height: 14px;
  border: 1.5px solid var(--edge-strong);
  border-radius: 50%;
  background: var(--bg);
}
.dr-pick[aria-checked='true'] .dr-radio {
  border-color: var(--accent);
  background: radial-gradient(circle, var(--accent) 0 3.5px, var(--bg) 4px);
}
.dr-time {
  color: var(--soft);
  font-size: 11px;
  white-space: nowrap;
}
.dr-main {
  display: grid;
  gap: 2px;
  min-width: 0;
}
.dr-who {
  overflow: hidden;
  font-size: 12px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dr-who small {
  font-size: 10px;
  font-weight: 400;
}
.dr-excerpt {
  overflow: hidden;
  color: var(--soft);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dr-excerpt.tone-red {
  color: var(--red);
}
.dr-badges {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
.dr-labels {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 4px;
  max-width: 180px;
}
.dr-label {
  padding: 1px 5px;
  border: 1px solid color-mix(in srgb, var(--accent) 30%, var(--edge));
  border-radius: 4px;
  background: color-mix(in srgb, var(--accent) 10%, var(--surface));
  color: var(--accent);
  font-size: 10px;
  font-weight: 550;
  line-height: 1.4;
  white-space: nowrap;
}
.dr-label.more {
  border-color: var(--edge);
  background: var(--surface-2);
  color: var(--muted);
}
.dr-nolabel {
  font-size: 10px;
}
.dr-ver {
  font-size: 10px;
}
.dr-more {
  margin-top: 9px;
}
.dr-form {
  display: grid;
  gap: 14px;
}
.dr-form .rg-fieldset > legend .mono {
  font-weight: 400;
  letter-spacing: 0;
}
.dr-form .rg-fieldset > legend.dr-legend-toggle {
  color: var(--ink);
  font-size: 12px;
  letter-spacing: 0;
}
.dr-inline-error {
  margin: 0 0 8px;
}
.dr-list + .dr-inline-error {
  margin: 9px 0 0;
}
.dr-person {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 14px;
}
.dr-text {
  min-height: 72px;
  font-family: var(--sans);
}
.dr-buttons {
  display: grid;
  gap: 6px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.dr-buttons li {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.3fr) 26px;
  align-items: center;
  gap: 6px;
}
.dr-add {
  justify-self: start;
}
.dr-form .rg-toggle {
  align-self: center;
  color: var(--ink);
  font-size: 12px;
}
.dr-hint {
  margin: -4px 0 0;
  color: var(--muted);
  font-size: 11px;
}
.dr-uploads {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(132px, 1fr));
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.dr-uploads li {
  position: relative;
  display: grid;
  gap: 3px;
  padding: 5px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--surface-2);
  font-size: 11px;
}
.dr-uploads li.invalid {
  border-color: color-mix(in srgb, var(--red) 60%, var(--edge));
}
.dr-uploads img {
  display: block;
  width: 100%;
  height: 84px;
  border-radius: 4px;
  background: var(--bg);
  object-fit: contain;
}
.dr-upload-name {
  overflow: hidden;
  color: var(--ink);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dr-upload-size {
  font-size: 10px;
}
.dr-upload-remove {
  position: absolute;
  top: 8px;
  right: 8px;
  width: 22px;
  height: 22px;
  border: 1px solid var(--edge);
  background: color-mix(in srgb, var(--surface) 88%, transparent);
}
.dr-uploads .error {
  color: var(--red);
  font-size: 10px;
}
.dr-file {
  display: inline-flex;
  justify-self: start;
  align-items: center;
  gap: 7px;
  min-height: 30px;
  padding: 4px 11px;
  border: 1px dashed var(--edge-strong);
  border-radius: 5px;
  color: var(--soft);
  font-size: 12px;
  cursor: pointer;
  transition:
    background-color 0.16s,
    border-color 0.16s;
}
.dr-file:hover {
  border-color: var(--accent);
  background: var(--hover);
  color: var(--ink);
}
.dr-file.disabled {
  opacity: 0.48;
  pointer-events: none;
}
.dr-notes {
  display: grid;
  gap: 3px;
  margin: 0;
  padding: 0;
  color: var(--warning);
  font-size: 11px;
  list-style: none;
}
.dr-notes li {
  display: flex;
  align-items: center;
  gap: 5px;
}
.dr-form .rg-fieldset > .error {
  color: var(--red);
  font-size: 11px;
}
.dr-methods {
  justify-self: start;
  flex-wrap: wrap;
}
.dr-foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px 14px;
  padding: 12px 19px 15px;
  border-top: 1px solid var(--edge);
  background: var(--surface);
}
.dr-wait {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 8px;
  min-width: 200px;
  margin: 0;
  color: var(--soft);
  font-size: 11.5px;
}
.dr-runat {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--soft);
  font-size: 11.5px;
}
.dr-runat input {
  width: 13ch;
}
.dr-actions {
  display: flex;
  gap: 8px;
  margin-left: auto;
}
@media (max-width: 650px) {
  .dr-head,
  .dr-panel,
  .dr-foot {
    padding-left: 13px;
    padding-right: 13px;
  }
  .dr-caveats,
  .dr-tabs,
  .dr-error {
    margin-left: 13px;
    margin-right: 13px;
  }
  .dr-pick {
    grid-template-columns: 14px minmax(0, 1fr) auto;
  }
  .dr-pick .dr-time {
    grid-column: 2;
  }
  .dr-pick .dr-main {
    grid-column: 2 / -1;
  }
  .dr-pick .dr-labels,
  .dr-pick .dr-ver {
    display: none;
  }
  .dr-person {
    grid-template-columns: minmax(0, 1fr);
  }
  .dr-buttons li {
    grid-template-columns: minmax(0, 1fr) 26px;
  }
  .dr-buttons li input:nth-child(2) {
    grid-column: 1;
  }
}
@media (prefers-reduced-motion: reduce) {
  .dr-pick,
  .dr-file,
  .dr-close,
  .dr-icon {
    transition: none;
  }
}
</style>
