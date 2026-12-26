<script setup lang="ts">
import { computed, onMounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, useMessage } from 'naive-ui'
import { getLlmUpstreamSettings, setLlmUpstreamSettings } from '../../api/gen/sdk.gen'
import type { LlmUpstreamSettingsBody, SetLlmUpstreamSettingsInputBody } from '../../api/gen/types.gen'
import { HttpError, statusOf, unwrap } from '../../api/result'
import { describeError } from '../../llmUpstreams'
import { dateTime } from '../../format'
import AppIcon from '../AppIcon.vue'
import SaveRow from '../SaveRow.vue'

const emit = defineEmits<{ notFound: []; dirty: [dirty: boolean] }>()
const PROXY_SCHEME = /^(https?|socks5h?):\/\/[^/]/i
const PROXY_CODES = new Set(['invalid_url', 'too_long'])
const PROXY_EXAMPLES = ['socks5://127.0.0.1:1080', 'socks5h://user:pass@127.0.0.1:1080', 'http://127.0.0.1:7890']

const { t } = useI18n()
const message = useMessage()
const uid = useId()

const settings = ref<LlmUpstreamSettingsBody | null>(null)
const loadFailed = ref(false)
const loading = ref(false)
const value = ref('')
const custom = ref(false)
const proxy = ref('')
const saving = ref(false)
const limitError = ref<string | null>(null)
const proxyError = ref<string | null>(null)
const summary = ref<string | null>(null)

const parsed = computed(() => (/^\d+$/.test(value.value.trim()) ? Number(value.value.trim()) : NaN))
const limitDirty = computed(() => settings.value !== null && parsed.value !== settings.value.group_llm_upstream_limit)
const customDirty = computed(() => settings.value !== null && custom.value !== settings.value.group_custom_base_url)
const proxyDirty = computed(() => settings.value !== null && proxy.value.trim() !== settings.value.group_proxy)
const dirty = computed(() => limitDirty.value || customDirty.value || proxyDirty.value)
const turningOff = computed(() => customDirty.value && !custom.value)
const hasPassword = computed(() => !!settings.value?.group_proxy.includes(':xxxxx@'))
watch(dirty, (v) => { emit('dirty', v); })

function apply(s: LlmUpstreamSettingsBody) {
  settings.value = s
  value.value = String(s.group_llm_upstream_limit)
  custom.value = s.group_custom_base_url
  proxy.value = s.group_proxy
}

function clearErrors() {
  limitError.value = null
  proxyError.value = null
  summary.value = null
}

function discard() {
  if (settings.value) apply(settings.value)
  clearErrors()
}

