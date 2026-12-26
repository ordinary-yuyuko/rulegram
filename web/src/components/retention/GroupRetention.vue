<script setup lang="ts">
import { computed, h, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useMessage } from 'naive-ui'
import { setGroupRetention } from '../../api/gen/sdk.gen'
import type { GroupRetention } from '../../api/gen/types.gen'
import { unwrap } from '../../api/result'
import AppIcon from '../AppIcon.vue'
import { useConfirm } from '../../composables/useConfirm'
import { useUnsavedGuard } from '../../composables/useUnsavedGuard'
import { DAYS_RANGE, RECORDS_RANGE, fieldCode, fromInput, limitText, pairText, summaryText, toInput } from './limits'

type Field = 'records' | 'days'

const props = defineProps<{ groupId: number; retention: GroupRetention | null; failed: boolean; canManage: boolean }>()
const emit = defineEmits<{ 'update:retention': [value: GroupRetention]; retry: [] }>()
const FIELDS: Field[] = ['records', 'days']
const RANGE = { records: RECORDS_RANGE, days: DAYS_RANGE }

const { t } = useI18n()
const message = useMessage()
const { confirm } = useConfirm()

const draft = ref<Record<Field, string>>({ records: '', days: '' })
const errors = ref<Partial<Record<Field, string>>>({})
const saving = ref(false)
const saveFailed = ref(false)

watch(
  () => props.retention,
  (r) => {
    if (!r) return
    draft.value = { records: toInput(r.own.records), days: toInput(r.own.days) }
    errors.value = {}
  },
  { immediate: true },
)

const dirty = computed(() => {
  const r = props.retention
  return !!r && FIELDS.some((f) => draft.value[f].trim() !== toInput(r.own[f]))
})
useUnsavedGuard(dirty)

const tighter = (a: number | null, b: number | null) => (a === null ? b : b === null ? a : Math.min(a, b))
const shorter = (next: number | null, now: number | null) => next !== null && (now === null || next < now)

function rangeText(f: Field) {
  return t('retention.range', RANGE[f])
}

function widerText(f: Field) {
  const cap = props.retention?.cap[f] ?? null
  return cap === null ? rangeText(f) : t('retention.wider', { n: cap })
}

function check(f: Field): string | null {
  const v = fromInput(draft.value[f])
  if (v === null) return null
  if (!Number.isInteger(v) || v < RANGE[f].min || v > RANGE[f].max) return rangeText(f)
  const cap = props.retention?.cap[f] ?? null
  if (cap !== null && v > cap) return widerText(f)
  return null
}

async function save() {
  if (!props.canManage || !props.retention) return
  saveFailed.value = false
  const next: Partial<Record<Field, string>> = {}
  for (const f of FIELDS) {
    const e = check(f)
    if (e) next[f] = e
  }
  errors.value = next
  if (Object.keys(next).length) return
  const body = { records: fromInput(draft.value.records), days: fromInput(draft.value.days) }
  const r = props.retention
  const after = { records: tighter(body.records, r.cap.records), days: tighter(body.days, r.cap.days) }
  if (!FIELDS.some((f) => shorter(after[f], r.effective[f]))) return send(body)
  try {
    await confirm({
      tone: 'warning',
      title: t('retention.shrinkTitle'),
      content: () => h('div', { class: 'dialog-body' }, [h('p', t('retention.shrinkBody', { pair: pairText(t, after) })), h('p', { class: 'dialog-warn' }, t('retention.shrinkIrreversible'))]),
      positiveText: t('retention.shrinkConfirm'),
      action: () => send(body),
    })
  } catch {
    saveFailed.value = true
  }
}

