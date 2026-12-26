<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton } from 'naive-ui'
import { createGroupLlmUpstream } from '../../api/gen/sdk.gen'
import type { CreateGroupLlmUpstreamInputBody, GroupLlmUpstream, GroupTemplate } from '../../api/gen/types.gen'
import { HttpError, unwrap } from '../../api/result'
import {
  BASE_URL_EXAMPLES,
  describeError,
  isOpenRouterProtocol,
  parseRetry,
  protocolKey,
  retryDraft,
  retryErrors,
  retryFilled,
  type ErrorText,
  type Protocol,
  type RetryErrors,
} from '../../llmUpstreams'
import AppIcon from '../AppIcon.vue'
import SegControl, { type SegOption } from '../SegControl.vue'
import ProtocolPicker from './ProtocolPicker.vue'
import RetryFields from './RetryFields.vue'

type Source = 'template' | 'custom'

const props = defineProps<{ groupId: number; templates: GroupTemplate[]; limit: number; custom: boolean }>()
const emit = defineEmits<{ created: [llmUpstream: GroupLlmUpstream]; refresh: []; close: [] }>()

const { t } = useI18n()

const FORM_FIELDS = ['template_id', 'protocol', 'base_url', 'name', 'key', 'retry']

const source = ref<Source>(props.templates.length === 0 && props.custom ? 'custom' : 'template')
const templateId = ref<number | null>(props.templates[0]?.id ?? null)
const protocol = ref<Protocol>('openai-compatible')
const baseUrl = ref('')
const name = ref('')
const key = ref('')
const allowImages = ref(false)
const retry = ref(retryDraft())
const retryError = ref<RetryErrors | null>(null)
const saving = ref(false)
const error = ref<ErrorText | null>(null)

const selected = computed(() => props.templates.find((x) => x.id === templateId.value) ?? null)
const isCustom = computed(() => props.custom && source.value === 'custom')
const shownProtocol = computed<Protocol | null>(() => (isCustom.value ? protocol.value : (selected.value?.protocol ?? null)))
const examples = computed(() => BASE_URL_EXAMPLES[protocol.value])
const blocked = computed(() => !props.custom && props.templates.length === 0)
const ready = computed(() => (isCustom.value ? !!baseUrl.value.trim() : templateId.value !== null))
const sourceOptions = computed<SegOption<Source>[]>(() => [
  {
    value: 'template',
    label: t('groupLLMUpstreams.sourceTemplate'),
    disabled: props.templates.length === 0,
    note: props.templates.length === 0 ? t('groupLLMUpstreams.noTemplatesNote') : undefined,
    testid: 'create-source-template',
  },
  { value: 'custom', label: t('groupLLMUpstreams.sourceCustom'), testid: 'create-source-custom' },
])

watch(
  () => props.templates,
  (list) => {
    if (!list.some((x) => x.id === templateId.value)) templateId.value = list[0]?.id ?? null
    if (list.length === 0 && props.custom) source.value = 'custom'
  },
)

watch(
  () => props.custom,
  (on) => {
    if (!on) source.value = 'template'
  },
)

