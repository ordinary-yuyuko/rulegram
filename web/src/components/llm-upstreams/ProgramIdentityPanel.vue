<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, useMessage } from 'naive-ui'
import { getLlmUpstreamSettings, setLlmUpstreamSettings } from '../../api/gen/sdk.gen'
import type { ProgramIdentityBody } from '../../api/gen/types.gen'
import { HttpError, statusOf, unwrap } from '../../api/result'
import { describeError } from '../../llmUpstreams'
import AppIcon from '../AppIcon.vue'
import SaveRow from '../SaveRow.vue'

type Field = 'referer' | 'title'

const emit = defineEmits<{ notFound: []; dirty: [dirty: boolean] }>()
const FIELDS: Field[] = ['referer', 'title']
const CODES = new Set(['required', 'too_long', 'invalid_url', 'invalid_chars', 'invalid_title'])

const { t } = useI18n()
const message = useMessage()

const saved = ref<ProgramIdentityBody | null>(null)
const loadFailed = ref(false)
const loading = ref(false)
const enabled = ref(true)
const draft = ref<Record<Field, string>>({ referer: '', title: '' })
const saving = ref(false)
const fieldErrors = ref<Partial<Record<Field, string>>>({})
const summary = ref<string | null>(null)

const defaults = computed<Record<Field, string>>(() => ({ referer: saved.value?.default_referer ?? '', title: saved.value?.default_title ?? '' }))
const dirty = computed(() => {
  const s = saved.value
  if (!s) return false
  return enabled.value !== s.enabled || FIELDS.some((f) => draft.value[f].trim() !== s[f])
})
watch(dirty, (v) => { emit('dirty', v); })

function discard() {
  if (saved.value) apply(saved.value)
  fieldErrors.value = {}
  summary.value = null
}

const shown = computed<Record<Field, string>>(() => ({
  referer: draft.value.referer.trim() || defaults.value.referer,
  title: draft.value.title.trim() || defaults.value.title,
}))

function apply(p: ProgramIdentityBody) {
  saved.value = p
  enabled.value = p.enabled
  draft.value = { referer: p.referer, title: p.title }
}

