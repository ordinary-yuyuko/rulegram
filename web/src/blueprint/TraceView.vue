<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, provide, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { BlueprintEvent, BlueprintNodeKind, Graph, Person, Step, Trace } from '../api/gen/types.gen'
import AppIcon from '../components/AppIcon.vue'
import { dateTimeSeconds } from '../format'
import BlueprintCanvas from './BlueprintCanvas.vue'
import { canvasHostKey } from './context'
import TraceHeader from './TraceHeader.vue'
import TraceProfiles from './TraceProfiles.vue'
import TraceSteps from './TraceSteps.vue'
import { graphToFlow, type CanvasEdge, type CanvasNode } from './flow'
import { EMPTY_PORTS, portTable, type PortLookup } from './ports'
import { failedStep, tracePorts, walkedEdges } from './trace'

const props = defineProps<{ trace: Trace; graph: Graph | null | undefined; nodeKinds?: BlueprintNodeKind[] | null; events?: BlueprintEvent[] | null }>()


const i18n = useI18n()


const { t } = i18n


const te = (key: string) => i18n.te(key)

const steps = computed<Step[]>(() => props.trace.steps ?? [])
const failed = computed(() => failedStep(props.trace))
const table = computed(() => tracePorts(portTable({ node_kinds: props.nodeKinds, events: props.events }), props.graph, props.trace))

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

const focused = ref<string | null>(null)
const canvas = ref<InstanceType<typeof BlueprintCanvas> | null>(null)
const stepList = ref<InstanceType<typeof TraceSteps> | null>(null)

