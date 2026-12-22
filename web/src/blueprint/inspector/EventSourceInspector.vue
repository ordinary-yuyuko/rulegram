<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { BlueprintEvent, GrantSet } from '../../api/gen/types.gen'
import { defaultSourceConfig, EVENTS, type EventKind, type SourceConfig } from '../config'
import { fieldIssues, type Issue } from '../issues'
import AppIcon from '../../components/AppIcon.vue'
import FieldIssues from './FieldIssues.vue'

type Exclude = NonNullable<SourceConfig['exclude']>
type Flag = 'edits' | 'sender_profile' | 'references' | 'public_pages' | 'images' | 'personal_channel'
type Switch = { key: string; label: string; hint?: string; value: boolean; granted: boolean; idle: boolean; warnings: Issue[]; set: (v: boolean) => void }

const FLAGS: Flag[] = ['edits', 'sender_profile', 'references', 'public_pages', 'images', 'personal_channel']
const ENRICH: string[] = ['references', 'public_pages', 'images', 'personal_channel']
const GRANTED: Flag[] = ['references', 'public_pages', 'images', 'personal_channel']
const EXCLUDE: Record<EventKind, { key: keyof Exclude; label: string; hint?: string }[]> = {
  message: [
    { key: 'admins', label: 'excludeAdmins', hint: 'excludeAdminsHint' },
    { key: 'bots', label: 'excludeBots' },
    { key: 'channel_forwards', label: 'excludeChannelForwards' },
  ],
  member_join: [
    { key: 'bots', label: 'excludeJoinBots' },
    { key: 'added_by_admins', label: 'excludeAddedByAdmins' },
  ],
  join_request: [],
}

const props = defineProps<{
  config: SourceConfig
  events?: BlueprintEvent[] | null
  grants?: GrantSet | null
  issues?: Issue[]
  warnings?: Issue[]
  readonly?: boolean
}>()
const emit = defineEmits<{ update: [config: SourceConfig] }>()
const { t, te } = useI18n()

const event = computed(() => props.config.event ?? 'message')
const fields = computed(() => props.events?.find((e) => e.event === event.value)?.config_fields ?? [])

const text = (key: string) => `blueprintEditor.source.${key}`
const camel = (field: string) => field.replace(/_(\w)/g, (_, c: string) => c.toUpperCase())

function flag(key: Flag): Switch {
  const name = camel(key)
  return {
    key,
    label: t(text(name)),
    hint: te(text(`${name}Hint`)) ? t(text(`${name}Hint`)) : undefined,
    value: !!props.config[key],
    granted: !GRANTED.includes(key) || !props.grants || props.grants[key as keyof GrantSet],
    idle: key === 'public_pages' && !props.config.references,
    warnings: fieldIssues(props.warnings, `config/${key}`).filter((w) => w.code === 'not_granted'),
    set: (v) => edit((c) => (c[key] = v)),
  }
}

function excludes(): Switch[] {
  return EXCLUDE[event.value].map((x) => ({
    key: `exclude/${x.key}`,
    label: t(text(x.label)),
    hint: x.hint ? t(text(x.hint)) : undefined,
    value: !!props.config.exclude?.[x.key],
    granted: true,
    idle: false,
    warnings: [],
    set: (v) => edit((c) => (c.exclude = { ...c.exclude, [x.key]: v })),
  }))
}

function draw(names: string[]): Switch[] {
  return names.flatMap((f) => (f === 'exclude' ? excludes() : (FLAGS as string[]).includes(f) ? [flag(f as Flag)] : []))
}

const base = computed(() => draw(fields.value.filter((f) => !ENRICH.includes(f))))
const enrich = computed(() => draw(fields.value.filter((f) => ENRICH.includes(f))))

function switchEvent(e: EventKind) {
  if (props.readonly || e === event.value) return
  emit('update', defaultSourceConfig(e))
}

function edit(fn: (c: SourceConfig) => void) {
  const c = JSON.parse(JSON.stringify(props.config)) as SourceConfig
  fn(c)
  emit('update', c)
}
</script>

