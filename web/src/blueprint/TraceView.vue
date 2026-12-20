<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, provide, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ActionStep, Answer, BlueprintEvent, BlueprintNodeKind, Graph, Person, Step, Trace } from '../api/gen/types.gen'
import { dateTimeSeconds } from '../format'
import AppIcon from '../components/AppIcon.vue'
import { duration } from './config'
import BlueprintCanvas from './BlueprintCanvas.vue'
import { canvasHostKey, CATEGORY, ICON } from './context'
import TraceReads from './TraceReads.vue'
import { graphToFlow, type CanvasEdge, type CanvasNode, type NodeKind } from './flow'
import { EMPTY_PORTS, portTable, type PortLookup } from './ports'
import { answerRows, exprParts, failedStep, formatMs, lastRecord, OUTCOME_TONE, percent, RECORDED_TONE, tracePorts, useTraceText, walkedEdges } from './trace'

const props = defineProps<{ trace: Trace; graph: Graph | null | undefined; nodeKinds?: BlueprintNodeKind[] | null; events?: BlueprintEvent[] | null }>()


const { t, te } = useI18n()
const text = useTraceText()

const ACTION_TONE: Record<string, string> = { ok: 'tone-good', failed: 'tone-red', undelivered: 'tone-warning', rate_limited: 'tone-warning' }

function actionName(a: string) {
  return te(`actions.action.${a}`) ? t(`actions.action.${a}`) : a
}

function actionText(a: ActionStep) {
  return a.effective ? t('trace.action.effective', { action: actionName(a.action), effective: actionName(a.effective) }) : actionName(a.action)
}

function templateOf(id: string): string {
  const cfg = props.graph?.nodes?.find((n) => n.id === id)?.config as { text?: unknown } | undefined
  return typeof cfg?.text === 'string' ? cfg.text : ''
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
const failed = computed(() => failedStep(props.trace))
const table = computed(() => tracePorts(portTable({ node_kinds: props.nodeKinds, events: props.events }), props.graph, props.trace))
const recorded = computed(() => lastRecord(props.trace))
const records = computed(() => props.trace.records ?? [])
const recordWriteFailed = computed(() => props.trace.error?.reason === 'record_write')

function nodeName(id: string) {
  const s = steps.value.find((x) => x.node_id === id)
  if (s?.name) return s.name
  return props.graph?.nodes?.find((n) => n.id === id)?.name || id
}
const walked = computed(() => walkedEdges(props.graph, steps.value))
const stepIndex = computed(() => new Map(steps.value.map((s, i) => [s.node_id, i])))

const nodes = ref<CanvasNode[]>([])
const edges = ref<CanvasEdge[]>([])
const ports = computed<PortLookup>(() => {
  const ids = new Set(nodes.value.map((n) => n.id))
  return (id) => (ids.has(id) ? table.value.get(id) ?? EMPTY_PORTS : undefined)
})

watch(
  () => [props.graph, props.trace] as const,
  ([graph]) => {
    const flow = graphToFlow(graph ?? { schema: 2, nodes: [], edges: [] })
    nodes.value = flow.nodes.map((n) => {
      const i = stepIndex.value.get(n.id)
      const step = i === undefined ? undefined : steps.value[i]
      const cls = i === undefined ? 'trace-dim' : step?.status === 'failed' ? 'trace-walked trace-failed' : 'trace-walked'
      return { ...n, class: cls, draggable: false, connectable: false, domAttributes: (i === undefined ? undefined : { 'data-step': String(i + 1) }) as unknown as CanvasNode['domAttributes'] }
    })
    edges.value = flow.edges
  },
  { immediate: true },
)

const upstreams = computed(() => {
  const m = new Map<string, string>()
  for (const s of steps.value) {
    const u = s.decision?.llm_upstream
    if (u) m.set(`${u.kind}:${u.id}`, u.name)
  }
  return m
})

provide(canvasHostKey, {
  errorCount: () => 0,
  warningCount: () => 0,
  nodeWarnings: () => [],
  portIssues: () => [],
  upstreamName: (r) => (r?.kind ? upstreams.value.get(`${r.kind}:${r.id}`) ?? null : null),
})

const open = ref(new Set<string>())
const focused = ref<string | null>(null)
const stepEls: Record<string, HTMLElement | null> = {}
const canvas = ref<InstanceType<typeof BlueprintCanvas> | null>(null)

watch(
  () => props.trace.id,
  () => {
    open.value = new Set(steps.value.filter((s) => s.decision || s.status === 'failed').map((s) => s.node_id))
    focused.value = failed.value?.node_id ?? null
  },
  { immediate: true },
)

// 只读的图跟着容器宽度重新适应：两栏和一栏切换时，初始化时的视口会把节点挤到画布外
const graphEl = ref<HTMLElement | null>(null)
let resize: ResizeObserver | undefined
let lastWidth = 0
onMounted(() => {
  if (!graphEl.value || typeof ResizeObserver === 'undefined') return
  resize = new ResizeObserver(([entry]) => {
    const w = Math.round(entry.contentRect.width)
    if (w === lastWidth) return
    lastWidth = w
    void canvas.value?.fit()
  })
  resize.observe(graphEl.value)
})
onBeforeUnmount(() => resize?.disconnect())

function toggle(id: string) {
  const next = new Set(open.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  open.value = next
}

function focusStep(s: Step) {
  focused.value = s.node_id
  canvas.value?.reveal(s.node_id)
}

function onCanvasSelect(sel: { node: string | null }) {
  if (!sel.node || !stepIndex.value.has(sel.node)) return
  focused.value = sel.node
  const next = new Set(open.value)
  next.add(sel.node)
  open.value = next
  void nextTick(() => stepEls[sel.node!]?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }))
}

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

