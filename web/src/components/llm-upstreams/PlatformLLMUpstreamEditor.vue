<script setup lang="ts">
import { computed, h, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useMessage } from 'naive-ui'
import {
  createLlmUpstream,
  deleteLlmUpstreamKey,
  getLlmUpstream,
  testLlmUpstream,
  updateLlmUpstream,
} from '../../api/gen/sdk.gen'
import type { LlmUpstreamTestResult, PlatformLlmUpstreamDetail, UpdateLlmUpstreamInputBody } from '../../api/gen/types.gen'
import { HttpError, unwrap } from '../../api/result'
import {
  BASE_URL_EXAMPLES,
  describeError,
  limitsChanged,
  limitsDraft,
  limitsErrors,
  limitsFilled,
  parseLimits,
  parseQuota,
  parseRetry,
  protocolKey,
  quotaChanged,
  quotaDraft,
  quotaErrors,
  retryChanged,
  retryDraft,
  retryErrors,
  retryFilled,
  type ErrorText,
  type LimitErrors,
  type Protocol,
  type QuotaErrors,
  type RetryErrors,
} from '../../llmUpstreams'
import { useConfirm } from '../../composables/useConfirm'
import AppIcon from '../AppIcon.vue'
import SaveRow from '../SaveRow.vue'
import TestResult from '../TestResult.vue'
import LLMUpstreamPresets from './LLMUpstreamPresets.vue'
import LimitFields from './LimitFields.vue'
import ProtocolPicker from './ProtocolPicker.vue'
import QuotaFields from './QuotaFields.vue'
import RetryFields from './RetryFields.vue'

const props = defineProps<{ llmUpstreamId: number | null }>()
const emit = defineEmits<{ saved: [llmUpstream: PlatformLlmUpstreamDetail]; close: []; dirty: [dirty: boolean] }>()

const { t } = useI18n()
const { confirm } = useConfirm()
const message = useMessage()
const uid = useId()

const FORM_FIELDS = ['name', 'protocol', 'base_url', 'key', 'retry', 'limits', 'quota']

const detail = ref<PlatformLlmUpstreamDetail | null>(null)
const loading = ref(false)
const loadError = ref<ErrorText | null>(null)

const name = ref('')
const protocol = ref<Protocol>('openai-compatible')
const baseUrl = ref('')
const key = ref('')
const allowImages = ref(false)
const retry = ref(retryDraft())
const retryError = ref<RetryErrors | null>(null)
const limits = ref(limitsDraft())
const limitsError = ref<LimitErrors | null>(null)
const quota = ref(quotaDraft())
const quotaError = ref<QuotaErrors | null>(null)
const overwriting = ref(false)
const saving = ref(false)
const formError = ref<ErrorText | null>(null)
const missing = ref<{ name?: boolean; base_url?: boolean }>({})
let loadSeq = 0

const testing = ref(false)
const testResult = ref<LlmUpstreamTestResult | null>(null)
const testError = ref<string | null>(null)

const isNew = computed(() => props.llmUpstreamId === null)
const keyInputShown = computed(() => isNew.value || !detail.value?.has_key || overwriting.value)
const presetsDirty = ref(false)
const dirty = computed(() => {
  const d = detail.value
  if (!d) return true
  return name.value !== d.name || baseUrl.value !== d.base_url || key.value !== '' || allowImages.value !== d.allow_images || retryChanged(retry.value, d.retry) || limitsChanged(limits.value, d.limits) || quotaChanged(quota.value, d.quota)
})
const examples = computed(() => BASE_URL_EXAMPLES[protocol.value])
const unsaved = computed(() =>
  isNew.value
    ? !!(name.value || baseUrl.value || key.value || allowImages.value || retryFilled(retry.value) || limitsFilled(limits.value) || quota.value.limited)
    : !!detail.value && (dirty.value || presetsDirty.value),
)
const nameError = computed(() => (missing.value.name ? t('common.required') : formError.value?.fields.name))
const baseUrlError = computed(() => (missing.value.base_url ? t('common.required') : formError.value?.fields.base_url))
watch(unsaved, (v) => { emit('dirty', v); }, { immediate: true })

