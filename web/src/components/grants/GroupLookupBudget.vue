<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useMessage } from 'naive-ui'
import { getGroupLookupBudget, setGroupLookupBudget } from '../../api/gen/sdk.gen'
import type { GroupLookupBudget, LookupBudgetOverride } from '../../api/gen/types.gen'
import { unwrap } from '../../api/result'
import AppIcon from '../AppIcon.vue'
import SegControl from '../SegControl.vue'
import { useUnsavedGuard } from '../../composables/useUnsavedGuard'
import { fieldCode } from '../retention/limits'
import { LOOKUP_BUDGET_RANGE, type LookupBudgetField } from './lookupBudget'

type Choice = 'default' | 'custom'
type Draft = Record<LookupBudgetField, { choice: Choice; value: string }>

const props = defineProps<{ groupId: number }>()
const FIELDS: LookupBudgetField[] = ['lookups', 'window_seconds']
const TESTID: Record<LookupBudgetField, string> = { lookups: 'lookups', window_seconds: 'window' }

const { t } = useI18n()
const message = useMessage()

const budget = ref<GroupLookupBudget | null>(null)
const draft = ref<Draft | null>(null)
const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const saveFailed = ref(false)
const errors = ref<Partial<Record<LookupBudgetField, string>>>({})

function draftOf(b: GroupLookupBudget): Draft {
  // eslint-disable-next-line @typescript-eslint/no-unnecessary-type-assertion -- vue-tsc needs this assertion
  const one = (v: number | null) => ({ choice: (v === null ? 'default' : 'custom') as Choice, value: v === null ? '' : String(v) })
  return { lookups: one(b.override.lookups), window_seconds: one(b.override.window_seconds) }
}

function intOf(v: string) {
  return /^\d+$/.test(v.trim()) ? Number(v.trim()) : NaN
}

function bodyOf(d: Draft): LookupBudgetOverride {
  const one = (f: LookupBudgetField) => (d[f].choice === 'default' ? null : intOf(d[f].value))
  return { lookups: one('lookups'), window_seconds: one('window_seconds') }
}

const dirty = computed(() => {
  if (!budget.value || !draft.value) return false
  return JSON.stringify(bodyOf(draft.value)) !== JSON.stringify(bodyOf(draftOf(budget.value)))
})
useUnsavedGuard(dirty)

function shown(f: LookupBudgetField, n: number) {
  return f === 'window_seconds' ? t('group.lookupBudget.secondsN', { n }) : String(n)
}

function options(f: LookupBudgetField) {
  return (['default', 'custom'] as Choice[]).map((c) => ({
    value: c,
    label: c === 'default' ? t('group.grantFollow') : t('group.lookupBudget.custom'),
    note: c === 'default' && budget.value ? t('group.grantFollowIs', { value: shown(f, budget.value.defaults[f]) }) : undefined,
    testid: `budget-${TESTID[f]}-${c}`,
  }))
}

function show(b: GroupLookupBudget) {
  budget.value = b
  draft.value = draftOf(b)
}

async function load() {
  const id = props.groupId
  loading.value = true
  try {
    const b = unwrap(await getGroupLookupBudget({ path: { group_id: id } }))
    if (id !== props.groupId) return
    show(b)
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
    budget.value = null
    draft.value = null
    errors.value = {}
    saveFailed.value = false
    void load()
  },
  { immediate: true },
)

function choose(f: LookupBudgetField, c: Choice) {
  if (!draft.value) return
  const value = c === 'custom' && !draft.value[f].value && budget.value ? String(budget.value.defaults[f]) : draft.value[f].value
  draft.value = { ...draft.value, [f]: { choice: c, value } }
  errors.value = {}
}

