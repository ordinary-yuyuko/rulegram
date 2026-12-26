<script setup lang="ts" generic="T extends string | number">
import { computed } from 'vue'

export interface SegOption<V> {
  value: V
  label: string
  disabled?: boolean
  note?: string
  testid?: string
}

const props = withDefaults(
  defineProps<{
    modelValue: T
    options: SegOption<T>[]
    ariaLabel?: string
    ariaLabelledby?: string
    ariaDescribedby?: string
    disabled?: boolean
    size?: 'small' | 'medium'
  }>(),
  { ariaLabel: undefined, ariaLabelledby: undefined, ariaDescribedby: undefined, disabled: false, size: 'medium' },
)
const emit = defineEmits<{ 'update:modelValue': [value: T] }>()

const buttons: HTMLButtonElement[] = []

const usable = (i: number) => !props.disabled && !props.options[i].disabled
const focusIndex = computed(() => {
  const at = props.options.findIndex((o, i) => o.value === props.modelValue && usable(i))
  if (at >= 0) return at
  const first = props.options.findIndex((_, i) => usable(i))
  return first >= 0 ? first : 0
})

function pick(i: number) {
  if (!usable(i)) return
  if (props.options[i].value !== props.modelValue) emit('update:modelValue', props.options[i].value)
  buttons[i]?.focus()
}

function step(from: number, delta: 1 | -1): number {
  const n = props.options.length
  for (let k = 1; k <= n; k++) {
    const i = (((from + delta * k) % n) + n) % n
    if (usable(i)) return i
  }
  return -1
}

function onKey(e: KeyboardEvent, i: number) {
  const n = props.options.length
  let to: number
  if (e.key === 'ArrowRight' || e.key === 'ArrowDown') to = step(i, 1)
  else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') to = step(i, -1)
  else if (e.key === 'Home') to = step(n - 1, 1)
  else if (e.key === 'End') to = step(0, -1)
  else return
  e.preventDefault()
  if (to >= 0) pick(to)
}
</script>

<template>
  <div
    class="rg-seg"
    :class="{ small: size === 'small' }"
    role="radiogroup"
    :aria-label="ariaLabel"
    :aria-labelledby="ariaLabelledby"
    :aria-describedby="ariaDescribedby || undefined"
    :aria-disabled="disabled || undefined"
  >
    <button
      v-for="(o, i) in options"
      :key="String(o.value)"
      :ref="(el) => (buttons[i] = el as HTMLButtonElement)"
      type="button"
      role="radio"
      :aria-checked="o.value === modelValue"
      :tabindex="i === focusIndex ? 0 : -1"
      :disabled="disabled || o.disabled"
      :data-testid="o.testid"
      @click="pick(i)"
      @keydown="onKey($event, i)"
    >
      <slot
        name="option"
        :option="o"
        :checked="o.value === modelValue"
      >
        <!-- eslint-disable vue/no-useless-mustaches -- a literal space here would be dropped by whitespace condensing -->
        {{ o.label }}<template v-if="o.note">
          {{ ' ' }}<small class="rg-seg-note">{{ o.note }}</small>
        </template>
        <!-- eslint-enable vue/no-useless-mustaches -->
      </slot>
    </button>
  </div>
</template>
