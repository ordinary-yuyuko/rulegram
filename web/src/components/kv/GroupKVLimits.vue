<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useMessage } from 'naive-ui'
import { getGroupKvLimits, setGroupKvLimits } from '../../api/gen/sdk.gen'
import type { GroupKvLimits, GroupKvLimitsRequest, GroupKvLimitValue } from '../../api/gen/types.gen'
import { unwrap } from '../../api/result'
import AppIcon from '../AppIcon.vue'
import SegControl from '../SegControl.vue'
import { useUnsavedGuard } from '../../composables/useUnsavedGuard'
import { fieldCode } from '../retention/limits'

type Choice = 'default' | 'custom' | 'unlimited'
type Field = 'item_limit' | 'rate' | 'burst'
type Draft = { item: Choice; itemValue: string; rate: Choice; rateValue: string; burstValue: string; disabled: boolean }

const props = defineProps<{ groupId: number }>()
const emit = defineEmits<{ saved: [] }>()
const CHOICES: Choice[] = ['default', 'custom', 'unlimited']
const RANGE: Record<Field, { min: number; max: number }> = {
  item_limit: { min: 1, max: 10_000_000 },
  rate: { min: 1, max: 1000 },
  burst: { min: 1, max: 10_000 },
}
const QUEUE = 600

const { t } = useI18n()
const message = useMessage()

const limits = ref<GroupKvLimits | null>(null)
const draft = ref<Draft | null>(null)
const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const saveFailed = ref(false)
const errors = ref<Partial<Record<Field, string>>>({})

function choiceOf(v: GroupKvLimitValue): Choice {
  if (!v.custom) return 'default'
  return v.value === -1 ? 'unlimited' : 'custom'
}

function textOf(v: GroupKvLimitValue) {
  return v.value === -1 ? '' : String(v.value)
}

function draftOf(l: GroupKvLimits): Draft {
  return {
    item: choiceOf(l.item_limit),
    itemValue: textOf(l.item_limit),
    rate: choiceOf(l.rate),
    rateValue: textOf(l.rate),
    burstValue: textOf(l.burst),
    disabled: l.disabled,
  }
}

function intOf(v: string) {
  return /^\d+$/.test(v.trim()) ? Number(v.trim()) : NaN
}

function valueOf(c: Choice, v: string) {
  return c === 'default' ? null : c === 'unlimited' ? -1 : intOf(v)
}

function bodyOf(d: Draft): GroupKvLimitsRequest {
  return {
    item_limit: valueOf(d.item, d.itemValue),
    rate: valueOf(d.rate, d.rateValue),
    burst: valueOf(d.rate, d.burstValue),
    disabled: d.disabled,
  }
}

const dirty = computed(() => {
  if (!limits.value || !draft.value) return false
  return JSON.stringify(bodyOf(draft.value)) !== JSON.stringify(bodyOf(draftOf(limits.value)))
})
useUnsavedGuard(dirty)
const custom = computed(() => !!limits.value && (limits.value.item_limit.custom || limits.value.rate.custom))

function followText(f: 'item' | 'rate') {
  const l = limits.value
  if (!l) return null
  if (f === 'item') {
    if (l.item_limit.custom) return null
    return t('group.kvLimits.followIs', { value: l.item_limit.value === -1 ? t('retention.unlimited') : t('group.kvLimits.itemsN', { n: l.item_limit.value }) })
  }
  if (l.rate.custom) return null
  return t('group.kvLimits.followIs', { value: l.rate.value === -1 ? t('retention.unlimited') : t('group.kvLimits.rateIs', { rate: l.rate.value, burst: l.burst.value }) })
}

const rateInEffect = computed(() => {
  const d = draft.value
  const l = limits.value
  if (!d || !l) return NaN
  if (d.rate === 'custom') return intOf(d.rateValue)
  if (d.rate === 'default' && !l.rate.custom) return l.rate.value
  return NaN
})
const queueNote = computed(() => {
  const r = rateInEffect.value
  if (!Number.isInteger(r) || r < RANGE.rate.min || r > RANGE.rate.max) return t('group.kvLimits.queueAny', { n: QUEUE })
  return t('group.kvLimits.queue', { n: QUEUE, rate: r, seconds: Math.round((QUEUE / r) * 10) / 10 })
})

function show(l: GroupKvLimits) {
  limits.value = l
  draft.value = draftOf(l)
}

async function load() {
  const id = props.groupId
  loading.value = true
  try {
    const l = unwrap(await getGroupKvLimits({ path: { group_id: id } }))
    if (id !== props.groupId) return
    show(l)
    loadFailed.value = false
  } catch {
    if (id === props.groupId) loadFailed.value = true
  } finally {
    loading.value = false
  }
}

