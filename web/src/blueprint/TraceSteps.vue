<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NModal } from 'naive-ui'
import type { ActionStep, Answer, Graph, ImageEntry, SentImage, Step, Trace } from '../api/gen/types.gen'
import AppIcon from '../components/AppIcon.vue'
import { dateTime, dateTimeSeconds } from '../format'
import { duration } from './config'
import { CATEGORY, ICON } from './context'
import TraceReads from './TraceReads.vue'
import TraceAttempts from './TraceAttempts.vue'
import type { NodeKind } from './flow'
import { answerRows, exprParts, formatMs, kvErrorField, kvFields, kvLine, kvOp, LABELS_PER_RECORD, percent, planned, useTraceText } from './trace'

const props = defineProps<{ trace: Trace; graph: Graph | null | undefined; selected: string | null }>()
const emit = defineEmits<{ select: [nodeId: string, reveal: boolean] }>()

const i18n = useI18n()

const { t } = i18n

const te = (key: string) => i18n.te(key)
const text = useTraceText()

const ACTION_TONE: Record<string, string> = { ok: 'tone-good', failed: 'tone-red', undelivered: 'tone-warning', rate_limited: 'tone-warning', dry_run: 'tone-dry' }

function resultText(r: string) {
  return r === 'dry_run' ? t('trace.dryRun.notDone') : t(`actions.result.${r}`)
}

function actionName(a: string) {
  return te(`actions.action.${a}`) ? t(`actions.action.${a}`) : a
}

function actionText(a: ActionStep) {
  return a.effective ? t('trace.action.effective', { action: actionName(a.action), effective: actionName(a.effective) }) : actionName(a.action)
}

function templateOf(id: string, field = 'text'): string {
  // eslint-disable-next-line @typescript-eslint/no-unnecessary-type-assertion -- vue-tsc needs this assertion
  const cfg = props.graph?.nodes?.find((n) => n.id === id)?.config as Record<string, unknown> | undefined
  const v = cfg?.[field]
  return typeof v === 'string' ? v : ''
}

function writes(a: ActionStep) {
  return a.action === 'send_message' || a.action === 'dm_admins'
}

function durationText(seconds: number) {
  const d = duration(seconds)
  return t(`blueprintEditor.action.duration.${d.unit}`, { n: d.n })
}

const steps = computed<Step[]>(() => props.trace.steps ?? [])
const total = computed(() => Math.max(1, props.trace.duration_ms, ...steps.value.map((s) => s.duration_ms)))

const open = ref(new Set<string>())
const stepEls: Record<string, HTMLElement | null> = {}

watch(
  () => props.trace.id,
  () => {
    open.value = new Set(steps.value.filter((s) => s.decision !== undefined || s.status === 'failed').map((s) => s.node_id))
  },
  { immediate: true },
)

function toggle(id: string) {
  const next = new Set(open.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  open.value = next
}

function show(id: string) {
  const next = new Set(open.value)
  next.add(id)
  open.value = next
  void nextTick(() => stepEls[id]?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }))
}

defineExpose({ show })

type DeclaredQuestion = { name: string; instructions?: string; options?: { name: string; description?: string }[] | null }

function declaredQuestions(nodeId: string): DeclaredQuestion[] {
  const node = props.graph?.nodes?.find((n) => n.id === nodeId)
  return (node?.config as { questions?: DeclaredQuestion[] } | undefined)?.questions ?? []
}

function rowsFor(nodeId: string, q: string, a: Answer) {
  const declared = (declaredQuestions(nodeId).find((x) => x.name === q)?.options ?? []).map((o) => o.name)
  return answerRows(a, declared)
}

function declared(nodeId: string, q: string): DeclaredQuestion | undefined {
  return declaredQuestions(nodeId).find((x) => x.name === q)
}

function questionText(nodeId: string, q: string): string {
  return (declared(nodeId, q)?.instructions ?? '').trim()
}

function optionText(nodeId: string, q: string, option: string): string {
  return (declared(nodeId, q)?.options?.find((o) => o.name === option)?.description ?? '').trim()
}

function hasLongText(nodeId: string, q: string): boolean {
  return !!questionText(nodeId, q) || !!declared(nodeId, q)?.options?.some((o) => (o.description ?? '').trim())
}

const unfolded = ref(new Set<string>())

function toggleAnswer(key: string) {
  const next = new Set(unfolded.value)
  if (!next.delete(key)) next.add(key)
  unfolded.value = next
}

function questionOrder(nodeId: string, answers: Record<string, unknown>): string[] {
  const declared = declaredQuestions(nodeId).map((q) => q.name)
  const keys = Object.keys(answers)
  return [...declared.filter((q) => keys.includes(q)), ...keys.filter((k) => !declared.includes(k))]
}

function json(v: unknown) {
  return JSON.stringify(v, null, 2)
}

const images = computed<ImageEntry[]>(() => props.trace.images ?? [])
const imagesShown = computed(() => images.value.length > 0 || props.trace.enrichment?.images === 'on')
const imageById = computed(() => new Map(images.value.map((x) => [x.id, x])))

function imageKind(kind: string | undefined) {
  return kind && te(`trace.imageKind.${kind}`) ? t(`trace.imageKind.${kind}`) : (kind ?? t('common.unknown'))
}

function imageStatus(status: string) {
  return te(`trace.imageStatus.${status}`) ? t(`trace.imageStatus.${status}`) : status
}

function imageSize(x: ImageEntry | undefined) {
  return x?.width && x.height ? t('trace.imageSize', { w: x.width, h: x.height }) : t('trace.imageSizeUnknown')
}

const gone = ref(new Set<string>())
const hasThumbs = computed(() => images.value.some((x) => x.status === 'ok' && x.stored))

watch(
  () => props.trace.id,
  () => {
    gone.value = new Set()
  },
)

function imageState(x: ImageEntry | undefined): 'stored' | 'gone' | 'not_stored' | null {
  if (x?.status !== 'ok') return null
  if (!x.stored) return 'not_stored'
  return x.key && !gone.value.has(x.key) ? 'stored' : 'gone'
}

function thumbOf(x: ImageEntry | undefined): string | null {
  if (!x?.key || imageState(x) !== 'stored') return null
  return `/api/groups/${props.trace.group_id}/images/${encodeURIComponent(x.key)}`
}

function lose(key: string | null) {
  if (!key || gone.value.has(key)) return
  gone.value = new Set(gone.value).add(key)
}

const zoomed = ref<{ src: string; alt: string; kind: string; size: string; ref: string } | null>(null)
const zoomOpen = ref(false)

function zoomable(x: SentImage) {
  return !!thumbOf(imageById.value.get(x.image))
}

function zoom(x: SentImage) {
  const entry = imageById.value.get(x.image)
  const src = thumbOf(entry)
  if (!src) return
  const kind = imageKind(entry?.kind)
  zoomed.value = { src, alt: t('trace.imageThumb', { kind }), kind, size: imageSize(entry), ref: x.ref }
  zoomOpen.value = true
}

