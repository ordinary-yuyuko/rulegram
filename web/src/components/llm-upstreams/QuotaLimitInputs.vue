<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import SegControl from '../SegControl.vue'
import { QUOTA_PERIODS, QUOTA_UNITS, TOKEN_FIELDS, type QuotaDraft, type QuotaErrors, type QuotaScope } from '../../llmUpstreams'

const props = defineProps<{ errors?: QuotaErrors | null; prefix: string; scope: QuotaScope }>()
const draft = defineModel<QuotaDraft>({ required: true })

const { t } = useI18n()

function set<K extends keyof QuotaDraft>(field: K, value: QuotaDraft[K]) {
  draft.value = { ...draft.value, [field]: value }
}

const id = (s: string) => `${props.prefix}-${s}`
</script>

<template>
  <div class="quota-limits">
    <div class="seg-row">
      <div class="rg-field">
        <span
          :id="id('unit-label')"
          class="label"
        >{{ t('llmUpstreams.quota.unit') }}</span>
        <SegControl
          :model-value="draft.unit"
          class="pick-seg"
          :options="QUOTA_UNITS.map((u) => ({ value: u, label: t(`llmUpstreams.quota.units.${u}`), testid: id(`unit-${u}`) }))"
          :aria-labelledby="id('unit-label')"
          :data-testid="id('unit')"
          @update:model-value="(u) => set('unit', u)"
        />
        <span
          v-if="errors?.unit"
          class="error"
        >{{ errors.unit }}</span>
      </div>
      <div class="rg-field">
        <span
          :id="id('period-label')"
          class="label"
        >{{ t('llmUpstreams.quota.period') }}</span>
        <SegControl
          :model-value="draft.period"
          class="pick-seg"
          :options="QUOTA_PERIODS.map((p) => ({ value: p, label: t(`llmUpstreams.quota.per.${p}`), testid: id(`period-${p}`) }))"
          :aria-labelledby="id('period-label')"
          :data-testid="id('period')"
          @update:model-value="(p) => set('period', p)"
        />
        <span
          v-if="errors?.period"
          class="error"
        >{{ errors.period }}</span>
      </div>
    </div>

    <label
      v-if="draft.unit === 'calls'"
      class="rg-field calls-field"
    >
      <span class="label">{{ t('llmUpstreams.quota.limit') }}</span>
      <input
        :value="draft.limit"
        class="rg-input mono"
        type="text"
        inputmode="numeric"
        autocomplete="off"
        spellcheck="false"
        :aria-invalid="!!errors?.limit"
        :data-testid="id('limit')"
        @input="set('limit', ($event.target as HTMLInputElement).value)"
      >
      <span
        v-if="errors?.limit"
        class="error"
        :data-testid="id('limit-error')"
      >{{ errors.limit }}</span>
      <span
        v-else-if="scope === 'default' && draft.limit.trim() === '0'"
        class="hint"
        :data-testid="id('limit-zero')"
      >{{ t('llmUpstreams.quota.zeroHint') }}</span>
    </label>

    <template v-else>
      <div class="token-row">
        <label
          v-for="f in TOKEN_FIELDS"
          :key="f"
          class="rg-field"
        >
          <span class="label">{{ t(`llmUpstreams.quota.tokenLabels.${f}`) }}</span>
          <input
            :value="draft[f]"
            class="rg-input mono"
            type="text"
            inputmode="numeric"
            autocomplete="off"
            spellcheck="false"
            :aria-invalid="!!errors?.[f] || !!errors?.all"
            :data-testid="id(f)"
            @input="set(f, ($event.target as HTMLInputElement).value)"
          >
          <span
            v-if="errors?.[f]"
            class="error"
            :data-testid="id(`${f}-error`)"
          >{{ errors[f] }}</span>
        </label>
      </div>
      <span
        v-if="errors?.all"
        class="error"
        role="alert"
        :data-testid="id('all-error')"
      >{{ errors.all }}</span>
      <span
        class="hint"
        :data-testid="id('token-hint')"
      >{{ t(`llmUpstreams.quota.tokenHint.${scope}`) }}</span>
    </template>
  </div>
</template>

<style scoped>
.quota-limits {
  display: grid;
  gap: 10px;
  animation: enter 0.15s ease-out;
}
.seg-row {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 18px;
}
.pick-seg {
  display: inline-grid;
  grid-auto-columns: 1fr;
  grid-auto-flow: column;
  align-self: start;
}
.pick-seg button {
  position: relative;
  padding: 2px 14px;
}
.pick-seg button + button::before {
  position: absolute;
  top: 6px;
  bottom: 6px;
  left: -1px;
  width: 1px;
  background: var(--edge);
  content: '';
}
.pick-seg button[aria-pressed='true']::before,
.pick-seg button[aria-pressed='true'] + button::before {
  opacity: 0;
}
.calls-field {
  max-width: 220px;
}
.token-row {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}
.quota-limits > .hint {
  color: var(--muted);
  font-size: 11px;
}
.quota-limits > .error {
  color: var(--red);
  font-size: 11px;
}
@keyframes enter {
  from {
    opacity: 0;
    transform: translateY(-3px);
  }
}
@media (prefers-reduced-motion: reduce) {
  .quota-limits {
    animation: none;
  }
}
@media (max-width: 650px) {
  .token-row {
    grid-template-columns: 1fr;
  }
}
</style>
