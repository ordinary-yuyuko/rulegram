<script setup lang="ts">
import { computed, h, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NDynamicTags } from 'naive-ui'
import AppIcon from './AppIcon.vue'

const props = withDefaults(
  defineProps<{
    value: string[]
    max: number
    maxLength: number
    disabled?: boolean
    trim?: boolean
    normalize?: (raw: string) => string
    isDuplicate?: (value: string, existing: string[]) => boolean
    invalid?: boolean
    label?: string
    describedby?: string
    testid?: string
  }>(),
  { testid: 'labels' },
)
const emit = defineEmits<{ update: [value: string[]]; problem: [message: string | null] }>()
const { t } = useI18n()

const draft = ref('')
const focused = new WeakSet<Element>()
const full = computed(() => props.value.length >= props.max)
const errorId = computed(() => `${props.testid}-error`)

const CONTROL = /\p{Cc}/u
const EDGE_SPACE = /^\s|\s$/u

function cleaned(raw: string) {
  const v = props.trim ? raw.trim() : raw
  return props.normalize ? props.normalize(v) : v
}

function taken(v: string) {
  return props.isDuplicate ? props.isDuplicate(v, props.value) : props.value.includes(v)
}

const problem = computed(() => {
  const v = cleaned(draft.value)
  if (v === '') return null
  if (full.value) return t('common.labels.full', { n: props.max })
  if (CONTROL.test(v)) return t('common.labels.control')
  if (EDGE_SPACE.test(v)) return t('common.labels.edgeSpace')
  if (Array.from(v).length > props.maxLength) return t('common.labels.tooLong', { n: props.maxLength })
  if (taken(v)) return t('common.labels.duplicate', { label: v })
  return null
})

watch(problem, (p) => { emit('problem', p); })

function focusOnce(el: unknown) {
  if (!(el instanceof HTMLInputElement) || focused.has(el)) return
  focused.add(el)
  el.focus()
}

function confirm(e: KeyboardEvent, submit: (v: string) => void) {
  if (e.isComposing) return
  const v = cleaned(draft.value)
  if (v === '' || problem.value) return
  draft.value = ''
  submit(v)
}

function cancel(deactivate: () => void) {
  draft.value = ''
  deactivate()
}

function leave(submit: (v: string) => void, deactivate: () => void) {
  const v = cleaned(draft.value)
  if (problem.value) return
  draft.value = ''
  if (v === '') deactivate()
  else submit(v)
}

function remove(index: number) {
  emit(
    'update',
    props.value.filter((_, i) => i !== index),
  )
}

function renderTag(tag: string, index: number) {
  return h('span', { class: 'lbl-tag', 'data-testid': `${props.testid}-tag-${index}` }, [
    h('span', { class: 'lbl-text', title: tag }, tag),
    props.disabled
      ? null
      : h(
          'button',
          {
            type: 'button',
            class: 'lbl-x',
            'aria-label': t('common.labels.remove', { label: tag }),
            'data-testid': `${props.testid}-remove-${index}`,
            onClick: () => { remove(index); },
          },
          [h(AppIcon, { name: 'cross', size: 9 })],
        ),
  ])
}
</script>

<template>
  <div class="lbl-wrap">
    <div
      class="lbl"
      :class="{ 'is-invalid': invalid || !!problem, 'is-disabled': disabled }"
      role="group"
      :aria-label="label"
      :data-testid="testid"
    >
      <NDynamicTags
        :value="value"
        :max="max"
        :disabled="disabled"
        :render-tag="renderTag"
        @update:value="(v: string[]) => emit('update', v)"
      >
        <template #input="{ submit, deactivate }">
          <input
            :ref="focusOnce"
            v-model="draft"
            class="lbl-input"
            :aria-label="t('common.labels.add')"
            :aria-invalid="!!problem"
            :aria-describedby="problem ? errorId : describedby"
            :placeholder="t('common.labels.placeholder')"
            autocomplete="off"
            spellcheck="false"
            :data-testid="`${testid}-input`"
            @keydown.enter.prevent="confirm($event, submit)"
            @keydown.esc.stop.prevent="cancel(deactivate)"
            @blur="leave(submit, deactivate)"
          >
        </template>
        <template #trigger="{ activate, disabled: off }">
          <button
            v-if="!disabled"
            type="button"
            class="lbl-add"
            :disabled="off"
            :title="full ? t('common.labels.full', { n: max }) : undefined"
            :data-testid="`${testid}-add`"
            @click="activate"
          >
            <AppIcon
              name="plus"
              :size="11"
            />{{ full ? t('common.labels.fullShort') : t('common.labels.add') }}
          </button>
        </template>
      </NDynamicTags>
      <span
        v-if="!disabled"
        class="lbl-count mono"
        :class="{ 'is-full': full }"
        aria-hidden="true"
      >{{ value.length }}/{{ max }}</span>
    </div>
    <p
      v-if="problem"
      :id="errorId"
      class="error lbl-problem"
      role="alert"
      :data-testid="`${testid}-problem`"
    >
      {{ problem }}
    </p>
  </div>
