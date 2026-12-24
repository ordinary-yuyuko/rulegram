<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NSpin } from 'naive-ui'
import type { ServiceBotCandidate, ServiceBotCurrent } from '../../api/gen/types.gen'
import AppIcon from '../AppIcon.vue'

type Bot = Pick<ServiceBotCandidate, 'kind' | 'bot_id' | 'username' | 'name'>

const props = defineProps<{
  candidates: ServiceBotCandidate[]
  current?: ServiceBotCurrent
  value: string
  implicit: boolean
  disabled: boolean
  busy: boolean
  labelId: string
}>()
const emit = defineEmits<{ choose: [key: string] }>()

const { t, te } = useI18n()
const id = useId()
const root = ref<HTMLElement | null>(null)
const trigger = ref<HTMLButtonElement | null>(null)
const list = ref<HTMLElement | null>(null)
const open = ref(false)
const active = ref(-1)

function keyOf(b: Pick<Bot, 'kind' | 'bot_id'>) {
  return b.kind === 'instance' ? 'instance' : `user:${b.bot_id}`
}

function labelOf(b: Bot) {
  if (b.kind === 'instance') return t('serviceBot.instanceBot')
  return b.name || (b.username ? `@${b.username}` : String(b.bot_id))
}

function handleOf(b: Bot) {
  if (!b.username) return null
  if (b.kind === 'user' && !b.name) return null
  return `@${b.username}`
}

function initialOf(b: Bot) {
  const source = b.kind === 'instance' ? b.username || 'R' : b.name || b.username || '?'
  return Array.from(source)[0]?.toUpperCase() ?? '?'
}

function reasonText(why: string | null | undefined) {
  if (why && te(`serviceBot.reason.${why}`)) return t(`serviceBot.reason.${why}`)
  return t('common.unknown')
}

const optionId = (i: number) => `${id}-opt-${i}`
const selected = computed<Bot | null>(() => {
  if (props.current && keyOf(props.current) === props.value) return props.current
  return props.candidates.find((c) => keyOf(c) === props.value) ?? null
})
const instanceUsername = computed(() => props.candidates.find((c) => c.kind === 'instance')?.username ?? null)
const shownCurrent = computed(() => (props.current && keyOf(props.current) === props.value ? props.current : null))
const presence = computed(() => {
  const s = shownCurrent.value?.status
  if (s === 'present') return { text: t('serviceBot.present'), tone: 'tone-good' }
  if (s === 'left') return { text: t('serviceBot.left'), tone: 'tone-warning' }
  return shownCurrent.value ? { text: t('serviceBot.statusUnknown'), tone: '' } : null
})

function onOutside(e: PointerEvent) {
  if (root.value && !root.value.contains(e.target as Node)) close(false)
}

async function show() {
  if (props.disabled || open.value) return
  open.value = true
  const at = props.candidates.findIndex((c) => keyOf(c) === props.value)
  active.value = at >= 0 ? at : 0
  document.addEventListener('pointerdown', onOutside)
  await nextTick()
  list.value?.focus()
  scrollActive()
}

function close(refocus: boolean) {
  if (!open.value) return
  open.value = false
  document.removeEventListener('pointerdown', onOutside)
  if (refocus) trigger.value?.focus()
}

function scrollActive() {
  const el = list.value?.children[active.value] as HTMLElement | undefined
  el?.scrollIntoView?.({ block: 'nearest' })
}

function pick(i: number) {
  const c = props.candidates[i]
  if (!c || !c.selectable) return
  close(true)
  if (keyOf(c) !== props.value) emit('choose', keyOf(c))
}

function move(to: number) {
  const n = props.candidates.length
  if (!n) return
  active.value = Math.max(0, Math.min(n - 1, to))
  void nextTick(scrollActive)
}

function onTriggerKey(e: KeyboardEvent) {
  if (['ArrowDown', 'ArrowUp', 'Enter', ' '].includes(e.key)) {
    e.preventDefault()
    void show()
  }
}

function onListKey(e: KeyboardEvent) {
  const n = props.candidates.length
  switch (e.key) {
    case 'ArrowDown':
      e.preventDefault()
      move(active.value + 1)
      break
    case 'ArrowUp':
      e.preventDefault()
      move(active.value - 1)
      break
    case 'Home':
      e.preventDefault()
      move(0)
      break
    case 'End':
      e.preventDefault()
      move(n - 1)
      break
    case 'Enter':
    case ' ':
      e.preventDefault()
      pick(active.value)
      break
    case 'Escape':
      e.preventDefault()
      close(true)
      break
    case 'Tab':
      close(false)
      break
  }
}

watch(
  () => props.disabled,
  (d) => {
    if (d) close(false)
  },
)

onBeforeUnmount(() => document.removeEventListener('pointerdown', onOutside))
</script>