async function load() {
  loading.value = true
  try {
    apply(unwrap(await getLlmUpstreamSettings()).program_identity)
    loadFailed.value = false
  } catch (err) {
    if (statusOf(err) === 404) emit('notFound')
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

function isDefault(f: Field) {
  return draft.value[f].trim() === '' || draft.value[f].trim() === defaults.value[f]
}

function restore(f: Field) {
  draft.value[f] = defaults.value[f]
  const { [f]: _, ...rest } = fieldErrors.value
  fieldErrors.value = rest
}

async function save() {
  fieldErrors.value = {}
  summary.value = null
  saving.value = true
  try {
    const body = { program_identity: { enabled: enabled.value, referer: draft.value.referer.trim(), title: draft.value.title.trim() } }
    apply(unwrap(await setLlmUpstreamSettings({ body })).program_identity)
    message.success(t('llmUpstreams.identity.saved'))
  } catch (err) {
    const out: Partial<Record<Field, string>> = {}
    for (const e of err instanceof HttpError ? err.errors : []) {
      const f = (/^program_identity\.(\w+)$/.exec(e.location.replace(/^body\./, '')))?.[1] as Field | undefined
      if (!f || !FIELDS.includes(f)) continue
      out[f] = t(CODES.has(e.message) ? `llmUpstreams.identity.error.${e.message}` : 'llmUpstreams.field.invalid')
    }
    fieldErrors.value = out
    if (!Object.keys(out).length) summary.value = describeError(t, err).summary
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <section
    class="rg-panel"
    data-testid="identity-panel"
    :aria-busy="loading"
  >
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title">
          <AppIcon
            name="tag"
            :size="16"
          />{{ t('llmUpstreams.identity.heading') }}
        </h2>
        <p class="rg-panel-desc">
          {{ t('llmUpstreams.identity.desc') }}
        </p>
      </div>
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
      class="identity"
      @submit.prevent="save"
    >
      <div class="settings">
        <label class="rg-toggle switch-row">
          <input
            v-model="enabled"
            type="checkbox"
            role="switch"
            class="rg-switch"
            :disabled="!saved"
            data-testid="identity-enabled"
          >
          <span>
            <b>{{ t('llmUpstreams.identity.enabled') }}</b>
            <small>{{ t('llmUpstreams.identity.enabledHint') }}</small>
          </span>
        </label>
        <div
          class="rg-form-grid"
          :class="{ off: !enabled }"
        >
          <div
            v-for="f in FIELDS"
            :key="f"
            class="rg-field"
          >
            <label
              class="label"
              :for="`identity-${f}`"
            >{{ t(`llmUpstreams.identity.${f}`) }}</label>
            <span class="input-row">
              <input
                :id="`identity-${f}`"
                v-model="draft[f]"
                class="rg-input mono"
                autocomplete="off"
                spellcheck="false"
                :inputmode="f === 'referer' ? 'url' : undefined"
                :placeholder="defaults[f]"
                :disabled="!saved || !enabled"
                :aria-invalid="!!fieldErrors[f]"
                :aria-describedby="fieldErrors[f] ? `identity-${f}-msg identity-${f}-hint` : `identity-${f}-hint`"
                :data-testid="`identity-${f}`"
              >
              <NButton
                size="small"
                class="rg-subtle"
                :disabled="!saved || !enabled || isDefault(f)"
                :data-testid="`identity-${f}-restore`"
                @click="restore(f)"
              >
                {{ t('llmUpstreams.identity.restore') }}
              </NButton>
            </span>
            <span
              v-if="fieldErrors[f]"
              :id="`identity-${f}-msg`"
              class="error"
              :data-testid="`identity-${f}-error`"
            >{{ fieldErrors[f] }}</span>
            <span
              :id="`identity-${f}-hint`"
              class="hint"
            >{{ t(`llmUpstreams.identity.${f}Hint`, { value: defaults[f] }) }}</span>
          </div>
        </div>
      </div>
      <aside
        class="preview"
        data-testid="identity-preview"
        :aria-label="t('llmUpstreams.identity.preview')"
      >
        <span class="preview-title">{{ t('llmUpstreams.identity.preview') }}</span>
        <template v-if="enabled">
          <div class="header-line">
            <code class="mono"><span class="key">User-Agent:</span> madoumaki/&lt;{{ t('llmUpstreams.identity.version') }}&gt;</code>
            <span class="scope">{{ t('llmUpstreams.identity.scopeAll') }}</span>
          </div>
          <div class="header-line">
            <code class="mono"><span class="key">HTTP-Referer:</span> {{ shown.referer }}</code>
            <span class="scope">OpenRouter</span>
          </div>
          <div class="header-line">
            <code class="mono"><span class="key">X-OpenRouter-Title:</span> {{ shown.title }}</code>
            <span class="scope">OpenRouter</span>
          </div>
        </template>
        <p
          v-else
          class="none"
          data-testid="identity-preview-off"
        >
          <AppIcon
            name="shield"
            :size="13"
          />{{ t('llmUpstreams.identity.previewOff') }}
        </p>
      </aside>
      <div class="rg-form-actions">
        <span
          v-if="summary"
          class="grow error-text"
          role="alert"
        >{{ summary }}</span>
        <SaveRow
          :dirty="dirty"
          :saving="saving"
          :save-label="t('llmUpstreams.save')"
          save-testid="identity-save"
          @discard="discard"
        />
      </div>
    </form>
  </section>
</template>

<style scoped>
.identity {
  display: grid;
  grid-template-columns: minmax(0, 1.25fr) minmax(0, 1fr);
  gap: 15px 20px;
  padding: 15px;
}
.settings {
  display: grid;
  align-content: start;
  gap: 15px;
}
.switch-row {
  font-size: 12px;
}
.switch-row small {
  font-size: 11px;
}
.rg-form-grid {
  grid-template-columns: 1fr;
  transition: opacity 0.16s;
}
.rg-form-grid.off {
  opacity: 0.6;
}
.input-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.input-row .rg-input {
  flex: 1;
  min-width: 0;
}
.preview {
  display: grid;
  align-self: start;
  align-content: start;
  gap: 6px;
  padding: 11px 12px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--bg);
  transition: opacity 0.16s;
}
.preview-title {
  margin-bottom: 2px;
  color: var(--muted);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
}
.header-line {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
}
.header-line code {
  min-width: 0;
  color: var(--ink);
  font-size: 11px;
  overflow-wrap: anywhere;
}
.header-line .key {
  color: var(--accent);
}
.scope {
  flex: none;
  padding: 0 5px;
  border: 1px solid var(--edge);
  border-radius: 4px;
  color: var(--muted);
  font-size: 10px;
}
.none {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--muted);
  font-size: 11px;
}
.rg-form-actions {
  grid-column: 1 / -1;
}
.rg-form-actions .error-text {
  color: var(--red);
}
@media (prefers-reduced-motion: reduce) {
  .rg-form-grid,
  .preview {
    transition: none;
  }
}
@media (max-width: 900px) {
  .identity {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 650px) {
  .identity {
    padding: 9px;
  }
}
</style>
