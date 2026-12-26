<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Enrichment, Graph, Trace } from '../api/gen/types.gen'
import { dateTimeSeconds } from '../format'
import AppIcon from '../components/AppIcon.vue'
import TraceProfiles from './TraceProfiles.vue'
import { failedStep, formatMs, KEPT_TONE, OUTCOME_TONE, RECORDED_TONE, useTraceText } from './trace'

const props = defineProps<{ trace: Trace; graph: Graph | null | undefined; profiles?: boolean; jumpFailed?: boolean }>()
const emit = defineEmits<{ showFailed: [nodeId: string] }>()

const { t } = useI18n()
const text = useTraceText()

const failed = computed(() => failedStep(props.trace))
const recorded = computed(() => !!props.trace.recorded)
const labels = computed(() => props.trace.labels ?? [])
const verdictIcon = computed(() => {
  if (props.trace.outcome === 'failed') return 'warn'
  if (props.trace.outcome === 'expired') return 'clock'
  return recorded.value ? 'record' : 'check'
})
const recordWriteFailed = computed(() => props.trace.error?.reason === 'record_write')
const ENRICH_ITEMS: (keyof Enrichment)[] = ['references', 'public_pages', 'images', 'personal_channel']
const ENRICH_TONE: Record<string, string> = { on: 'tone-good', off: '', not_granted: 'tone-warning' }
const enrichment = computed(() => {
  const e = props.trace.enrichment
  return e ? ENRICH_ITEMS.map((item) => ({ item, status: e[item] })) : []
})
const storage = computed(() => props.trace.image_storage ?? null)
const recordNode = computed(() => {
  const id = props.trace.recorded
  if (!id) return ''
   
  return props.trace.steps?.find((x) => x.node_id === id)?.name || props.graph?.nodes?.find((n) => n.id === id)?.name || id
})
</script>

