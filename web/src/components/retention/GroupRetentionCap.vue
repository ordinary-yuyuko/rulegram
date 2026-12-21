<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useMessage } from 'naive-ui'
import { deleteGroupRetentionCap, setGroupRetentionCap } from '../../api/gen/sdk.gen'
import type { GroupRetention } from '../../api/gen/types.gen'
import { unwrap } from '../../api/result'
import AppIcon from '../AppIcon.vue'
import LimitInput from './LimitInput.vue'
import { DAYS_RANGE, RECORDS_RANGE, draftOf, fieldCode, inRange, pairText, valueOf, type LimitDraft } from './limits'

type Field = 'records' | 'days'

const FIELDS: Field[] = ['records', 'days']
const RANGE = { records: RECORDS_RANGE, days: DAYS_RANGE }

const props = defineProps<{ groupId: number; retention: GroupRetention | null; failed: boolean }>()
const emit = defineEmits<{ 'update:retention': [value: GroupRetention]; retry: [] }>()

const { t } = useI18n()
const message = useMessage()

const editing = ref(false)
const draft = ref<Record<Field, LimitDraft>>({ records: draftOf(null), days: draftOf(null) })
const errors = ref<Partial<Record<Field, string>>>({})
const busy = ref<'save' | 'revoke' | null>(null)
const failure = ref(false)

watch(
  () => props.groupId,
  () => {
    editing.value = false
    failure.value = false
  },
)

function open() {
  const r = props.retention
  if (!r) return
  draft.value = { records: draftOf(r.cap.records), days: draftOf(r.cap.days) }
  errors.value = {}
  failure.value = false
  editing.value = true
}

function rangeText(f: Field) {
  return t('retention.range', RANGE[f])
}

function check(f: Field): string | null {
  const d = draft.value[f]
  if (d.unlimited) return null
  if (d.value.trim() === '') return t('retention.required')
  return inRange(valueOf(d), RANGE[f]) ? null : rangeText(f)
}

async function save() {
  const next: Partial<Record<Field, string>> = {}
  for (const f of FIELDS) {
    const e = check(f)
    if (e) next[f] = e
  }
  errors.value = next
  if (Object.keys(next).length) return
  failure.value = false
  busy.value = 'save'
  try {
    const body = { records: valueOf(draft.value.records), days: valueOf(draft.value.days) }
    emit('update:retention', unwrap(await setGroupRetentionCap({ path: { group_id: props.groupId }, body })))
    editing.value = false
    message.success(t('retention.capSaved'))
  } catch (err) {
    const refused: Partial<Record<Field, string>> = {}
    for (const f of FIELDS) if (fieldCode(err, f)) refused[f] = rangeText(f)
    errors.value = refused
    if (!Object.keys(refused).length) failure.value = true
  } finally {
    busy.value = null
  }
}

async function revoke() {
  failure.value = false
  busy.value = 'revoke'
  try {
    emit('update:retention', unwrap(await deleteGroupRetentionCap({ path: { group_id: props.groupId } })))
    editing.value = false
    message.success(t('retention.capRevoked'))
  } catch {
    failure.value = true
  } finally {
    busy.value = null
  }
}
</script>

<template>
  <section class="rg-panel" data-testid="group-retention-cap" :aria-busy="busy !== null || (!retention && !failed)">
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title"><AppIcon name="lock" :size="16" />{{ t('retention.capTitle') }}</h2>
        <p class="rg-panel-desc">{{ t('retention.capDesc') }}</p>
      </div>
      <span v-if="retention?.cap_custom" class="badge tone-warning" data-testid="cap-custom">{{ t('retention.custom') }}</span>
    </div>
    <div v-if="failed" class="rg-notice tone-red" role="alert" data-testid="cap-load-failed">
      <AppIcon name="warn" :size="16" /><span>{{ t('retention.loadFailed') }}</span>
      <NButton size="small" @click="emit('retry')">{{ t('common.retry') }}</NButton>
    </div>
    <div v-else-if="!retention" class="rg-more"><NSpin size="small" /></div>
    <template v-else>
      <div v-if="failure" class="rg-notice tone-red" role="alert" data-testid="cap-error">
        <AppIcon name="warn" :size="16" /><span>{{ t('common.actionFailed') }}</span>
      </div>
      <div class="rc-row">
        <p v-if="retention.cap_custom" class="rc-now" data-testid="cap-value">
          <span class="rc-now-h">{{ t('retention.exceptionIs') }}</span><b class="mono">{{ pairText(t, retention.cap) }}</b>
        </p>
        <p v-else class="rc-now" data-testid="cap-default">{{ t('retention.defaultIs', { pair: pairText(t, retention.cap) }) }}</p>
        <span v-if="!editing" class="rc-actions">
          <template v-if="retention.cap_custom">
            <NButton size="small" class="rg-subtle" :disabled="busy !== null" data-testid="cap-edit" @click="open">{{ t('retention.edit') }}</NButton>
            <NButton size="small" class="rg-danger" :loading="busy === 'revoke'" :disabled="busy !== null" data-testid="cap-revoke" @click="revoke">{{ t('retention.revoke') }}</NButton>
          </template>
          <NButton v-else size="small" class="rg-subtle" :disabled="busy !== null" data-testid="cap-set" @click="open">
            <AppIcon name="plus" :size="12" />{{ t('retention.setException') }}
          </NButton>
        </span>
      </div>
      <form v-if="editing" class="rc-form" data-testid="cap-form" @submit.prevent="save">
        <div class="rc-fields">
          <LimitInput
            v-for="f in FIELDS"
            :key="f"
            v-model="draft[f]"
            :label="t(`retention.${f}Label`)"
            :unit="t(`retention.${f}Unit`)"
            :error="errors[f]"
            :disabled="busy !== null"
            :testid="`cap-${f}`"
          />
        </div>
        <div class="rg-form-actions">
          <NButton class="rg-subtle" size="small" :disabled="busy !== null" @click="editing = false">{{ t('common.cancel') }}</NButton>
          <NButton attr-type="submit" type="primary" size="small" :loading="busy === 'save'" data-testid="cap-save">{{ t('retention.save') }}</NButton>
        </div>
      </form>
    </template>
  </section>
</template>

<style scoped>
.rc-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 16px;
  padding: 11px 15px;
}
.rc-now {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 9px;
  margin: 0;
  color: var(--soft);
  font-size: 12px;
}
.rc-now-h {
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.03em;
}
.rc-now b {
  color: var(--ink);
  font-size: 12px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.rc-actions {
  display: flex;
  gap: 6px;
}
.rc-form {
  display: grid;
  gap: 10px;
  margin: 0 15px 13px;
  padding: 10px 12px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--surface-2);
  animation: enter 0.15s ease-out;
}
.rc-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: 12px 24px;
}
@keyframes enter {
  from {
    opacity: 0;
    transform: translateY(-3px);
  }
}
@media (prefers-reduced-motion: reduce) {
  .rc-form {
    animation: none;
  }
}
@media (max-width: 650px) {
  .rc-row {
    padding: 11px 9px;
  }
  .rc-form {
    margin: 0 9px 11px;
  }
}
</style>