function sentImages(s: Step): SentImage[] {
  return s.decision?.images?.sent ?? []
}

const hasResponse = (s: Step) => s.decision?.response !== null && s.decision?.response !== undefined
const responseText = (v: unknown) => (typeof v === 'string' ? v : json(v))
</script>

<template>
  <section
    class="tv-steps"
    :aria-label="t('trace.steps')"
  >
    <h3 class="tv-h">
      {{ t('trace.steps') }} <span class="mono muted">{{ steps.length }}</span>
    </h3>
    <p
      v-if="!steps.length"
      class="muted tv-empty"
    >
      {{ t('trace.noSteps') }}
    </p>
    <ol class="tv-step-list">
      <li
        v-for="(s, i) in steps"
        :key="`${s.node_id}-${i}`"
        :ref="(el) => (stepEls[s.node_id] = el as HTMLElement | null)"
        class="tv-step"
        :class="[`cat-${CATEGORY[s.kind as NodeKind] ?? 'action'}`, { failed: s.status === 'failed', focused: selected === s.node_id }]"
        :data-testid="`step-${i}`"
      >
        <div class="tv-step-head">
          <span
            class="tv-step-no mono"
            aria-hidden="true"
          >{{ i + 1 }}</span>
          <button
            type="button"
            class="tv-step-title"
            :aria-expanded="s.decision ? open.has(s.node_id) : undefined"
            @click="s.decision ? toggle(s.node_id) : emit('select', s.node_id, true)"
            @focus="emit('select', s.node_id, true)"
            @mouseenter="emit('select', s.node_id, false)"
          >
            <AppIcon
              :name="ICON[s.kind as NodeKind] ?? 'blueprint'"
              :size="13"
            />
            <span class="tv-step-name">{{ s.name || text.kind(s.kind) }}</span>
            <code class="mono">{{ s.kind }}</code>
          </button>
          <span class="tv-step-time mono">{{ formatMs(s.duration_ms) }}</span>
          <span
            v-if="s.held"
            class="badge compact tone-warning"
            :data-testid="`step-${i}-held`"
          ><AppIcon
            name="clock"
            :size="10"
          />{{ t('sendNodes.held') }}</span>
          <span
            v-else-if="planned(s)"
            class="badge compact tone-dry"
            :data-testid="`step-${i}-dry`"
          >{{ t('trace.dryRun.badge') }}</span>
          <span
            v-else
            class="badge compact"
            :class="s.status === 'failed' ? 'tone-red' : 'tone-good'"
          >{{ s.status === 'failed' ? t('trace.stepFailed') : t('trace.stepOk') }}</span>
        </div>
        <div
          class="tv-bar"
          aria-hidden="true"
        >
          <i :style="{ width: `${Math.max(1.5, (s.duration_ms / total) * 100)}%` }" />
        </div>
        <p class="tv-step-line">
          <span
            v-if="s.port"
            class="mono"
          >→ {{ s.port }}</span>
          <span
            v-else-if="s.status !== 'failed'"
            class="muted"
          >{{ t('trace.noPort') }}</span>
          <span
            v-if="s.error"
            class="tv-error"
            data-testid="step-error"
          >
            <strong>{{ text.category(s.error.category) }}</strong><template v-if="s.error.category === 'quota'"><template v-if="s.decision?.quota_reset_at"> · <span
              :title="dateTimeSeconds(s.decision.quota_reset_at)"
              :data-testid="`step-${i}-quota-reset`"
            >{{ t('trace.quotaReset', { time: dateTime(s.decision.quota_reset_at) }) }}</span></template></template><template v-else-if="!(s.error.category === 'expression' && (s.condition?.error || s.action?.error || s.kv?.error))"> · {{ text.reason(s.error) }}</template>
            <code class="mono">{{ s.error.reason }}</code>
          </span>
        </p>

        <div
          v-if="s.condition"
          class="tv-condition"
          :data-testid="`condition-${i}`"
        >
          <div class="tv-cond-head">
            <span class="tv-cond-label">{{ t('trace.condition.expr') }}</span>
            <span
              class="tv-branch"
              :class="s.condition.result === null ? 'none' : s.condition.result ? 'yes' : 'no'"
              :data-testid="`condition-${i}-result`"
            >
              {{ s.condition.result === null ? t('trace.condition.none') : s.condition.result ? t('trace.condition.yes') : t('trace.condition.no') }}
            </span>
          </div>
          <code
            class="tv-expr mono"
            :data-testid="`condition-${i}-expr`"
          ><template
            v-for="(part, j) in exprParts(s.condition.expr, s.condition.error)"
            :key="j"
          ><mark
            v-if="part.mark"
            class="tv-expr-mark"
            :data-testid="`condition-${i}-mark`"
          >{{ part.text }}</mark><template v-else>{{ part.text }}</template></template></code>
          <p
            v-if="s.condition.error"
            class="tv-cond-error"
            role="note"
            :data-testid="`condition-${i}-error`"
          >
            <AppIcon
              name="warn"
              :size="12"
            />
            <span>{{ text.exprIssue(s.condition.error) }}</span>
            <code class="mono">{{ s.condition.error.code }}</code>
          </p>
          <TraceReads
            :reads="s.condition.reads"
            :step="i"
          />
        </div>

        <div
          v-if="s.labels"
          class="tv-condition tv-step-labels"
          :data-testid="`labels-${i}`"
        >
          <div class="tv-lbl-row">
            <span class="tv-cond-label">{{ t('trace.labelsAdded') }}</span>
            <ul
              v-if="s.labels.added?.length"
              class="tv-lbl-list"
            >
              <li
                v-for="(l, j) in s.labels.added"
                :key="j"
                class="tv-lbl"
                :data-testid="`labels-${i}-added-${j}`"
              >
                {{ l }}
              </li>
            </ul>
            <span
              v-else
              class="muted tv-note"
              :data-testid="`labels-${i}-none`"
            >{{ t('trace.labelsNoneAdded') }}</span>
          </div>
          <div
            v-if="s.labels.dropped?.length"
            class="tv-lbl-row"
            :data-testid="`labels-${i}-dropped`"
          >
            <p
              class="tv-img-warn tone-warning"
              role="note"
            >
              <AppIcon
                name="warn"
                :size="12"
              />{{ t('trace.labelsDropped', { n: LABELS_PER_RECORD }) }}
            </p>
            <ul class="tv-lbl-list">
              <li
                v-for="(l, j) in s.labels.dropped"
                :key="j"
                class="tv-lbl dropped"
                :data-testid="`labels-${i}-dropped-${j}`"
              >
                {{ l }}
              </li>
            </ul>
          </div>
        </div>

        <div
          v-if="s.action"
          class="tv-action"
          :class="{ 'is-dry': s.action.result === 'dry_run' }"
          :data-testid="`action-${i}`"
        >
          <span
            v-if="s.action.result === 'dry_run'"
            class="tv-cond-label"
            :data-testid="`action-${i}-would`"
          >{{ t('trace.dryRun.wouldDo') }}</span>
          <div class="tv-cond-head">
            <span
              class="tv-action-did"
              :data-testid="`action-${i}-did`"
            >{{ actionText(s.action) }}</span>
            <span
              v-if="s.action.result"
              class="badge compact"
              :class="ACTION_TONE[s.action.result]"
              :data-testid="`action-${i}-result`"
            >{{ resultText(s.action.result) }}</span>
          </div>
          <dl class="tv-kv">
            <div v-if="s.action.target">
              <dt>{{ t('trace.action.target') }}</dt>
              <dd :data-testid="`action-${i}-target`">
                {{ s.action.target.name }} <code class="mono">{{ s.action.target.id }}</code>
              </dd>
            </div>
            <div v-if="s.action.message_id !== null">
              <dt>{{ t('trace.action.message') }}</dt>
              <dd
                class="mono"
                :data-testid="`action-${i}-message`"
              >
                {{ s.action.message_id }}
              </dd>
            </div>
            <div v-if="s.action.seconds !== null && s.action.seconds !== undefined">
              <dt>{{ t('trace.action.seconds') }}</dt>
              <dd>{{ durationText(s.action.seconds) }}</dd>
            </div>
            <div v-if="s.action.reply_to !== null && s.action.reply_to !== undefined">
              <dt>{{ t('trace.action.replyTo') }}</dt>
              <dd
                class="mono"
                :data-testid="`action-${i}-reply`"
              >
                {{ s.action.reply_to }}
              </dd>
            </div>
            <div v-if="s.action.delete_after">
              <dt>{{ t('trace.action.deleteAfter') }}</dt>
              <dd :data-testid="`action-${i}-delete-after`">
                {{ t('trace.action.deleteAfterValue', { n: s.action.delete_after }) }}
              </dd>
            </div>
          </dl>
          <template v-if="s.action.error">
            <code
              class="tv-expr mono"
              :data-testid="`action-${i}-template`"
            ><template
              v-for="(part, j) in exprParts(templateOf(s.node_id), s.action.error)"
              :key="j"
            ><mark
              v-if="part.mark"
              class="tv-expr-mark"
              :data-testid="`action-${i}-mark`"
            >{{ part.text }}</mark><template v-else>{{ part.text }}</template></template></code>
            <p
              class="tv-cond-error"
              role="note"
              :data-testid="`action-${i}-error`"
            >
              <AppIcon
                name="warn"
                :size="12"
              />
              <span>{{ text.exprIssue(s.action.error) }}</span>
              <code class="mono">{{ s.action.error.code }}</code>
            </p>
          </template>
          <template v-else-if="writes(s.action)">
            <div class="tv-cond-head">
              <span class="tv-cond-label">{{ t('trace.action.text') }}</span>
              <span
                v-if="s.action.truncated"
                class="badge compact tone-warning"
                :data-testid="`action-${i}-truncated`"
              >{{ t('trace.action.truncated') }}</span>
            </div>
            <pre
              class="tv-expr tv-sent mono"
              :data-testid="`action-${i}-text`"
            >{{ s.action.text }}</pre>
            <p
              v-if="s.action.text === ''"
              class="muted tv-note"
            >
              {{ t('trace.action.noText') }}
            </p>
            <div
              v-if="s.action.mentions?.length"
              class="tv-mentions"
              :data-testid="`action-${i}-mentions`"
            >
              <span class="tv-cond-label">{{ t('trace.action.mentions') }}</span>
              <ul>
                <li
                  v-for="m in s.action.mentions"
                  :key="m.id"
                >
                  <span>{{ m.username ? `@${m.username}` : m.name }}</span>
                  <code class="mono muted">{{ m.id }}</code>
                  <span
                    v-if="m.channel"
                    class="badge compact"
                  >{{ t('trace.action.channel') }}</span>
                </li>
              </ul>
            </div>
            <div
              v-if="s.action.recipients"
              class="tv-recipients"
              :data-testid="`action-${i}-recipients`"
            >
              <span class="tv-cond-label">{{ t('trace.action.recipients') }}</span>
              <ul>
                <li
                  v-for="r in s.action.recipients"
                  :key="r.id"
                  :data-testid="`action-${i}-recipient-${r.id}`"
                >
                  <span class="tv-recipient-name">{{ r.name }} <code class="mono muted">{{ r.id }}</code></span>
                  <span
                    class="badge compact"
                    :class="ACTION_TONE[r.result]"
                  >{{ resultText(r.result) }}</span>
                  <span
                    v-if="r.reason && r.reason !== 'rate_limited'"
                    class="tv-recipient-reason"
                  >{{ text.reason({ category: 'action', reason: r.reason }) }}</span>
                  <span
                    v-if="r.merged"
                    class="muted"
                  >{{ t('trace.action.merged', { n: r.merged }) }}</span>
                  <pre
                    v-if="r.text && r.text !== s.action.text"
                    class="tv-expr tv-sent tv-recipient-text mono"
                    :data-testid="`action-${i}-recipient-${r.id}-text`"
                  >{{ r.text }}</pre>
                  <TraceAttempts
                    v-if="r.attempts?.length"
                    class="tv-recipient-attempts"
                    :attempts="r.attempts"
                    category="action"
                    :data-testid="`action-${i}-recipient-${r.id}-attempts`"
                  />
                </li>
              </ul>
              <p
                v-if="!s.action.recipients.length"
                class="muted tv-note"
              >
                {{ t('trace.action.noRecipients') }}
              </p>
            </div>
            <TraceReads
              :reads="s.action.reads"
              :step="i"
            />
          </template>
          <TraceAttempts
            v-if="s.action.attempts?.length"
            :attempts="s.action.attempts"
            category="action"
            :data-testid="`action-${i}-attempts`"
          />
          <p
            v-if="s.action.reason && s.action.reason !== 'rate_limited'"
            class="tv-action-reason"
            :data-testid="`action-${i}-reason`"
          >
            <span>{{ text.reason({ category: 'action', reason: s.action.reason }) }}</span>
            <code class="mono">{{ s.action.reason }}</code>
          </p>
          <details
            v-if="s.action.raw"
            class="tv-action-raw"
            :data-testid="`action-${i}-raw`"
          >
            <summary>{{ t('trace.action.raw') }}</summary>
            <pre class="mono">{{ s.action.raw }}</pre>
          </details>
        </div>

        <div
          v-if="s.kv"
          class="tv-action is-kv"
          :class="{ 'is-dry': s.kv.dry_run }"
          :data-testid="`kv-${i}`"
        >
          <span
            v-if="s.kv.dry_run"
            class="tv-cond-label"
            :data-testid="`kv-${i}-would`"
          >{{ t('trace.dryRun.wouldDo') }}</span>
          <div class="tv-cond-head">
            <span class="tv-cond-label">{{ t(s.kv.write ? 'trace.kv.write' : 'trace.kv.read') }}</span>
            <span
              v-if="s.kv.dry_run"
              class="badge compact tone-dry"
            >{{ t('trace.dryRun.notDone') }}</span>
            <span
              v-if="s.kv.result?.full"
              class="badge compact tone-warning"
              :data-testid="`kv-${i}-full`"
            ><AppIcon
              name="warn"
              :size="10"
            />{{ t('trace.kv.full') }}</span>
          </div>
          <div class="tv-kv-op">
            <span
              v-if="kvOp(s.kv)"
              class="tv-kv-op-name"
              :data-testid="`kv-${i}-op`"
            >{{ t(`blueprintEditor.kv.ops.${kvOp(s.kv)}`) }}</span>
            <code
              class="tv-expr tv-kv-line mono"
              :data-testid="`kv-${i}-command`"
            >{{ kvLine(s.kv) }}</code>
          </div>
          <dl
            v-if="kvFields(s.kv.result).length"
            class="tv-kv tv-kv-result"
            :data-testid="`kv-${i}-result`"
          >
            <div
              v-for="f in kvFields(s.kv.result)"
              :key="f.name"
            >
              <dt class="mono">
                {{ f.name }}
              </dt>
              <dd class="mono">
                {{ f.text }}
              </dd>
            </div>
          </dl>
          <p
            v-if="s.kv.waited_ms > 0"
            class="muted tv-note"
            :data-testid="`kv-${i}-waited`"
          >
            {{ t('trace.kv.waited', { d: formatMs(s.kv.waited_ms) }) }}
          </p>
          <template v-if="s.kv.error">
            <code
              class="tv-expr mono"
              :data-testid="`kv-${i}-template`"
            ><template
              v-for="(part, j) in exprParts(templateOf(s.node_id, kvErrorField(s.kv.error)), s.kv.error)"
              :key="j"
            ><mark
              v-if="part.mark"
              class="tv-expr-mark"
              :data-testid="`kv-${i}-mark`"
            >{{ part.text }}</mark><template v-else>{{ part.text }}</template></template></code>
            <p
              class="tv-cond-error"
              role="note"
              :data-testid="`kv-${i}-error`"
            >
              <AppIcon
                name="warn"
                :size="12"
              />
              <span>{{ text.exprIssue(s.kv.error) }}</span>
              <code class="mono">{{ s.kv.error.code }}</code>
            </p>
          </template>
        </div>

        <div
          v-if="s.record?.would_record"
          class="tv-action is-dry"
          :data-testid="`record-${i}`"
        >
          <span class="tv-cond-label">{{ t('trace.dryRun.wouldDo') }}</span>
          <div class="tv-cond-head">
            <span class="tv-action-did"><AppIcon
              name="record"
              :size="12"
            />{{ t('trace.dryRun.wouldRecord') }}</span>
            <span class="badge compact tone-dry">{{ t('trace.dryRun.notDone') }}</span>
          </div>
          <dl class="tv-kv">
            <div class="wide">
              <dt>{{ t('trace.dryRun.labels') }}</dt>
              <dd :data-testid="`record-${i}-labels`">
                <ul
                  v-if="s.record.labels?.length"
                  class="tv-lbl-list"
                >
                  <li
                    v-for="(l, j) in s.record.labels"
                    :key="j"
                    class="tv-lbl"
                  >
                    {{ l }}
                  </li>
                </ul>
                <span
                  v-else
                  class="muted"
                >{{ t('trace.dryRun.noLabels') }}</span>
              </dd>
            </div>
            <div class="wide">
              <dt>{{ t('trace.dryRun.storage') }}</dt>
              <dd :data-testid="`record-${i}-storage`">
                <span>{{ t(`trace.imageStorageTier.${s.record.image_storage}`) }}</span>
                <span
                  v-if="s.record.downgraded"
                  class="badge compact tone-warning"
                  :data-testid="`record-${i}-downgraded`"
                ><AppIcon
                  name="warn"
                  :size="10"
                />{{ t('trace.imageStorageDowngraded') }}</span>
              </dd>
            </div>
          </dl>
        </div>

        <div
          v-if="s.stop === 'would_stop'"
          class="tv-action is-dry"
          :data-testid="`stop-${i}`"
        >
          <span class="tv-cond-label">{{ t('trace.dryRun.wouldDo') }}</span>
          <div class="tv-cond-head">
            <span class="tv-action-did"><AppIcon
              name="stop"
              :size="12"
            />{{ t('trace.dryRun.wouldStop') }}</span>
            <span class="badge compact tone-dry">{{ t('trace.dryRun.notDone') }}</span>
          </div>
        </div>

        <div
          v-if="s.decision && open.has(s.node_id)"
          class="tv-decision"
          :data-testid="`decision-${i}`"
        >
          <dl class="tv-kv">
            <div>
              <dt>{{ t('trace.llmUpstream') }}</dt>
              <dd>{{ s.decision.llm_upstream?.name ?? t('common.unknown') }}</dd>
            </div>
            <div>
              <dt>{{ t('trace.model') }}</dt>
              <dd class="mono">
                {{ s.decision.model || '—' }}
              </dd>
            </div>
            <div>
              <dt>{{ t('trace.keyTypeLabel') }}</dt>
              <dd>{{ s.decision.key_type ? text.keyType(s.decision.key_type) : '—' }}</dd>
            </div>
            <div>
              <dt>{{ t('trace.requests') }}</dt>
              <dd class="mono">
                {{ s.decision.requests }}
              </dd>
            </div>
            <div>
              <dt>{{ t('trace.tokens') }}</dt>
              <dd class="mono">
                {{ s.decision.input_tokens ?? '—' }} / {{ s.decision.output_tokens ?? '—' }}
              </dd>
            </div>
          </dl>

          <TraceAttempts
            v-if="s.decision.attempts?.length"
            :attempts="s.decision.attempts"
            requests
            :data-testid="`attempts-${i}`"
          />

          <div
            v-if="s.decision.answers && Object.keys(s.decision.answers).length"
            class="tv-answers"
          >
            <div
              v-for="q in questionOrder(s.node_id, s.decision.answers)"
              :key="q"
              class="tv-answer"
              :class="{ unfolded: unfolded.has(`${i}-${q}`) }"
              :data-testid="`answer-${i}-${q}`"
            >
              <div class="tv-answer-head">
                <span class="tv-q mono">{{ q }}</span>
                <p
                  v-if="questionText(s.node_id, q)"
                  class="tv-qtext"
                  :title="questionText(s.node_id, q)"
                  data-testid="answer-question"
                >
                  {{ questionText(s.node_id, q) }}
                </p>
                <span class="tv-pick">
                  <span
                    class="badge compact tv-a"
                    :class="{ uncertain: s.decision.answers[q].uncertain }"
                    data-testid="answer-picked"
                  >
                    {{ text.answer(s.decision.answers[q]) }}
                  </span>
                  <span
                    v-if="s.decision.answers[q].confidence !== undefined"
                    class="tv-conf mono"
                  >
                    {{ t('trace.confidence', { p: percent(s.decision.answers[q].confidence!) }) }}
                  </span>
                  <button
                    v-if="hasLongText(s.node_id, q)"
                    type="button"
                    class="tv-unfold"
                    :aria-expanded="unfolded.has(`${i}-${q}`)"
                    :aria-label="unfolded.has(`${i}-${q}`) ? t('trace.foldAnswer') : t('trace.unfoldAnswer')"
                    :title="unfolded.has(`${i}-${q}`) ? t('trace.foldAnswer') : t('trace.unfoldAnswer')"
                    :data-testid="`answer-${i}-${q}-unfold`"
                    @click="toggleAnswer(`${i}-${q}`)"
                  >
                    <AppIcon
                      name="chevron"
                      :size="12"
                    />
                  </button>
                </span>
              </div>
              <ul
                v-if="rowsFor(s.node_id, q, s.decision.answers[q]).length"
                class="tv-probs"
              >
                <li
                  v-for="row in rowsFor(s.node_id, q, s.decision.answers[q])"
                  :key="row.key"
                  :class="{ picked: row.picked }"
                  :aria-current="row.picked ? 'true' : undefined"
                  :data-testid="`answer-${i}-${q}-${row.key}`"
                >
                  <span
                    class="tv-meter"
                    aria-hidden="true"
                  ><i :style="{ width: `${row.pct}%` }" /></span>
                  <span
                    class="tv-opt"
                    :class="{ mono: s.decision.answers[q].probability === undefined }"
                  >
                    {{ s.decision.answers[q].probability !== undefined ? t(`trace.answer.${row.key}`) : row.key }}
                  </span>
                  <span
                    class="tv-desc"
                    :title="optionText(s.node_id, q, row.key) || undefined"
                    data-testid="answer-option-desc"
                  >{{ optionText(s.node_id, q, row.key) }}</span>
                  <span class="mono tv-pct">{{ row.pct }}%</span>
                </li>
              </ul>
            </div>
          </div>
          <p
            v-else
            class="muted tv-note"
          >
            {{ t('trace.noAnswers') }}
          </p>

          <p
            v-if="s.decision.missing?.length"
            class="tv-missing"
            data-testid="step-missing"
          >
            <AppIcon
              name="warn"
              :size="12"
            />
            {{ t('trace.missing') }}
            <span
              v-for="m in s.decision.missing"
              :key="m.kind"
              class="badge compact tone-warning"
            >{{ text.profileKind(m.kind) }} · {{ text.profileStatus(m.status, m.kind) }}</span>
          </p>

          <div
            v-if="s.decision.images"
            class="tv-sent-images"
            :data-testid="`decision-${i}-images`"
          >
            <span class="tv-cond-label">{{ t('trace.sentImages') }}</span>
            <p
              v-if="s.decision.images.reason"
              class="tv-img-warn tone-warning"
              role="note"
              :data-testid="`decision-${i}-images-reason`"
            >
              <AppIcon
                name="warn"
                :size="12"
              />{{ t('trace.imagesDisallowed') }}
            </p>
            <ul
              v-else-if="sentImages(s).length"
              class="tv-sent-list"
            >
              <li
                v-for="x in sentImages(s)"
                :key="x.ref"
                :data-testid="`decision-${i}-image-${x.image}`"
              >
                <component
                  :is="zoomable(x) ? 'button' : 'div'"
                  class="tv-sent-chip"
                  :type="zoomable(x) ? 'button' : undefined"
                  :title="zoomable(x) ? t('trace.imageZoom') : undefined"
                  :data-testid="zoomable(x) ? `decision-${i}-image-${x.image}-zoom` : undefined"
                  @click="zoomable(x) && zoom(x)"
                >
                  <img
                    v-if="zoomable(x)"
                    class="tv-sent-thumb"
                    :src="thumbOf(imageById.get(x.image))!"
                    :alt="t('trace.imageThumb', { kind: imageKind(imageById.get(x.image)?.kind) })"
                    loading="lazy"
                    decoding="async"
                    @error="lose(imageById.get(x.image)!.key)"
                  >
                  <span class="tv-sent-text">
                    <span class="tv-sent-line">
                      <span class="tv-img-kind">{{ imageKind(imageById.get(x.image)?.kind) }}</span>
                      <code class="mono muted">{{ x.ref }}</code>
                    </span>
                    <span class="mono tv-img-size">{{ imageSize(imageById.get(x.image)) }}</span>
                  </span>
                </component>
              </li>
            </ul>
            <p
              v-else
              class="muted tv-note"
            >
              {{ t('trace.noSentImages') }}
            </p>
          </div>

          <details class="tv-fold">
            <summary>{{ t('trace.material') }}</summary>
            <pre class="tv-pre mono">{{ json(s.decision.material) }}</pre>
          </details>
          <details
            v-if="hasResponse(s)"
            class="tv-fold"
            :data-testid="`response-${i}`"
          >
            <summary>{{ t('trace.response') }}</summary>
            <p
              v-if="s.decision.response_truncated"
              class="tv-truncated"
              :data-testid="`response-${i}-truncated`"
            >
              <AppIcon
                name="warn"
                :size="12"
              />{{ t('trace.responseTruncated') }}
            </p>
            <pre class="tv-pre mono">{{ responseText(s.decision.response) }}</pre>
          </details>
          <p
            v-else-if="s.status === 'failed'"
            class="muted tv-note"
            :data-testid="`response-${i}-none`"
          >
            {{ t('trace.noResponse') }}
          </p>
        </div>
        <button
          v-else-if="s.decision"
          type="button"
          class="tv-more"
          @click="toggle(s.node_id)"
        >
          {{ t('trace.showDecision') }}
        </button>
      </li>
    </ol>

    <div
      v-if="imagesShown"
      class="tv-images"
      data-testid="trace-images"
    >
      <h3 class="tv-h">
        {{ t('trace.images') }} <span class="mono muted">{{ images.length }}</span>
      </h3>
      <p
        v-if="!images.length"
        class="muted tv-empty"
      >
        {{ t('trace.noImages') }}
      </p>
      <ul
        v-else
        class="tv-image-list"
        :class="{ 'has-thumbs': hasThumbs }"
      >
        <li
          v-for="x in images"
          :key="x.id"
          class="tv-image"
          :class="{ 'tone-warning': x.status !== 'ok' }"
          :data-testid="`image-${x.id}`"
        >
          <span
            v-if="hasThumbs"
            class="tv-img-thumb-cell"
          >
            <span
              v-if="imageState(x) === 'gone'"
              class="tv-img-gone"
              role="note"
              :data-testid="`image-${x.id}-gone`"
            >{{ t('trace.imageGone') }}</span>
            <a
              v-else-if="thumbOf(x)"
              class="tv-img-thumb"
              :href="thumbOf(x)!"
              target="_blank"
              rel="noopener"
              :data-testid="`image-${x.id}-thumb`"
            >
              <img
                :src="thumbOf(x)!"
                :alt="t('trace.imageThumb', { kind: imageKind(x.kind) })"
                loading="lazy"
                decoding="async"
                @error="lose(x.key)"
              >
            </a>
          </span>
          <span class="tv-img-kind">{{ imageKind(x.kind) }}<code class="mono muted tv-img-id">{{ x.id }}</code><span
            v-if="imageState(x) === 'stored'"
            class="tv-img-stored"
            :data-testid="`image-${x.id}-stored`"
          ><AppIcon
            name="record"
            :size="10"
          />{{ t('trace.imageStored') }}</span><span
            v-else-if="imageState(x) === 'not_stored'"
            class="tv-img-stored off"
            :data-testid="`image-${x.id}-not-stored`"
          >{{ t('trace.imageNotStored') }}</span></span>
          <span class="mono tv-img-size">{{ imageSize(x) }}</span>
          <span
            class="tv-img-status"
            :data-testid="`image-${x.id}-status`"
          >
            <AppIcon
              v-if="x.status !== 'ok'"
              name="warn"
              :size="11"
            />{{ imageStatus(x.status) }}
          </span>
        </li>
      </ul>
    </div>
    <!-- 内容要留到关闭动画结束：NModal 在 after-leave 才解除页面滚动锁，内容提前消失这个事件就不来，页面会一直滚不动 -->
    <NModal
      v-model:show="zoomOpen"
      :auto-focus="false"
      transform-origin="center"
      @after-leave="zoomed = null"
    >
      <div
        v-if="zoomed"
        class="tv-zoom"
        data-testid="image-zoom"
      >
        <img
          :src="zoomed.src"
          :alt="zoomed.alt"
          decoding="async"
        >
        <p class="tv-zoom-caption">
          <span>{{ zoomed.kind }}</span>
          <span class="mono">{{ zoomed.size }}</span>
          <code class="mono">{{ zoomed.ref }}</code>
        </p>
      </div>
    </NModal>
  </section>
