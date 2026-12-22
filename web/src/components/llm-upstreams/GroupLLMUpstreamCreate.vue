<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton } from 'naive-ui'
import { createGroupLlmUpstream } from '../../api/gen/sdk.gen'
import type { GroupLlmUpstream, GroupTemplate } from '../../api/gen/types.gen'
import { HttpError, unwrap } from '../../api/result'
import { describeError, isOpenRouterProtocol, parseRetry, protocolKey, retryDraft, retryErrors, retryFilled, type ErrorText, type RetryErrors } from '../../llmUpstreams'
import AppIcon from '../AppIcon.vue'
import RetryFields from './RetryFields.vue'

const props = defineProps<{ groupId: number; templates: GroupTemplate[]; limit: number }>()
const emit = defineEmits<{ created: [llmUpstream: GroupLlmUpstream]; refresh: []; close: [] }>()

const { t } = useI18n()

const FORM_FIELDS = ['template_id', 'name', 'key', 'retry']

const templateId = ref<number | null>(props.templates[0]?.id ?? null)
const name = ref('')
const key = ref('')
const allowImages = ref(false)
const retry = ref(retryDraft())
const retryError = ref<RetryErrors | null>(null)
const saving = ref(false)
const error = ref<ErrorText | null>(null)

const selected = computed(() => props.templates.find((x) => x.id === templateId.value) ?? null)

watch(
  () => props.templates,
  (list) => {
    if (!list.some((x) => x.id === templateId.value)) templateId.value = list[0]?.id ?? null
  },
)

