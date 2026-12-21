<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { QUOTA_PERIODS, QUOTA_UNITS, type QuotaDraft, type QuotaErrors } from '../../llmUpstreams'

defineProps<{ errors?: QuotaErrors | null }>()
const draft = defineModel<QuotaDraft>({ required: true })

const { t } = useI18n()

function set<K extends keyof QuotaDraft>(field: K, value: QuotaDraft[K]) {
  draft.value = { ...draft.value, [field]: value }
}
</script>

<template>
  <fieldset class="rg-fieldset" data-testid="quota-fields">
    <legend>{{ t('llmUpstreams.quota.legend') }}</legend>
    <p class="rg-fieldset-desc">{{ t('llmUpstreams.quota.desc') }}</p>
    <div class="rg-field">
      <span class="label" id="quota-mode-label">{{ t('llmUpstreams.quota.perGroup') }}</span>
      <div class="rg-seg quota-seg" role="group" aria-labelledby="quota-mode-label">
        <button type="button" :aria-pressed="!draft.limited" data-testid="quota-mode-unlimited" @click="set('limited', false)">
          {{ t('llmUpstreams.quota.unlimited') }}
        </button>
        <button type="button" :aria-pressed="draft.limited" data-testid="quota-mode-limited" @click="set('limited', true)">
          {{ t('llmUpstreams.quota.limited') }}
        </button>
      </div>
    </div>
    <div v-if="draft.limited" class="rg-fieldset-grid quota-grid">
      <label class="rg-field">
        <span class="label">{{ t('llmUpstreams.quota.limit') }}</span>
        <input
          :value="draft.limit"
          class="rg-input mono"
          type="text"
          inputmode="numeric"
          autocomplete="off"
          spellcheck="false"
          :aria-invalid="!!errors?.limit"
          data-testid="quota-limit"
          @input="set('limit', ($event.target as HTMLInputElement).value)"
        />
        <span v-if="errors?.limit" class="error" data-testid="quota-limit-error">{{ errors.limit }}</span>
        <span v-else-if="draft.limit.trim() === '0'" class="hint" data-testid="quota-limit-zero">{{ t('llmUpstreams.quota.zeroHint') }}</span>
      </label>
      <label class="rg-field">
        <span class="label">{{ t('llmUpstreams.quota.unit') }}</span>
        <select
          :value="draft.unit"
          class="rg-input"
          :aria-invalid="!!errors?.unit"
          data-testid="quota-unit"
          @change="set('unit', ($event.target as HTMLSelectElement).value as QuotaDraft['unit'])"
        >
          <option v-for="u in QUOTA_UNITS" :key="u" :value="u">{{ t(`llmUpstreams.quota.units.${u}`) }}</option>
        </select>
        <span v-if="errors?.unit" class="error">{{ errors.unit }}</span>
      </label>
      <label class="rg-field">
        <span class="label">{{ t('llmUpstreams.quota.period') }}</span>
        <select
          :value="draft.period"
          class="rg-input"
          :aria-invalid="!!errors?.period"
          data-testid="quota-period"
          @change="set('period', ($event.target as HTMLSelectElement).value as QuotaDraft['period'])"
        >
          <option v-for="p in QUOTA_PERIODS" :key="p" :value="p">{{ t(`llmUpstreams.quota.per.${p}`) }}</option>
        </select>
        <span v-if="errors?.period" class="error">{{ errors.period }}</span>
      </label>
    </div>
  </fieldset>
</template>

<style scoped>
.quota-seg {
  align-self: start;
}
.quota-grid {
  animation: enter 0.15s ease-out;
}
@keyframes enter {
  from {
    opacity: 0;
    transform: translateY(-3px);
  }
}
@media (prefers-reduced-motion: reduce) {
  .quota-grid {
    animation: none;
  }
}
</style>