function person(p: Person | null | undefined) {
  if (!p) return null
  return p.username ? `${p.name} @${p.username}` : p.name
}

const snapshot = computed(() => props.trace.snapshot)
const message = computed(() => snapshot.value?.message ?? null)
const join = computed(() => snapshot.value?.join ?? null)
const sender = computed(() => {
  const m = message.value
  if (!m) return null
  if (m.sender_chat?.title) return m.sender_chat.username ? `${m.sender_chat.title} @${m.sender_chat.username}` : m.sender_chat.title
  return person(m.from)
})
const joinWay = computed(() => {
  const j = join.value
  if (!j) return null
  if (j.via_join_request) return t('trace.join.request')
  if (j.via_chat_folder_invite_link) return t('trace.join.folder')
  if (j.invite_link) return t('trace.join.link', { name: j.invite_link.name || t('trace.join.unnamed') })
  if (j.actor && j.member && j.actor.id !== j.member.id) return t('trace.join.added', { name: person(j.actor) })
  return t('trace.join.self')
})

const rawSnapshot = computed(() => JSON.stringify(props.trace.snapshot, null, 2))
const FACTS: Record<string, string[]> = {
  message: ['sender_is_admin', 'sender_is_bot', 'automatic_forward'],
  member_join: ['member_is_bot', 'added_by_admin'],
}
const facts = computed(() => {
  const f = (props.trace.facts ?? {}) as unknown as Record<string, unknown>
  const known = FACTS[props.trace.event] ?? Object.keys(f)
  return known.filter((k) => f[k] === true)
})

function json(v: unknown) {
  return JSON.stringify(v, null, 2)
}

const hasResponse = (s: Step) => s.decision?.response !== null && s.decision?.response !== undefined
const responseText = (v: unknown) => (typeof v === 'string' ? v : json(v))
</script>

