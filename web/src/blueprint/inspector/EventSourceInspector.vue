<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SourceConfig } from '../config'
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
  const top = (key: 'edits' | 'sender_profile', label: string) => ({
    key,
    label,
    hint: undefined as string | undefined,
    value: !!props.config[key],
    set: (v: boolean) => edit((c) => (c[key] = v)),
  })
  return event.value === 'member_join'
    ? [
        exclude('bots', t('blueprintEditor.source.excludeJoinBots')),
        exclude('added_by_admins', t('blueprintEditor.source.excludeAddedByAdmins')),
        top('sender_profile', t('blueprintEditor.source.senderProfile')),
      ]
    : [
        top('edits', t('blueprintEditor.source.edits')),
        exclude('admins', t('blueprintEditor.source.excludeAdmins'), t('blueprintEditor.source.excludeAdminsHint')),
        exclude('bots', t('blueprintEditor.source.excludeBots')),
        exclude('channel_forwards', t('blueprintEditor.source.excludeChannelForwards')),
        top('sender_profile', t('blueprintEditor.source.senderProfile')),
      ]
})

function edit(fn: (c: SourceConfig) => void) {
  const c = JSON.parse(JSON.stringify(props.config)) as SourceConfig
  fn(c)
  emit('update', c)
}
</script>

<template>
  <div class="bp-fields">
    <div class="rg-field">
      <span class="label">{{ t('blueprintEditor.source.event') }}</span>
      <span class="rg-readonly" data-testid="source-event">{{ t(`blueprintTerms.event.${event}`) }}</span>
      <span class="hint">{{ t('blueprintEditor.source.eventFixed') }}</span>
      <FieldIssues :codes="fieldIssues(issues, 'config/event')" />
    </div>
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