watch(
  () => props.groupId,
  () => {
    limits.value = null
    draft.value = null
    errors.value = {}
    saveFailed.value = false
    void load()
  },
  { immediate: true },
)

function choose(f: 'item' | 'rate', c: Choice) {
  if (!draft.value) return
  draft.value = { ...draft.value, [f]: c }
  errors.value = {}
}

function options(f: 'item' | 'rate') {
  return CHOICES.map((c) => ({
    value: c,
    label: c === 'unlimited' ? t('retention.unlimited') : t(`group.kvLimits.${c}`),
    note: c === 'default' ? (followText(f) ?? undefined) : undefined,
    testid: `kv-${f}-${c}`,
  }))
}

function check(body: GroupKvLimitsRequest) {
  const next: Partial<Record<Field, string>> = {}
  for (const f of ['item_limit', 'rate', 'burst'] as Field[]) {
    const v = body[f]
    if (v === null || v === -1) continue
    const r = RANGE[f]
    if (!Number.isInteger(v) || v < r.min || v > r.max) next[f] = t('retention.range', r)
  }
  return next
}

async function save() {
  const d = draft.value
  if (!d || saving.value) return
  saveFailed.value = false
  const body = bodyOf(d)
  const next = check(body)
  errors.value = next
  if (Object.keys(next).length) return
  saving.value = true
  try {
    show(unwrap(await setGroupKvLimits({ path: { group_id: props.groupId }, body })))
    message.success(t('group.kvLimits.saved'))
    emit('saved')
  } catch (err) {
    const refused: Partial<Record<Field, string>> = {}
    for (const f of ['item_limit', 'rate', 'burst'] as Field[]) {
      const code = fieldCode(err, f)
      if (code) refused[f] = code === 'rate_burst_mismatch' ? t('group.kvLimits.mismatch') : t('retention.range', RANGE[f])
    }
    errors.value = refused
    if (!Object.keys(refused).length) saveFailed.value = true
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <section
    class="rg-panel"
    data-testid="group-kv-limits"
    :aria-busy="loading || saving"
  >
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title">
          <AppIcon
            name="lock"
            :size="16"
          />{{ t('group.kvLimits.title') }}
        </h2>
        <p class="rg-panel-desc">
          {{ t('group.kvLimits.desc') }}
        </p>
      </div>
      <span
        v-if="custom"
        class="badge tone-warning"
        data-testid="kv-custom"
      >{{ t('group.grantsCustom') }}</span>
    </div>
    <div
      v-if="loadFailed"
      class="rg-notice tone-red"
      role="alert"
      data-testid="kv-limits-load-failed"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ t('group.kvLimits.loadFailed') }}</span>
      <NButton
        size="small"
        :loading="loading"
        data-testid="kv-limits-retry"
        @click="load"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>
    <div
      v-else-if="!limits || !draft"
      class="rg-more"
    >
      <NSpin size="small" />
    </div>
    <form
      v-else
      class="kl"
      data-testid="kv-limits-form"
      @submit.prevent="save"
    >
      <div
        v-if="saveFailed"
        class="rg-notice tone-red"
        role="alert"
        data-testid="kv-limits-error"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('common.actionFailed') }}</span>
      </div>
      <div class="kl-row">
        <div class="kl-name">
          <b id="kl-item">{{ t('group.kvLimits.itemLimit') }}</b>
          <small data-testid="kv-used">{{ t('group.kvLimits.used', { n: limits.used }) }}</small>
        </div>
        <div class="kl-ctl">
          <SegControl
            :model-value="draft.item"
            :options="options('item')"
            aria-labelledby="kl-item"
            :disabled="saving"
            @update:model-value="(c: Choice) => choose('item', c)"
          />
          <label
            v-if="draft.item === 'custom'"
            class="rg-field kl-field"
          >
            <span class="label">{{ t('group.kvLimits.itemLimit') }}</span>
            <span class="kl-num">
              <input
                v-model="draft.itemValue"
                class="rg-input mono"
                inputmode="numeric"
                autocomplete="off"
                :disabled="saving"
                :aria-invalid="!!errors.item_limit"
                data-testid="kv-item-value"
              >
              <span class="kl-unit">{{ t('group.kvLimits.itemsUnit') }}</span>
            </span>
            <span
              v-if="errors.item_limit"
              class="error"
              role="alert"
              data-testid="kv-item-error"
            >{{ errors.item_limit }}</span>
          </label>
        </div>
      </div>
      <div class="kl-row">
        <div class="kl-name">
          <b id="kl-rate">{{ t('group.kvLimits.limit') }}</b>
          <small>{{ t('group.kvLimits.limitDesc') }}</small>
        </div>
        <div class="kl-ctl">
          <SegControl
            :model-value="draft.rate"
            :options="options('rate')"
            aria-labelledby="kl-rate"
            :disabled="saving"
            @update:model-value="(c: Choice) => choose('rate', c)"
          />
          <span
            v-if="draft.rate === 'custom'"
            class="kl-pair"
          >
            <label class="rg-field kl-field">
              <span class="label">{{ t('group.kvLimits.rateLabel') }}</span>
              <span class="kl-num">
                <input
                  v-model="draft.rateValue"
                  class="rg-input mono"
                  inputmode="numeric"
                  autocomplete="off"
                  :disabled="saving"
                  :aria-invalid="!!errors.rate"
                  data-testid="kv-rate-value"
                >
                <span class="kl-unit">{{ t('group.kvLimits.rateUnit') }}</span>
              </span>
              <span
                v-if="errors.rate"
                class="error"
                role="alert"
                data-testid="kv-rate-error"
              >{{ errors.rate }}</span>
            </label>
            <label class="rg-field kl-field">
              <span class="label">{{ t('group.kvLimits.burstLabel') }}</span>
              <span class="kl-num">
                <input
                  v-model="draft.burstValue"
                  class="rg-input mono"
                  inputmode="numeric"
                  autocomplete="off"
                  :disabled="saving"
                  :aria-invalid="!!errors.burst"
                  data-testid="kv-burst-value"
                >
                <span class="kl-unit">{{ t('group.kvLimits.burstUnit') }}</span>
              </span>
              <span
                v-if="errors.burst"
                class="error"
                role="alert"
                data-testid="kv-burst-error"
              >{{ errors.burst }}</span>
            </label>
          </span>
          <span
            v-else-if="errors.burst || errors.rate"
            class="kl-error"
            role="alert"
            data-testid="kv-burst-error"
          >{{ errors.burst || errors.rate }}</span>
        </div>
      </div>
      <div class="kl-notes">
        <p
          v-if="draft.rate === 'unlimited'"
          class="rg-fieldset-warn"
          role="status"
          data-testid="kv-unlimited-warning"
        >
          <AppIcon
            name="warn"
            :size="12"
          />{{ t('group.kvLimits.risk') }}
        </p>
        <p
          class="kl-note"
          data-testid="kv-queue-note"
        >
          <AppIcon
            name="clock"
            :size="12"
          />{{ queueNote }}
        </p>
      </div>
      <label class="rg-toggle kl-off">
        <input
          v-model="draft.disabled"
          type="checkbox"
          role="switch"
          class="rg-switch"
          :disabled="saving"
          data-testid="kv-disabled"
        >
        <span>
          <b>{{ t('group.kvLimits.disable') }}</b>
          <small>{{ t('group.kvLimits.disableDesc') }}</small>
        </span>
      </label>
      <div class="rg-form-actions kl-foot">
        <NButton
          attr-type="submit"
          type="primary"
          size="small"
          :loading="saving"
          :disabled="saving || !dirty"
          data-testid="kv-limits-save"
        >
          {{ t('group.kvLimits.save') }}
        </NButton>
      </div>
    </form>
  </section>
