<script setup lang="ts">
import { computed, h, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, useMessage } from 'naive-ui'
import { createLlmUpstreamPreset, deleteLlmUpstreamPreset, testLlmUpstream, updateLlmUpstreamPreset } from '../../api/gen/sdk.gen'
import type { LlmUpstreamPreset, LlmUpstreamTestResult, PlatformLlmUpstreamDetail } from '../../api/gen/types.gen'
import { HttpError, unwrap } from '../../api/result'
import { EXTRA_PARAM_EXAMPLES, describeError, isDecisionProtocol, jsonObjectHint, type ErrorText } from '../../llmUpstreams'
import { useConfirm } from '../../composables/useConfirm'
import AppIcon from '../AppIcon.vue'
import TestResult from '../TestResult.vue'

const props = defineProps<{ llmUpstream: PlatformLlmUpstreamDetail; dirty: boolean; lastTest: LlmUpstreamTestResult | null }>()
const emit = defineEmits<{ changed: []; dirty: [dirty: boolean] }>()

const { t, locale } = useI18n()
const { confirm } = useConfirm()
const message = useMessage()
const uid = useId()

const FORM_FIELDS = ['display_name', 'model_id', 'extra_params']

const editing = ref<LlmUpstreamPreset | 'new' | null>(null)
const displayName = ref('')
const modelId = ref('')
const extra = ref('')
const saving = ref(false)
const formError = ref<ErrorText | null>(null)
const listNotice = ref<string | null>(null)
const fetching = ref(false)
const fetched = ref<LlmUpstreamTestResult | null>(null)
const picking = ref(false)
const pickNotice = ref<{ tone: string; text: string } | null>(null)
const missing = ref<{ display_name?: boolean; model_id?: boolean }>({})

const formDirty = computed(() => {
  const p = editing.value
  if (p === null) return false
  const orig = p === 'new' ? { display_name: '', model_id: '', extra: '' } : { display_name: p.display_name, model_id: p.model_id, extra: p.extra_params === '{}' ? '' : p.extra_params }
  return displayName.value !== orig.display_name || modelId.value !== orig.model_id || extra.value !== orig.extra
})
watch(formDirty, (v) => { emit('dirty', v); }, { immediate: true })
onBeforeUnmount(() => { emit('dirty', false); })

const presets = computed(() => props.llmUpstream.presets ?? [])
const isDecision = computed(() => isDecisionProtocol(props.llmUpstream.protocol))
const examples = computed(() => EXTRA_PARAM_EXAMPLES[props.llmUpstream.protocol])
const extraHint = computed(() => jsonObjectHint(extra.value))
const nameError = computed(() => (missing.value.display_name ? t('common.required') : formError.value?.fields.display_name))
const modelError = computed(() => (missing.value.model_id ? t('common.required') : formError.value?.fields.model_id))

watch(
  () => props.llmUpstream.id,
  () => { close(); },
)
watch(
  [() => props.llmUpstream.id, () => props.llmUpstream.base_url],
  () => {
    fetched.value = null
    pickNotice.value = null
  },
)

function open(p: LlmUpstreamPreset | 'new') {
  editing.value = p
  formError.value = null
  missing.value = {}
  displayName.value = p === 'new' ? '' : p.display_name
  modelId.value = p === 'new' ? '' : p.model_id
  extra.value = p === 'new' || p.extra_params === '{}' ? '' : p.extra_params
}

function close() {
  editing.value = null
  formError.value = null
  missing.value = {}
}

async function save() {
  const target = editing.value
  if (!target) return
  missing.value = { display_name: !displayName.value.trim() || undefined, model_id: !modelId.value.trim() || undefined }
  if (missing.value.display_name || missing.value.model_id) return
  formError.value = null
  saving.value = true
  const path = { llm_upstream_id: props.llmUpstream.id }
  try {
    if (target === 'new') {
      const body = {
        display_name: displayName.value,
        model_id: modelId.value,
        ...(!isDecision.value && extra.value.trim() ? { extra_params: extra.value } : {}),
      }
      unwrap(await createLlmUpstreamPreset({ path, body }))
      message.success(t('llmUpstreams.presetCreated'))
    } else {
      const body = {
        display_name: displayName.value,
        model_id: modelId.value,
        ...(!isDecision.value ? { extra_params: extra.value.trim() ? extra.value : '{}' } : {}),
      }
      unwrap(await updateLlmUpstreamPreset({ path: { ...path, preset_id: target.id }, body }))
      message.success(t('llmUpstreams.presetSaved'))
    }
    close()
    emit('changed')
  } catch (err) {
    formError.value = describeError(t, err, FORM_FIELDS)
    if (err instanceof HttpError && err.status === 404) emit('changed')
  } finally {
    saving.value = false
  }
}

