<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { BlueprintLimits, GroupAdminItem } from '../../api/gen/types.gen'
import AppIcon from '../../components/AppIcon.vue'
import { duration, MUTE_PRESETS, type DmAdminsConfig, type Mention, type MuteConfig, type SendMessageConfig } from '../config'
import ExprInput from '../ExprInput.vue'
import type { Scope } from '../expr/complete'
import type { NodeKind } from '../flow'
import { fieldIssues, issuesUnder, type Issue } from '../issues'
import { useIssueText } from '../text'
import FieldIssues from './FieldIssues.vue'

const props = defineProps<{
  kind: NodeKind
  config: Record<string, unknown>
  issues?: Issue[]
  warnings?: Issue[]
  scope?: Scope
  readonly?: boolean
  maxSeconds?: number
  limits?: Partial<BlueprintLimits>
  admins?: GroupAdminItem[]
}>()
const emit = defineEmits<{ update: [config: Record<string, unknown>] }>()
const { t } = useI18n()
const issueText = useIssueText()
const id = useId()

const seconds = computed(() => (props.config as Partial<MuteConfig>).seconds ?? 0)
const isPreset = (s: number) => (MUTE_PRESETS as readonly number[]).includes(s)
const custom = ref(!isPreset(seconds.value))
watch(
  () => props.config,
  () => {
    if (!isPreset(seconds.value)) custom.value = true
  },
)

const short = computed(() => seconds.value >= 1 && seconds.value <= 29)

function label(s: number) {
  const d = duration(s)
  return t(`blueprintEditor.action.duration.${d.unit}`, { n: d.n })
}

function pick(s: number) {
  custom.value = false
  emit('update', { ...props.config, seconds: s })
}

function setSeconds(v: string) {
  const n = Number(v)
  if (v.trim() === '' || !Number.isFinite(n)) return
  emit('update', { ...props.config, seconds: Math.trunc(n) })
}

const writes = computed(() => props.kind === 'send_message' || props.kind === 'dm_admins')
const text = computed(() => (typeof props.config.text === 'string' ? props.config.text : ''))
const textIssues = computed(() => fieldIssues(props.issues, 'config/text'))
const textWarnings = computed(() => fieldIssues(props.warnings, 'config/text'))
const otherIssues = computed(() => issuesUnder(props.issues, 'config').filter((i) => i.path !== 'config/text'))
const admins = computed(() => props.admins ?? [])
const adminIds = computed(() => new Set(admins.value.map((a) => a.telegram_id)))

function set(patch: Record<string, unknown>) {
  emit('update', { ...props.config, ...patch })
}

const send = computed(() => props.config as Partial<SendMessageConfig>)
const mentions = computed<Mention[]>(() => send.value.mentions ?? [])
const mentionIds = computed(() => new Set(mentions.value.filter((m) => m.id !== undefined).map((m) => m.id)))
const goneMentions = computed(() => mentions.value.filter((m) => m.id !== undefined && !adminIds.value.has(m.id)))
const usernames = computed(() => mentions.value.filter((m) => m.username))
const username = ref('')

function toggleMention(tid: number, on: boolean) {
  const rest = mentions.value.filter((m) => m.id !== tid)
  set({ mentions: on ? [...rest, { id: tid }] : rest })
}

function removeMention(m: Mention) {
  set({ mentions: mentions.value.filter((x) => x !== m) })
}

function addUsername() {
  const name = username.value.trim().replace(/^@/, '')
  if (!name) return
  username.value = ''
  if (mentions.value.some((m) => m.username?.toLowerCase() === name.toLowerCase())) return
  set({ mentions: [...mentions.value, { username: name }] })
}

function setDeleteAfter(v: string) {
  const n = Number(v)
  if (v.trim() === '' || !Number.isFinite(n)) return
  set({ delete_after: Math.trunc(n) })
}

const dm = computed(() => props.config as Partial<DmAdminsConfig>)
const selected = computed(() => dm.value.selected ?? [])
const goneSelected = computed(() => selected.value.filter((x) => !adminIds.value.has(x)))
const TO = ['owner', 'admins', 'selected'] as const

