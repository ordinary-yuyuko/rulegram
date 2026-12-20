<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Enrichment, Graph, Trace } from '../api/gen/types.gen'
import { dateTimeSeconds } from '../format'
import AppIcon from '../components/AppIcon.vue'
import { failedStep, formatMs, lastRecord, OUTCOME_TONE, RECORDED_TONE, useTraceText } from './trace'

const props = defineProps<{ trace: Trace; graph: Graph | null | undefined; profiles?: boolean }>()

const { t } = useI18n()
const text = useTraceText()

const failed = computed(() => failedStep(props.trace))
const recorded = computed(() => lastRecord(props.trace))
const records = computed(() => props.trace.records ?? [])
const recordWriteFailed = computed(() => props.trace.error?.reason === 'record_write')
const ENRICH_ITEMS: (keyof Enrichment)[] = ['references', 'public_pages', 'images', 'personal_channel']
const ENRICH_TONE: Record<string, string> = { on: 'tone-good', off: '', not_granted: 'tone-warning' }
const enrichment = computed(() => {
  const e = props.trace.enrichment
  return e ? ENRICH_ITEMS.map((item) => ({ item, status: e[item] })) : []
})

function nodeName(id: string) {
  const s = props.trace.steps?.find((x) => x.node_id === id)
  if (s?.name) return s.name
  return props.graph?.nodes?.find((n) => n.id === id)?.name || id
}
</script>

<template>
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
    <div v-if="enrichment.length" class="tv-enrich" data-testid="trace-enrichment">
      <span class="tv-records-h">{{ t('trace.enrichment') }}</span>
      <ul>
        <li
          v-for="e in enrichment"
          :key="e.item"
          class="tv-enrich-item"
          :class="[ENRICH_TONE[e.status], { 'is-off': e.status === 'off' }]"
          :data-status="e.status"
          :data-testid="`trace-enrichment-${e.item}`"
        >
          <span class="tv-enrich-name">{{ t(`blueprintTerms.grant.${e.item}`) }}</span>
          <span class="tv-enrich-status"
            ><AppIcon v-if="e.status === 'not_granted'" name="warn" :size="11" />{{ t(`trace.enrichmentStatus.${e.status}`) }}</span
          >
        </li>
      </ul>
    </div>
    <p v-if="trace.stopped_folder" class="tv-stopped" data-testid="trace-stopped-folder">
      <AppIcon name="stop" :size="14" />{{ t('trace.stoppedFolder') }}
    </p>
    <div v-if="profiles" class="tv-head-profiles">
      <span class="tv-records-h">{{ t('trace.profiles') }}</span>
      <p v-if="!trace.profiles?.length" class="muted tv-note">{{ t('trace.noProfiles') }}</p>
      <ul v-else class="tv-profiles">
        <li v-for="(p, i) in trace.profiles" :key="i" :data-testid="`profile-${i}`">
          <span>{{ text.profileKind(p.kind) }} <code class="mono muted">{{ p.target }}</code></span>
          <span class="badge compact">{{ text.profileSource(p.source) }}</span>
          <span class="badge compact" :class="p.status === 'ok' ? 'tone-good' : 'tone-warning'">{{ text.profileStatus(p.status) }}</span>
          <span class="mono muted">{{ dateTimeSeconds(p.fetched_at) }}</span>
        </li>
      </ul>
    </div>
  </header>
</template>

<style scoped>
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
.tv-meta dt {
  margin-bottom: 3px;
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.03em;
}
.tv-meta dd {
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
.tv-enrich {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 6px 12px;
  font-size: 12px;
}
.tv-enrich ul {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.tv-enrich-item {
  display: inline-flex;
  align-items: center;
  overflow: hidden;
  border: 1px solid color-mix(in srgb, var(--tone, var(--muted)) 30%, var(--edge));
  border-radius: 5px;
  background: var(--surface);
  font-size: 11px;
  line-height: 1.35;
}
.tv-enrich-name {
  padding: 2px 7px;
  color: var(--soft);
}
.tv-enrich-status {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 7px;
  border-left: 1px solid color-mix(in srgb, var(--tone, var(--muted)) 30%, var(--edge));
  background: color-mix(in srgb, var(--tone, var(--muted)) 10%, var(--surface));
  color: var(--tone, var(--muted));
  font-weight: 550;
}
.tv-enrich-item.is-off .tv-enrich-name {
  color: var(--muted);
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
.tv-head-profiles {
  display: grid;
  gap: 6px;
}
.tv-note {
  margin: 0;
  font-size: 12px;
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
@media (max-width: 650px) {
  .tv-head {
    padding: 11px;
  }
}
</style>