<template>
  <div class="tv" :data-testid="`trace-${trace.id}`">
    <p v-if="recordWriteFailed" class="tv-record-write" role="alert" data-testid="trace-record-write">
      <AppIcon name="warn" :size="14" /><span>{{ t('trace.recordWrite') }}</span>
    </p>
    <header class="tv-head">
      <div class="tv-verdict" :class="trace.outcome === 'ended' && recorded ? RECORDED_TONE : OUTCOME_TONE[trace.outcome]" data-testid="trace-outcome">
        <AppIcon :name="trace.outcome === 'failed' ? 'warn' : recorded ? 'record' : 'check'" :size="18" />
        <div>
          <strong>{{ text.outcome(trace.outcome) }}</strong>
          <span v-if="failed?.error" class="tv-verdict-sub">{{ failed.name }} · {{ text.stepFailure(failed) }}</span>
          <span v-if="recorded" class="tv-verdict-sub" data-testid="trace-recorded">
            {{ recorded.label ? t('trace.recordedWith', { label: recorded.label }) : t('trace.recordedNoLabel') }}
          </span>
        </div>
      </div>
      <div v-if="records.length > 1" class="tv-records" data-testid="trace-records">
        <span class="tv-records-h">{{ t('trace.records') }}</span>
        <ol>
          <li v-for="(r, i) in records" :key="i" :data-testid="`trace-record-${i}`">
            <AppIcon name="record" :size="12" />
            <span class="tv-records-name">{{ nodeName(r.node_id) }}</span>
            <span class="badge compact" :class="r.label ? RECORDED_TONE : ''">{{ r.label ?? t('blueprintNode.noLabel') }}</span>
          </li>
        </ol>
      </div>
      <dl class="tv-meta">
        <div>
          <dt>{{ t('trace.blueprint') }}</dt>
          <dd data-testid="trace-blueprint">{{ trace.blueprint_name }} <span class="mono muted">v{{ trace.version }}</span></dd>
        </div>
        <div>
          <dt>{{ t('trace.event') }}</dt>
          <dd>
            <span class="badge compact">{{ text.event(trace.event) }}</span>
            <span v-if="trace.edited" class="badge compact tone-warning" data-testid="trace-edited">
              {{ trace.edit_date ? t('trace.editedAt', { time: dateTimeSeconds(trace.edit_date) }) : t('trace.edited') }}
            </span>
          </dd>
        </div>
        <div>
          <dt>{{ t('trace.startedAt') }}</dt>
          <dd class="mono">{{ dateTimeSeconds(trace.started_at) }}</dd>
        </div>
        <div>
          <dt>{{ t('trace.duration') }}</dt>
          <dd class="mono" data-testid="trace-duration">{{ formatMs(trace.duration_ms) }}</dd>
        </div>
        <div>
          <dt>{{ t('trace.triggerLabel') }}</dt>
          <dd>{{ text.trigger(trace.trigger) }}</dd>
        </div>
        <div v-if="trace.kept_for">
          <dt>{{ t('trace.keptForLabel') }}</dt>
          <dd><span class="badge compact" :class="trace.kept_for === 'failed' ? 'tone-red' : 'tone-warning'">{{ text.keptFor(trace.kept_for) }}</span></dd>
        </div>
      </dl>
      <p v-if="trace.stopped_folder" class="tv-stopped" data-testid="trace-stopped-folder">
        <AppIcon name="stop" :size="14" />{{ t('trace.stoppedFolder') }}
      </p>
    </header>

    <div class="tv-main">
      <section ref="graphEl" class="tv-graph" :aria-label="t('trace.graph')">
        <BlueprintCanvas
          v-if="graph"
          ref="canvas"
          v-model:nodes="nodes"
          v-model:edges="edges"
          readonly
          :ports="ports"
          :walked-edges="walked"
          :label="`${trace.blueprint_name} · v${trace.version}`"
          @select="onCanvasSelect"
        />
        <div v-else class="tv-graph-gone" data-testid="trace-graph-gone">
          <AppIcon name="blueprint" :size="20" />
          <p>{{ t('trace.graphGone', { n: trace.version }) }}</p>
        </div>
      </section>

      <section class="tv-steps" :aria-label="t('trace.steps')">
        <h3 class="tv-h">{{ t('trace.steps') }} <span class="mono muted">{{ steps.length }}</span></h3>
        <p v-if="!steps.length" class="muted tv-empty">{{ t('trace.noSteps') }}</p>
        <ol class="tv-step-list">
          <li
            v-for="(s, i) in steps"
            :key="`${s.node_id}-${i}`"
            :ref="(el) => (stepEls[s.node_id] = el as HTMLElement | null)"
            class="tv-step"
            :class="[`cat-${CATEGORY[s.kind as NodeKind] ?? 'action'}`, { failed: s.status === 'failed', focused: focused === s.node_id }]"
            :data-testid="`step-${i}`"
          >
            <div class="tv-step-head">
              <span class="tv-step-no mono" aria-hidden="true">{{ i + 1 }}</span>
              <button type="button" class="tv-step-title" :aria-expanded="open.has(s.node_id)" @click="toggle(s.node_id)" @focus="focusStep(s)" @mouseenter="focused = s.node_id">
                <AppIcon :name="ICON[s.kind as NodeKind] ?? 'blueprint'" :size="13" />
                <span class="tv-step-name">{{ s.name || text.kind(s.kind) }}</span>
                <code class="mono">{{ s.kind }}</code>
              </button>
              <span class="tv-step-time mono">{{ formatMs(s.duration_ms) }}</span>
              <span class="badge compact" :class="s.status === 'failed' ? 'tone-red' : 'tone-good'">{{ s.status === 'failed' ? t('trace.stepFailed') : t('trace.stepOk') }}</span>
            </div>
            <div class="tv-bar" aria-hidden="true"><i :style="{ width: `${Math.max(1.5, (s.duration_ms / total) * 100)}%` }" /></div>
            <p class="tv-step-line">
              <span v-if="s.port" class="mono">→ {{ s.port }}</span>
              <span v-else-if="s.status !== 'failed'" class="muted">{{ t('trace.noPort') }}</span>
              <span v-if="s.error" class="tv-error" data-testid="step-error">
                <strong>{{ text.category(s.error.category) }}</strong><template v-if="!(s.error.category === 'expression' && (s.condition?.error || s.action?.error))"> · {{ text.reason(s.error) }}</template>
                <code class="mono">{{ s.error.reason }}</code>
              </span>
            </p>

            <div v-if="s.condition" class="tv-condition" :data-testid="`condition-${i}`">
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
              <code class="tv-expr mono" :data-testid="`condition-${i}-expr`"
                ><template v-for="(part, j) in exprParts(s.condition.expr, s.condition.error)" :key="j"
                  ><mark v-if="part.mark" class="tv-expr-mark" :data-testid="`condition-${i}-mark`">{{ part.text }}</mark
                  ><template v-else>{{ part.text }}</template></template
                ></code
              >
              <p v-if="s.condition.error" class="tv-cond-error" role="note" :data-testid="`condition-${i}-error`">
                <AppIcon name="warn" :size="12" />
                <span>{{ text.exprIssue(s.condition.error) }}</span>
                <code class="mono">{{ s.condition.error.code }}</code>
              </p>
              <TraceReads :reads="s.condition.reads" :step="i" />
            </div>

            <div v-if="s.action" class="tv-action" :data-testid="`action-${i}`">
              <div class="tv-cond-head">
                <span class="tv-action-did" :data-testid="`action-${i}-did`">{{ actionText(s.action) }}</span>
                <span v-if="s.action.result" class="badge compact" :class="ACTION_TONE[s.action.result]" :data-testid="`action-${i}-result`">{{ t(`actions.result.${s.action.result}`) }}</span>
              </div>
              <dl class="tv-kv">
                <div v-if="s.action.target">
                  <dt>{{ t('trace.action.target') }}</dt>
                  <dd :data-testid="`action-${i}-target`">{{ s.action.target.name }} <code class="mono">{{ s.action.target.id }}</code></dd>
                </div>
                <div v-if="s.action.message_id !== null">
                  <dt>{{ t('trace.action.message') }}</dt>
                  <dd class="mono" :data-testid="`action-${i}-message`">{{ s.action.message_id }}</dd>
                </div>
                <div v-if="s.action.seconds !== null && s.action.seconds !== undefined">
                  <dt>{{ t('trace.action.seconds') }}</dt>
                  <dd>{{ durationText(s.action.seconds) }}</dd>
                </div>
                <div v-if="s.action.reply_to !== null && s.action.reply_to !== undefined">
                  <dt>{{ t('trace.action.replyTo') }}</dt>
                  <dd class="mono" :data-testid="`action-${i}-reply`">{{ s.action.reply_to }}</dd>
                </div>
                <div v-if="s.action.delete_after">
                  <dt>{{ t('trace.action.deleteAfter') }}</dt>
                  <dd :data-testid="`action-${i}-delete-after`">{{ t('trace.action.deleteAfterValue', { n: s.action.delete_after }) }}</dd>
                </div>
              </dl>
              <template v-if="s.action.error">
                <code class="tv-expr mono" :data-testid="`action-${i}-template`"
                  ><template v-for="(part, j) in exprParts(templateOf(s.node_id), s.action.error)" :key="j"
                    ><mark v-if="part.mark" class="tv-expr-mark" :data-testid="`action-${i}-mark`">{{ part.text }}</mark
                    ><template v-else>{{ part.text }}</template></template
                  ></code
                >
                <p class="tv-cond-error" role="note" :data-testid="`action-${i}-error`">
                  <AppIcon name="warn" :size="12" />
                  <span>{{ text.exprIssue(s.action.error) }}</span>
                  <code class="mono">{{ s.action.error.code }}</code>
                </p>
              </template>
              <template v-else-if="writes(s.action)">
                <div class="tv-cond-head">
                  <span class="tv-cond-label">{{ t('trace.action.text') }}</span>
                  <span v-if="s.action.truncated" class="badge compact tone-warning" :data-testid="`action-${i}-truncated`">{{ t('trace.action.truncated') }}</span>
                </div>
                <pre class="tv-expr tv-sent mono" :data-testid="`action-${i}-text`">{{ s.action.text }}</pre>
                <p v-if="s.action.text === ''" class="muted tv-note">{{ t('trace.action.noText') }}</p>
                <div v-if="s.action.mentions?.length" class="tv-mentions" :data-testid="`action-${i}-mentions`">
                  <span class="tv-cond-label">{{ t('trace.action.mentions') }}</span>
                  <ul>
                    <li v-for="m in s.action.mentions" :key="m.id">
                      <span>{{ m.username ? `@${m.username}` : m.name }}</span>
                      <code class="mono muted">{{ m.id }}</code>
                      <span v-if="m.channel" class="badge compact">{{ t('trace.action.channel') }}</span>
                    </li>
                  </ul>
                </div>
                <div v-if="s.action.recipients" class="tv-recipients" :data-testid="`action-${i}-recipients`">
                  <span class="tv-cond-label">{{ t('trace.action.recipients') }}</span>
                  <ul>
                    <li v-for="r in s.action.recipients" :key="r.id" :data-testid="`action-${i}-recipient-${r.id}`">
                      <span class="tv-recipient-name">{{ r.name }} <code class="mono muted">{{ r.id }}</code></span>
                      <span class="badge compact" :class="ACTION_TONE[r.result]">{{ t(`actions.result.${r.result}`) }}</span>
                      <span v-if="r.reason && r.reason !== 'rate_limited'" class="tv-recipient-reason">{{ text.reason({ category: 'action', reason: r.reason }) }}</span>
                      <span v-if="r.merged" class="muted">{{ t('trace.action.merged', { n: r.merged }) }}</span>
                    </li>
                  </ul>
                  <p v-if="!s.action.recipients.length" class="muted tv-note">{{ t('trace.action.noRecipients') }}</p>
                </div>
                <TraceReads :reads="s.action.reads" :step="i" />
              </template>
              <p v-if="s.action.reason && s.action.reason !== 'rate_limited'" class="tv-action-reason" :data-testid="`action-${i}-reason`">
                <span>{{ text.reason({ category: 'action', reason: s.action.reason }) }}</span>
                <code class="mono">{{ s.action.reason }}</code>
              </p>
              <details v-if="s.action.raw" class="tv-action-raw" :data-testid="`action-${i}-raw`">
                <summary>{{ t('trace.action.raw') }}</summary>
                <pre class="mono">{{ s.action.raw }}</pre>
              </details>
            </div>

            <div v-if="s.decision && open.has(s.node_id)" class="tv-decision" :data-testid="`decision-${i}`">
              <dl class="tv-kv">
                <div>
                  <dt>{{ t('trace.llmUpstream') }}</dt>
                  <dd>{{ s.decision.llm_upstream?.name ?? t('common.unknown') }}</dd>
                </div>
                <div>
                  <dt>{{ t('trace.model') }}</dt>
                  <dd class="mono">{{ s.decision.model || '—' }}</dd>
                </div>
                <div>
                  <dt>{{ t('trace.keyTypeLabel') }}</dt>
                  <dd>{{ s.decision.key_type ? text.keyType(s.decision.key_type) : '—' }}</dd>
                </div>
                <div>
                  <dt>{{ t('trace.requests') }}</dt>
                  <dd class="mono">{{ s.decision.requests }}</dd>
                </div>
                <div>
                  <dt>{{ t('trace.tokens') }}</dt>
                  <dd class="mono">
                    {{ s.decision.input_tokens ?? '—' }} / {{ s.decision.output_tokens ?? '—' }}
                  </dd>
                </div>
              </dl>

              <div v-if="s.decision.answers && Object.keys(s.decision.answers).length" class="tv-answers">
                <div
                  v-for="q in questionOrder(s.node_id, s.decision.answers)"
                  :key="q"
                  class="tv-answer"
                  :class="{ unfolded: unfolded.has(`${i}-${q}`) }"
                  :data-testid="`answer-${i}-${q}`"
                >
                  <div class="tv-answer-head">
                    <span class="tv-q mono">{{ q }}</span>
                    <p v-if="questionText(s.node_id, q)" class="tv-qtext" :title="questionText(s.node_id, q)" data-testid="answer-question">{{ questionText(s.node_id, q) }}</p>
                    <span class="tv-pick">
                      <span class="badge compact tv-a" :class="{ uncertain: s.decision.answers[q].uncertain }" data-testid="answer-picked">
                        {{ text.answer(s.decision.answers[q]) }}
                      </span>
                      <span v-if="s.decision.answers[q].confidence !== undefined" class="tv-conf mono">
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
                        <AppIcon name="chevron" :size="12" />
                      </button>
                    </span>
                  </div>
                  <ul v-if="rowsFor(s.node_id, q, s.decision.answers[q]).length" class="tv-probs">
                    <li
                      v-for="row in rowsFor(s.node_id, q, s.decision.answers[q])"
                      :key="row.key"
                      :class="{ picked: row.picked }"
                      :aria-current="row.picked ? 'true' : undefined"
                      :data-testid="`answer-${i}-${q}-${row.key}`"
                    >
                      <span class="tv-meter" aria-hidden="true"><i :style="{ width: `${row.pct}%` }" /></span>
                      <span class="tv-opt" :class="{ mono: s.decision.answers[q].probability === undefined }">
                        {{ s.decision.answers[q].probability !== undefined ? t(`trace.answer.${row.key}`) : row.key }}
                      </span>
                      <span class="tv-desc" :title="optionText(s.node_id, q, row.key) || undefined" data-testid="answer-option-desc">{{ optionText(s.node_id, q, row.key) }}</span>
                      <span class="mono tv-pct">{{ row.pct }}%</span>
                    </li>
                  </ul>
                </div>
              </div>
              <p v-else class="muted tv-note">{{ t('trace.noAnswers') }}</p>

              <p v-if="s.decision.missing?.length" class="tv-missing" data-testid="step-missing">
                <AppIcon name="warn" :size="12" />
                {{ t('trace.missing') }}
                <span v-for="m in s.decision.missing" :key="m.kind" class="badge compact tone-warning">{{ text.profileKind(m.kind) }} · {{ text.profileStatus(m.status) }}</span>
              </p>

              <details class="tv-fold">
                <summary>{{ t('trace.material') }}</summary>
                <pre class="tv-pre mono">{{ json(s.decision.material) }}</pre>
              </details>
              <details v-if="hasResponse(s)" class="tv-fold" :data-testid="`response-${i}`">
                <summary>{{ t('trace.response') }}</summary>
                <p v-if="s.decision.response_truncated" class="tv-truncated" :data-testid="`response-${i}-truncated`">
                  <AppIcon name="warn" :size="12" />{{ t('trace.responseTruncated') }}
                </p>
                <pre class="tv-pre mono">{{ responseText(s.decision.response) }}</pre>
              </details>
              <p v-else-if="s.status === 'failed'" class="muted tv-note" :data-testid="`response-${i}-none`">{{ t('trace.noResponse') }}</p>
            </div>
            <button v-else-if="s.decision" type="button" class="tv-more" @click="toggle(s.node_id)">{{ t('trace.showDecision') }}</button>
          </li>
        </ol>
      </section>
    </div>

    <div class="tv-side">
      <section class="tv-card" :aria-label="t('trace.snapshot')">
        <h3 class="tv-h">{{ t('trace.snapshot') }}</h3>
        <dl class="tv-kv">
          <template v-if="message">
            <div>
              <dt>{{ t('trace.sender') }}</dt>
              <dd>{{ sender ?? t('common.unknown') }}</dd>
            </div>
            <div v-if="message.text || message.caption" class="wide">
              <dt>{{ message.text ? t('trace.text') : t('trace.caption') }}</dt>
              <dd class="tv-quote">{{ message.text || message.caption }}</dd>
            </div>
            <div v-if="message.media?.length">
              <dt>{{ t('trace.media') }}</dt>
              <dd class="mono">{{ message.media.map((m) => m.type).join(', ') }}</dd>
            </div>
            <div v-if="message.forward_origin">
              <dt>{{ t('trace.forwarded') }}</dt>
              <dd>{{ message.forward_origin.name }}</dd>
            </div>
            <div v-if="message.reply">
              <dt>{{ t('trace.reply') }}</dt>
              <dd class="tv-quote">{{ message.reply.text || message.reply.caption || '—' }}</dd>
            </div>
          </template>
          <template v-else-if="join">
            <div>
              <dt>{{ t('trace.member') }}</dt>
              <dd>{{ person(join.member) ?? t('common.unknown') }}</dd>
            </div>
            <div>
              <dt>{{ t('trace.joinWay') }}</dt>
              <dd>{{ joinWay }}</dd>
            </div>
          </template>
        </dl>
        <details class="tv-fold" data-testid="snapshot-raw">
          <summary>{{ t('trace.snapshotRaw') }}</summary>
          <pre class="tv-pre mono">{{ rawSnapshot }}</pre>
        </details>
      </section>

      <section class="tv-card" :aria-label="t('trace.facts')">
        <h3 class="tv-h">{{ t('trace.facts') }}</h3>
        <p v-if="!facts.length" class="muted tv-note">{{ t('trace.noFacts') }}</p>
        <ul v-else class="tv-facts">
          <li v-for="k in facts" :key="k" :data-testid="`fact-${k}`">
            {{ te(`trace.fact.${k}`) ? t(`trace.fact.${k}`) : k }}
          </li>
        </ul>
        <h3 class="tv-h">{{ t('trace.profiles') }}</h3>
        <p v-if="!trace.profiles?.length" class="muted tv-note">{{ t('trace.noProfiles') }}</p>
        <ul v-else class="tv-profiles">
          <li v-for="(p, i) in trace.profiles" :key="i" :data-testid="`profile-${i}`">
            <span>{{ text.profileKind(p.kind) }} <code class="mono muted">{{ p.target }}</code></span>
            <span class="badge compact">{{ text.profileSource(p.source) }}</span>
            <span class="badge compact" :class="p.status === 'ok' ? 'tone-good' : 'tone-warning'">{{ text.profileStatus(p.status) }}</span>
            <span class="mono muted">{{ dateTimeSeconds(p.fetched_at) }}</span>
          </li>
        </ul>
      </section>
    </div>
  </div>