function setTo(to: (typeof TO)[number]) {
  set({ to, selected: to === 'selected' ? selected.value : [] })
}

function toggleSelected(tid: number, on: boolean) {
  const rest = selected.value.filter((x) => x !== tid)
  set({ selected: on ? [...rest, tid] : rest })
}

function adminLabel(a: GroupAdminItem) {
  return a.username ? `${a.display_name} (@${a.username})` : a.display_name
}

const notes = computed(() =>
  props.kind === 'send_message'
    ? ['plain', 'links', 'interp', 'braces', 'lists', 'deleteMax', 'kickMention']
    : ['plain', 'links', 'interp', 'braces', 'lists', 'dm'],
)
</script>

<template>
  <div class="bp-fields">
    <p class="muted bp-note" data-testid="action-desc">{{ t(`blueprintTerms.kindDesc.${kind}`) }}</p>
    <template v-if="kind === 'mute'">
      <fieldset class="rg-field bp-mute">
        <legend class="label">{{ t('blueprintEditor.action.muteFor') }}</legend>
        <div class="rg-seg" role="radiogroup" :aria-label="t('blueprintEditor.action.muteFor')">
          <button
            v-for="s in MUTE_PRESETS"
            :key="s"
            type="button"
            role="radio"
            :aria-checked="!custom && seconds === s"
            :aria-pressed="!custom && seconds === s"
            :disabled="readonly"
            :data-testid="`mute-preset-${s}`"
            @click="pick(s)"
          >
            {{ label(s) }}
          </button>
          <button
            type="button"
            role="radio"
            :aria-checked="custom"
            :aria-pressed="custom"
            :disabled="readonly"
            data-testid="mute-custom"
            @click="custom = true"
          >
            {{ t('blueprintEditor.action.custom') }}
          </button>
        </div>
      </fieldset>
      <label v-if="custom" class="rg-field">
        <span class="label">{{ t('blueprintEditor.action.seconds') }}</span>
        <input
          class="rg-input bp-short mono"
          type="number"
          min="0"
          :max="maxSeconds"
          step="1"
          :value="seconds"
          :disabled="readonly"
          :aria-invalid="fieldIssues(issues, 'config/seconds').length > 0"
          data-testid="mute-seconds"
          @input="setSeconds(($event.target as HTMLInputElement).value)"
        />
        <span v-if="short" class="hint warn" data-testid="mute-short">{{ t('blueprintEditor.action.shortMute') }}</span>
        <span v-else class="hint">{{ t('blueprintEditor.action.secondsHint', { max: maxSeconds ?? '' }) }}</span>
        <FieldIssues :codes="fieldIssues(issues, 'config/seconds')" />
      </label>
    </template>
    <template v-else-if="writes">
      <fieldset v-if="kind === 'dm_admins'" class="rg-field bp-mute">
        <legend class="label">{{ t('blueprintEditor.action.to') }}</legend>
        <div class="rg-seg" role="radiogroup" :aria-label="t('blueprintEditor.action.to')">
          <button
            v-for="to in TO"
            :key="to"
            type="button"
            role="radio"
            :aria-checked="(dm.to ?? 'owner') === to"
            :aria-pressed="(dm.to ?? 'owner') === to"
            :disabled="readonly"
            :data-testid="`dm-to-${to}`"
            @click="setTo(to)"
          >
            {{ t(`blueprintEditor.action.${to === 'owner' ? 'toOwner' : to === 'admins' ? 'toAdmins' : 'toSelected'}`) }}
          </button>
        </div>
        <FieldIssues :codes="fieldIssues(issues, 'config/to')" />
      </fieldset>
      <fieldset v-if="kind === 'dm_admins' && dm.to === 'selected'" class="bp-group" data-testid="dm-selected">
        <div class="bp-group-head">
          <legend class="label">{{ t('blueprintEditor.action.selected') }}</legend>
          <span class="muted bp-count mono">{{ selected.length }} / {{ limits?.dm_recipients ?? '' }}</span>
        </div>
        <p v-if="!admins.length" class="muted bp-note">{{ t('blueprintEditor.action.noAdmins') }}</p>
        <label v-for="a in admins" :key="a.telegram_id" class="bp-check">
          <input
            type="checkbox"
            :checked="selected.includes(a.telegram_id)"
            :disabled="readonly || (!selected.includes(a.telegram_id) && selected.length >= (limits?.dm_recipients ?? Infinity))"
            :data-testid="`dm-admin-${a.telegram_id}`"
            @change="toggleSelected(a.telegram_id, ($event.target as HTMLInputElement).checked)"
          />
          <span>{{ adminLabel(a) }}</span>
          <code class="bp-code mono">{{ a.telegram_id }}</code>
        </label>
        <div v-for="g in goneSelected" :key="g" class="bp-check stray" :data-testid="`dm-gone-${g}`">
          <code class="mono">{{ g }}</code>
          <button v-if="!readonly" type="button" class="bp-icon-button bp-code" :aria-label="t('blueprintEditor.action.remove', { name: g })" @click="toggleSelected(g, false)">
            <AppIcon name="cross" :size="12" />
          </button>
          <span class="hint">{{ t('blueprintEditor.action.goneAdmin') }}</span>
        </div>
        <span class="hint muted">{{ t('blueprintEditor.action.selectedHint', { max: limits?.dm_recipients ?? '' }) }}</span>
        <FieldIssues :codes="issuesUnder(issues, 'config/selected')" />
      </fieldset>
      <div class="rg-field">
        <span :id="`${id}-label`" class="label">{{ t('blueprintEditor.action.text') }}</span>
        <ExprInput
          :model-value="text"
          template
          :scope="scope"
          :errors="textIssues"
          :warnings="textWarnings"
          :readonly="readonly"
          :invalid="textIssues.length > 0"
          :labelledby="`${id}-label`"
          :describedby="`${id}-hint`"
          data-testid="action-text"
          @update:model-value="(v: string) => set({ text: v })"
        />
        <span :id="`${id}-hint`" class="hint">{{ t('blueprintEditor.action.textHint') }}</span>
        <FieldIssues :codes="textIssues" :source="text" data-testid="action-text-issues" />
        <ul v-if="textWarnings.length" class="bp-warnings" data-testid="action-text-warnings">
          <li v-for="(w, i) in textWarnings" :key="i"><AppIcon name="warn" :size="12" />{{ issueText.warning(w) }}</li>
        </ul>
      </div>
      <details class="bp-notes" data-testid="action-notes">
        <summary>{{ t('blueprintEditor.action.notes') }}</summary>
        <ul>
          <li v-for="n in notes" :key="n" :data-testid="`action-note-${n}`">{{ t(`blueprintEditor.action.note.${n}`) }}</li>
        </ul>
      </details>
      <template v-if="kind === 'send_message'">
        <div class="bp-switch-row">
          <label class="rg-toggle bp-switch">
            <input
              type="checkbox"
              role="switch"
              class="rg-switch"
              :checked="!!send.mention_admins"
              :disabled="readonly"
              data-testid="send-mention-admins"
              @change="set({ mention_admins: ($event.target as HTMLInputElement).checked })"
            />
            <span>{{ t('blueprintEditor.action.mentionAdmins') }}</span>
          </label>
          <span class="hint">{{ t('blueprintEditor.action.mentionAdminsHint') }}</span>
        </div>
        <fieldset class="bp-group" data-testid="send-mentions">
          <div class="bp-group-head">
            <legend class="label">{{ t('blueprintEditor.action.mentions') }}</legend>
            <span class="muted bp-count mono">{{ mentions.length }} / {{ limits?.mentions ?? '' }}</span>
          </div>
          <p v-if="!admins.length" class="muted bp-note">{{ t('blueprintEditor.action.noAdmins') }}</p>
          <label v-for="a in admins" :key="a.telegram_id" class="bp-check">
            <input
              type="checkbox"
              :checked="mentionIds.has(a.telegram_id)"
              :disabled="readonly || (!mentionIds.has(a.telegram_id) && mentions.length >= (limits?.mentions ?? Infinity))"
              :data-testid="`send-admin-${a.telegram_id}`"
              @change="toggleMention(a.telegram_id, ($event.target as HTMLInputElement).checked)"
            />
            <span>{{ adminLabel(a) }}</span>
            <code class="bp-code mono">{{ a.telegram_id }}</code>
          </label>
          <div v-for="m in goneMentions" :key="`id-${m.id}`" class="bp-check stray" :data-testid="`send-gone-${m.id}`">
            <code class="mono">{{ m.id }}</code>
            <button v-if="!readonly" type="button" class="bp-icon-button bp-code" :aria-label="t('blueprintEditor.action.remove', { name: m.id })" @click="removeMention(m)">
              <AppIcon name="cross" :size="12" />
            </button>
            <span class="hint">{{ t('blueprintEditor.action.goneAdmin') }}</span>
          </div>
          <ul v-if="usernames.length" class="bp-chips">
            <li v-for="m in usernames" :key="`u-${m.username}`" class="bp-chip mono" :data-testid="`send-username-${m.username}`">
              @{{ m.username }}
              <button v-if="!readonly" type="button" class="bp-icon-button" :aria-label="t('blueprintEditor.action.remove', { name: `@${m.username}` })" @click="removeMention(m)">
                <AppIcon name="cross" :size="11" />
              </button>
            </li>
          </ul>
          <input
            v-if="!readonly"
            v-model="username"
            class="rg-input mono"
            :aria-label="t('blueprintEditor.action.username')"
            :placeholder="t('blueprintEditor.action.usernamePlaceholder')"
            :disabled="mentions.length >= (limits?.mentions ?? Infinity)"
            spellcheck="false"
            autocapitalize="off"
            autocomplete="off"
            data-testid="send-username"
            @keydown.enter.prevent="addUsername"
          />
          <span class="hint muted">{{ t('blueprintEditor.action.mentionsHint', { max: limits?.mentions ?? '' }) }}</span>
          <FieldIssues :codes="issuesUnder(issues, 'config/mentions')" />
        </fieldset>
        <label class="rg-field">
          <span class="label">{{ t('blueprintEditor.action.deleteAfter') }}</span>
          <input
            class="rg-input bp-short mono"
            type="number"
            min="0"
            :max="limits?.delete_after"
            step="1"
            :value="send.delete_after ?? 0"
            :disabled="readonly"
            :aria-invalid="fieldIssues(issues, 'config/delete_after').length > 0"
            data-testid="send-delete-after"
            @input="setDeleteAfter(($event.target as HTMLInputElement).value)"
          />
          <span class="hint">{{ t('blueprintEditor.action.deleteAfterHint', { max: limits?.delete_after ?? '' }) }}</span>
          <FieldIssues :codes="fieldIssues(issues, 'config/delete_after')" />
        </label>
      </template>
      <FieldIssues :codes="otherIssues.filter((i) => !/^config\/(to|selected|mentions|delete_after)(\/|$)/.test(i.path))" />
    </template>
    <FieldIssues v-else :codes="issuesUnder(issues, 'config').map((i) => i.code)" />
  </div>
</template>

<style scoped>
.bp-mute {
  margin: 0;
  padding: 0;
  border: 0;
}
.bp-mute .rg-seg {
  flex-wrap: wrap;
  justify-self: start;
}
.bp-mute .rg-seg button:disabled {
  cursor: default;
}
.bp-notes {
  color: var(--soft);
  font-size: 11px;
}
.bp-notes summary {
  color: var(--muted);
  cursor: pointer;
}
.bp-notes ul {
  display: grid;
  gap: 4px;
  margin: 6px 0 0;
  padding-left: 16px;
}
.bp-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.bp-chip {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 3px 1px 7px;
  border: 1px solid var(--edge);
  border-radius: 4px;
  background: var(--surface-2);
  color: var(--ink);
  font-size: 11px;
}
</style>
