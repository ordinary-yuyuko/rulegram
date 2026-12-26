<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, useMessage } from 'naive-ui'
import { createLlmUpstreamTemplate, testLlmUpstreamTemplate, updateLlmUpstreamTemplate } from '../../api/gen/sdk.gen'
import type { LlmUpstreamTemplate, LlmUpstreamTestResult } from '../../api/gen/types.gen'
import { unwrap } from '../../api/result'
import { BASE_URL_EXAMPLES, describeError, protocolKey, type ErrorText, type Protocol } from '../../llmUpstreams'
import AppIcon from '../AppIcon.vue'
import SaveRow from '../SaveRow.vue'
import TestResult from '../TestResult.vue'
import ProtocolPicker from './ProtocolPicker.vue'

const props = defineProps<{ template: LlmUpstreamTemplate | null }>()
const emit = defineEmits<{ saved: [template: LlmUpstreamTemplate]; close: []; dirty: [dirty: boolean] }>()

const { t } = useI18n()
const message = useMessage()
const uid = useId()

const FORM_FIELDS = ['name', 'protocol', 'base_url']

const current = ref<LlmUpstreamTemplate | null>(null)
const name = ref('')
const protocol = ref<Protocol>('openai-compatible')
const baseUrl = ref('')
const saving = ref(false)
const formError = ref<ErrorText | null>(null)
const testing = ref(false)
const testResult = ref<LlmUpstreamTestResult | null>(null)
const testError = ref<string | null>(null)
const missing = ref<{ name?: boolean; base_url?: boolean }>({})

const isNew = computed(() => current.value === null)
const dirty = computed(() => !current.value || name.value !== current.value.name)
const examples = computed(() => BASE_URL_EXAMPLES[protocol.value])
const unsaved = computed(() => (current.value ? name.value !== current.value.name : !!(name.value || baseUrl.value)))
const nameError = computed(() => (missing.value.name ? t('common.required') : formError.value?.fields.name))
const baseUrlError = computed(() => (missing.value.base_url ? t('common.required') : formError.value?.fields.base_url))
watch(unsaved, (v) => { emit('dirty', v); }, { immediate: true })

function apply(tpl: LlmUpstreamTemplate | null) {
  current.value = tpl
  name.value = tpl?.name ?? ''
  protocol.value = tpl?.protocol ?? 'openai-compatible'
  baseUrl.value = tpl?.base_url ?? ''
}

watch(
  () => props.template?.id ?? null,
  () => {
    apply(props.template)
    formError.value = null
    missing.value = {}
    testResult.value = null
    testError.value = null
  },
  { immediate: true },
)

watch(
  () => props.template,
  (tpl) => {
    if (tpl && current.value && tpl.id === current.value.id && !dirty.value) apply(tpl)
    else if (tpl && current.value && tpl.id === current.value.id) current.value = tpl
  },
)

function discard() {
  apply(current.value)
  formError.value = null
  missing.value = {}
}

async function save() {
  missing.value = { name: !name.value.trim() || undefined, base_url: (isNew.value && !baseUrl.value.trim()) || undefined }
  if (missing.value.name || missing.value.base_url) return
  formError.value = null
  saving.value = true
  try {
    const tpl = current.value
      ? unwrap(await updateLlmUpstreamTemplate({ path: { template_id: current.value.id }, body: { name: name.value } }))
      : unwrap(await createLlmUpstreamTemplate({ body: { name: name.value, protocol: protocol.value, base_url: baseUrl.value } }))
    message.success(t(current.value ? 'llmUpstreams.saved' : 'llmUpstreams.templateCreated'))
    apply(tpl)
    emit('saved', tpl)
  } catch (err) {
    formError.value = describeError(t, err, FORM_FIELDS)
  } finally {
    saving.value = false
  }
}

async function runTest() {
  const tpl = current.value
  if (!tpl || dirty.value) return
  testing.value = true
  testError.value = null
  try {
    testResult.value = unwrap(await testLlmUpstreamTemplate({ path: { template_id: tpl.id } }))
  } catch (err) {
    testResult.value = null
    testError.value = describeError(t, err).summary
  } finally {
    testing.value = false
  }
}
</script>