<template>
  <p
    v-if="recordWriteFailed"
    class="tv-record-write"
    role="alert"
    data-testid="trace-record-write"
  >
    <AppIcon
      name="warn"
      :size="14"
    /><span>{{ t('trace.recordWrite') }}</span>
  </p>
  <header class="tv-head">
    <div
      class="tv-verdict"
      :class="trace.outcome === 'ended' && recorded ? RECORDED_TONE : OUTCOME_TONE[trace.outcome]"
      data-testid="trace-outcome"
    >
      <AppIcon
        :name="verdictIcon"
        :size="18"
      />
      <div>
        <strong>{{ text.outcome(trace.outcome) }}</strong>
        <span
          v-if="trace.outcome === 'expired'"
          class="tv-verdict-sub"
          data-testid="trace-expired"
        >{{ t('trace.expiredBody', { time: formatMs(trace.queued_ms ?? 0) }) }}</span>
        <span
          v-if="failed?.error"
          class="tv-verdict-sub"
        >{{ failed.name }} · {{ text.stepFailure(failed) }}</span>
        <span
          v-if="recorded"
          class="tv-verdict-sub"
          data-testid="trace-recorded"
        >{{ t('trace.recordedAt', { node: recordNode }) }}</span>
        <button
          v-if="jumpFailed && failed"
          type="button"
          class="tv-verdict-jump"
          data-testid="trace-show-failed"
          @click="emit('showFailed', failed.node_id)"
        >
          {{ t('trace.showFailed') }}<AppIcon
            name="chevron"
            :size="11"
          />
        </button>
      </div>
    </div>
    <div
      v-if="labels.length || recorded"
      class="tv-labels"
      data-testid="trace-labels"
    >
      <span class="tv-records-h">{{ t('trace.labels') }}</span>
      <ul v-if="labels.length">
        <li
          v-for="(l, i) in labels"
          :key="i"
          class="tv-label"
          :data-testid="`trace-label-${i}`"
        >
          <AppIcon
            name="tag"
            :size="10"
          /><span>{{ l }}</span>
        </li>
      </ul>
      <span
        v-else
        class="muted"
        data-testid="trace-no-labels"
      >{{ t('trace.noLabels') }}</span>
      <span
        v-if="labels.length && !recorded && trace.trigger !== 'dry_run'"
        class="tv-labels-note muted"
        data-testid="trace-labels-unkept"
      >{{ t('trace.labelsUnkept') }}</span>
    </div>
    <dl class="tv-meta">
      <div>
        <dt>{{ t('trace.blueprint') }}</dt>
        <dd data-testid="trace-blueprint">
          {{ trace.blueprint_name }} <span class="mono muted">v{{ trace.version }}</span>
        </dd>
      </div>
      <div>
        <dt>{{ t('trace.event') }}</dt>
        <dd>
          <span class="badge compact">{{ text.event(trace.event) }}</span>
          <span
            v-if="trace.edited"
            class="badge compact tone-warning"
            data-testid="trace-edited"
          >
            {{ trace.edit_date ? t('trace.editedAt', { time: dateTimeSeconds(trace.edit_date) }) : t('trace.edited') }}
          </span>
        </dd>
      </div>
      <div>
        <dt>{{ t('trace.startedAt') }}</dt>
        <dd class="mono">
          {{ dateTimeSeconds(trace.started_at) }}
        </dd>
      </div>
      <div v-if="trace.queued_ms != null">
        <dt>{{ t('trace.queued') }}</dt>
        <dd
          class="mono"
          data-testid="trace-queued"
        >
          {{ formatMs(trace.queued_ms) }}
        </dd>
      </div>
      <div>
        <dt>{{ t('trace.duration') }}</dt>
        <dd
          class="mono"
          data-testid="trace-duration"
        >
          {{ formatMs(trace.duration_ms) }}
        </dd>
      </div>
      <div>
        <dt>{{ t('trace.triggerLabel') }}</dt>
        <dd>{{ text.trigger(trace.trigger) }}</dd>
      </div>
      <div v-if="trace.kept_for">
        <dt>{{ t('trace.keptForLabel') }}</dt>
        <dd>
          <span
            class="badge compact"
            :class="KEPT_TONE[trace.kept_for] ?? 'tone-warning'"
          >{{ text.keptFor(trace.kept_for) }}</span>
        </dd>
      </div>
    </dl>
    <div
      v-if="enrichment.length"
      class="tv-enrich"
      data-testid="trace-enrichment"
    >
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
          <span class="tv-enrich-status"><AppIcon
            v-if="e.status === 'not_granted'"
            name="warn"
            :size="11"
          />{{ t(`trace.enrichmentStatus.${e.status}`) }}</span>
        </li>
      </ul>
    </div>
    <div
      v-if="storage"
      class="tv-enrich tv-storage"
      :class="{ 'tone-warning': storage.downgraded }"
      :data-actual="storage.actual"
      data-testid="trace-image-storage"
    >
      <span class="tv-records-h">{{ t('trace.imageStorage') }}</span>
      <span class="tv-enrich-item">
        <span class="tv-enrich-name">
          <template v-if="storage.downgraded && storage.wanted !== storage.actual">
            <del
              class="tv-storage-wanted"
              :title="t('trace.imageStorageWanted', { tier: t(`trace.imageStorageTier.${storage.wanted}`) })"
              data-testid="trace-image-storage-wanted"
            >{{ t(`trace.imageStorageTier.${storage.wanted}`) }}</del>
            <span
              class="tv-storage-arrow"
              aria-hidden="true"
            >→</span>
          </template>
          <span class="tv-storage-actual">{{ t(`trace.imageStorageTier.${storage.actual}`) }}</span>
        </span>
        <span
          v-if="storage.downgraded"
          class="tv-enrich-status"
          data-testid="trace-image-storage-downgraded"
        ><AppIcon
          name="warn"
          :size="11"
        />{{ t('trace.imageStorageDowngraded') }}</span>
      </span>
    </div>
    <p
      v-if="trace.stopped_folder"
      class="tv-stopped"
      data-testid="trace-stopped-folder"
    >
      <AppIcon
        name="stop"
        :size="14"
      />{{ t('trace.stoppedFolder') }}
    </p>
    <div
      v-if="profiles"
      class="tv-head-profiles"
    >
      <span class="tv-records-h">{{ t('trace.profiles') }}</span>
      <TraceProfiles :profiles="trace.profiles" />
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
.tv-verdict-jump {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  margin-top: 3px;
  padding: 0;
  border: 0;
  background: none;
  color: var(--accent);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
}
.tv-verdict-jump:hover {
  text-decoration: underline;
}
.tv-verdict-jump:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
  border-radius: 3px;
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
.tv-labels {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 6px 12px;
  font-size: 12px;
}
.tv-labels ul {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.tv-label {
  --tone: var(--accent);
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
  padding: 2px 7px 2px 6px;
  border: 1px solid color-mix(in srgb, var(--tone) 30%, var(--edge));
  border-radius: 4px;
  background: color-mix(in srgb, var(--tone) 10%, var(--surface));
  color: var(--tone);
  font-size: 11px;
  font-weight: 550;
  line-height: 1.35;
}
.tv-label span {
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
.tv-labels-note {
  font-size: 11px;
}
.tv-records-h {
  color: var(--muted);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.04em;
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
.tv-storage .tv-enrich-name {
  display: inline-flex;
  align-items: baseline;
  gap: 5px;
}
.tv-storage-actual {
  color: var(--ink);
  font-weight: 550;
}
.tv-storage-wanted {
  color: var(--muted);
  text-decoration-color: color-mix(in srgb, var(--warning) 70%, var(--muted));
  text-decoration-thickness: 1.5px;
}
.tv-storage-arrow {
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
@media (max-width: 650px) {
  .tv-head {
    padding: 11px;
  }
}
</style>