async function fetchModels() {
  if (props.dirty) return
  const id = props.llmUpstream.id
  fetching.value = true
  fetched.value = null
  pickNotice.value = null
  try {
    const r = unwrap(await testLlmUpstream({ path: { llm_upstream_id: id } }))
    if (props.llmUpstream.id !== id) return
    // 拉取和测试连接共用同一个 5 秒冷却；刚测试成功就来拉取时，直接用那次的模型列表。
    fetched.value = r.result === 'cooldown' && props.lastTest?.result === 'ok' ? props.lastTest : r
  } catch (err) {
    if (props.llmUpstream.id === id) pickNotice.value = { tone: 'tone-red', text: describeError(t, err).summary }
  } finally {
    fetching.value = false
  }
}

async function pickModels(models: string[]) {
  const id = props.llmUpstream.id
  picking.value = true
  pickNotice.value = null
  const errors: string[] = []
  for (const m of models) {
    try {
      unwrap(await createLlmUpstreamPreset({ path: { llm_upstream_id: id }, body: { display_name: m, model_id: m } }))
    } catch (err) {
      errors.push(t('testResult.failedItem', { name: m, reason: describeError(t, err).summary }))
    }
  }
  picking.value = false
  if (props.llmUpstream.id !== id) return
  const ok = models.length - errors.length
  if (errors.length) {
    pickNotice.value = { tone: ok ? 'tone-warning' : 'tone-red', text: t('testResult.createPartial', { ok, failed: errors.length, list: new Intl.ListFormat(locale.value, { type: 'conjunction' }).format(errors) }) }
  } else {
    pickNotice.value = { tone: 'tone-good', text: t('testResult.createdPresets', { n: ok }) }
    fetched.value = null
  }
  if (ok) emit('changed')
}

async function askDelete(p: LlmUpstreamPreset) {
  try {
    await confirm({
      tone: 'danger',
      title: t('llmUpstreams.presetDeleteTitle'),
      content: () =>
        h('div', { class: 'dialog-body' }, [
          h('p', t('llmUpstreams.presetDeleteConfirm')),
          h('div', { class: 'dialog-target' }, `${p.display_name} · ${p.model_id}`),
        ]),
      positiveText: t('llmUpstreams.delete'),
      action: async () => {
        listNotice.value = null
        const { response } = await deleteLlmUpstreamPreset({ path: { llm_upstream_id: props.llmUpstream.id, preset_id: p.id } })
        if (response?.status === 204) message.success(t('llmUpstreams.presetDeleted'))
        else listNotice.value = describeError(t, new HttpError(response?.status ?? 0)).summary
        if (editing.value !== 'new' && editing.value?.id === p.id) close()
        emit('changed')
      },
    })
  } catch (err) {
    listNotice.value = describeError(t, err).summary
  }
}
</script>

