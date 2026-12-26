<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { LIMIT_FIELDS, type LimitDraft, type LimitErrors, type LimitField } from '../../llmUpstreams'

defineProps<{ errors?: LimitErrors | null }>()
const draft = defineModel<LimitDraft>({ required: true })

const { t } = useI18n()

const LABEL: Record<LimitField, string> = {
  max_concurrency: 'llmUpstreams.limits.maxConcurrency',
  per_minute: 'llmUpstreams.limits.perMinute',
}

function set(field: LimitField, value: string) {
  draft.value = { ...draft.value, [field]: value }
}
</script>

<template>
  <fieldset
    class="rg-fieldset"
    data-testid="limits-fields"
  >
    <legend>{{ t('llmUpstreams.limits.legend') }}</legend>
    <p class="rg-fieldset-desc">
      {{ t('llmUpstreams.limits.desc') }}
    </p>
    <div class="rg-fieldset-grid">
      <label
        v-for="f in LIMIT_FIELDS"
        :key="f"
        class="rg-field"
      >
        <span class="label">{{ t(LABEL[f]) }}</span>
        <input
          :value="draft[f]"
          class="rg-input mono"
          type="text"
          inputmode="numeric"
          autocomplete="off"
          spellcheck="false"
          :placeholder="t('llmUpstreams.limits.unlimited')"
          :aria-invalid="!!errors?.[f]"
          :data-testid="`limits-${f}`"
          @input="set(f, ($event.target as HTMLInputElement).value)"
        >
        <span
          v-if="errors?.[f]"
          class="error"
          :data-testid="`limits-${f}-error`"
        >{{ errors[f] }}</span>
        <span
          v-else-if="draft[f].trim() === ''"
          class="hint"
          :data-testid="`limits-${f}-unlimited`"
        >{{ t('llmUpstreams.limits.emptyUnlimited') }}</span>
      </label>
    </div>
  </fieldset>
</template>