async function send(body: { records: number | null; days: number | null }) {
  saving.value = true
  try {
    const r = unwrap(await setGroupRetention({ path: { group_id: props.groupId }, body }))
    emit('update:retention', r)
    message.success(t('retention.saved'))
  } catch (err) {
    const refused: Partial<Record<Field, string>> = {}
    for (const f of FIELDS) if (fieldCode(err, f)) refused[f] = widerText(f)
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
    data-testid="group-retention"
    :aria-busy="saving || (!retention && !failed)"
  >
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title">
          <AppIcon
            name="clock"
            :size="16"
          />{{ t('retention.title') }}
        </h2>
        <p class="rg-panel-desc">
          {{ t('retention.ownDesc') }}
        </p>
      </div>
    </div>
    <div
      v-if="failed"
      class="rg-notice tone-red"
      role="alert"
      data-testid="retention-load-failed"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ t('retention.loadFailed') }}</span>
      <NButton
        size="small"
        data-testid="retention-retry"
        @click="emit('retry')"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>
    <div
      v-else-if="!retention"
      class="rg-more"
    >
      <NSpin size="small" />
    </div>
    <template v-else>
      <div
        v-if="!canManage"
        class="rg-notice"
        role="status"
        data-testid="retention-readonly"
      >
        <AppIcon
          name="lock"
          :size="16"
        /><span>{{ t('retention.readonly') }}</span>
      </div>
      <div
        v-if="saveFailed"
        class="rg-notice tone-red"
        role="alert"
        data-testid="retention-save-failed"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('common.actionFailed') }}</span>
      </div>
      <form
        class="rt-form"
        @submit.prevent="save"
      >
        <div class="rt-fields">
          <label
            v-for="f in FIELDS"
            :key="f"
            class="rg-field"
          >
            <span class="label">{{ t(`retention.${f}Label`) }}</span>
            <span class="rt-row">
              <input
                v-model="draft[f]"
                class="rg-input mono rt-num"
                inputmode="numeric"
                autocomplete="off"
                spellcheck="false"
                :readonly="!canManage"
                :placeholder="t('retention.placeholder', { v: limitText(t, retention.cap[f]) })"
                :aria-invalid="!!errors[f]"
                :data-testid="`retention-${f}`"
              >
              <span class="rt-unit">{{ t(`retention.${f}Unit`) }}</span>
            </span>
            <span
              v-if="errors[f]"
              class="error"
              role="alert"
              :data-testid="`retention-${f}-error`"
            >{{ errors[f] }}</span>
            <span
              v-else-if="retention.capped[f]"
              class="rt-capped"
              :data-testid="`retention-${f}-capped`"
            >
              <AppIcon
                name="warn"
                :size="11"
              />{{ t('retention.capped', { n: limitText(t, retention.cap[f]) }) }}
            </span>
            <span
              v-else
              class="hint"
            >{{ t('retention.emptyHint') }}</span>
          </label>
        </div>
        <div
          v-if="canManage"
          class="rt-actions"
        >
          <NButton
            attr-type="submit"
            type="primary"
            size="small"
            :loading="saving"
            :disabled="saving || !dirty"
            data-testid="retention-save"
          >
            {{ t('retention.save') }}
          </NButton>
        </div>
      </form>
      <p
        class="rt-effective"
        data-testid="retention-effective"
      >
        <span class="rt-effective-h">{{ t('retention.inEffect') }}</span><span>{{ summaryText(t, retention.effective) }}</span>
      </p>
    </template>
  </section>
</template>

<style scoped>
.rt-form {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 12px 24px;
  padding: 13px 15px 14px;
}
.rt-fields {
  display: grid;
  flex: 1 1 420px;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 12px 24px;
}
.rt-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.rt-num {
  width: 200px;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.rt-num:read-only {
  background: var(--surface-2);
  border-style: dashed;
  cursor: default;
}
.rt-unit {
  color: var(--muted);
  font-size: 12px;
}
.rt-capped {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--warning);
  font-size: 11px;
}
.rt-actions {
  align-self: flex-end;
  margin-left: auto;
}
.rt-effective {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 9px;
  margin: 0;
  padding: 8px 15px;
  border-top: 1px solid var(--edge);
  border-radius: 0 0 var(--radius) var(--radius);
  background: var(--surface-2);
  color: var(--soft);
  font-size: 11.5px;
}
.rt-effective-h {
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.03em;
}
@media (max-width: 650px) {
  .rt-form {
    padding: 11px 9px;
  }
  .rt-effective {
    padding: 8px 9px;
  }
  .rt-actions {
    margin-left: 0;
  }
}
</style>