async function save() {
  if (!ready.value) return
  error.value = null
  retryError.value = null
  const parsed = retryFilled(retry.value) ? parseRetry(t, retry.value) : null
  if (parsed?.errors) {
    retryError.value = parsed.errors
    return
  }
  saving.value = true
  try {
    const body: CreateGroupLlmUpstreamInputBody = {
      ...(isCustom.value ? { protocol: protocol.value, base_url: baseUrl.value.trim() } : { template_id: templateId.value ?? undefined }),
      name: name.value,
      key: key.value,
      allow_images: allowImages.value,
      ...(parsed ? { retry: parsed.retry } : {}),
    }
    const ch = unwrap(await createGroupLlmUpstream({ path: { group_id: props.groupId }, body }))
    name.value = ''
    key.value = ''
    baseUrl.value = ''
    allowImages.value = false
    retry.value = retryDraft()
    emit('created', ch)
  } catch (err) {
    retryError.value = retryErrors(t, err)
    const e = describeError(t, err, FORM_FIELDS)
    if (err instanceof HttpError && err.reason === 'limit_reached') e.summary = t('groupLLMUpstreams.limitReached', { limit: props.limit })
    error.value = e
    const customGone = err instanceof HttpError && err.errors.some((x) => x.message === 'custom_not_allowed')
    if (err instanceof HttpError && (err.reason === 'limit_reached' || e.fields.template_id || customGone)) emit('refresh')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <form
    class="create"
    data-testid="create-form"
    @submit.prevent="save"
  >
    <b class="form-title"><AppIcon
      name="plus"
      :size="14"
    />{{ t('groupLLMUpstreams.create') }}</b>
    <div
      v-if="error"
      class="rg-notice tone-red flush"
      role="alert"
      data-testid="create-error"
    >
      <AppIcon
        name="warn"
        :size="16"
      />
      <span>
        {{ error.summary }}
        <template
          v-for="line in error.extra"
          :key="line"
        ><br><span class="mono">{{ line }}</span></template>
      </span>
    </div>
    <p
      v-if="blocked"
      class="muted empty"
      data-testid="no-templates"
    >
      {{ t('groupLLMUpstreams.noTemplates') }}
    </p>
    <div
      v-else
      class="rg-form-grid"
    >
      <div
        v-if="custom"
        class="rg-field wide"
      >
        <span
          :id="`create-source-${groupId}`"
          class="label"
        >{{ t('groupLLMUpstreams.source') }}</span>
        <SegControl
          v-model="source"
          :options="sourceOptions"
          size="small"
          :aria-labelledby="`create-source-${groupId}`"
          data-testid="create-source"
        />
      </div>
      <template v-if="isCustom">
        <div class="rg-field">
          <span class="label">{{ t('llmUpstreams.protocol') }}</span>
          <ProtocolPicker
            v-model="protocol"
            :invalid="!!error?.fields.protocol"
            testid="create-protocol"
          />
          <span
            v-if="error?.fields.protocol"
            class="error"
          >{{ error.fields.protocol }}</span>
        </div>
        <div class="rg-field wide">
          <label
            class="label"
            for="create-base-url"
          >{{ t('llmUpstreams.baseUrl') }}</label>
          <input
            id="create-base-url"
            v-model="baseUrl"
            class="rg-input mono"
            autocomplete="off"
            inputmode="url"
            spellcheck="false"
            aria-required="true"
            :placeholder="examples[0]"
            :aria-invalid="!!error?.fields.base_url"
            data-testid="create-base-url"
          >
          <span
            v-if="error?.fields.base_url"
            class="error"
            data-testid="create-base-url-error"
          >{{ error.fields.base_url }}</span>
          <span class="hint rg-examples">
            {{ t(`llmUpstreams.baseUrlHint.${protocolKey(protocol)}`) }}
            <span>{{ t('llmUpstreams.examples') }}</span>
            <button
              v-for="ex in examples"
              :key="ex"
              type="button"
              class="rg-example mono"
              @click="baseUrl = ex"
            >{{ ex }}</button>
          </span>
          <span
            class="hint"
            data-testid="create-custom-hint"
          >{{ t('groupLLMUpstreams.customHint') }}</span>
        </div>
      </template>
      <label
        v-else
        class="rg-field"
      >
        <span class="label">{{ t('groupLLMUpstreams.template') }}</span>
        <select
          v-model="templateId"
          class="rg-input"
          :aria-invalid="!!error?.fields.template_id"
          data-testid="create-template"
        >
          <option
            v-for="tpl in templates"
            :key="tpl.id"
            :value="tpl.id"
          >{{ tpl.name }}</option>
        </select>
        <span
          v-if="selected"
          class="hint"
        >
          {{ t(`protocols.${protocolKey(selected.protocol)}`) }} · <span class="mono">{{ selected.host }}</span>
        </span>
        <span
          v-if="error?.fields.template_id"
          class="error"
        >{{ error.fields.template_id }}</span>
      </label>
      <div
        v-if="shownProtocol && isOpenRouterProtocol(shownProtocol)"
        class="rg-field wide"
      >
        <span
          class="hint identity-note"
          data-testid="create-identity-note"
        >
          <AppIcon
            name="tag"
            :size="12"
          />{{ t('groupLLMUpstreams.openRouterIdentity') }}
        </span>
      </div>
      <label class="rg-field">
        <span class="label">{{ t('llmUpstreams.name') }}</span>
        <input
          v-model="name"
          class="rg-input"
          autocomplete="off"
          :aria-invalid="!!error?.fields.name"
          data-testid="create-name"
        >
        <span
          v-if="error?.fields.name"
          class="error"
        >{{ error.fields.name }}</span>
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
        >
        <span
          v-if="error?.fields.key"
          class="error"
        >{{ error.fields.key }}</span>
        <span class="hint">{{ t('groupLLMUpstreams.keyHint') }}</span>
      </label>
      <div class="rg-field wide">
        <label class="rg-toggle">
          <input
            v-model="allowImages"
            type="checkbox"
            role="switch"
            class="rg-switch"
            data-testid="create-allow-images"
          >
          <span>
            <b>{{ t('groupLLMUpstreams.allowImages') }}</b>
            <small>{{ t('groupLLMUpstreams.allowImagesHint') }}</small>
          </span>
        </label>
        <span
          v-if="shownProtocol === 'openrouter-decisions'"
          class="hint images-caveat"
          data-testid="create-images-caveat"
        >
          <AppIcon
            name="warn"
            :size="12"
          />{{ t('llmUpstreams.allowImagesOpenRouterDecisions') }}
        </span>
      </div>
      <RetryFields
        v-model="retry"
        class="span-all"
        :errors="retryError"
      />
    </div>
    <div class="rg-form-actions">
      <NButton
        class="rg-subtle"
        :disabled="saving"
        @click="emit('close')"
      >
        {{ t('common.cancel') }}
      </NButton>
      <NButton
        attr-type="submit"
        type="primary"
        :loading="saving"
        :disabled="saving || blocked || !ready || !name.trim() || !key"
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
