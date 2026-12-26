<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { LlmUpstreamEffective } from '../../api/gen/types.gen'
import { RETRY_FIELDS, retryPlaceholders, type RetryDraft, type RetryErrors, type RetryField } from '../../llmUpstreams'
import AppIcon from '../AppIcon.vue'

const props = defineProps<{
  effective?: LlmUpstreamEffective | null
  warnings?: readonly string[] | null
  errors?: RetryErrors | null
}>()
const draft = defineModel<RetryDraft>({ required: true })

const { t } = useI18n()

const LABEL: Record<RetryField, string> = {
  timeout_ms: 'llmUpstreams.retry.timeout',
  max_retries: 'llmUpstreams.retry.maxRetries',
  retry_backoff_ms: 'llmUpstreams.retry.backoff',
}

const placeholders = computed(() => retryPlaceholders(props.effective))
const exceeds = computed(() => props.warnings?.includes('retries_exceed_task_timeout') ?? false)

function set(field: RetryField, value: string) {
  draft.value = { ...draft.value, [field]: value }
}
</script>

<template>
  <fieldset
    class="rg-fieldset"
    data-testid="retry-fields"
  >
    <legend>{{ t('llmUpstreams.retry.legend') }}</legend>
    <p class="rg-fieldset-desc">
      {{ t('llmUpstreams.retry.desc') }}
    </p>
    <div class="rg-fieldset-grid">
      <label
        v-for="f in RETRY_FIELDS"
        :key="f"
        class="rg-field"
      >
        <span class="label">{{ t(LABEL[f]) }}</span>
        <input
          :value="draft[f]"
          class="rg-input mono"
          type="text"
          :inputmode="f === 'retry_backoff_ms' ? 'decimal' : 'numeric'"
          autocomplete="off"
          spellcheck="false"
          :placeholder="placeholders[f]"
          :aria-invalid="!!errors?.[f]"
          :data-testid="`retry-${f}`"
          @input="set(f, ($event.target as HTMLInputElement).value)"
        >
        <span
          v-if="errors?.[f]"
          class="error"
          :data-testid="`retry-${f}-error`"
        >{{ errors[f] }}</span>
        <span
          v-else-if="draft[f].trim() === ''"
          class="hint"
          :data-testid="`retry-${f}-default`"
        >{{ t('llmUpstreams.retry.useDefault') }}</span>
      </label>
    </div>
    <p
      v-if="exceeds"
      class="rg-fieldset-warn"
      role="status"
      data-testid="retry-warning"
    >
      <AppIcon
        name="warn"
        :size="12"
      />{{ t('llmUpstreams.retry.exceeds') }}
    </p>
  </fieldset>
</template>