<template>
  <div class="bp-fields">
    <fieldset class="rg-field bp-event">
      <legend class="label">{{ t('blueprintEditor.source.event') }}</legend>
      <div class="rg-seg" role="radiogroup" :aria-label="t('blueprintEditor.source.event')">
        <button
          v-for="e in EVENTS"
          :key="e"
          type="button"
          role="radio"
          :aria-checked="event === e"
          :aria-pressed="event === e"
          :disabled="readonly"
          :data-testid="`source-event-${e}`"
          @click="switchEvent(e)"
        >
          {{ t(`blueprintTerms.event.${e}`) }}
        </button>
      </div>
      <span class="hint">{{ t('blueprintEditor.source.eventHint') }}</span>
      <FieldIssues :codes="fieldIssues(issues, 'config/event')" />
    </fieldset>
    <p v-if="event === 'join_request'" class="hint" data-testid="source-join-request-hint">{{ t('blueprintEditor.source.joinRequestHint') }}</p>
    <div v-for="s in base" :key="s.key" class="bp-switch-row">
      <label class="rg-toggle bp-switch">
        <input
          type="checkbox"
          role="switch"
          class="rg-switch"
          :checked="s.value"
          :disabled="readonly"
          :data-testid="`source-${s.key.replace('/', '-')}`"
          @change="s.set(($event.target as HTMLInputElement).checked)"
        />
        <span>{{ s.label }}</span>
      </label>
      <span v-if="s.hint" class="hint">{{ s.hint }}</span>
      <FieldIssues :codes="fieldIssues(issues, `config/${s.key}`)" />
    </div>
    <div v-if="enrich.length" class="bp-group bp-enrich" role="group" aria-labelledby="bp-source-enrich" data-testid="source-enrich">
      <span id="bp-source-enrich" class="label">{{ t('blueprintEditor.source.enrich') }}</span>
      <div v-for="s in enrich" :key="s.key" class="bp-switch-row" :class="{ 'is-idle': s.idle }" :data-testid="`enrich-row-${s.key}`">
        <label class="rg-toggle bp-switch">
          <input
            type="checkbox"
            role="switch"
            class="rg-switch"
            :checked="s.value"
            :disabled="readonly || ((!s.granted || s.idle) && !s.value)"
            :data-testid="`source-${s.key}`"
            @change="s.set(($event.target as HTMLInputElement).checked)"
          />
          <span>{{ s.label }}</span>
          <span v-if="!s.granted" class="badge compact tone-warning bp-grant" :data-testid="`grant-${s.key}`">
            <AppIcon name="lock" :size="10" />{{ t('blueprintEditor.source.needsGrant') }}
          </span>
        </label>
        <span v-if="s.idle" class="hint bp-needs" data-testid="needs-references">{{ t('blueprintEditor.source.needsReferences') }}</span>
        <span v-if="s.hint" class="hint">{{ s.hint }}</span>
        <p v-for="(w, i) in s.warnings" :key="i" class="bp-grant-warn" role="status" :data-testid="`not-granted-${s.key}`">
          <AppIcon name="warn" :size="12" />{{ t('blueprintEditor.source.notGranted') }}
        </p>
        <FieldIssues :codes="fieldIssues(issues, `config/${s.key}`)" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.bp-event {
  margin: 0;
  padding: 0;
  border: 0;
}
.bp-event .rg-seg {
  justify-self: start;
}
.bp-enrich {
  gap: 9px;
  padding-top: 11px;
  border-top: 1px solid var(--edge);
}
.bp-grant {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  margin-left: auto;
  white-space: nowrap;
}
.bp-switch-row.is-idle .bp-switch > span:not(.bp-grant) {
  color: var(--muted);
}
.bp-switch-row.is-idle .rg-switch {
  opacity: 0.55;
}
.bp-needs {
  display: flex;
  align-items: center;
  gap: 5px;
}
.bp-needs::before {
  content: '';
  flex: none;
  width: 10px;
  height: 7px;
  margin-top: -3px;
  border-bottom: 1.5px solid var(--edge-strong);
  border-left: 1.5px solid var(--edge-strong);
  border-bottom-left-radius: 3px;
}
.bp-grant-warn {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 0;
  padding: 5px 8px;
  border: 1px solid color-mix(in srgb, var(--warning) 30%, var(--edge));
  border-left-width: 3px;
  border-radius: 5px;
  background: color-mix(in srgb, var(--warning) 10%, var(--surface));
  color: var(--warning);
  font-size: 11.5px;
  line-height: 1.4;
}
.bp-grant-warn .icon {
  flex: none;
  margin-top: 2px;
}
.bp-event .rg-seg button:disabled {
  cursor: default;
}
.bp-event .rg-seg button:disabled:not([aria-pressed='true']) {
  opacity: 0.55;
}
</style>