<template>
  <div
    class="presets"
    data-testid="presets"
  >
    <div class="head">
      <div>
        <h3>
          <AppIcon
            name="sliders"
            :size="14"
          />{{ t('llmUpstreams.presetsTitle') }}<span class="count mono">{{ presets.length }}</span>
        </h3>
        <p>{{ t('llmUpstreams.presetsDesc') }}</p>
      </div>
      <div class="head-actions">
        <NButton
          size="small"
          :disabled="dirty || fetching || picking"
          :loading="fetching"
          :title="dirty ? t('llmUpstreams.fetchDirty') : undefined"
          data-testid="preset-fetch"
          @click="fetchModels"
        >
          <template #icon>
            <AppIcon
              name="refresh"
              :size="14"
            />
          </template>
          {{ t('llmUpstreams.fetchModels') }}
        </NButton>
        <NButton
          v-if="editing !== 'new'"
          size="small"
          type="primary"
          data-testid="preset-add"
          @click="open('new')"
        >
          <template #icon>
            <AppIcon
              name="plus"
              :size="14"
            />
          </template>
          {{ t('llmUpstreams.addPreset') }}
        </NButton>
      </div>
    </div>

    <div
      v-if="fetched"
      class="fetched"
      data-testid="preset-fetched"
    >
      <div class="fetched-head">
        <b class="form-title">{{ t('llmUpstreams.fetchModels') }}</b>
        <NButton
          size="small"
          class="rg-subtle"
          :disabled="picking"
          data-testid="preset-fetched-close"
          @click="fetched = null"
        >
          {{ t('llmUpstreams.close') }}
        </NButton>
      </div>
      <TestResult
        :result="fetched"
        pickable
        :picking="picking"
        @pick="pickModels"
      />
    </div>
    <div
      v-if="pickNotice"
      class="rg-notice flush"
      :class="pickNotice.tone"
      role="status"
      data-testid="pick-notice"
    >
      <AppIcon
        :name="pickNotice.tone === 'tone-good' ? 'check' : 'warn'"
        :size="16"
      /><span>{{ pickNotice.text }}</span>
    </div>

    <div
      v-if="listNotice"
      class="rg-notice tone-red flush"
      role="alert"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ listNotice }}</span>
    </div>

    <form
      v-if="editing"
      class="preset-form"
      data-testid="preset-form"
      @submit.prevent="save"
    >
      <b class="form-title">{{ editing === 'new' ? t('llmUpstreams.addPreset') : t('llmUpstreams.editPreset', { name: editing.display_name }) }}</b>
      <div
        v-if="formError"
        class="rg-notice tone-red flush"
        role="alert"
        data-testid="preset-error"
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
          <span class="label">{{ t('llmUpstreams.displayName') }} <small class="muted">{{ t('common.required') }}</small></span>
          <input
            v-model="displayName"
            class="rg-input"
            autocomplete="off"
            aria-required="true"
            :aria-invalid="!!nameError"
            :aria-describedby="nameError ? `${uid}-name-msg` : undefined"
            data-testid="preset-display-name"
          >
          <span
            v-if="nameError"
            :id="`${uid}-name-msg`"
            class="error"
            data-testid="preset-display-name-error"
          >{{ nameError }}</span>
        </label>
        <label class="rg-field">
          <span class="label">{{ t('llmUpstreams.modelId') }} <small class="muted">{{ t('common.required') }}</small></span>
          <input
            v-model="modelId"
            class="rg-input mono"
            autocomplete="off"
            spellcheck="false"
            aria-required="true"
            :aria-invalid="!!modelError"
            :aria-describedby="modelError ? `${uid}-model-msg` : undefined"
            data-testid="preset-model-id"
          >
          <span
            v-if="modelError"
            :id="`${uid}-model-msg`"
            class="error"
            data-testid="preset-model-id-error"
          >{{ modelError }}</span>
        </label>
        <div
          v-if="!isDecision"
          class="rg-field wide"
          data-testid="preset-extra-field"
        >
          <label
            class="label"
            for="preset-extra"
          >{{ t('llmUpstreams.extraParams') }}</label>
          <textarea
            id="preset-extra"
            v-model="extra"
            class="rg-input"
            rows="4"
            spellcheck="false"
            placeholder="{}"
            :aria-invalid="extraHint === 'bad' || !!formError?.fields.extra_params"
            :aria-describedby="formError?.fields.extra_params ? `${uid}-extra-msg ${uid}-extra-hint` : `${uid}-extra-hint`"
            data-testid="preset-extra"
          />
          <span
            v-if="formError?.fields.extra_params"
            :id="`${uid}-extra-msg`"
            class="error"
          >{{ formError.fields.extra_params }}</span>
          <span
            :id="`${uid}-extra-hint`"
            class="hint json-hint"
            :class="extraHint"
            data-testid="extra-hint"
          >
            <AppIcon
              :name="extraHint === 'bad' ? 'warn' : extraHint === 'ok' ? 'check' : 'box'"
              :size="12"
            />
            {{ t(`llmUpstreams.extraHint.${extraHint}`) }}
          </span>
          <span class="hint rg-examples">
            <span>{{ t('llmUpstreams.extraExamples') }}</span>
            <button
              v-for="ex in examples"
              :key="ex"
              type="button"
              class="rg-example mono"
              :aria-label="t('llmUpstreams.fillExample', { example: ex })"
              @click="extra = ex"
            >
              {{ ex }}
            </button>
          </span>
        </div>
        <p
          v-else
          class="hint wide jev-note"
          data-testid="jev-note"
        >
          {{ t('llmUpstreams.decisionNoExtra') }}
        </p>
      </div>
      <div class="rg-form-actions">
        <NButton
          class="rg-subtle"
          :disabled="saving"
          @click="close"
        >
          {{ t('common.cancel') }}
        </NButton>
        <NButton
          attr-type="submit"
          type="primary"
          :loading="saving"
          :disabled="saving"
          data-testid="preset-save"
        >
          {{ t(editing === 'new' ? 'llmUpstreams.create' : 'llmUpstreams.save') }}
        </NButton>
      </div>
    </form>

    <div class="rg-table-wrap list">
      <table class="rg-table">
        <thead>
          <tr>
            <th scope="col">
              {{ t('llmUpstreams.displayName') }}
            </th>
            <th scope="col">
              {{ t('llmUpstreams.modelId') }}
            </th>
            <th
              v-if="!isDecision"
              scope="col"
            >
              {{ t('llmUpstreams.extraParams') }}
            </th>
            <th
              scope="col"
              class="end"
            >
              <span class="sr-only">{{ t('llmUpstreams.actions') }}</span>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="p in presets"
            :key="p.id"
            :class="{ 'is-selected': editing !== 'new' && editing?.id === p.id }"
            :data-testid="`preset-${p.id}`"
          >
            <td class="lead">
              <span class="title">{{ p.display_name }}</span>
            </td>
            <td
              class="mono"
              :data-label="t('llmUpstreams.modelId')"
            >
              {{ p.model_id }}
            </td>
            <td
              v-if="!isDecision"
              :data-label="t('llmUpstreams.extraParams')"
            >
              <code
                v-if="p.extra_params !== '{}'"
                class="params mono"
              >{{ p.extra_params }}</code>
              <span
                v-else
                class="muted"
              >{{ t('llmUpstreams.noExtra') }}</span>
            </td>
            <td class="end">
              <span class="rg-actions">
                <NButton
                  size="small"
                  class="rg-subtle"
                  :data-testid="`preset-edit-${p.id}`"
                  @click="open(p)"
                >{{ t('llmUpstreams.edit') }}</NButton>
                <NButton
                  size="small"
                  class="rg-danger"
                  :data-testid="`preset-delete-${p.id}`"
                  @click="askDelete(p)"
                >{{ t('llmUpstreams.delete') }}</NButton>
              </span>
            </td>
          </tr>
          <tr
            v-if="presets.length === 0"
            class="placeholder"
            data-testid="presets-empty"
          >
            <td :colspan="isDecision ? 3 : 4">
              {{ t('llmUpstreams.presetsEmpty') }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 15px 15px 11px;
}
.head h3 {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 13px;
  font-weight: 650;
}
.head h3 .icon {
  color: var(--accent);
}
.count {
  padding: 0 5px;
  border: 1px solid var(--edge);
  border-radius: 4px;
  color: var(--muted);
  font-size: 10px;
  font-weight: 550;
}
.head p {
  color: var(--muted);
  font-size: 12px;
  margin-top: 2px;
}
.head-actions {
  display: flex;
  flex: none;
  gap: 6px;
}
.fetched {
  display: grid;
  gap: 8px;
  margin: 0 15px 15px;
}
.fetched-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.rg-notice.flush {
  margin: 0 15px 11px;
}
.preset-form .rg-notice.flush {
  margin: 0;
}
.preset-form {
  display: grid;
  gap: 12px;
  margin: 0 15px 15px;
  padding: 12px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--surface-2);
  animation: enter 0.15s ease-out;
}
.form-title {
  font-size: 12px;
  font-weight: 600;
}
.json-hint {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.json-hint.ok {
  color: var(--good);
}
.json-hint.bad {
  color: var(--red);
}
.wide {
  grid-column: 1 / -1;
}
.jev-note {
  color: var(--muted);
  font-size: 11px;
}
.list {
  border-top: 1px solid var(--edge);
}
.params {
  display: inline-block;
  max-width: 260px;
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--surface-2);
  color: var(--soft);
  font-size: 11px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  vertical-align: middle;
}
@keyframes enter {
  from {
    opacity: 0;
    transform: translateY(-5px);
  }
}
@media (prefers-reduced-motion: reduce) {
  .preset-form {
    animation: none;
  }
}
@media (max-width: 650px) {
  .head {
    flex-direction: column;
    padding: 9px;
  }
  .preset-form,
  .fetched {
    margin: 0 9px 9px;
  }
}
</style>