<template>
  <section
    class="rg-panel editor"
    data-testid="template-editor"
  >
    <div class="rg-panel-head">
      <div>
        <h2
          class="rg-panel-title"
          tabindex="-1"
        >
          <AppIcon
            name="stack"
            :size="16"
          />
          <template v-if="isNew">
            {{ t('llmUpstreams.addTemplate') }}
          </template>
          <template v-else>
            {{ t('llmUpstreams.editTemplate', { name: current?.name }) }}
          </template>
        </h2>
        <p class="rg-panel-desc">
          {{ t('llmUpstreams.templateFixed') }}
        </p>
      </div>
      <NButton
        size="small"
        class="rg-subtle"
        data-testid="template-close"
        @click="emit('close')"
      >
        {{ t('llmUpstreams.close') }}
      </NButton>
    </div>
    <div class="columns">
      <form
        class="rg-form"
        data-testid="template-form"
        @submit.prevent="save"
      >
        <div
          v-if="formError"
          class="rg-notice tone-red form-notice"
          role="alert"
          data-testid="template-error"
        >
          <AppIcon
            name="warn"
            :size="16"
          />
          <span>
            {{ formError.summary }}
            <template
              v-for="line in formError.extra"
              :key="line"
            ><br><span class="mono">{{ line }}</span></template>
          </span>
        </div>
        <div class="rg-form-grid">
          <label class="rg-field">
            <span class="label">{{ t('llmUpstreams.name') }} <small class="muted">{{ t('common.required') }}</small></span>
            <input
              v-model="name"
              class="rg-input"
              autocomplete="off"
              aria-required="true"
              :aria-invalid="!!nameError"
              :aria-describedby="nameError ? `${uid}-name-msg` : undefined"
              data-testid="template-name"
            >
            <span
              v-if="nameError"
              :id="`${uid}-name-msg`"
              class="error"
              data-testid="template-name-error"
            >{{ nameError }}</span>
          </label>
          <div class="rg-field">
            <span class="label">{{ t('llmUpstreams.protocol') }}</span>
            <ProtocolPicker
              v-if="isNew"
              v-model="protocol"
              :invalid="!!formError?.fields.protocol"
              testid="template-protocol-select"
            />
            <div
              v-else
              class="rg-readonly"
            >
              <AppIcon
                name="lock"
                :size="13"
              />{{ t(`protocols.${protocolKey(protocol)}`) }}
            </div>
            <span
              v-if="formError?.fields.protocol"
              class="error"
            >{{ formError.fields.protocol }}</span>
          </div>
          <div class="rg-field wide">
            <label
              class="label"
              for="template-base-url"
            >{{ t('llmUpstreams.baseUrl') }} <small
              v-if="isNew"
              class="muted"
            >{{ t('common.required') }}</small></label>
            <input
              v-if="isNew"
              id="template-base-url"
              v-model="baseUrl"
              class="rg-input mono"
              autocomplete="off"
              inputmode="url"
              spellcheck="false"
              aria-required="true"
              :placeholder="examples[0]"
              :aria-invalid="!!baseUrlError"
              :aria-describedby="baseUrlError ? `${uid}-base-url-msg` : undefined"
              data-testid="template-base-url"
            >
            <div
              v-else
              id="template-base-url"
              class="rg-readonly mono"
            >
              <AppIcon
                name="lock"
                :size="13"
              />{{ baseUrl }}
            </div>
            <span
              v-if="baseUrlError"
              :id="`${uid}-base-url-msg`"
              class="error"
              data-testid="template-base-url-error"
            >{{ baseUrlError }}</span>
            <span
              v-if="isNew"
              class="hint rg-examples"
            >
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
          </div>
        </div>
        <div class="rg-form-actions">
          <SaveRow
            :dirty="dirty"
            :saving="saving"
            :marks="!isNew"
            :save-label="t(isNew ? 'llmUpstreams.create' : 'llmUpstreams.save')"
            save-testid="template-save"
            @discard="discard"
          />
        </div>
      </form>
      <div class="test-block">
        <NButton
          class="test-button"
          :disabled="isNew || dirty || testing"
          :loading="testing"
          data-testid="template-test"
          @click="runTest"
        >
          <template #icon>
            <AppIcon
              name="refresh"
              :size="14"
            />
          </template>
          {{ t('llmUpstreams.test') }}
        </NButton>
        <p
          v-if="isNew"
          class="muted small"
        >
          {{ t('llmUpstreams.testAfterCreate') }}
        </p>
        <p
          v-else-if="dirty"
          class="dirty-hint"
          data-testid="template-test-dirty"
        >
          <AppIcon
            name="warn"
            :size="13"
          />{{ t('llmUpstreams.testDirty') }}
        </p>
        <div
          v-if="testError"
          class="rg-notice tone-red flush"
          role="alert"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ testError }}</span>
        </div>
        <TestResult
          v-if="testResult"
          :result="testResult"
        />
      </div>
    </div>
  </section>
</template>

<style scoped>
.editor {
  border-color: color-mix(in srgb, var(--accent) 34%, var(--edge));
  box-shadow: inset 2px 0 var(--accent);
}
.columns {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
}
.rg-notice.form-notice,
.rg-notice.flush {
  margin: 0;
}
.test-button {
  justify-self: start;
}
.small {
  color: var(--muted);
  font-size: 12px;
  margin-top: 2px;
}
.test-block {
  display: grid;
  align-content: start;
  gap: 10px;
  padding: 15px;
  border-left: 1px solid var(--edge);
}
.dirty-hint {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--warning);
  font-size: 11px;
}
@media (max-width: 900px) {
  .columns {
    grid-template-columns: 1fr;
  }
  .test-block {
    border-left: 0;
    border-top: 1px solid var(--edge);
  }
}
</style>