async function save() {
  if (templateId.value === null) return
  error.value = null
  retryError.value = null
  const parsed = retryFilled(retry.value) ? parseRetry(t, retry.value) : null
  if (parsed?.errors) {
    retryError.value = parsed.errors
    return
  }
  saving.value = true
  try {
    const body = {
      template_id: templateId.value,
      name: name.value,
      key: key.value,
      allow_images: allowImages.value,
      ...(parsed ? { retry: parsed.retry } : {}),
    }
    const ch = unwrap(await createGroupLlmUpstream({ path: { group_id: props.groupId }, body }))
    name.value = ''
    key.value = ''
    allowImages.value = false
    retry.value = retryDraft()
    emit('created', ch)
  } catch (err) {
    retryError.value = retryErrors(t, err)
    const e = describeError(t, err, FORM_FIELDS)
    if (err instanceof HttpError && err.reason === 'limit_reached') e.summary = t('groupLLMUpstreams.limitReached', { limit: props.limit })
    error.value = e
    if (err instanceof HttpError && (err.reason === 'limit_reached' || e.fields.template_id)) emit('refresh')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <form class="create" data-testid="create-form" @submit.prevent="save">
    <b class="form-title"><AppIcon name="plus" :size="14" />{{ t('groupLLMUpstreams.create') }}</b>
    <div v-if="error" class="rg-notice tone-red flush" role="alert" data-testid="create-error">
      <AppIcon name="warn" :size="16" />
      <span>
        {{ error.summary }}
        <template v-for="line in error.extra" :key="line"><br /><span class="mono">{{ line }}</span></template>
      </span>
    </div>
    <p v-if="templates.length === 0" class="muted empty" data-testid="no-templates">{{ t('groupLLMUpstreams.noTemplates') }}</p>
    <div v-else class="rg-form-grid">
      <label class="rg-field">
        <span class="label">{{ t('groupLLMUpstreams.template') }}</span>
        <select v-model="templateId" class="rg-input" :aria-invalid="!!error?.fields.template_id" data-testid="create-template">
          <option v-for="tpl in templates" :key="tpl.id" :value="tpl.id">{{ tpl.name }}</option>
        </select>
        <span v-if="selected" class="hint">
          {{ t(`protocols.${protocolKey(selected.protocol)}`) }} · <span class="mono">{{ selected.host }}</span>
        </span>
        <span v-if="selected && isOpenRouterProtocol(selected.protocol)" class="hint identity-note" data-testid="create-identity-note">
          <AppIcon name="tag" :size="12" />{{ t('groupLLMUpstreams.openRouterIdentity') }}
        </span>
        <span v-if="error?.fields.template_id" class="error">{{ error.fields.template_id }}</span>
      </label>
      <label class="rg-field">
        <span class="label">{{ t('llmUpstreams.name') }}</span>
        <input v-model="name" class="rg-input" autocomplete="off" :aria-invalid="!!error?.fields.name" data-testid="create-name" />
        <span v-if="error?.fields.name" class="error">{{ error.fields.name }}</span>
      </label>
      <label class="rg-field wide">
        <span class="label">{{ t('groupLLMUpstreams.key') }}</span>
        <input
          v-model="key"
          class="rg-input mono"
          type="password"
          autocomplete="new-password"
          spellcheck="false"
          :aria-invalid="!!error?.fields.key"
          data-testid="create-key"
        />
        <span v-if="error?.fields.key" class="error">{{ error.fields.key }}</span>
        <span class="hint">{{ t('groupLLMUpstreams.keyHint') }}</span>
      </label>
      <label class="rg-field wide images-field">
        <span class="images-switch">
          <input v-model="allowImages" type="checkbox" role="switch" class="rg-switch" data-testid="create-allow-images" />
          <span class="label">{{ t('groupLLMUpstreams.allowImages') }}</span>
        </span>
        <span class="hint">{{ t('groupLLMUpstreams.allowImagesHint') }}</span>
        <span v-if="selected?.protocol === 'openrouter-decisions'" class="hint images-caveat" data-testid="create-images-caveat">
          <AppIcon name="warn" :size="12" />{{ t('llmUpstreams.allowImagesOpenRouterDecisions') }}
        </span>
      </label>
      <RetryFields v-model="retry" class="span-all" :errors="retryError" />
    </div>
    <div class="rg-form-actions">
      <NButton class="rg-subtle" :disabled="saving" @click="emit('close')">{{ t('common.cancel') }}</NButton>
      <NButton
        attr-type="submit"
        type="primary"
        :loading="saving"
        :disabled="saving || templateId === null || !name.trim() || !key"
        data-testid="create-save"
      >
        {{ t('llmUpstreams.create') }}
      </NButton>
    </div>
  </form>
</template>

<style scoped>
.create {
  display: grid;
  gap: 12px;
  margin: 11px 15px 15px;
  padding: 12px;
  border: 1px solid color-mix(in srgb, var(--accent) 34%, var(--edge));
  border-radius: 6px;
  background: var(--surface-2);
  box-shadow: inset 2px 0 var(--accent);
  animation: enter 0.15s ease-out;
}
.form-title {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  font-weight: 600;
}
.form-title .icon {
  color: var(--accent);
}
.rg-notice.flush {
  margin: 0;
}
.empty {
  font-size: 12px;
}
select.rg-input {
  cursor: pointer;
}
.images-field {
  cursor: pointer;
}
.images-switch {
  display: inline-flex;
  align-items: center;
  gap: 9px;
}
.images-switch .label {
  margin: 0;
}
.identity-note {
  display: flex;
  align-items: flex-start;
  gap: 5px;
}
.identity-note .icon {
  flex: none;
  margin-top: 2px;
  color: var(--accent);
}
.images-caveat {
  display: flex;
  align-items: flex-start;
  gap: 5px;
  color: var(--warning);
}
.images-caveat .icon {
  flex: none;
  margin-top: 2px;
}
.span-all {
  grid-column: 1 / -1;
}
@keyframes enter {
  from {
    opacity: 0;
    transform: translateY(-5px);
  }
}
@media (prefers-reduced-motion: reduce) {
  .create {
    animation: none;
  }
}
@media (max-width: 650px) {
  .create {
    margin: 9px;
  }
}
</style>
