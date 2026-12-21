<script setup lang="ts">
import { computed, h, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useDialog, useMessage } from 'naive-ui'
import {
  createLlmUpstream,
  createLlmUpstreamPreset,
  deleteLlmUpstreamKey,
  getLlmUpstream,
  testLlmUpstream,
  updateLlmUpstream,
} from '../../api/gen/sdk.gen'
import type { LlmUpstreamTestResult, PlatformLlmUpstreamDetail, UpdateLlmUpstreamInputBody } from '../../api/gen/types.gen'
import { HttpError, unwrap } from '../../api/result'
import {
  BASE_URL_EXAMPLES,
  PROTOCOLS,
  describeError,
  limitsChanged,
  limitsDraft,
  limitsErrors,
  limitsFilled,
  parseLimits,
  parseQuota,
  parseRetry,
  protocolKey,
  quotaBody,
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
import AppIcon from '../AppIcon.vue'
import TestResult from '../TestResult.vue'
import LLMUpstreamPresets from './LLMUpstreamPresets.vue'
import GroupQuotaList from './GroupQuotaList.vue'
import LimitFields from './LimitFields.vue'
import QuotaFields from './QuotaFields.vue'
import RetryFields from './RetryFields.vue'

const props = defineProps<{ llmUpstreamId: number | null }>()
const emit = defineEmits<{ saved: [llmUpstream: PlatformLlmUpstreamDetail]; close: [] }>()

const { t } = useI18n()
const dialog = useDialog()
const message = useMessage()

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

const testing = ref(false)
const testResult = ref<LlmUpstreamTestResult | null>(null)
const testError = ref<string | null>(null)
const picking = ref(false)
const pickNotice = ref<{ tone: string; text: string } | null>(null)

const isNew = computed(() => props.llmUpstreamId === null)
const keyInputShown = computed(() => isNew.value || !detail.value?.has_key || overwriting.value)
const dirty = computed(() => {
  const d = detail.value
  if (!d) return true
  return name.value !== d.name || baseUrl.value !== d.base_url || key.value !== '' || allowImages.value !== d.allow_images || retryChanged(retry.value, d.retry) || limitsChanged(limits.value, d.limits) || quotaChanged(quota.value, d.quota)
})
const examples = computed(() => BASE_URL_EXAMPLES[protocol.value])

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
  testResult.value = null
  testError.value = null
  pickNotice.value = null
}