</template>

<style scoped>
.lbl-wrap {
  display: grid;
  gap: 4px;
  min-width: 0;
}
.lbl {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: 8px;
  min-height: 32px;
  padding: 4px 6px 4px 5px;
  border: 1px solid var(--edge);
  border-radius: 5px;
  background: var(--bg);
  transition: border-color 0.16s;
}
.lbl:focus-within {
  border-color: var(--accent);
  outline: 1px solid var(--accent);
}
.lbl.is-invalid {
  border-color: color-mix(in srgb, var(--red) 60%, var(--edge));
}
.lbl.is-invalid:focus-within {
  outline-color: color-mix(in srgb, var(--red) 60%, var(--edge));
}
.lbl.is-disabled {
  background: var(--surface-2);
}
.lbl :deep(.n-dynamic-tags) {
  flex: 1;
  min-width: 0;
}
.lbl :deep(.lbl-tag) {
  --tone: var(--accent);
  display: inline-flex;
  align-items: center;
  gap: 2px;
  max-width: 220px;
  height: 22px;
  padding: 0 2px 0 7px;
  border: 1px solid color-mix(in srgb, var(--tone) 30%, var(--edge));
  border-radius: 4px;
  background: color-mix(in srgb, var(--tone) 10%, var(--surface));
  color: var(--tone);
  font-size: 11px;
  font-weight: 550;
  line-height: 1.35;
}
.lbl.is-disabled :deep(.lbl-tag) {
  padding-right: 7px;
}
.lbl :deep(.lbl-text) {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: pre;
}
.lbl :deep(.lbl-x) {
  display: grid;
  flex: none;
  place-items: center;
  width: 16px;
  height: 16px;
  padding: 0;
  border: 0;
  border-radius: 3px;
  background: none;
  color: inherit;
  opacity: 0.7;
  cursor: pointer;
}
.lbl :deep(.lbl-x:hover),
.lbl :deep(.lbl-x:focus-visible) {
  background: color-mix(in srgb, var(--tone) 18%, transparent);
  opacity: 1;
}
.lbl-input {
  width: 128px;
  height: 22px;
  padding: 0 6px;
  border: 1px dashed color-mix(in srgb, var(--accent) 55%, var(--edge));
  border-radius: 4px;
  background: var(--surface);
  color: var(--ink);
  font: 11px / 1.35 var(--sans);
  outline: none;
}
.lbl-input[aria-invalid='true'] {
  border-style: solid;
  border-color: var(--red);
  color: var(--red);
}
.lbl-input::placeholder {
  color: var(--muted);
}
.lbl-add {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  height: 22px;
  padding: 0 7px 0 5px;
  border: 1px dashed var(--edge-strong);
  border-radius: 4px;
  background: none;
  color: var(--soft);
  font-size: 11px;
  white-space: nowrap;
  cursor: pointer;
  transition:
    border-color 0.16s,
    color 0.16s;
}
.lbl-add:hover:not(:disabled) {
  border-color: var(--accent);
  color: var(--accent);
}
.lbl-add:disabled {
  border-style: solid;
  border-color: var(--edge);
  color: var(--muted);
  cursor: default;
}
.lbl-count {
  flex: none;
  margin-top: 4px;
  color: var(--muted);
  font-size: 10px;
  font-variant-numeric: tabular-nums;
}
.lbl-count.is-full {
  color: var(--warning);
}
.lbl-problem {
  margin: 0;
  color: var(--red);
  font-size: 11px;
}
</style>
