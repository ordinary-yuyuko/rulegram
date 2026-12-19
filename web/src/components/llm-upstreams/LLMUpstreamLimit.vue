<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, useMessage } from 'naive-ui'
import { getLlmUpstreamSettings, setLlmUpstreamSettings } from '../../api/gen/sdk.gen'
import type { LlmUpstreamSettingsBody } from '../../api/gen/types.gen'
import { statusOf, unwrap } from '../../api/result'
import { describeError, type ErrorText } from '../../llmUpstreams'
import { dateTime } from '../../format'
import AppIcon from '../AppIcon.vue'

const emit = defineEmits<{ notFound: [] }>()

const { t } = useI18n()
const message = useMessage()

const settings = ref<LlmUpstreamSettingsBody | null>(null)
const loadFailed = ref(false)
const loading = ref(false)
const value = ref('')
const saving = ref(false)
const error = ref<ErrorText | null>(null)
const localError = ref(false)

const parsed = computed(() => (/^\d+$/.test(value.value.trim()) ? Number(value.value.trim()) : NaN))
const dirty = computed(() => settings.value !== null && parsed.value !== settings.value.group_llm_upstream_limit)

async function load() {
  loading.value = true
  try {
    settings.value = unwrap(await getLlmUpstreamSettings())
    value.value = String(settings.value.group_llm_upstream_limit)
    loadFailed.value = false
  } catch (err) {
    if (statusOf(err) === 404) emit('notFound')
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

async function save() {
  error.value = null
  localError.value = false
  const n = parsed.value
  if (!Number.isInteger(n) || n < 1 || n > 1000) {
    localError.value = true
    return
  }
  saving.value = true
  try {
    settings.value = unwrap(await setLlmUpstreamSettings({ body: { group_llm_upstream_limit: n } }))
    value.value = String(settings.value.group_llm_upstream_limit)
    message.success(t('llmUpstreams.limitSaved'))
  } catch (err) {
    error.value = describeError(t, err, ['group_llm_upstream_limit'])
  } finally {
    saving.value = false
  }
}

function who(s: LlmUpstreamSettingsBody) {
  return s.updated_by?.display_name || String(s.updated_by?.telegram_id ?? '')
}

onMounted(load)
</script>

<template>
  <section class="rg-panel" data-testid="limit-panel" :aria-busy="loading">
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title"><AppIcon name="box" :size="16" />{{ t('llmUpstreams.limitTitle') }}</h2>
        <p class="rg-panel-desc">{{ t('llmUpstreams.limitDesc') }}</p>
      </div>
      <span v-if="settings" class="muted meta" data-testid="limit-updated">
        <template v-if="settings.updated_by && settings.updated_at">{{ t('llmUpstreams.updatedBy', { name: who(settings), time: dateTime(settings.updated_at) }) }}</template>
        <template v-else>{{ t('llmUpstreams.neverUpdated') }}</template>
      </span>
    </div>
    <div v-if="loadFailed" class="rg-notice tone-red" role="alert">
      <AppIcon name="warn" :size="16" />
      <span>{{ t('common.loadFailed') }}</span>
      <NButton size="small" :loading="loading" @click="load">{{ t('common.retry') }}</NButton>
    </div>
    <form v-else class="limit" @submit.prevent="save">
      <label class="rg-field">
        <span class="label">{{ t('llmUpstreams.limitInput') }}</span>
        <span class="limit-row">
          <input
            v-model="value"
            class="rg-input mono"
            inputmode="numeric"
            autocomplete="off"
            :disabled="!settings"
            :aria-invalid="localError || !!error?.fields.group_llm_upstream_limit"
            data-testid="limit-input"
          />
          <span class="muted unit">{{ t('llmUpstreams.limitUnit') }}</span>
          <NButton attr-type="submit" type="primary" :loading="saving" :disabled="saving || !dirty" data-testid="limit-save">{{ t('llmUpstreams.save') }}</NButton>
        </span>
        <span v-if="localError" class="error" data-testid="limit-range">{{ t('llmUpstreams.limitRange') }}</span>
        <span v-else-if="error" class="error" role="alert">{{ error.fields.group_llm_upstream_limit ?? error.summary }}</span>
      </label>
    </form>
  </section>
</template>

<style scoped>
.meta {
  font-size: 11px;
}
.limit {
  padding: 15px;
}
.limit-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.limit-row .rg-input {
  width: 110px;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.unit {
  font-size: 12px;
}
@media (max-width: 650px) {
  .limit {
    padding: 9px;
  }
}
</style>