watch(
  () => props.trace.id,
  () => {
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

function onStepSelect(id: string, reveal: boolean) {
  focused.value = id
  if (reveal) canvas.value?.reveal(id)
}

function onShowFailed(id: string) {
  focused.value = id
  stepList.value?.show(id)
  canvas.value?.reveal(id)
}

function onCanvasSelect(sel: { node: string | null }) {
  if (!sel.node || !stepIndex.value.has(sel.node)) return
  focused.value = sel.node
  stepList.value?.show(sel.node)
}

function person(p: Person | null | undefined) {
  if (!p) return null
  return p.username ? `${p.name} @${p.username}` : p.name
}

const snapshot = computed(() => props.trace.snapshot)
const message = computed(() => snapshot.value?.message ?? null)
const join = computed(() => snapshot.value?.join ?? null)
const request = computed(() => snapshot.value?.join_request ?? null)
const requestedAt = computed(() => (request.value?.date ? dateTimeSeconds(new Date(request.value.date * 1000).toISOString()) : null))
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
</script>

<template>
  <div
    class="tv"
    :data-testid="`trace-${trace.id}`"
  >
    <TraceHeader
      :trace="trace"
      :graph="graph"
      jump-failed
      @show-failed="onShowFailed"
    />

    <div class="tv-main">
      <div class="tv-left">
        <section
          ref="graphEl"
          class="tv-graph"
          :aria-label="t('trace.graph')"
        >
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
          <div
            v-else
            class="tv-graph-gone"
            data-testid="trace-graph-gone"
          >
            <AppIcon
              name="blueprint"
              :size="20"
            />
            <p>{{ t('trace.graphGone', { n: trace.version }) }}</p>
          </div>
        </section>

        <section
          class="tv-card"
          :aria-label="t('trace.snapshot')"
        >
          <h3 class="tv-h">
            {{ t('trace.snapshot') }}
          </h3>
          <dl class="tv-kv">
            <template v-if="message">
              <div>
                <dt>{{ t('trace.sender') }}</dt>
                <dd>{{ sender ?? t('common.unknown') }}</dd>
              </div>
              <div
                v-if="message.text || message.caption"
                class="wide"
              >
                <dt>{{ message.text ? t('trace.text') : t('trace.caption') }}</dt>
                <dd class="tv-quote">
                  {{ message.text || message.caption }}
                </dd>
              </div>
              <div v-if="message.media?.length">
                <dt>{{ t('trace.media') }}</dt>
                <dd class="mono">
                  {{ message.media.map((m) => m.type).join(', ') }}
                </dd>
              </div>
              <div v-if="message.forward_origin">
                <dt>{{ t('trace.forwarded') }}</dt>
                <dd>{{ message.forward_origin.name }}</dd>
              </div>
              <div v-if="message.reply">
                <dt>{{ t('trace.reply') }}</dt>
                <dd class="tv-quote">
                  {{ message.reply.text || message.reply.caption || '—' }}
                </dd>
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
            <template v-else-if="request">
              <div data-testid="snapshot-applicant">
                <dt>{{ t('trace.applicant') }}</dt>
                <dd>{{ person(request.applicant) ?? t('common.unknown') }}</dd>
              </div>
              <div
                v-if="requestedAt"
                data-testid="snapshot-request-date"
              >
                <dt>{{ t('trace.requestedAt') }}</dt>
                <dd class="mono">
                  {{ requestedAt }}
                </dd>
              </div>
              <div
                v-if="request.invite_link"
                data-testid="snapshot-request-link"
              >
                <dt>{{ t('trace.requestLink') }}</dt>
                <dd>{{ request.invite_link.name || t('trace.join.unnamed') }}</dd>
              </div>
              <div
                v-if="request.bio"
                class="wide"
                data-testid="snapshot-request-bio"
              >
                <dt>{{ t('trace.requestBio') }}</dt>
                <dd class="tv-quote">
                  {{ request.bio }}
                </dd>
              </div>
            </template>
          </dl>
          <details
            class="tv-fold"
            data-testid="snapshot-raw"
          >
            <summary>{{ t('trace.snapshotRaw') }}</summary>
            <pre class="tv-pre mono">{{ rawSnapshot }}</pre>
          </details>
        </section>
      </div>

      <div class="tv-right">
        <TraceSteps
          ref="stepList"
          :trace="trace"
          :graph="graph"
          :selected="focused"
          @select="onStepSelect"
        />

        <section
          class="tv-card"
          :aria-label="t('trace.facts')"
        >
          <h3 class="tv-h">
            {{ t('trace.facts') }}
          </h3>
          <p
            v-if="!facts.length"
            class="muted tv-note"
          >
            {{ t('trace.noFacts') }}
          </p>
          <ul
            v-else
            class="tv-facts"
          >
            <li
              v-for="k in facts"
              :key="k"
              :data-testid="`fact-${k}`"
            >
              {{ te(`trace.fact.${k}`) ? t(`trace.fact.${k}`) : k }}
            </li>
          </ul>
          <h3 class="tv-h">
            {{ t('trace.profiles') }}
          </h3>
          <TraceProfiles :profiles="trace.profiles" />
        </section>
      </div>
    </div>
  </div>
</template>

<style scoped>
.tv {
  display: grid;
  gap: 14px;
  min-width: 0;
  container: tv / inline-size;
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
.tv-main {
  display: grid;
  grid-template-columns: minmax(0, 1.15fr) minmax(320px, 1fr);
  gap: 14px;
  align-items: start;
}
.tv-left {
  position: sticky;
  top: 12px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
  max-height: calc(100vh - 24px);
}
.tv-left > .tv-card {
  min-height: 0;
  overflow: auto;
}
.tv-right {
  display: grid;
  gap: 14px;
  min-width: 0;
}
.tv-graph {
  flex: none;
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
.tv-note {
  margin: 0;
  font-size: 12px;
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
.tv-fold summary {
  color: var(--accent);
  font-size: 11px;
  cursor: pointer;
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
  padding: 2px 6px;
  border: 1px solid color-mix(in srgb, var(--accent) 30%, var(--edge));
  border-radius: 4px;
  background: color-mix(in srgb, var(--accent) 10%, var(--surface));
  color: var(--accent);
  font-size: 11px;
  font-weight: 550;
  line-height: 1.35;
}
@container tv (max-width: 860px) {
  .tv-main {
    grid-template-columns: minmax(0, 1fr);
  }
  .tv-left {
    position: relative;
    top: 0;
    max-height: none;
  }
  .tv-graph {
    height: 340px;
  }
}
@media (max-width: 650px) {
  .tv-card {
    padding: 11px;
  }
  .tv-graph {
    height: 300px;
  }
}
</style>