async function load() {
  loading.value = true
  try {
    apply(unwrap(await getLlmUpstreamSettings()))
    loadFailed.value = false
  } catch (err) {
    if (statusOf(err) === 404) emit('notFound')
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

async function save() {
  clearErrors()
  const n = parsed.value
  const p = proxy.value.trim()
  if (limitDirty.value && (!Number.isInteger(n) || n < 1 || n > 1000)) limitError.value = t('llmUpstreams.limitRange')
  if (proxyDirty.value && p && !PROXY_SCHEME.test(p)) proxyError.value = t('llmUpstreams.proxyError.invalid_url')
  if (limitError.value || proxyError.value) return
  const body: SetLlmUpstreamSettingsInputBody = {}
  if (limitDirty.value) body.group_llm_upstream_limit = n
  if (customDirty.value) body.group_custom_base_url = custom.value
  if (proxyDirty.value) body.group_proxy = p
  saving.value = true
  try {
    apply(unwrap(await setLlmUpstreamSettings({ body })))
    message.success(t('llmUpstreams.limitSaved'))
  } catch (err) {
    const e = describeError(t, err, ['group_llm_upstream_limit'])
    limitError.value = e.fields.group_llm_upstream_limit ?? null
    for (const fe of err instanceof HttpError ? err.errors : []) {
      if (fe.location.replace(/^body\./, '') !== 'group_proxy') continue
      proxyError.value = t(PROXY_CODES.has(fe.message) ? `llmUpstreams.proxyError.${fe.message}` : 'llmUpstreams.field.invalid')
    }
    if (!limitError.value && !proxyError.value) summary.value = e.summary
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
  <section
    class="rg-panel"
    data-testid="byok-panel"
    :aria-busy="loading"
  >
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title">
          <AppIcon
            name="box"
            :size="16"
          />{{ t('llmUpstreams.limitTitle') }}
        </h2>
        <p class="rg-panel-desc">
          {{ t('llmUpstreams.limitDesc') }}
        </p>
      </div>
      <span
        v-if="settings"
        class="muted meta"
        data-testid="limit-updated"
      >
        <template v-if="settings.updated_by && settings.updated_at">{{ t('llmUpstreams.updatedBy', { name: who(settings), time: dateTime(settings.updated_at) }) }}</template>
        <template v-else>{{ t('llmUpstreams.neverUpdated') }}</template>
      </span>
    </div>
    <div
      v-if="loadFailed"
      class="rg-notice tone-red"
      role="alert"
    >
      <AppIcon
        name="warn"
        :size="16"
      />
      <span>{{ t('common.loadFailed') }}</span>
      <NButton
        size="small"
        :loading="loading"
        @click="load"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>
    <form
      v-else
      class="byok"
      @submit.prevent="save"
    >
      <div
        class="item"
        :class="{ changed: limitDirty }"
        data-testid="byok-limit"
      >
        <span
          class="mark"
          aria-hidden="true"
        >01</span>
        <div class="rg-field">
          <label
            class="label"
            :for="`${uid}-limit`"
          >{{ t('llmUpstreams.limitInput') }}</label>
          <span class="limit-row">
            <input
              :id="`${uid}-limit`"
              v-model="value"
              class="rg-input mono"
              inputmode="numeric"
              autocomplete="off"
              :disabled="!settings"
              :aria-invalid="!!limitError"
              :aria-describedby="limitError ? `${uid}-limit-msg ${uid}-limit-hint` : `${uid}-limit-hint`"
              data-testid="limit-input"
            >
            <span class="muted unit">{{ t('llmUpstreams.limitUnit') }}</span>
          </span>
          <span
            v-if="limitError"
            :id="`${uid}-limit-msg`"
            class="error"
            data-testid="limit-error"
          >{{ limitError }}</span>
          <span
            :id="`${uid}-limit-hint`"
            class="hint"
          >{{ t('llmUpstreams.limitHint') }}</span>
        </div>
      </div>

      <div
        class="item"
        :class="{ changed: customDirty }"
        data-testid="byok-custom"
      >
        <span
          class="mark"
          aria-hidden="true"
        >02</span>
        <div class="rg-field">
          <label class="rg-toggle switch-row">
            <input
              v-model="custom"
              type="checkbox"
              role="switch"
              class="rg-switch"
              :disabled="!settings"
              data-testid="custom-base-url"
            >
            <span>
              <b>{{ t('llmUpstreams.customBaseUrl') }}</b>
              <small>{{ t('llmUpstreams.customBaseUrlHint') }}</small>
            </span>
          </label>
          <span
            v-if="turningOff"
            class="hint caveat"
            role="status"
            data-testid="custom-base-url-off"
          >
            <AppIcon
              name="warn"
              :size="12"
            />{{ t('llmUpstreams.customBaseUrlOff') }}
          </span>
        </div>
      </div>

      <div
        class="item"
        :class="{ changed: proxyDirty }"
        data-testid="byok-proxy"
      >
        <span
          class="mark"
          aria-hidden="true"
        >03</span>
        <div class="rg-field">
          <label
            class="label"
            :for="`${uid}-proxy`"
          >
            {{ t('llmUpstreams.proxy') }}
            <small
              v-if="!proxy.trim()"
              class="muted"
              data-testid="proxy-none"
            >{{ t('llmUpstreams.proxyNone') }}</small>
          </label>
          <input
            :id="`${uid}-proxy`"
            v-model="proxy"
            class="rg-input mono"
            inputmode="url"
            autocomplete="off"
            spellcheck="false"
            placeholder="socks5://user:pass@127.0.0.1:1080"
            :disabled="!settings"
            :aria-invalid="!!proxyError"
            :aria-describedby="proxyError ? `${uid}-proxy-msg ${uid}-proxy-hint` : `${uid}-proxy-hint`"
            data-testid="proxy-input"
          >
          <span
            v-if="proxyError"
            :id="`${uid}-proxy-msg`"
            class="error"
            data-testid="proxy-error"
          >{{ proxyError }}</span>
          <span
            :id="`${uid}-proxy-hint`"
            class="hint"
          >{{ t('llmUpstreams.proxyHint') }}</span>
          <span
            v-if="hasPassword"
            class="hint"
            data-testid="proxy-password"
          >{{ t('llmUpstreams.proxyPassword') }}</span>
          <span class="hint rg-examples">
            <span>{{ t('llmUpstreams.examples') }}</span>
            <button
              v-for="ex in PROXY_EXAMPLES"
              :key="ex"
              type="button"
              class="rg-example mono"
              :disabled="!settings"
              @click="proxy = ex"
            >{{ ex }}</button>
          </span>
        </div>
      </div>

      <div class="rg-form-actions">
        <span
          v-if="summary"
          class="grow error-text"
          role="alert"
          data-testid="byok-error"
        >{{ summary }}</span>
        <SaveRow
          :dirty="dirty"
          :saving="saving"
          :save-label="t('llmUpstreams.save')"
          save-testid="byok-save"
          @discard="discard"
        />
      </div>
    </form>
  </section>
</template>

<style scoped>
.meta {
  font-size: 11px;
}
.byok {
  display: grid;
  padding: 4px 15px 15px;
}
.item {
  display: grid;
  grid-template-columns: 26px minmax(0, 1fr);
  gap: 0 10px;
  padding: 13px 0;
  border-bottom: 1px dashed var(--edge);
}
.mark {
  padding-top: 1px;
  color: var(--muted);
  font: 600 10px var(--mono);
  letter-spacing: 0.06em;
  font-variant-numeric: tabular-nums;
  transition: color 0.16s;
}
.item.changed .mark {
  color: var(--accent);
}
.item .rg-field {
  max-width: 620px;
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
.switch-row {
  font-size: 12px;
}
.switch-row small {
  font-size: 11px;
}
.caveat {
  display: flex;
  align-items: flex-start;
  gap: 5px;
  color: var(--warning);
}
.caveat .icon {
  flex: none;
  margin-top: 2px;
}
.label small {
  margin-left: 6px;
  font-weight: 400;
}
.rg-form-actions {
  padding-top: 12px;
}
.rg-form-actions .error-text {
  color: var(--red);
}
@media (prefers-reduced-motion: reduce) {
  .mark {
    transition: none;
  }
}
@media (max-width: 650px) {
  .byok {
    padding: 2px 9px 9px;
  }
  .item {
    grid-template-columns: minmax(0, 1fr);
  }
  .mark {
    display: none;
  }
}
</style>