</template>

<style scoped>
.kl > .rg-notice {
  margin: 11px 15px 0;
}
.kl-row {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) minmax(0, auto);
  align-items: start;
  gap: 10px 18px;
  padding: 11px 15px;
}
.kl-row + .kl-row {
  border-top: 1px solid var(--edge);
}
.kl-name b {
  display: block;
  color: var(--ink);
}
.kl-name small {
  display: block;
  margin-top: 2px;
  color: var(--muted);
}
.kl-ctl {
  display: grid;
  justify-items: end;
  gap: 9px;
}
.kl-pair {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 10px 14px;
}
.kl-num {
  display: flex;
  align-items: center;
  gap: 7px;
}
.kl-num .rg-input {
  width: 110px;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.kl-unit {
  min-width: 24px;
  color: var(--muted);
  font-size: 12px;
}
.kl-error {
  color: var(--red);
  font-size: 11px;
}
.kl-notes {
  display: grid;
  gap: 8px;
  padding: 11px 15px;
  border-top: 1px solid var(--edge);
}
.kl-note {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  max-width: 620px;
  margin: 0;
  color: var(--muted);
  font-size: 11.5px;
  line-height: 1.4;
}
.kl-note .icon {
  flex: none;
  margin-top: 2px;
}
.kl-off {
  padding: 12px 15px;
  border-top: 1px solid var(--edge);
}
.kl-foot {
  padding: 0 15px 13px;
}
@media (max-width: 650px) {
  .kl-row {
    grid-template-columns: 1fr;
    padding: 11px 9px;
  }
  .kl-ctl {
    justify-items: start;
  }
  .kl-pair {
    justify-content: flex-start;
  }
  .kl-notes,
  .kl-off {
    padding-inline: 9px;
  }
  .kl-foot {
    padding: 0 9px 11px;
  }
}
</style>
