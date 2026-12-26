<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { QuotaDraft, QuotaErrors } from '../../llmUpstreams'
import QuotaLimitInputs from './QuotaLimitInputs.vue'

defineProps<{ errors?: QuotaErrors | null }>()
const draft = defineModel<QuotaDraft>({ required: true })

const { t } = useI18n()

function setLimited(limited: boolean) {
  draft.value = { ...draft.value, limited }
}
</script>

<template>
  <fieldset
    class="rg-fieldset"
    data-testid="quota-fields"
  >
    <legend>
      <label class="quota-switch">
        <input
          type="checkbox"
          role="switch"
          class="rg-switch"
          :checked="draft.limited"
          data-testid="quota-mode"
          @change="setLimited(($event.target as HTMLInputElement).checked)"
        >
        <span>{{ t('llmUpstreams.quota.legend') }}</span>
        <small
          v-if="!draft.limited"
          class="quota-off"
        >{{ t('llmUpstreams.quota.unlimited') }}</small>
      </label>
    </legend>
    <template v-if="draft.limited">
      <p class="rg-fieldset-desc">
        {{ t('llmUpstreams.quota.desc') }}
      </p>
      <QuotaLimitInputs
        v-model="draft"
        :errors="errors"
        prefix="quota"
        scope="default"
      />
    </template>
  </fieldset>
</template>

<style scoped>
.quota-switch {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
}
.quota-off {
  color: var(--muted);
  font-size: 11px;
  font-weight: 500;
}
</style>