</template>

<style scoped>
.tv-h {
  display: flex;
  align-items: baseline;
  gap: 7px;
  margin: 0 0 9px;
  color: var(--ink);
  font-size: 13px;
}
.tv-h .mono {
  font-size: 11px;
}
.tv-steps {
  min-width: 0;
}
.tv-empty,
.tv-note {
  margin: 0;
  font-size: 12px;
}
.tv-step-list {
  display: grid;
  gap: 0;
  margin: 0;
  padding: 0;
  list-style: none;
}
.tv-step {
  --cat: var(--accent);
  position: relative;
  display: grid;
  gap: 6px;
  padding: 10px 12px 11px 40px;
  border: 1px solid var(--edge);
  border-top-width: 0;
  background: var(--surface);
  transition: background-color 0.16s;
}
.tv-step:first-child {
  border-top-width: 1px;
  border-radius: var(--radius) var(--radius) 0 0;
}
.tv-step:last-child {
  border-radius: 0 0 var(--radius) var(--radius);
}
.tv-step:only-child {
  border-radius: var(--radius);
}
.tv-step::before {
  content: '';
  position: absolute;
  top: 0;
  bottom: 0;
  left: 20px;
  width: 2px;
  background: color-mix(in srgb, var(--cat) 30%, var(--edge));
}
.tv-step:first-child::before {
  top: 18px;
}
.tv-step:last-child::before {
  bottom: calc(100% - 18px);
}
.tv-step.cat-condition {
  --cat: var(--violet);
}
.tv-step.cat-action {
  --cat: var(--coral);
}
.tv-step.cat-data {
  --cat: var(--kv);
}
.tv-step.failed {
  --cat: var(--red);
  background: color-mix(in srgb, var(--red) 5%, var(--surface));
}
.tv-step.focused {
  background: color-mix(in srgb, var(--cat) 7%, var(--surface));
}
.tv-step-head {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.tv-step-no {
  position: absolute;
  top: 9px;
  left: 11px;
  z-index: 1;
  display: grid;
  place-items: center;
  width: 20px;
  height: 20px;
  border-radius: 10px;
  background: var(--cat);
  color: var(--surface);
  font-size: 10px;
  font-weight: 700;
}
.tv-step-title {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding: 0;
  border: 0;
  background: none;
  color: var(--cat);
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.tv-step-name {
  overflow: hidden;
  color: var(--ink);
  font-size: 13px;
  font-weight: 650;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.tv-step-title code {
  color: var(--muted);
  font-size: 10px;
}
.tv-step-time {
  color: var(--soft);
  font-size: 11px;
  white-space: nowrap;
}
.tv-bar {
  height: 3px;
  border-radius: 2px;
  background: color-mix(in srgb, var(--edge) 60%, transparent);
  overflow: hidden;
}
.tv-bar i {
  display: block;
  height: 100%;
  border-radius: 2px;
  background: var(--cat);
}
.tv-step-line {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  margin: 0;
  color: var(--soft);
  font-size: 11px;
}
.tv-error {
  color: var(--red);
}
.tv-error code {
  margin-left: 4px;
  opacity: 0.7;
}
.tv-decision {
  display: grid;
  gap: 10px;
  margin-top: 3px;
  padding: 10px 11px;
  border: 1px solid color-mix(in srgb, var(--cat) 22%, var(--edge));
  border-radius: 6px;
  background: var(--surface-2);
}
.tv-action {
  display: grid;
  gap: 8px;
  margin-top: 3px;
  padding: 9px 11px 10px;
  border: 1px solid color-mix(in srgb, var(--coral) 22%, var(--edge));
  border-radius: 6px;
  background: var(--surface-2);
}
.tv-action-did {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  font-weight: 600;
}
.tv-action.is-kv {
  border-color: color-mix(in srgb, var(--kv) 22%, var(--edge));
}
.tv-action.is-dry {
  border: 1px dashed color-mix(in srgb, var(--soft) 55%, var(--edge));
  background: color-mix(in srgb, var(--surface-2) 60%, var(--surface));
}
.tv-action.is-dry .tv-action-did {
  color: var(--soft);
}
.tone-dry {
  --tone: var(--soft);
  border-style: dashed;
}
.tv-recipient-text {
  flex-basis: 100%;
  margin: 2px 0 0;
  font-size: 11px;
}
.tv-recipient-attempts {
  flex-basis: 100%;
  margin: 2px 0 1px;
}
.tv-action-reason {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  margin: 0;
  font-size: 12px;
  overflow-wrap: anywhere;
}
.tv-action-reason code {
  font-size: 10px;
  opacity: 0.7;
}
.tv-action-raw summary {
  color: var(--muted);
  font-size: 11px;
  cursor: pointer;
}
.tv-action-raw pre {
  margin: 5px 0 0;
  font-size: 11px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.tv-sent {
  margin: 0;
}
.tv-mentions,
.tv-recipients {
  display: grid;
  gap: 5px;
}
.tv-mentions ul,
.tv-recipients ul {
  display: grid;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
  font-size: 12px;
}
.tv-mentions li,
.tv-recipients li {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 8px;
  min-width: 0;
}
.tv-mentions code,
.tv-recipients code {
  font-size: 10px;
}
.tv-recipient-name {
  font-weight: 600;
}
.tv-recipient-reason {
  overflow-wrap: anywhere;
}
.tv-condition {
  display: grid;
  gap: 8px;
  margin-top: 3px;
  padding: 9px 11px 10px;
  border: 1px solid color-mix(in srgb, var(--cat) 22%, var(--edge));
  border-radius: 6px;
  background: var(--surface-2);
}
.tv-cond-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px 12px;
}
.tv-cond-label {
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.03em;
}
.tv-step-labels {
  gap: 7px;
}
.tv-lbl-row {
  display: grid;
  gap: 5px;
}
.tv-lbl-list {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.tv-lbl {
  --tone: var(--accent);
  padding: 2px 7px;
  border: 1px solid color-mix(in srgb, var(--tone) 30%, var(--edge));
  border-radius: 4px;
  background: color-mix(in srgb, var(--tone) 10%, var(--surface));
  color: var(--tone);
  font-size: 11px;
  font-weight: 550;
  line-height: 1.35;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
.tv-lbl.dropped {
  --tone: var(--muted);
  border-style: dashed;
  text-decoration: line-through;
  text-decoration-color: color-mix(in srgb, var(--muted) 70%, transparent);
}
.tv-branch {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  color: var(--ink);
  font-size: 12px;
  font-weight: 650;
}
.tv-branch::before {
  content: '';
  width: 18px;
  border-top: 2px solid var(--ink);
}
.tv-branch.no::before {
  border-top-style: dashed;
}
.tv-branch.none {
  color: var(--red);
}
.tv-branch.none::before {
  border-top-color: var(--red);
  border-top-style: dotted;
}
.tv-expr {
  display: block;
  padding: 7px 9px;
  border: 1px solid var(--edge);
  border-radius: 5px;
  background: var(--bg);
  color: var(--ink);
  font-size: 12px;
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.tv-expr-mark {
  padding: 1px 0;
  border-radius: 2px;
  background: color-mix(in srgb, var(--red) 18%, transparent);
  color: var(--red);
  text-decoration: underline wavy var(--red);
  text-decoration-skip-ink: none;
  text-underline-offset: 3px;
}
.tv-cond-error {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  margin: 0;
  color: var(--red);
  font-size: 12px;
  overflow-wrap: anywhere;
}
.tv-cond-error code {
  font-size: 10px;
  opacity: 0.7;
}
.tv-kv dt {
  margin-bottom: 3px;
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.03em;
}
.tv-kv dd {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  margin: 0;
  color: var(--soft);
  font-size: 12px;
  overflow-wrap: anywhere;
}
.tv-kv {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(118px, 1fr));
  gap: 9px 14px;
  margin: 0;
}
.tv-kv-op {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 7px;
}
.tv-kv-op-name {
  color: var(--kv);
  font-size: 12px;
  font-weight: 600;
}
.tv-kv .wide {
  grid-column: 1 / -1;
}
.tv-kv-result dd {
  color: var(--ink);
}
.tv-answers {
  display: grid;
  gap: 5px;
  container-type: inline-size;
}
.tv-answer {
  display: grid;
  gap: 5px;
  padding: 6px 7px 7px;
  border-radius: 5px;
  background: var(--surface);
}
.tv-answer-head {
  display: grid;
  grid-template-areas: 'id text pick';
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: start;
  gap: 2px 8px;
}
.tv-answer-head .tv-q {
  grid-area: id;
}
.tv-answer-head .tv-qtext {
  grid-area: text;
}
.tv-answer-head .tv-pick {
  grid-area: pick;
}
@container (max-width: 380px) {
  .tv-answer-head {
    grid-template-areas: 'id pick' 'text text';
    grid-template-columns: minmax(0, 1fr) auto;
  }
}
.tv-q {
  max-width: 96px;
  overflow: hidden;
  padding: 1px 0;
  color: var(--muted);
  font-size: 10px;
  line-height: 16px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.tv-qtext {
  display: -webkit-box;
  margin: 0;
  overflow: hidden;
  color: var(--ink);
  font-size: 12px;
  line-height: 18px;
  overflow-wrap: anywhere;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  line-clamp: 2;
}
.tv-answer.unfolded .tv-qtext {
  display: block;
  -webkit-line-clamp: none;
  line-clamp: none;
  white-space: pre-line;
}
.tv-pick {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: 18px;
}
.tv-a {
  --tone: var(--violet);
  font-size: 10px;
  font-weight: 650;
  white-space: nowrap;
}
.tv-a.uncertain {
  --tone: var(--warning);
}
.tv-conf {
  color: var(--muted);
  font-size: 10px;
  white-space: nowrap;
}
.tv-unfold {
  display: grid;
  place-items: center;
  width: 18px;
  height: 18px;
  padding: 0;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--muted);
  cursor: pointer;
}
.tv-unfold .icon {
  transform: rotate(90deg);
  transition: transform 0.15s ease-out;
}
.tv-answer.unfolded .tv-unfold .icon {
  transform: rotate(-90deg);
}
.tv-unfold:hover {
  background: var(--hover);
  color: var(--ink);
}
.tv-unfold:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 1px;
}
.tv-probs {
  display: grid;
  gap: 2px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.tv-probs li {
  position: relative;
  display: grid;
  grid-template-columns: max-content minmax(0, 1fr) 34px;
  align-items: baseline;
  gap: 8px;
  padding: 2px 7px;
  border-radius: 4px;
  background: color-mix(in srgb, var(--edge) 32%, transparent);
  color: var(--soft);
  font-size: 11px;
  line-height: 17px;
  overflow: hidden;
}
.tv-meter {
  position: absolute;
  inset: 0;
  pointer-events: none;
}
.tv-meter i {
  display: block;
  height: 100%;
  background: color-mix(in srgb, var(--muted) 18%, transparent);
}
.tv-opt,
.tv-desc,
.tv-pct {
  position: relative;
}
.tv-opt {
  max-width: 160px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.tv-desc {
  overflow: hidden;
  color: var(--muted);
  font-size: 10.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.tv-answer.unfolded .tv-opt,
.tv-answer.unfolded .tv-desc {
  overflow-wrap: anywhere;
  white-space: normal;
}
.tv-pct {
  color: var(--muted);
  font-size: 10px;
  text-align: right;
}
.tv-probs li.picked {
  box-shadow: inset 2px 0 0 var(--violet);
  color: var(--ink);
}
.tv-probs li.picked .tv-opt {
  font-weight: 650;
}
.tv-probs li.picked .tv-pct {
  color: var(--ink);
  font-weight: 650;
}
.tv-probs li.picked .tv-meter i {
  background: color-mix(in srgb, var(--violet) 26%, transparent);
}
@media (prefers-reduced-motion: reduce) {
  .tv-unfold .icon {
    transition: none;
  }
}
.tv-missing {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin: 0;
  color: var(--warning);
  font-size: 11px;
}
.tv-sent-images {
  display: grid;
  gap: 5px;
}
.tv-sent-list {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.tv-sent-chip {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-height: 44px;
  margin: 0;
  padding: 4px 10px 4px 8px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--surface);
  color: inherit;
  font: inherit;
  font-size: 11px;
  text-align: left;
}
button.tv-sent-chip {
  cursor: zoom-in;
  transition: border-color 0.15s ease, background-color 0.15s ease;
}
button.tv-sent-chip:hover {
  border-color: color-mix(in srgb, var(--accent) 55%, var(--edge));
  background: var(--hover);
}
button.tv-sent-chip:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 1px;
}
.tv-sent-text {
  display: grid;
  gap: 2px;
  min-width: 0;
}
.tv-sent-line {
  display: flex;
  align-items: baseline;
  gap: 6px;
  white-space: nowrap;
}
.tv-sent-list code {
  font-size: 10px;
}
.tv-sent-text .tv-img-size {
  grid-area: auto;
  justify-self: start;
}
.tv-img-warn {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  padding: 4px 8px;
  border: 1px solid color-mix(in srgb, var(--tone) 30%, var(--edge));
  border-left-width: 3px;
  border-radius: 5px;
  background: color-mix(in srgb, var(--tone) 10%, var(--surface));
  color: var(--tone);
  font-size: 11.5px;
}
.tv-images {
  display: grid;
  gap: 0;
  margin-top: 14px;
}
.tv-image-list {
  display: grid;
  margin: 0;
  padding: 0;
  border: 1px solid var(--edge);
  border-radius: var(--radius);
  background: var(--surface);
  list-style: none;
  overflow: hidden;
}
.tv-image {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto auto;
  grid-template-areas: 'kind size status';
  align-items: center;
  gap: 4px 12px;
  padding: 7px 12px;
  font-size: 12px;
}
.tv-image + .tv-image {
  border-top: 1px solid var(--edge);
}
.tv-image .tv-img-kind {
  grid-area: kind;
  display: flex;
  align-items: baseline;
  gap: 7px;
  min-width: 0;
}
.tv-img-kind {
  color: var(--ink);
  font-weight: 600;
}
.tv-img-id {
  font-size: 10px;
  font-weight: 400;
}
.tv-img-size {
  grid-area: size;
  color: var(--soft);
  font-size: 11px;
  white-space: nowrap;
}
.tv-img-status {
  grid-area: status;
  display: inline-flex;
  align-items: center;
  justify-self: end;
  gap: 4px;
  padding: 1px 7px;
  border-radius: 4px;
  background: color-mix(in srgb, var(--good) 12%, var(--surface));
  color: var(--good);
  font-size: 11px;
  font-weight: 550;
  white-space: nowrap;
}
.tv-image-list.has-thumbs .tv-image {
  grid-template-columns: 64px minmax(0, 1fr) auto auto;
  grid-template-areas: 'thumb kind size status';
  padding-left: 9px;
}
@media (max-width: 650px) {
  .tv-image-list.has-thumbs .tv-image {
    grid-template-columns: 64px minmax(0, 1fr) auto;
    grid-template-areas:
      'thumb kind kind'
      'thumb size status';
  }
}
.tv-img-thumb-cell {
  grid-area: thumb;
  display: block;
  width: 64px;
  min-height: 1px;
}
.tv-img-thumb,
.tv-img-gone {
  display: grid;
  place-items: center;
  box-sizing: border-box;
  width: 64px;
  height: 64px;
  border-radius: 5px;
}
.tv-img-thumb {
  overflow: hidden;
  border: 1px solid var(--edge);
  background-color: var(--bg);
  background-image:
    linear-gradient(45deg, color-mix(in srgb, var(--edge) 55%, transparent) 25%, transparent 25% 75%, color-mix(in srgb, var(--edge) 55%, transparent) 75%),
    linear-gradient(45deg, color-mix(in srgb, var(--edge) 55%, transparent) 25%, transparent 25% 75%, color-mix(in srgb, var(--edge) 55%, transparent) 75%);
  background-position:
    0 0,
    4px 4px;
  background-size: 8px 8px;
  transition: border-color 0.16s;
}
.tv-img-thumb:hover {
  border-color: var(--edge-strong);
}
.tv-img-thumb:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 1px;
}
.tv-img-thumb img {
  display: block;
  max-width: 100%;
  max-height: 100%;
  object-fit: contain;
}
.tv-img-gone {
  padding: 4px;
  border: 1px dashed color-mix(in srgb, var(--warning) 55%, var(--edge));
  background: color-mix(in srgb, var(--warning) 7%, var(--surface));
  color: var(--warning);
  font-size: 10px;
  font-weight: 550;
  line-height: 1.25;
  text-align: center;
  overflow-wrap: anywhere;
}
.tv-img-stored {
  display: inline-flex;
  align-items: center;
  align-self: center;
  gap: 3px;
  padding: 0 5px;
  border: 1px solid color-mix(in srgb, var(--accent) 30%, var(--edge));
  border-radius: 4px;
  background: color-mix(in srgb, var(--accent) 10%, var(--surface));
  color: var(--accent);
  font-size: 10px;
  font-weight: 550;
  line-height: 1.5;
  white-space: nowrap;
}
.tv-img-stored.off {
  border-color: var(--edge);
  background: var(--surface);
  color: var(--muted);
}
.tv-sent-thumb {
  display: block;
  flex: none;
  width: 34px;
  height: 34px;
  border-radius: 4px;
  background: var(--bg);
  object-fit: cover;
}
@media (prefers-reduced-motion: reduce) {
  button.tv-sent-chip {
    transition: none;
  }
}
.tv-zoom {
  display: grid;
  justify-items: center;
  gap: 8px;
  max-width: 92vw;
}
.tv-zoom img {
  display: block;
  max-width: min(92vw, 960px);
  max-height: 82vh;
  border-radius: 6px;
  background: var(--bg);
  object-fit: contain;
  box-shadow: var(--shadow);
}
.tv-zoom-caption {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 4px 12px;
  margin: 0;
  padding: 4px 10px;
  border-radius: 5px;
  background: var(--surface);
  color: var(--soft);
  font-size: 12px;
}
.tv-image.tone-warning {
  box-shadow: inset 3px 0 var(--tone);
  background: color-mix(in srgb, var(--tone) 6%, var(--surface));
}
.tv-image.tone-warning .tv-img-status {
  background: color-mix(in srgb, var(--tone) 14%, var(--surface));
  color: var(--tone);
}
.tv-more {
  justify-self: start;
  padding: 0;
  border: 0;
  background: none;
  color: var(--accent);
  font-size: 11px;
  cursor: pointer;
}
.tv-fold summary {
  color: var(--accent);
  font-size: 11px;
  cursor: pointer;
}
.tv-truncated {
  display: flex;
  align-items: center;
  gap: 5px;
  margin: 7px 0 0;
  color: var(--warning);
  font-size: 11px;
}
.tv-pre {
  max-height: 320px;
  margin: 7px 0 0;
  padding: 9px 10px;
  overflow: auto;
  border: 1px solid var(--edge);
  border-radius: 5px;
  background: var(--bg);
  color: var(--soft);
  font-size: 11px;
  line-height: 1.5;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
@media (max-width: 650px) {
  .tv-step {
    padding-right: 9px;
  }
  .tv-step-title code {
    display: none;
  }
}
@media (prefers-reduced-motion: reduce) {
  .tv-step {
    transition: none;
  }
}
</style>