async function save() {
  const d = draft.value
  if (!d || saving.value) return
  saveFailed.value = false
  const body = bodyOf(d)
  const next: Partial<Record<LookupBudgetField, string>> = {}
  for (const f of FIELDS) {
    const v = body[f]
    const r = LOOKUP_BUDGET_RANGE[f]
    if (v !== null && (!Number.isInteger(v) || v < r.min || v > r.max)) next[f] = t('retention.range', r)
  }
  errors.value = next
  if (Object.keys(next).length) return
  saving.value = true
  try {
    show(unwrap(await setGroupLookupBudget({ path: { group_id: props.groupId }, body })))
    message.success(t('group.lookupBudget.saved'))
  } catch (err) {
    const refused: Partial<Record<LookupBudgetField, string>> = {}
    for (const f of FIELDS) if (fieldCode(err, f)) refused[f] = t('retention.range', LOOKUP_BUDGET_RANGE[f])
    errors.value = refused
    if (!Object.keys(refused).length) saveFailed.value = true
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div
    class="glb"
    data-testid="group-lookup-budget"
    :aria-busy="loading || saving"
  >
    <div class="glb-head">
      <b>{{ t('group.lookupBudget.title') }}</b>
      <small>{{ t('group.lookupBudget.desc') }}</small>
      <span
        v-if="budget?.custom"
        class="badge compact tone-warning"
        data-testid="budget-custom"
      >{{ t('group.grantsCustom') }}</span>
    </div>
    <div
      v-if="loadFailed"
      class="rg-notice tone-red"
      role="alert"
      data-testid="budget-load-failed"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ t('group.lookupBudget.loadFailed') }}</span>
      <NButton
        size="small"
        :loading="loading"
        @click="load"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>
    <div
      v-else-if="!budget || !draft"
      class="rg-more"
    >
      <NSpin size="small" />
    </div>
    <form
      v-else
      data-testid="budget-form"
      @submit.prevent="save"
    >
      <div
        v-if="saveFailed"
        class="rg-notice tone-red"
        role="alert"
        data-testid="budget-save-failed"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('common.actionFailed') }}</span>
      </div>
      <div
        v-for="f in FIELDS"
        :key="f"
        class="glb-row"
        :data-testid="`budget-${TESTID[f]}`"
      >
        <div class="glb-name">
          <b :id="`glb-${f}`">{{ t(`group.lookupBudget.${f}`) }}</b>
          <small>{{ t(`group.lookupBudget.${f}Desc`) }}</small>
        </div>
        <div class="glb-ctl">
          <SegControl
            :model-value="draft[f].choice"
            :options="options(f)"
            :aria-labelledby="`glb-${f}`"
            :disabled="saving"
            @update:model-value="(c: Choice) => choose(f, c)"
          />
          <label
            v-if="draft[f].choice === 'custom'"
            class="rg-field"
          >
            <span class="label">{{ t(`group.lookupBudget.${f}`) }}</span>
            <span class="glb-num">
              <input
                v-model="draft[f].value"
                class="rg-input mono"
                inputmode="numeric"
                autocomplete="off"
                :disabled="saving"
                :aria-invalid="!!errors[f]"
                :data-testid="`budget-${TESTID[f]}-value`"
              >
              <span class="glb-unit">{{ t(`group.lookupBudget.${f}Unit`) }}</span>
            </span>
          </label>
          <span
            v-if="errors[f]"
            class="glb-error"
            role="alert"
            :data-testid="`budget-${TESTID[f]}-error`"
          >{{ errors[f] }}</span>
        </div>
        <span class="glb-effective">
          <span class="glb-effective-h">{{ t('group.grantEffective') }}</span>
          <span
            class="badge compact mono"
            :data-testid="`budget-${TESTID[f]}-effective`"
          >{{ shown(f, budget.effective[f]) }}</span>
        </span>
      </div>
      <div class="rg-form-actions glb-foot">
        <NButton
          attr-type="submit"
          type="primary"
          size="small"
          :loading="saving"
          :disabled="saving || !dirty"
          data-testid="budget-save"
        >
          {{ t('group.lookupBudget.save') }}
        </NButton>
      </div>
    </form>
  </div>
</template>

<style scoped>
.glb {
  border-top: 1px solid var(--edge);
}
.glb > .rg-notice,
.glb form > .rg-notice {
  margin: 11px 15px 0;
}
.glb-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 10px;
  padding: 11px 15px 0;
}
.glb-head b {
  color: var(--ink);
}
.glb-head small {
  color: var(--muted);
}
.glb-row {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) minmax(0, auto) minmax(92px, auto);
  align-items: start;
  gap: 10px 18px;
  padding: 11px 15px;
}
.glb-name b {
  display: block;
  color: var(--ink);
}
.glb-name small {
  display: block;
  margin-top: 2px;
  color: var(--muted);
}
.glb-ctl {
  display: grid;
  justify-items: end;
  gap: 9px;
}
.glb-num {
  display: flex;
  align-items: center;
  gap: 7px;
}
.glb-num .rg-input {
  width: 90px;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.glb-unit {
  min-width: 24px;
  color: var(--muted);
  font-size: 12px;
}
.glb-error {
  color: var(--red);
  font-size: 11px;
}
.glb-effective {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  padding-top: 4px;
}
.glb-effective-h {
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.03em;
}
.glb-foot {
  padding: 0 15px 13px;
}
@media (max-width: 650px) {
  .glb-head,
  .glb-row {
    padding-inline: 9px;
  }
  .glb-row {
    grid-template-columns: 1fr;
  }
  .glb-ctl {
    justify-items: start;
  }
  .glb-effective {
    justify-content: flex-start;
  }
  .glb-foot {
    padding: 0 9px 11px;
  }
}
</style>