async function load(id: number) {
  loading.value = true
  try {
    apply(unwrap(await getLlmUpstream({ path: { llm_upstream_id: id } })))
    loadError.value = null
  } catch (err) {
    loadError.value = describeError(t, err)
  } finally {
    loading.value = false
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
  if (parsed?.errors || parsedLimits?.errors || parsedQuota?.error) {
    retryError.value = parsed?.errors ?? null
    limitsError.value = parsedLimits?.errors ?? null
    quotaError.value = parsedQuota?.error ? { limit: parsedQuota.error } : null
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
        ...(parsedQuota?.quota ? { quota: quotaBody(parsedQuota.quota) } : {}),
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
  if (parsedQuota?.quota) body.quota = quotaBody(parsedQuota.quota)
  await send(d.id, body)
}

async function send(id: number, body: UpdateLlmUpstreamInputBody) {
  saving.value = true
  try {
    const d = unwrap(await updateLlmUpstream({ path: { llm_upstream_id: id }, body }))
    apply(d)
    message.success(t('llmUpstreams.saved'))
    emit('saved', d)
  } catch (err) {
    if (err instanceof HttpError && err.reason === 'key_will_be_cleared' && !body.confirm_clear_key) {
      askClearKey(id, body)
      return
    }
    fail(err)
  } finally {
    saving.value = false
  }
}

function askClearKey(id: number, body: UpdateLlmUpstreamInputBody) {
  dialog.warning({
    title: t('llmUpstreams.clearKeyTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('llmUpstreams.clearKeyBody')),
        h('div', { class: 'dialog-target mono' }, `${detail.value?.base_url ?? ''} → ${body.base_url ?? ''}`),
        h('p', t(body.key ? 'llmUpstreams.clearKeyBodyNewKey' : 'llmUpstreams.clearKeyBodyNoKey')),
      ]),
    positiveText: t('llmUpstreams.clearKeyConfirm'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => send(id, { ...body, confirm_clear_key: true }),
  })
}

function askDeleteKey() {
  const d = detail.value
  if (!d) return
  dialog.error({
    title: t('llmUpstreams.keyDeleteTitle'),
    content: () => h('div', { class: 'dialog-body' }, [h('p', t('llmUpstreams.keyDeleteConfirm')), h('div', { class: 'dialog-target' }, d.name)]),
    positiveText: t('llmUpstreams.keyDelete'),
    negativeText: t('common.cancel'),
    onPositiveClick: async () => {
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
}

async function runTest() {
  const d = detail.value
  if (!d || dirty.value) return
  testing.value = true
  testError.value = null
  pickNotice.value = null
  try {
    testResult.value = unwrap(await testLlmUpstream({ path: { llm_upstream_id: d.id } }))
  } catch (err) {
    testResult.value = null
    testError.value = describeError(t, err).summary
  } finally {
    testing.value = false
  }
}

async function pickModels(models: string[]) {
  const d = detail.value
  if (!d) return
  picking.value = true
  pickNotice.value = null
  const failed: string[] = []
  for (const m of models) {
    try {
      unwrap(await createLlmUpstreamPreset({ path: { llm_upstream_id: d.id }, body: { display_name: m, model_id: m } }))
    } catch (err) {
      failed.push(`${m}（${describeError(t, err).summary}）`)
    }
  }
  picking.value = false
  const ok = models.length - failed.length
  pickNotice.value = failed.length
    ? { tone: ok ? 'tone-warning' : 'tone-red', text: t('testResult.createPartial', { ok, failed: failed.length, list: failed.join('、') }) }
    : { tone: 'tone-good', text: t('testResult.createdPresets', { n: ok }) }
  if (ok) await reload()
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
  <section class="rg-panel editor" data-testid="llm-upstream-editor" :aria-busy="loading">
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title">
          <AppIcon name="plug" :size="16" />
          <template v-if="isNew">{{ t('llmUpstreams.addPlatform') }}</template>
          <template v-else>{{ t('llmUpstreams.editPlatform', { name: detail?.name ?? '…' }) }}</template>
        </h2>
        <p class="rg-panel-desc">{{ t(isNew ? 'llmUpstreams.editorNewDesc' : 'llmUpstreams.editorDesc') }}</p>
      </div>
      <NButton size="small" class="rg-subtle" data-testid="editor-close" @click="emit('close')">{{ t('llmUpstreams.close') }}</NButton>
    </div>

    <div v-if="loadError" class="rg-notice tone-red" role="alert" data-testid="editor-load-error">
      <AppIcon name="warn" :size="16" />
      <span>{{ loadError.summary }}</span>
      <NButton v-if="loadError.status !== 404 && llmUpstreamId !== null" size="small" @click="load(llmUpstreamId)">{{ t('common.retry') }}</NButton>
    </div>
    <div v-else-if="loading && !detail" class="rg-more"><NSpin size="small" />{{ t('common.loading') }}</div>

    <div v-if="isNew || detail" class="columns">
      <div class="column">
        <form class="rg-form" data-testid="llm-upstream-form" @submit.prevent="save">
          <div v-if="formError" class="rg-notice tone-red form-notice" role="alert" data-testid="form-error">
            <AppIcon name="warn" :size="16" />
            <span>
              {{ formError.summary }}
              <template v-for="line in formError.extra" :key="line"><br /><span class="mono">{{ line }}</span></template>
            </span>
          </div>
          <div class="rg-form-grid">
            <label class="rg-field">
              <span class="label">{{ t('llmUpstreams.name') }}</span>
              <input
                v-model="name"
                class="rg-input"
                autocomplete="off"
                :aria-invalid="!!formError?.fields.name"
                data-testid="llm-upstream-name"
              />
              <span v-if="formError?.fields.name" class="error">{{ formError.fields.name }}</span>
            </label>
            <div class="rg-field">
              <span class="label">{{ t('llmUpstreams.protocol') }}</span>
              <div v-if="isNew" class="rg-seg protocol-seg" role="group" :aria-label="t('llmUpstreams.protocol')">
                <button
                  v-for="p in PROTOCOLS"
                  :key="p"
                  type="button"
                  :aria-pressed="protocol === p"
                  :data-testid="`protocol-${p}`"
                  @click="protocol = p"
                >
                  {{ t(`protocols.${protocolKey(p)}`) }}
                </button>
              </div>
              <div v-else class="rg-readonly" data-testid="llm-upstream-protocol">
                <AppIcon name="lock" :size="13" />{{ t(`protocols.${protocolKey(protocol)}`) }}
              </div>
              <span v-if="!isNew" class="hint">{{ t('llmUpstreams.protocolFixed') }}</span>
              <span v-if="formError?.fields.protocol" class="error">{{ formError.fields.protocol }}</span>
            </div>
            <label class="rg-field wide">
              <span class="label">{{ t('llmUpstreams.baseUrl') }}</span>
              <input
                v-model="baseUrl"
                class="rg-input mono"
                autocomplete="off"
                inputmode="url"
                spellcheck="false"
                :placeholder="examples[0]"
                :aria-invalid="!!formError?.fields.base_url"
                data-testid="llm-upstream-base-url"
              />
              <span v-if="formError?.fields.base_url" class="error">{{ formError.fields.base_url }}</span>
              <span class="hint examples">
                {{ t(`llmUpstreams.baseUrlHint.${protocolKey(protocol)}`) }}
                <span>{{ t('llmUpstreams.examples') }}</span>
                <button v-for="ex in examples" :key="ex" type="button" class="example mono" @click="baseUrl = ex">{{ ex }}</button>
              </span>
            </label>
            <div class="rg-field wide">
              <span class="label">{{ t('llmUpstreams.key') }}</span>
              <div v-if="!keyInputShown && detail" class="key-row">
                <div class="rg-readonly key-mask" data-testid="key-mask">
                  <AppIcon name="key" :size="13" />
                  <span class="mono">{{ maskText(detail.key_last4) }}</span>
                  <span class="muted">{{ t(detail.key_last4 ? 'llmUpstreams.keySaved' : 'llmUpstreams.keySavedShort') }}</span>
                </div>
                <NButton size="small" class="rg-subtle" data-testid="key-overwrite" @click="overwriting = true">{{ t('llmUpstreams.keyOverwrite') }}</NButton>
                <NButton size="small" class="rg-danger" data-testid="key-delete" @click="askDeleteKey">{{ t('llmUpstreams.keyDelete') }}</NButton>
              </div>
              <div v-else class="key-row">
                <input
                  v-model="key"
                  class="rg-input mono"
                  type="password"
                  autocomplete="new-password"
                  spellcheck="false"
                  :aria-label="t('llmUpstreams.key')"
                  :placeholder="t(overwriting ? 'llmUpstreams.keyOverwritePlaceholder' : 'llmUpstreams.keyPlaceholder')"
                  :aria-invalid="!!formError?.fields.key"
                  data-testid="llm-upstream-key"
                />
                <NButton v-if="overwriting" size="small" class="rg-subtle" @click="cancelOverwrite">
                  {{ t('llmUpstreams.keyKeep') }}
                </NButton>
              </div>
              <span v-if="formError?.fields.key" class="error">{{ formError.fields.key }}</span>
              <span class="hint">{{ t('llmUpstreams.keyHint') }}</span>
            </div>
            <label class="rg-field wide images-field">
              <span class="images-switch">
                <input v-model="allowImages" type="checkbox" role="switch" class="rg-switch" data-testid="llm-upstream-allow-images" />
                <span class="label">{{ t('llmUpstreams.allowImages') }}</span>
              </span>
              <span class="hint">{{ t('llmUpstreams.allowImagesHint') }}</span>
            </label>
          </div>
          <RetryFields v-model="retry" :effective="detail?.effective" :warnings="detail?.warnings" :errors="retryError" />
          <LimitFields v-model="limits" :errors="limitsError" />
          <QuotaFields v-model="quota" :errors="quotaError" />
          <div class="rg-form-actions">
            <span v-if="!isNew && dirty" class="grow badge tone-warning" data-testid="unsaved">{{ t('llmUpstreams.unsaved') }}</span>
            <NButton v-if="!isNew && dirty" class="rg-subtle" :disabled="saving" @click="detail && apply(detail)">{{ t('llmUpstreams.discard') }}</NButton>
            <NButton
              v-if="detail"
              :disabled="dirty || testing"
              :loading="testing"
              :title="dirty ? t('llmUpstreams.testDirty') : undefined"
              data-testid="test"
              @click="runTest"
            >
              <template #icon><AppIcon name="refresh" :size="14" /></template>
              {{ t('llmUpstreams.test') }}
            </NButton>
            <NButton
              attr-type="submit"
              type="primary"
              :loading="saving"
              :disabled="saving || !dirty"
              data-testid="llm-upstream-save"
            >
              {{ t(isNew ? 'llmUpstreams.create' : 'llmUpstreams.save') }}
            </NButton>
          </div>
        </form>

        <div v-if="detail && (dirty || testError || testResult || pickNotice)" class="test-block" data-testid="test-block">
          <p v-if="dirty" class="dirty-hint" data-testid="test-dirty"><AppIcon name="warn" :size="13" />{{ t('llmUpstreams.testDirty') }}</p>
          <div v-if="testError" class="rg-notice tone-red flush" role="alert" data-testid="test-error">
            <AppIcon name="warn" :size="16" /><span>{{ testError }}</span>
          </div>
          <TestResult v-if="testResult" :result="testResult" pickable :picking="picking" @pick="pickModels" />
          <div v-if="pickNotice" class="rg-notice flush" :class="pickNotice.tone" role="status" data-testid="pick-notice">
            <AppIcon :name="pickNotice.tone === 'tone-good' ? 'check' : 'warn'" :size="16" /><span>{{ pickNotice.text }}</span>
          </div>
        </div>

        <GroupQuotaList v-if="detail" :llm-upstream-id="detail.id" :default-quota="detail.quota" />
      </div>

      <div v-if="detail" class="column presets-column">
        <LLMUpstreamPresets :llm-upstream="detail" @changed="reload" />
      </div>
      <div v-else class="column presets-column placeholder-column">
        <AppIcon name="sliders" :size="20" />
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
.protocol-seg {
  display: inline-grid;
  grid-auto-columns: 1fr;
  grid-auto-flow: column;
  align-self: start;
}
.protocol-seg button {
  position: relative;
  padding: 2px 14px;
}
.protocol-seg button + button::before {
  position: absolute;
  top: 6px;
  bottom: 6px;
  left: -1px;
  width: 1px;
  background: var(--edge);
  content: '';
}
.protocol-seg button[aria-pressed='true']::before,
.protocol-seg button[aria-pressed='true'] + button::before {
  opacity: 0;
}
.examples {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
}
.example {
  padding: 1px 6px;
  border: 1px solid var(--edge);
  border-radius: 4px;
  background: var(--surface-2);
  color: var(--soft);
  font-size: 11px;
  cursor: pointer;
  transition: border-color 0.16s, color 0.16s;
}
.example:hover {
  border-color: var(--accent);
  color: var(--accent);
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
