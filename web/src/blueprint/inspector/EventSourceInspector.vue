<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { defaultSourceConfig, EVENTS, type EventKind, type SourceConfig } from '../config'
import { fieldIssues, type Issue } from '../issues'
import FieldIssues from './FieldIssues.vue'

type Exclude = NonNullable<SourceConfig['exclude']>

const props = defineProps<{ config: SourceConfig; issues?: Issue[]; readonly?: boolean }>()
const emit = defineEmits<{ update: [config: SourceConfig] }>()
const { t } = useI18n()

const event = computed(() => props.config.event ?? 'message')

const switches = computed(() => {
  const exclude = (key: keyof Exclude, label: string, hint?: string) => ({
    key: `exclude/${key}`,
    label,
    hint,
    value: !!props.config.exclude?.[key],
    set: (v: boolean) => edit((c) => (c.exclude = { ...c.exclude, [key]: v })),
  })
  const top = (key: 'edits' | 'sender_profile', label: string, hint?: string) => ({
    key,
    label,
    hint,
    value: !!props.config[key],
    set: (v: boolean) => edit((c) => (c[key] = v)),
  })
  if (event.value === 'join_request') return []
  return event.value === 'member_join'
    ? [
        exclude('bots', t('blueprintEditor.source.excludeJoinBots')),
        exclude('added_by_admins', t('blueprintEditor.source.excludeAddedByAdmins')),
        top('sender_profile', t('blueprintEditor.source.senderProfile'), t('blueprintEditor.source.senderProfileHint')),
      ]
    : [
        top('edits', t('blueprintEditor.source.edits')),
        exclude('admins', t('blueprintEditor.source.excludeAdmins'), t('blueprintEditor.source.excludeAdminsHint')),
        exclude('bots', t('blueprintEditor.source.excludeBots')),
        exclude('channel_forwards', t('blueprintEditor.source.excludeChannelForwards')),
        top('sender_profile', t('blueprintEditor.source.senderProfile'), t('blueprintEditor.source.senderProfileHint')),
      ]
})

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
    <div v-for="s in switches" :key="s.key" class="bp-switch-row">
      <label class="bp-switch">
        <input
          type="checkbox"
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
.bp-event .rg-seg button:disabled {
  cursor: default;
}
.bp-event .rg-seg button:disabled:not([aria-pressed='true']) {
  opacity: 0.55;
}
</style>