</template>

<style scoped>
.tv {
  display: grid;
  gap: 14px;
  min-width: 0;
}
.tv-head {
  display: grid;
  gap: 12px;
  padding: 14px 15px;
  border: 1px solid var(--edge);
  border-radius: var(--radius);
  background: var(--surface);
}
.tv-verdict {
  display: flex;
  align-items: center;
  gap: 11px;
  color: var(--tone, var(--soft));
}
.tv-verdict > .icon {
  display: grid;
  flex: none;
  place-items: center;
  width: 34px;
  height: 34px;
  padding: 7px;
  border-radius: 8px;
  background: color-mix(in srgb, var(--tone, var(--muted)) 13%, var(--surface));
}
.tv-verdict strong {
  display: block;
  color: var(--ink);
  font-size: 15px;
}
.tv-verdict-sub {
  display: block;
  color: var(--tone, var(--muted));
  font-size: 12px;
  overflow-wrap: anywhere;
}
.tv-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 26px;
  margin: 0;
}
.tv-meta dt,
.tv-kv dt {
  margin-bottom: 3px;
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.03em;
}
.tv-meta dd,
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
.tv-record-write {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0 0 10px;
  padding: 7px 11px;
  border: 1px solid color-mix(in srgb, var(--red) 40%, var(--edge));
  border-left-width: 3px;
  border-radius: 5px;
  background: color-mix(in srgb, var(--red) 9%, var(--surface));
  color: var(--red);
  font-size: 12.5px;
  font-weight: 600;
}
.tv-records {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 6px 12px;
  font-size: 12px;
}
.tv-records-h {
  color: var(--muted);
  font-size: 11px;
  letter-spacing: 0.04em;
}
.tv-records ol {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin: 0;
  padding: 0;
  list-style: none;
  counter-reset: rec;
}
.tv-records li {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 4px 2px 7px;
  border: 1px solid var(--edge);
  border-radius: 5px;
  background: var(--surface);
  counter-increment: rec;
}
.tv-records li::before {
  content: counter(rec);
  color: var(--muted);
  font-family: var(--mono, monospace);
  font-size: 10.5px;
}
.tv-records-name {
  font-weight: 600;
}
.tv-stopped {
  display: inline-flex;
  align-items: center;
  justify-self: start;
  gap: 6px;
  padding: 4px 9px;
  border: 1px solid color-mix(in srgb, var(--coral) 40%, var(--edge));
  border-radius: 5px;
  background: color-mix(in srgb, var(--coral) 10%, var(--surface));
  color: var(--coral);
  font-size: 12px;
  font-weight: 600;
}
.tv-main {
  display: grid;
  grid-template-columns: minmax(0, 1.15fr) minmax(320px, 1fr);
  gap: 14px;
  align-items: start;
}
.tv-graph {
  position: sticky;
  top: 12px;
  height: 440px;
  overflow: hidden;
  border: 1px solid var(--edge);
  border-radius: var(--radius);
}
.tv-graph-gone {
  display: grid;
  place-content: center;
  justify-items: center;
  gap: 8px;
  height: 100%;
  padding: 20px;
  background: var(--surface-2);
  color: var(--muted);
  font-size: 12px;
  text-align: center;
}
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
  font-size: 12px;
  font-weight: 600;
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
.tv-kv {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(118px, 1fr));
  gap: 9px 14px;
  margin: 0;
}
.tv-kv .wide {
  grid-column: 1 / -1;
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
.tv-side {
  display: grid;
  grid-template-columns: minmax(0, 1.15fr) minmax(320px, 1fr);
  gap: 14px;
  align-items: start;
}
.tv-card {
  display: grid;
  gap: 10px;
  min-width: 0;
  padding: 13px 15px;
  border: 1px solid var(--edge);
  border-radius: var(--radius);
  background: var(--surface);
}
.tv-card .tv-h {
  margin: 0;
}
.tv-quote {
  padding-left: 8px;
  border-left: 2px solid var(--edge-strong);
  color: var(--ink);
  white-space: pre-wrap;
}
.tv-facts {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.tv-facts li {
  display: inline-flex;
  align-items: center;
  padding: 3px 8px;
  border: 1px solid color-mix(in srgb, var(--accent) 45%, var(--edge));
  border-radius: 12px;
  background: var(--accent-soft);
  color: var(--accent);
  font-size: 11px;
  font-weight: 600;
}
.tv-profiles {
  display: grid;
  gap: 6px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.tv-profiles li {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 8px;
  font-size: 12px;
  color: var(--soft);
}
.tv-profiles li > .mono:last-child {
  margin-left: auto;
  font-size: 10px;
}
@media (max-width: 1100px) {
  .tv-main,
  .tv-side {
    grid-template-columns: minmax(0, 1fr);
  }
  .tv-graph {
    position: relative;
    top: 0;
    height: 340px;
  }
}
@media (max-width: 650px) {
  .tv-head,
  .tv-card {
    padding: 11px;
  }
  .tv-graph {
    height: 300px;
  }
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