<template>
  <div ref="root" class="sbp" :class="{ open }">
    <button
      ref="trigger"
      type="button"
      class="sbp-trigger"
      role="combobox"
      aria-haspopup="listbox"
      :aria-expanded="open"
      :aria-controls="`${id}-list`"
      :aria-labelledby="labelId"
      :aria-busy="busy"
      :disabled="disabled"
      :data-value="value"
      data-testid="service-bot-select"
      @click="open ? close(false) : show()"
      @keydown="onTriggerKey"
    >
      <span class="sbp-row" data-testid="service-bot-current">
        <template v-if="selected">
          <span class="rg-avatar" :class="selected.kind === 'instance' ? 'is-instance' : ''" aria-hidden="true">{{ initialOf(selected) }}</span>
          <span class="sbp-who">
            <span class="sbp-line">
              <b>{{ labelOf(selected) }}</b>
              <span v-if="handleOf(selected)" class="mono sbp-handle">{{ handleOf(selected) }}</span>
              <span v-if="selected.bot_id !== null" class="mono sbp-id-sm">{{ selected.bot_id }}</span>
            </span>
            <span class="sbp-meta">
              <span class="badge compact" :class="selected.kind === 'instance' ? 'tone-accent' : ''">{{
                t(selected.kind === 'instance' ? 'serviceBot.kindInstance' : 'serviceBot.kindUser')
              }}</span>
              <span v-if="presence" class="badge compact" :class="presence.tone" data-testid="service-bot-current-status"><i class="dot" />{{ presence.text }}</span>
              <span v-if="shownCurrent?.is_admin === true" class="badge compact tone-good">{{ t('serviceBot.isAdmin') }}</span>
              <span v-else-if="shownCurrent?.is_admin === false" class="badge compact tone-warning">{{ t('serviceBot.notAdmin') }}</span>
              <span v-if="shownCurrent?.reads_all_messages === false" class="badge compact tone-warning">{{ t('serviceBot.privacyOn') }}</span>
              <span v-if="shownCurrent?.owner" class="sbp-owner" data-testid="service-bot-registrant">{{
                t('serviceBot.registrant', { name: shownCurrent.owner.display_name || shownCurrent.owner.telegram_id })
              }}</span>
            </span>
          </span>
          <span v-if="selected.bot_id !== null" class="mono sbp-id">{{ selected.bot_id }}</span>
        </template>
        <template v-else-if="implicit">
          <span class="rg-avatar is-instance" aria-hidden="true">{{ initialOf({ kind: 'instance', bot_id: null, username: instanceUsername, name: null }) }}</span>
          <span class="sbp-who">
            <span class="sbp-line"><b>{{ t('serviceBot.instanceBot') }}</b><span class="badge compact">{{ t('serviceBot.implicitTag') }}</span></span>
            <span class="sbp-meta"><span class="sbp-owner">{{ t('serviceBot.implicitOption') }}</span></span>
          </span>
        </template>
        <template v-else>
          <span class="rg-avatar sbp-empty" aria-hidden="true"><AppIcon name="plus" :size="13" /></span>
          <span class="sbp-who">
            <span class="sbp-line"><b class="muted">{{ t('serviceBot.placeholder') }}</b></span>
            <span class="sbp-meta"><span class="sbp-owner">{{ disabled ? t('serviceBot.pickReadonly') : t('serviceBot.pickHint') }}</span></span>
          </span>
        </template>
      </span>
      <NSpin v-if="busy" size="small" class="sbp-spin" />
      <AppIcon v-else-if="disabled" name="lock" :size="14" class="sbp-caret" />
      <AppIcon v-else name="down" :size="15" class="sbp-caret" />
    </button>

    <div v-show="open" class="sbp-pop">
      <ul
        :id="`${id}-list`"
        ref="list"
        class="sbp-list"
        role="listbox"
        tabindex="-1"
        :aria-labelledby="labelId"
        :aria-activedescendant="active >= 0 ? optionId(active) : undefined"
        @keydown="onListKey"
      >
        <li
          v-for="(c, i) in candidates"
          :id="optionId(i)"
          :key="keyOf(c)"
          role="option"
          class="sbp-option"
          :class="{ active: i === active, off: !c.selectable }"
          :aria-selected="keyOf(c) === value"
          :aria-disabled="!c.selectable"
          :data-testid="`service-bot-option-${keyOf(c)}`"
          @pointermove="active = i"
          @click="pick(i)"
        >
          <span class="rg-avatar" :class="c.kind === 'instance' ? 'is-instance' : ''" aria-hidden="true">{{ initialOf(c) }}</span>
          <span class="sbp-who">
            <span class="sbp-line">
              <b>{{ labelOf(c) }}</b>
              <span v-if="handleOf(c)" class="mono sbp-handle">{{ handleOf(c) }}</span>
              <span v-if="c.bot_id !== null" class="mono sbp-id-sm">{{ c.bot_id }}</span>
            </span>
            <span v-if="!c.selectable" class="sbp-why"><AppIcon name="lock" :size="11" />{{ reasonText(c.why) }}</span>
          </span>
          <span class="mono sbp-id">{{ c.bot_id ?? '' }}</span>
          <span class="badge compact" :class="c.kind === 'instance' ? 'tone-accent' : ''">{{
            t(c.kind === 'instance' ? 'serviceBot.kindInstance' : 'serviceBot.kindUser')
          }}</span>
          <AppIcon v-if="keyOf(c) === value" name="check" :size="14" class="sbp-check" />
          <span v-else class="sbp-check" />
        </li>
      </ul>
      <p class="sbp-foot"><AppIcon name="lines" :size="12" />{{ t('serviceBot.pickFoot') }}</p>
    </div>
  </div>