function apply(d: PlatformLlmUpstreamDetail) {
  detail.value = d
  name.value = d.name
  protocol.value = d.protocol
  baseUrl.value = d.base_url
  key.value = ''
  allowImages.value = d.allow_images
  retry.value = retryDraft(d.retry)
  retryError.value = null
  limits.value = limitsDraft(d.limits)
  quota.value = quotaDraft(d.quota)
  limitsError.value = null
  quotaError.value = null
  overwriting.value = false
}

function reset() {
  detail.value = null
  name.value = ''
  protocol.value = 'openai-compatible'
  baseUrl.value = ''
  key.value = ''
  allowImages.value = false
  retry.value = retryDraft()
  retryError.value = null
  limits.value = limitsDraft()
  quota.value = quotaDraft()
  limitsError.value = null
  quotaError.value = null
  overwriting.value = false
  formError.value = null
  missing.value = {}
  loadError.value = null
  testResult.value = null
  testError.value = null
}

async function load(id: number) {
  const seq = ++loadSeq
  loading.value = true
  try {
    const d = unwrap(await getLlmUpstream({ path: { llm_upstream_id: id } }))
    if (seq !== loadSeq) return
    apply(d)
    loadError.value = null
  } catch (err) {
    if (seq === loadSeq) loadError.value = describeError(t, err)
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

async function reload() {
  if (!detail.value) return
  try {
    const d = unwrap(await getLlmUpstream({ path: { llm_upstream_id: detail.value.id } }))
    const keepForm = dirty.value
    if (keepForm) detail.value = d
    else apply(d)
    emit('saved', d)
  } catch (err) {
    loadError.value = describeError(t, err)
  }
}

watch(
  () => props.llmUpstreamId,
  (id) => {
    if (id !== null && detail.value?.id === id) return
    loadSeq++
    reset()
    if (id !== null) void load(id)
  },
  { immediate: true },
)

function fail(err: unknown) {
  formError.value = describeError(t, err, FORM_FIELDS)
  retryError.value = retryErrors(t, err)
  limitsError.value = limitsErrors(t, err)
  quotaError.value = quotaErrors(t, err)
}

async function save() {
  missing.value = { name: !name.value.trim() || undefined, base_url: !baseUrl.value.trim() || undefined }
  if (missing.value.name || missing.value.base_url) return
  formError.value = null
  retryError.value = null
  limitsError.value = null
  quotaError.value = null
  const d = detail.value
  const sendRetry = isNew.value ? retryFilled(retry.value) : retryChanged(retry.value, d?.retry)
  const parsed = sendRetry ? parseRetry(t, retry.value) : null
  const sendLimits = isNew.value ? limitsFilled(limits.value) : limitsChanged(limits.value, d?.limits)
  const parsedLimits = sendLimits ? parseLimits(t, limits.value) : null
  const sendQuota = isNew.value ? quota.value.limited : quotaChanged(quota.value, d?.quota)
  const parsedQuota = sendQuota ? parseQuota(t, quota.value) : null
  if (parsed?.errors || parsedLimits?.errors || parsedQuota?.errors) {
    retryError.value = parsed?.errors ?? null
    limitsError.value = parsedLimits?.errors ?? null
    quotaError.value = parsedQuota?.errors ?? null
    return
  }
  if (isNew.value) {
    saving.value = true
    try {
      const body = {
        name: name.value,
        protocol: protocol.value,
        base_url: baseUrl.value,
        ...(key.value ? { key: key.value } : {}),
        allow_images: allowImages.value,
        ...(parsed ? { retry: parsed.retry } : {}),
        ...(parsedLimits ? { limits: parsedLimits.limits } : {}),
        ...(parsedQuota?.quota ? { quota: parsedQuota.quota } : {}),
      }
      const created = unwrap(await createLlmUpstream({ body }))
      apply(created)
      message.success(t('llmUpstreams.created'))
      emit('saved', created)
    } catch (err) {
      fail(err)
    } finally {
      saving.value = false
    }
    return
  }
  if (!d) return
  const body: UpdateLlmUpstreamInputBody = {}
  if (name.value !== d.name) body.name = name.value
  if (baseUrl.value !== d.base_url) body.base_url = baseUrl.value
  if (key.value !== '') body.key = key.value
  if (allowImages.value !== d.allow_images) body.allow_images = allowImages.value
  if (parsed) body.retry = parsed.retry
  if (parsedLimits) body.limits = parsedLimits.limits
  if (parsedQuota?.quota) body.quota = parsedQuota.quota
  await send(d.id, body)
}

async function send(id: number, body: UpdateLlmUpstreamInputBody) {
  saving.value = true
  try {
    const d = unwrap(await updateLlmUpstream({ path: { llm_upstream_id: id }, body }))
    apply(d)
    testResult.value = null
    testError.value = null
    message.success(t('llmUpstreams.saved'))
    emit('saved', d)
  } catch (err) {
    if (err instanceof HttpError && err.reason === 'key_will_be_cleared' && !body.confirm_clear_key) {
      void askClearKey(id, body)
      return
    }
    fail(err)
  } finally {
    saving.value = false
  }
}

async function askClearKey(id: number, body: UpdateLlmUpstreamInputBody) {
  try {
    await confirm({
      tone: 'warning',
      title: t('llmUpstreams.clearKeyTitle'),
      content: () =>
        h('div', { class: 'dialog-body' }, [
          h('p', t('llmUpstreams.clearKeyBody')),
          h('div', { class: 'dialog-target mono' }, `${detail.value?.base_url ?? ''} → ${body.base_url ?? ''}`),
          h('p', t(body.key ? 'llmUpstreams.clearKeyBodyNewKey' : 'llmUpstreams.clearKeyBodyNoKey')),
        ]),
      positiveText: t('llmUpstreams.clearKeyConfirm'),
      action: () => send(id, { ...body, confirm_clear_key: true }),
    })
  } catch (err) {
    fail(err)
  }
}

async function askDeleteKey() {
  const d = detail.value
  if (!d) return
  try {
    await confirm({
      tone: 'danger',
      title: t('llmUpstreams.keyDeleteTitle'),
      content: () => h('div', { class: 'dialog-body' }, [h('p', t('llmUpstreams.keyDeleteConfirm')), h('div', { class: 'dialog-target' }, d.name)]),
      positiveText: t('llmUpstreams.keyDelete'),
      action: async () => {
        formError.value = null
        const { response } = await deleteLlmUpstreamKey({ path: { llm_upstream_id: d.id } })
        if (response?.status === 204) {
          message.success(t('llmUpstreams.keyDeleted'))
          await reload()
        } else {
          formError.value = describeError(t, new HttpError(response?.status ?? 0))
        }
      },
    })
  } catch (err) {
    formError.value = describeError(t, err)
  }
}

async function runTest() {
  const d = detail.value
  if (!d || dirty.value) return
  testing.value = true
  testError.value = null
  try {
    testResult.value = unwrap(await testLlmUpstream({ path: { llm_upstream_id: d.id } }))
  } catch (err) {
    testResult.value = null
    testError.value = describeError(t, err).summary
  } finally {
    testing.value = false
  }
}

function discard() {
  if (!detail.value) return
  apply(detail.value)
  formError.value = null
  missing.value = {}
}

function cancelOverwrite() {
  overwriting.value = false
  key.value = ''
}

function maskText(last4: string | null) {
  return last4 ? `••••${last4}` : '••••••••'
}
</script>

<template>
  <section
    class="rg-panel editor"
    data-testid="llm-upstream-editor"
    :aria-busy="loading"
  >
    <div class="rg-panel-head">
      <div>
        <h2
          class="rg-panel-title"
          tabindex="-1"
        >
          <AppIcon
            name="plug"
            :size="16"
          />
          <template v-if="isNew">
            {{ t('llmUpstreams.addPlatform') }}
          </template>
          <template v-else>
            {{ t('llmUpstreams.editPlatform', { name: detail?.name ?? '…' }) }}
          </template>
        </h2>
        <p class="rg-panel-desc">
          {{ t(isNew ? 'llmUpstreams.editorNewDesc' : 'llmUpstreams.editorDesc') }}
        </p>
      </div>
      <NButton
        size="small"
        class="rg-subtle"
        data-testid="editor-close"
        @click="emit('close')"
      >
        {{ t('llmUpstreams.close') }}
      </NButton>
    </div>

    <div
      v-if="loadError"
      class="rg-notice tone-red"
      role="alert"
      data-testid="editor-load-error"
    >
      <AppIcon
        name="warn"
        :size="16"
      />
      <span>{{ loadError.summary }}</span>
      <NButton
        v-if="loadError.status !== 404 && llmUpstreamId !== null"
        size="small"
        @click="load(llmUpstreamId)"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>
    <div
      v-else-if="loading && !detail"
      class="rg-more"
    >
      <NSpin size="small" />{{ t('common.loading') }}
    </div>

    <div
      v-if="isNew || detail"
      class="columns"
    >
      <div class="column">
        <form
          class="rg-form"
          data-testid="llm-upstream-form"
          @submit.prevent="save"
        >
          <div
            v-if="formError"
            class="rg-notice tone-red form-notice"
            role="alert"
            data-testid="form-error"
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
                data-testid="llm-upstream-name"
              >
              <span
                v-if="nameError"
                :id="`${uid}-name-msg`"
                class="error"
                data-testid="llm-upstream-name-error"
              >{{ nameError }}</span>
            </label>
            <div class="rg-field">
              <span class="label">{{ t('llmUpstreams.protocol') }}</span>
              <ProtocolPicker
                v-if="isNew"
                v-model="protocol"
                :invalid="!!formError?.fields.protocol"
                testid="llm-upstream-protocol-select"
              />
              <div
                v-else
                class="rg-readonly"
                data-testid="llm-upstream-protocol"
              >
                <AppIcon
                  name="lock"
                  :size="13"
                />{{ t(`protocols.${protocolKey(protocol)}`) }}
              </div>
              <span
                v-if="!isNew"
                class="hint"
              >{{ t('llmUpstreams.protocolFixed') }}</span>
              <span
                v-if="formError?.fields.protocol"
                class="error"
              >{{ formError.fields.protocol }}</span>
            </div>
            <div class="rg-field wide">
              <label
                class="label"
                :for="`${uid}-base-url`"
              >{{ t('llmUpstreams.baseUrl') }} <small class="muted">{{ t('common.required') }}</small></label>
              <input
                :id="`${uid}-base-url`"
                v-model="baseUrl"
                class="rg-input mono"
                autocomplete="off"
                inputmode="url"
                spellcheck="false"
                aria-required="true"
                :placeholder="examples[0]"
                :aria-invalid="!!baseUrlError"
                :aria-describedby="baseUrlError ? `${uid}-base-url-msg ${uid}-base-url-hint` : `${uid}-base-url-hint`"
                data-testid="llm-upstream-base-url"
              >
              <span
                v-if="baseUrlError"
                :id="`${uid}-base-url-msg`"
                class="error"
                data-testid="llm-upstream-base-url-error"
              >{{ baseUrlError }}</span>
              <span class="hint rg-examples">
                <span :id="`${uid}-base-url-hint`">{{ t(`llmUpstreams.baseUrlHint.${protocolKey(protocol)}`) }}</span>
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
            <div class="rg-field wide">
              <span class="label">{{ t('llmUpstreams.key') }}</span>
              <div
                v-if="!keyInputShown && detail"
                class="key-row"
              >
                <div
                  class="rg-readonly key-mask"
                  data-testid="key-mask"
                >
                  <AppIcon
                    name="key"
                    :size="13"
                  />
                  <span class="mono">{{ maskText(detail.key_last4) }}</span>
                  <span class="muted">{{ t(detail.key_last4 ? 'llmUpstreams.keySaved' : 'llmUpstreams.keySavedShort') }}</span>
                </div>
                <NButton
                  size="small"
                  class="rg-subtle"
                  data-testid="key-overwrite"
                  @click="overwriting = true"
                >
                  {{ t('llmUpstreams.keyOverwrite') }}
                </NButton>
                <NButton
                  size="small"
                  class="rg-danger"
                  data-testid="key-delete"
                  @click="askDeleteKey"
                >
                  {{ t('llmUpstreams.keyDelete') }}
                </NButton>
              </div>
              <div
                v-else
                class="key-row"
              >
                <input
                  v-model="key"
                  class="rg-input mono"
                  type="password"
                  autocomplete="new-password"
                  spellcheck="false"
                  :aria-label="t('llmUpstreams.key')"
                  :placeholder="t(overwriting ? 'llmUpstreams.keyOverwritePlaceholder' : 'llmUpstreams.keyPlaceholder')"
                  :aria-invalid="!!formError?.fields.key"
                  :aria-describedby="formError?.fields.key ? `${uid}-key-msg ${uid}-key-hint` : `${uid}-key-hint`"
                  data-testid="llm-upstream-key"
                >
                <NButton
                  v-if="overwriting"
                  size="small"
                  class="rg-subtle"
                  @click="cancelOverwrite"
                >
                  {{ t('llmUpstreams.keyKeep') }}
                </NButton>
              </div>
              <span
                v-if="formError?.fields.key"
                :id="`${uid}-key-msg`"
                class="error"
              >{{ formError.fields.key }}</span>
              <span
                :id="`${uid}-key-hint`"
                class="hint"
              >{{ t('llmUpstreams.keyHint') }}</span>
            </div>
            <div class="rg-field wide">
              <label class="rg-toggle">
                <input
                  v-model="allowImages"
                  type="checkbox"
                  role="switch"
                  class="rg-switch"
                  data-testid="llm-upstream-allow-images"
                >
                <span>
                  <b>{{ t('llmUpstreams.allowImages') }}</b>
                  <small>{{ t('llmUpstreams.allowImagesHint') }}</small>
                </span>
              </label>
              <span
                v-if="protocol === 'openrouter-decisions'"
                class="hint images-caveat"
                data-testid="allow-images-caveat"
              >
                <AppIcon
                  name="warn"
                  :size="12"
                />{{ t('llmUpstreams.allowImagesOpenRouterDecisions') }}
              </span>
            </div>
          </div>
          <RetryFields
            v-model="retry"
            :effective="detail?.effective"
            :warnings="detail?.warnings"
            :errors="retryError"
          />
          <LimitFields
            v-model="limits"
            :errors="limitsError"
          />
          <QuotaFields
            v-model="quota"
            :errors="quotaError"
          />
          <div class="rg-form-actions">
            <SaveRow
              :dirty="dirty"
              :saving="saving"
              :marks="!isNew"
              :save-label="t(isNew ? 'llmUpstreams.create' : 'llmUpstreams.save')"
              save-testid="llm-upstream-save"
              @discard="discard"
            >
              <NButton
                v-if="detail"
                :disabled="dirty || testing"
                :loading="testing"
                :title="dirty ? t('llmUpstreams.testDirty') : undefined"
                data-testid="test"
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
            </SaveRow>
          </div>
        </form>

        <div
          v-if="detail && (dirty || testError || testResult)"
          class="test-block"
          data-testid="test-block"
        >
          <p
            v-if="dirty"
            class="dirty-hint"
            data-testid="test-dirty"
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
            data-testid="test-error"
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

      <div
        v-if="detail"
        class="column presets-column"
      >
        <LLMUpstreamPresets
          :llm-upstream="detail"
          :dirty="dirty"
          :last-test="testResult"
          @changed="reload"
          @dirty="(v: boolean) => (presetsDirty = v)"
        />
      </div>
      <div
        v-else
        class="column presets-column placeholder-column"
      >
        <AppIcon
          name="sliders"
          :size="20"
        />
        <p>{{ t('llmUpstreams.presetsAfterCreate') }}</p>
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
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.15fr);
}
.column {
  min-width: 0;
}
.presets-column {
  border-left: 1px solid var(--edge);
}
.placeholder-column {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 24px;
  color: var(--muted);
  font-size: 12px;
  text-align: center;
}
.rg-notice.form-notice {
  margin: 0;
}
.key-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.key-row > .rg-input,
.key-mask {
  flex: 1;
  min-width: 0;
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
.key-mask .muted {
  font-size: 11px;
}
.test-block {
  display: grid;
  gap: 10px;
  padding: 15px;
  border-top: 1px solid var(--edge);
}
.dirty-hint {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--warning);
  font-size: 11px;
}
.rg-notice.flush {
  margin: 0;
}
@media (max-width: 900px) {
  .columns {
    grid-template-columns: 1fr;
  }
  .presets-column {
    border-left: 0;
    border-top: 1px solid var(--edge);
  }
}
@media (max-width: 650px) {
  .key-row {
    flex-wrap: wrap;
  }
}
</style>
