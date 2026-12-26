<script setup lang="ts">
import { useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { LimitDraft } from './limits'

defineProps<{ label: string; unit: string; testid: string; error?: string | null; disabled?: boolean; offLabel?: string }>()
const draft = defineModel<LimitDraft>({ required: true })

const { t } = useI18n()
const id = useId()

function set<K extends keyof LimitDraft>(key: K, value: LimitDraft[K]) {
  draft.value = { ...draft.value, [key]: value }
}
</script>

<template>
  <div class="rg-field rt-limit">
    <label
      :for="id"
      class="label"
    >{{ label }}</label>
    <span class="rt-row">
      <input
        :id="id"
        class="rg-input mono rt-num"
        inputmode="numeric"
        autocomplete="off"
        spellcheck="false"
        :value="draft.unlimited ? '' : draft.value"
        :placeholder="draft.unlimited ? (offLabel ?? t('retention.unlimited')) : undefined"
        :disabled="disabled || draft.unlimited"
        :aria-invalid="!!error"
        :aria-describedby="error || $slots.hint ? `${id}-msg` : undefined"
        :data-testid="testid"
        @input="set('value', ($event.target as HTMLInputElement).value)"
      >
      <span
        class="rt-unit"
        :class="{ off: draft.unlimited }"
      >{{ unit }}</span>
      <label class="rt-switch">
        <input
          type="checkbox"
          role="switch"
          class="rg-switch"
          :checked="draft.unlimited"
          :disabled="disabled"
          :data-testid="`${testid}-unlimited`"
          @change="set('unlimited', ($event.target as HTMLInputElement).checked)"
        >
        <span>{{ offLabel ?? t('retention.unlimited') }}</span>
      </label>
      <slot name="after" />
    </span>
    <span
      v-if="error"
      :id="`${id}-msg`"
      class="error"
      role="alert"
      :data-testid="`${testid}-error`"
    >{{ error }}</span>
    <span
      v-else-if="$slots.hint"
      :id="`${id}-msg`"
      class="rt-msg"
    ><slot name="hint" /></span>
  </div>
</template>

<style scoped>
.rt-msg {
  display: contents;
}
.rt-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.rt-num {
  width: 120px;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.rt-num:disabled {
  background: var(--surface-2);
  border-style: dashed;
  cursor: default;
}
.rt-unit {
  min-width: 30px;
  color: var(--muted);
  font-size: 12px;
}
.rt-unit.off {
  opacity: 0.5;
}
.rt-switch {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding-left: 10px;
  border-left: 1px solid var(--edge);
  color: var(--soft);
  font-size: 12px;
  cursor: pointer;
}
.rt-switch:has(input:checked) {
  color: var(--accent);
  font-weight: 600;
}
.rt-switch:has(input:disabled) {
  cursor: default;
}
</style>