</template>

<style scoped>
.sbp {
  position: relative;
  min-width: 0;
}
.sbp-trigger {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  min-height: 52px;
  padding: 9px 12px 9px 10px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--bg);
  color: var(--ink);
  font: inherit;
  text-align: left;
  cursor: pointer;
  transition:
    border-color 0.16s,
    background-color 0.16s;
}
.sbp-trigger:hover:not(:disabled) {
  border-color: color-mix(in srgb, var(--accent) 45%, var(--edge));
}
.sbp-trigger:focus-visible,
.sbp.open .sbp-trigger {
  border-color: var(--accent);
  outline: 1px solid var(--accent);
}
.sbp-trigger:disabled {
  cursor: default;
  background: color-mix(in srgb, var(--surface-2) 55%, var(--surface));
}
.sbp-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex: 1;
  min-width: 0;
}
.rg-avatar {
  width: 32px;
  height: 32px;
  font-size: 12px;
}
.rg-avatar.is-instance {
  --avatar: var(--accent);
}
.sbp-empty {
  --avatar: var(--muted);
  border-style: dashed;
  background: transparent;
}
.sbp-who {
  display: grid;
  gap: 4px;
  flex: 1;
  min-width: 0;
}
.sbp-line {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 3px 8px;
  min-width: 0;
  font-size: 13px;
}
.sbp-line b {
  color: var(--ink);
  font-weight: 600;
  overflow-wrap: anywhere;
}
.sbp-line b.muted {
  color: var(--muted);
  font-weight: 550;
}
.sbp-handle {
  color: var(--soft);
  font-size: 11px;
}
.sbp-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  min-width: 0;
}
.sbp-owner {
  color: var(--muted);
  font-size: 11px;
}
.sbp-id {
  flex: none;
  min-width: 72px;
  color: var(--soft);
  font-size: 11.5px;
  text-align: right;
}
.sbp-id-sm {
  display: none;
  color: var(--muted);
  font-size: 10.5px;
}
.sbp-caret {
  flex: none;
  color: var(--muted);
  transition: transform 0.16s;
}
.sbp.open .sbp-caret {
  transform: rotate(180deg);
  color: var(--accent);
}
.sbp-spin {
  flex: none;
}
.sbp-pop {
  position: absolute;
  z-index: 20;
  top: calc(100% + 6px);
  left: 0;
  right: 0;
  overflow: hidden;
  border: 1px solid var(--edge-strong);
  border-radius: 8px;
  background: var(--surface);
  box-shadow: var(--shadow);
  animation: sbp-in 0.14s ease-out;
}
.sbp-list {
  max-height: min(340px, 60vh);
  margin: 0;
  padding: 4px;
  overflow-y: auto;
  list-style: none;
  outline: none;
}
.sbp-option {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto auto 14px;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 5px;
  cursor: pointer;
}
.sbp-option + .sbp-option {
  margin-top: 2px;
}
.sbp-option .rg-avatar {
  width: 26px;
  height: 26px;
  font-size: 11px;
}
.sbp-option.active {
  background: color-mix(in srgb, var(--accent) 9%, var(--surface));
}
.sbp-list:focus-visible .sbp-option.active {
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent) 45%, var(--edge));
}
.sbp-option[aria-selected='true'] .sbp-line b {
  color: var(--accent);
}
.sbp-option.off {
  cursor: not-allowed;
}
.sbp-option.off.active {
  background: var(--surface-2);
}
.sbp-option.off .rg-avatar,
.sbp-option.off .sbp-line,
.sbp-option.off .sbp-id,
.sbp-option.off .badge {
  opacity: 0.55;
}
.sbp-option .sbp-id {
  min-width: 0;
}
.sbp-why {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--warning);
  font-size: 11px;
}
.sbp-check {
  color: var(--accent);
}
.sbp-foot {
  display: flex;
  align-items: center;
  gap: 7px;
  margin: 0;
  padding: 8px 14px;
  border-top: 1px solid var(--edge);
  background: var(--surface-2);
  color: var(--muted);
  font-size: 11px;
}
@keyframes sbp-in {
  from {
    opacity: 0;
    transform: translateY(-4px);
  }
}
@media (prefers-reduced-motion: reduce) {
  .sbp-pop {
    animation: none;
  }
  .sbp-caret {
    transition: none;
  }
}
@media (max-width: 650px) {
  .sbp-trigger > .sbp-row > .sbp-id {
    display: none;
  }
  .sbp-option {
    grid-template-columns: auto minmax(0, 1fr) auto 14px;
  }
  .sbp-option .sbp-id {
    display: none;
  }
  .sbp-id-sm {
    display: inline;
  }
}
</style>
