<script setup lang="ts">
import { computed, h, onMounted, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { NButton, NSpin, useMessage } from 'naive-ui'
import {
  clearProfileCache,
  getBlueprintSettings,
  getBotSettings,
  getGrantDefaults,
  getLookupBudgetDefaults,
  getGroupKvSettings,
  getProfileCache,
  getRecordExportSettings,
  getRetentionSettings,
  previewAllBlueprintGc,
  runAllBlueprintGc,
  setBlueprintSettings,
  setBotSettings,
  setGrantDefaults,
  setLookupBudgetDefaults,
  setGroupKvSettings,
  setProfileCache,
  setRecordExportSettings,
  setRetentionSettings,
} from '../api/gen/sdk.gen'
import type {
  AllBlueprintGcPreview,
  BlueprintSettings,
  BotSettingsBody,
  GrantSet,
  LookupBudget,
  GroupGcResult,
  GroupKvSettings,
  ProfileCacheKind,
  RecordExportSettingsBody,
  RecordExportSettingsInputBody,
  RetentionSettings,
} from '../api/gen/types.gen'
import { HttpError, statusOf, unwrap } from '../api/result'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import SaveRow from '../components/SaveRow.vue'
import SegControl from '../components/SegControl.vue'
import { useConfirm } from '../composables/useConfirm'
import { useUnsavedGuard } from '../composables/useUnsavedGuard'
import LimitInput from '../components/retention/LimitInput.vue'
import { LOOKUP_BUDGET_RANGE, type LookupBudgetField } from '../components/grants/lookupBudget'
import { DAYS_RANGE, RECORDS_RANGE, USAGE_DAYS_RANGE, draftOf, fieldCode, inRange, valueOf, type LimitDraft } from '../components/retention/limits'

const BS_FIELDS = ['register_per_minute', 'register_per_day', 'total_limit', 'per_user_limit'] as const
type BsField = (typeof BS_FIELDS)[number]
const BS_RANGE = {
  register_per_minute: { min: 1, max: 60 },
  register_per_day: { min: 1, max: 1000 },
  total_limit: { min: 1, max: 500 },
  per_user_limit: { min: 1, max: 100 },
}
const BS_KEY = { register_per_minute: 'perMinute', register_per_day: 'perDay', total_limit: 'total', per_user_limit: 'perUser' }
const BS_TESTID = { register_per_minute: 'bs-per-minute', register_per_day: 'bs-per-day', total_limit: 'bs-total', per_user_limit: 'bs-per-user' }
const RECYCLE_RANGE = { min: 7, max: 365 }

const MAX_GROUP_LIMIT = 1000
const MAX_SEND = 20
const MAX_DRY_RUN = 60
const SHOWN_KINDS = ['sender', 'reference', 'public_page', 'personal_channel']
const GRANT_ITEMS: (keyof GrantSet)[] = ['references', 'public_pages', 'images', 'personal_channel', 'image_storage']
const RS_FIELDS = ['records', 'days', 'usage_days'] as const
type RsField = (typeof RS_FIELDS)[number]
const RS_RANGE = { records: RECORDS_RANGE, days: DAYS_RANGE, usage_days: USAGE_DAYS_RANGE }
const RS_TESTID = { records: 'rs-records', days: 'rs-days', usage_days: 'rs-usage-days' }
const RS_LABEL = { records: 'rootSettings.rsRecords', days: 'rootSettings.rsDays', usage_days: 'rootSettings.rsUsageDays' }
const RS_UNIT = { records: 'retention.recordsUnit', days: 'retention.daysUnit', usage_days: 'retention.daysUnit' }

const KV_FIELDS = ['item_limit', 'rate', 'burst'] as const
type KvField = (typeof KV_FIELDS)[number]
const KV_RANGE = { item_limit: { min: 1, max: 10_000_000 }, rate: { min: 1, max: 1000 }, burst: { min: 1, max: 10_000 } }
const KV_TESTID = { item_limit: 'kv-item-limit', rate: 'kv-rate', burst: 'kv-burst' }
const KV_LABEL = { item_limit: 'rootSettings.kvItemLimit', rate: 'rootSettings.kvRate', burst: 'rootSettings.kvBurst' }
const KV_UNIT = { item_limit: 'group.kvLimits.itemsUnit', rate: 'group.kvLimits.rateUnit', burst: 'group.kvLimits.burstUnit' }
const KV_QUEUE = 600

const TTL_FACTOR = { s: 1, m: 60, h: 3600, d: 86400 } as const
type TtlUnit = keyof typeof TTL_FACTOR
const TTL_UNITS: TtlUnit[] = ['s', 'm', 'h', 'd']
type TtlDraft = { value: string; unit: TtlUnit }

const SECTIONS = [
  { id: 'settings-limit', title: 'rootSettings.limitTitle' },
  { id: 'settings-grants', title: 'rootSettings.grantsTitle' },
  { id: 'settings-retention', title: 'rootSettings.rsTitle' },
  { id: 'settings-exports', title: 'rootSettings.recordExports.title' },
  { id: 'settings-kv', title: 'rootSettings.kvTitle' },
  { id: 'settings-bots', title: 'rootSettings.bots.title' },
  { id: 'settings-gc', title: 'rootSettings.gcTitle' },
  { id: 'settings-cache', title: 'rootSettings.cacheTitle' },
]

const MB = 1048576
const GB = 1073741824
const RE_BYTES = { min: 104857600, max: 10737418240 }
const RE_FIELDS = ['window_start', 'window_end', 'concurrency', 'batch_gap_minutes', 'limit_count', 'limit_period', 'ttl_days', 'max_bytes'] as const
type ReField = (typeof RE_FIELDS)[number]
type SizeUnit = 'mb' | 'gb'
type ReDraft = {
  window_start: string
  window_end: string
  concurrency: string
  batch_gap_minutes: string
  count: LimitDraft
  limit_period: 'day' | 'week'
  ttl_days: string
  size: string
  unit: SizeUnit
}
const RE_INT = {
  concurrency: { min: 1, max: 8, error: 'rootSettings.recordExports.concurrencyRange' },
  batch_gap_minutes: { min: 0, max: 120, error: 'rootSettings.recordExports.batchGapRange' },
  ttl_days: { min: 1, max: 30, error: 'rootSettings.recordExports.ttlRange' },
} as const
const RE_NUMBERS = [
  { field: 'concurrency', key: 'concurrency', testid: 're-concurrency' },
  { field: 'batch_gap_minutes', key: 'batchGap', testid: 're-batch-gap' },
  { field: 'ttl_days', key: 'ttl', testid: 're-ttl' },
] as const
const RE_ERROR: Record<ReField, string> = {
  window_start: 'rootSettings.recordExports.invalidFormat',
  window_end: 'rootSettings.recordExports.invalidFormat',
  concurrency: RE_INT.concurrency.error,
  batch_gap_minutes: RE_INT.batch_gap_minutes.error,
  limit_count: 'rootSettings.recordExports.countRange',
  limit_period: 'rootSettings.recordExports.invalid',
  ttl_days: RE_INT.ttl_days.error,
  max_bytes: 'rootSettings.recordExports.maxBytesRange',
}

const i18n = useI18n()
const { t } = i18n
const te = (key: string) => i18n.te(key)
const { confirm } = useConfirm()
const message = useMessage()
const uid = useId()
const msgId = (name: string) => `${uid}-${name}-msg`

const notFound = ref(false)

const limit = ref<number | null>(null)
const limitValue = ref('')
const send = ref<number | null>(null)
const sendValue = ref('')
const dryRun = ref<number | null>(null)
const dryRunValue = ref('')
const dryRunError = ref<string | null>(null)
const sendError = ref<string | null>(null)
const limitLoading = ref(false)
const limitLoadFailed = ref(false)
const limitSaving = ref(false)
const limitError = ref<string | null>(null)
const limitFormError = ref<string | null>(null)

const preview = ref<AllBlueprintGcPreview | null>(null)
const previewing = ref(false)
const running = ref(false)
const gcError = ref<string | null>(null)
const results = ref<GroupGcResult[] | null>(null)

const grants = ref<GrantSet | null>(null)
const grantsDraft = ref<GrantSet | null>(null)
const grantsLoading = ref(false)
const grantsLoadFailed = ref(false)
const grantsSaving = ref(false)
const grantsError = ref<string | null>(null)
const shownGrants = computed(() => grantsDraft.value ?? grants.value)

const rs = ref<RetentionSettings | null>(null)
const rsDraft = ref<Record<RsField, LimitDraft>>({ records: draftOf(null), days: draftOf(null), usage_days: draftOf(null) })
const rsErrors = ref<Partial<Record<RsField, string>>>({})
const rsLoading = ref(false)
const rsLoadFailed = ref(false)
const rsSaving = ref(false)
const rsError = ref<string | null>(null)
const rsDirty = computed(() => {
  const cur = rs.value
  if (!cur) return false
  return RS_FIELDS.some((f) => {
    const d = rsDraft.value[f]
    return d.unlimited !== (cur[f] === null) || (!d.unlimited && valueOf(d) !== cur[f])
  })
})

const re = ref<RecordExportSettingsBody | null>(null)
const reDraft = ref<ReDraft | null>(null)
const reErrors = ref<Partial<Record<ReField, string>>>({})
const reLoading = ref(false)
const reLoadFailed = ref(false)
const reSaving = ref(false)
const reError = ref<string | null>(null)

const bs = ref<BotSettingsBody | null>(null)
const bsDraft = ref<Record<BsField, string>>({ register_per_minute: '', register_per_day: '', total_limit: '', per_user_limit: '' })
const bsRecycle = ref<LimitDraft>(draftOf(null))
const bsErrors = ref<Partial<Record<BsField | 'recycle_days', string>>>({})
const bsLoading = ref(false)
const bsLoadFailed = ref(false)
const bsSaving = ref(false)
const bsError = ref<string | null>(null)
const bsBody = computed<BotSettingsBody>(() => {
  const d = bsDraft.value
  const recycle = valueOf(bsRecycle.value)
  return {
    register_per_minute: parseInt10(d.register_per_minute),
    register_per_day: parseInt10(d.register_per_day),
    total_limit: parseInt10(d.total_limit),
    per_user_limit: parseInt10(d.per_user_limit),
    recycle_days: recycle ?? 0,
  }
})
const bsDirty = computed(() => {
  const cur = bs.value
  if (!cur) return false
  const next = bsBody.value
  return [...BS_FIELDS, 'recycle_days' as const].some((f) => next[f] !== cur[f])
})

const kinds = ref<ProfileCacheKind[] | null>(null)
const ttlDrafts = ref<Record<string, TtlDraft>>({})
const ttlErrors = ref<Record<string, string>>({})
const cacheLoading = ref(false)
const cacheLoadFailed = ref(false)
const cacheBusy = ref<string | null>(null)
const cacheError = ref<string | null>(null)

function parseInt10(v: string) {
  return /^\d+$/.test(v.trim()) ? Number(v.trim()) : NaN
}
const parsedLimit = computed(() => parseInt10(limitValue.value))
const parsedSend = computed(() => parseInt10(sendValue.value))
const parsedDryRun = computed(() => parseInt10(dryRunValue.value))
const limitDirty = computed(
  () => limit.value !== null && (parsedLimit.value !== limit.value || parsedSend.value !== send.value || parsedDryRun.value !== dryRun.value),
)
const shownKinds = computed(() => (kinds.value ?? []).filter((k) => SHOWN_KINDS.includes(k.kind)))
const ttlUnitOptions = (kind: string) => TTL_UNITS.map((u) => ({ value: u, label: t(`rootSettings.ttlUnit.${u}`), testid: `ttl-unit-${kind}-${u}` }))
const resultTotal = computed(() => (results.value ?? []).reduce((n, r) => n + r.deleted, 0))
const resultFailed = computed(() => (results.value ?? []).filter((r) => r.error).length)

function failed(err: unknown) {
  if (statusOf(err) === 404) notFound.value = true
  if (statusOf(err) === 503) return t('common.unavailable')
  return t('common.actionFailed')
}

function kindName(kind: string) {
  return te(`rootSettings.kind.${kind}`) ? t(`rootSettings.kind.${kind}`) : kind
}

function ttlDraft(n: number): TtlDraft {
  const unit = n === 0 ? 's' : ([...TTL_UNITS].reverse().find((u) => n % TTL_FACTOR[u] === 0) ?? 's')
  return { value: String(n / TTL_FACTOR[unit]), unit }
}

function ttlSecondsOf(d: TtlDraft | undefined) {
  const raw = d?.value.trim() ?? ''
  return /^\d+$/.test(raw) ? Number(raw) * TTL_FACTOR[d?.unit ?? 's'] : NaN
}

function setTtlUnit(kind: string, unit: TtlUnit) {
  const d = ttlDrafts.value[kind]
  if (!d || d.unit === unit) return
  const secs = ttlSecondsOf(d)
  const value = Number.isFinite(secs) && secs % TTL_FACTOR[unit] === 0 ? String(secs / TTL_FACTOR[unit]) : d.value
  ttlDrafts.value = { ...ttlDrafts.value, [kind]: { value, unit } }
}

function setTtlValue(kind: string, value: string) {
  const d = ttlDrafts.value[kind]
  if (d) ttlDrafts.value = { ...ttlDrafts.value, [kind]: { ...d, value } }
}

function seconds(n: number) {
  if (n === 0) return t('rootSettings.noCache')
  if (n % 86400 === 0) return t('rootSettings.days', { n: n / 86400 })
  if (n % 3600 === 0) return t('rootSettings.hours', { n: n / 3600 })
  if (n % 60 === 0) return t('rootSettings.minutes', { n: n / 60 })
  return t('rootSettings.seconds', { n })
}

async function loadLimit() {
  limitLoading.value = true
  try {
    showSettings(unwrap(await getBlueprintSettings()))
    limitLoadFailed.value = false
  } catch (err) {
    failed(err)
    limitLoadFailed.value = true
  } finally {
    limitLoading.value = false
  }
}

function showSettings(r: BlueprintSettings) {
  limit.value = r.group_limit
  limitValue.value = String(r.group_limit)
  send.value = r.send_per_minute
  sendValue.value = String(r.send_per_minute)
  dryRun.value = r.dry_run_per_minute
  dryRunValue.value = String(r.dry_run_per_minute)
}

function refusedField(err: unknown): 'limit' | 'send' | 'dryRun' | null {
  if (!(err instanceof HttpError) || err.status !== 422) return null
  if (err.errors.some((e) => e.location === 'body.send_per_minute')) return 'send'
  if (err.errors.some((e) => e.location === 'body.dry_run_per_minute')) return 'dryRun'
  return 'limit'
}

function discardLimit() {
  if (limit.value === null || send.value === null || dryRun.value === null) return
  showSettings({ group_limit: limit.value, send_per_minute: send.value, dry_run_per_minute: dryRun.value })
  limitError.value = null
  sendError.value = null
  dryRunError.value = null
  limitFormError.value = null
}

async function saveLimit() {
  limitFormError.value = null
  limitError.value = null
  sendError.value = null
  dryRunError.value = null
  const n = parsedLimit.value
  const m = parsedSend.value
  const d = parsedDryRun.value
  if (!Number.isInteger(n) || n < 1 || n > MAX_GROUP_LIMIT) limitError.value = t('rootSettings.limitRange')
  if (!Number.isInteger(m) || m < 1 || m > MAX_SEND) sendError.value = t('rootSettings.sendRange')
  if (!Number.isInteger(d) || d < 1 || d > MAX_DRY_RUN) dryRunError.value = t('rootSettings.dryRunRange')
  if (limitError.value || sendError.value || dryRunError.value) return
  limitSaving.value = true
  try {
    showSettings(unwrap(await setBlueprintSettings({ body: { group_limit: n, send_per_minute: m, dry_run_per_minute: d } })))
    message.success(t('rootSettings.limitSaved'))
  } catch (err) {
    const field = refusedField(err)
    if (field === 'send') sendError.value = t('rootSettings.sendRange')
    else if (field === 'dryRun') dryRunError.value = t('rootSettings.dryRunRange')
    else if (field === 'limit') limitError.value = t('rootSettings.limitRange')
    else limitFormError.value = failed(err)
  } finally {
    limitSaving.value = false
  }
}

async function loadGrants() {
  grantsLoading.value = true
  try {
    grants.value = unwrap(await getGrantDefaults())
    grantsLoadFailed.value = false
  } catch (err) {
    failed(err)
    grantsLoadFailed.value = true
  } finally {
    grantsLoading.value = false
  }
}

const budget = ref<LookupBudget | null>(null)
const budgetDraft = ref<Record<LookupBudgetField, string>>({ lookups: '', window_seconds: '' })
const budgetLoading = ref(false)
const budgetLoadFailed = ref(false)
const budgetSaving = ref(false)
const budgetFormError = ref<string | null>(null)
const budgetErrors = ref<Partial<Record<LookupBudgetField, string>>>({})
const BUDGET_FIELDS: LookupBudgetField[] = ['lookups', 'window_seconds']
const budgetDirty = computed(() => !!budget.value && BUDGET_FIELDS.some((f) => parseInt10(budgetDraft.value[f]) !== budget.value?.[f]))

function showBudget(b: LookupBudget) {
  budget.value = b
  budgetDraft.value = { lookups: String(b.lookups), window_seconds: String(b.window_seconds) }
}

async function loadBudget() {
  budgetLoading.value = true
  try {
    showBudget(unwrap(await getLookupBudgetDefaults()))
    budgetLoadFailed.value = false
  } catch (err) {
    failed(err)
    budgetLoadFailed.value = true
  } finally {
    budgetLoading.value = false
  }
}

function discardBudget() {
  if (budget.value) showBudget(budget.value)
  budgetErrors.value = {}
  budgetFormError.value = null
}

async function saveBudget() {
  budgetFormError.value = null
  const body = { lookups: parseInt10(budgetDraft.value.lookups), window_seconds: parseInt10(budgetDraft.value.window_seconds) }
  const next: Partial<Record<LookupBudgetField, string>> = {}
  for (const f of BUDGET_FIELDS) {
    const r = LOOKUP_BUDGET_RANGE[f]
    if (!Number.isInteger(body[f]) || body[f] < r.min || body[f] > r.max) next[f] = t('retention.range', r)
  }
  budgetErrors.value = next
  if (Object.keys(next).length) return
  budgetSaving.value = true
  try {
    showBudget(unwrap(await setLookupBudgetDefaults({ body })))
    message.success(t('rootSettings.budgetSaved'))
  } catch (err) {
    const refused: Partial<Record<LookupBudgetField, string>> = {}
    for (const f of BUDGET_FIELDS) if (fieldCode(err, f)) refused[f] = t('retention.range', LOOKUP_BUDGET_RANGE[f])
    budgetErrors.value = refused
    if (!Object.keys(refused).length) budgetFormError.value = failed(err)
  } finally {
    budgetSaving.value = false
  }
}

async function toggleGrant(item: keyof GrantSet, on: boolean) {
  if (!grants.value) return
  const next = { ...grants.value, [item]: on }
  grantsDraft.value = next
  grantsError.value = null
  grantsSaving.value = true
  try {
    grants.value = unwrap(await setGrantDefaults({ body: next }))
    message.success(t('rootSettings.grantsSaved'))
  } catch (err) {
    grantsError.value = failed(err)
  } finally {
    grantsDraft.value = null
    grantsSaving.value = false
  }
}

function showRetention(r: RetentionSettings) {
  rs.value = r
  rsDraft.value = { records: draftOf(r.records), days: draftOf(r.days), usage_days: draftOf(r.usage_days) }
}

async function loadRetention() {
  rsLoading.value = true
  try {
    showRetention(unwrap(await getRetentionSettings()))
    rsLoadFailed.value = false
  } catch (err) {
    failed(err)
    rsLoadFailed.value = true
  } finally {
    rsLoading.value = false
  }
}

function rsRange(f: RsField) {
  return t('retention.range', RS_RANGE[f])
}

function discardRetention() {
  if (rs.value) showRetention(rs.value)
  rsErrors.value = {}
  rsError.value = null
}

async function askSaveRetention() {
  const cur = rs.value
  if (!cur || rsSaving.value) return
  rsError.value = null
  const errors: Partial<Record<RsField, string>> = {}
  for (const f of RS_FIELDS) {
    const d = rsDraft.value[f]
    if (d.unlimited) continue
    if (d.value.trim() === '') errors[f] = t('retention.required')
    else if (!inRange(valueOf(d), RS_RANGE[f])) errors[f] = rsRange(f)
  }
  rsErrors.value = errors
  if (Object.keys(errors).length) return
  const body: RetentionSettings = { records: valueOf(rsDraft.value.records), days: valueOf(rsDraft.value.days), usage_days: valueOf(rsDraft.value.usage_days) }
  const fewer = body.usage_days !== null && (cur.usage_days === null || body.usage_days < cur.usage_days)
  if (!fewer) return void saveRetention(body)
  try {
    await confirm({
      tone: 'danger',
      title: t('rootSettings.rsShrinkTitle'),
      content: () =>
        h('div', { class: 'dialog-body' }, [
          h('p', t('rootSettings.rsShrinkConfirm', { n: body.usage_days })),
          h('p', { class: 'dialog-warn' }, t('rootSettings.rsShrinkIrreversible')),
        ]),
      positiveText: t('rootSettings.rsShrinkRun'),
      action: () => saveRetention(body),
    })
  } catch (err) {
    rsError.value = failed(err)
  }
}

async function saveRetention(body: RetentionSettings) {
  rsSaving.value = true
  try {
    showRetention(unwrap(await setRetentionSettings({ body })))
    rsErrors.value = {}
    message.success(t('rootSettings.rsSaved'))
  } catch (err) {
    const refused: Partial<Record<RsField, string>> = {}
    for (const f of RS_FIELDS) if (fieldCode(err, f)) refused[f] = rsRange(f)
    rsErrors.value = refused
    if (!Object.keys(refused).length) rsError.value = failed(err)
  } finally {
    rsSaving.value = false
  }
}

const kv = ref<GroupKvSettings | null>(null)
const kvDraft = ref<Record<KvField, LimitDraft>>({ item_limit: draftOf(null), rate: draftOf(null), burst: draftOf(null) })
const kvErrors = ref<Partial<Record<KvField, string>>>({})
const kvLoading = ref(false)
const kvLoadFailed = ref(false)
const kvSaving = ref(false)
const kvError = ref<string | null>(null)

function kvValue(d: LimitDraft) {
  return valueOf(d) ?? -1
}

const kvBody = computed<GroupKvSettings>(() => ({
  item_limit: kvValue(kvDraft.value.item_limit),
  rate: kvValue(kvDraft.value.rate),
  burst: kvValue(kvDraft.value.burst),
}))
const kvDirty = computed(() => !!kv.value && KV_FIELDS.some((f) => kvBody.value[f] !== kv.value?.[f]))
const kvQueueNote = computed(() => {
  const r = kvBody.value.rate
  if (!inRange(r, KV_RANGE.rate)) return t('group.kvLimits.queueAny', { n: KV_QUEUE })
  return t('group.kvLimits.queue', { n: KV_QUEUE, rate: r, seconds: Math.round((KV_QUEUE / r) * 10) / 10 })
})

function showKV(s: GroupKvSettings) {
  kv.value = s
  const of = (n: number) => draftOf(n === -1 ? null : n)
  kvDraft.value = { item_limit: of(s.item_limit), rate: of(s.rate), burst: of(s.burst) }
}

function setKV(f: KvField, d: LimitDraft) {
  const next = { ...kvDraft.value, [f]: d }
  if (f !== 'item_limit' && d.unlimited !== kvDraft.value[f].unlimited) {
    const other = f === 'rate' ? 'burst' : 'rate'
    next[other] = { ...next[other], unlimited: d.unlimited }
  }
  kvDraft.value = next
}

function discardKV() {
  if (kv.value) showKV(kv.value)
  kvErrors.value = {}
  kvError.value = null
}

async function loadKV() {
  kvLoading.value = true
  try {
    showKV(unwrap(await getGroupKvSettings()))
    kvLoadFailed.value = false
  } catch (err) {
    failed(err)
    kvLoadFailed.value = true
  } finally {
    kvLoading.value = false
  }
}

async function saveKV() {
  if (!kv.value || kvSaving.value) return
  kvError.value = null
  const errors: Partial<Record<KvField, string>> = {}
  for (const f of KV_FIELDS) {
    const d = kvDraft.value[f]
    if (d.unlimited) continue
    if (d.value.trim() === '') errors[f] = t('retention.required')
    else if (!inRange(valueOf(d), KV_RANGE[f])) errors[f] = t('retention.range', KV_RANGE[f])
  }
  kvErrors.value = errors
  if (Object.keys(errors).length) return
  kvSaving.value = true
  try {
    showKV(unwrap(await setGroupKvSettings({ body: kvBody.value })))
    kvErrors.value = {}
    message.success(t('rootSettings.kvSaved'))
  } catch (err) {
    const refused: Partial<Record<KvField, string>> = {}
    for (const f of KV_FIELDS) {
      const code = fieldCode(err, f)
      if (code) refused[f] = code === 'rate_burst_mismatch' ? t('group.kvLimits.mismatch') : t('retention.range', KV_RANGE[f])
    }
    kvErrors.value = refused
    if (!Object.keys(refused).length) kvError.value = failed(err)
  } finally {
    kvSaving.value = false
  }
}

function showBots(r: BotSettingsBody) {
  bs.value = r
  bsDraft.value = {
    register_per_minute: String(r.register_per_minute),
    register_per_day: String(r.register_per_day),
    total_limit: String(r.total_limit),
    per_user_limit: String(r.per_user_limit),
  }
  bsRecycle.value = draftOf(r.recycle_days === 0 ? null : r.recycle_days)
}

function discardBots() {
  if (bs.value) showBots(bs.value)
  bsErrors.value = {}
  bsError.value = null
}

async function loadBots() {
  bsLoading.value = true
  try {
    showBots(unwrap(await getBotSettings()))
    bsLoadFailed.value = false
  } catch (err) {
    failed(err)
    bsLoadFailed.value = true
  } finally {
    bsLoading.value = false
  }
}

async function saveBots() {
  if (!bs.value || bsSaving.value) return
  bsError.value = null
  const body = bsBody.value
  const errors: Partial<Record<BsField | 'recycle_days', string>> = {}
  for (const f of BS_FIELDS) if (!inRange(body[f], BS_RANGE[f])) errors[f] = t('retention.range', BS_RANGE[f])
  const r = bsRecycle.value
  if (!r.unlimited && r.value.trim() === '') errors.recycle_days = t('rootSettings.bots.required')
  else if (!r.unlimited && !inRange(body.recycle_days, RECYCLE_RANGE)) errors.recycle_days = t('retention.range', RECYCLE_RANGE)
  bsErrors.value = errors
  if (Object.keys(errors).length) return
  bsSaving.value = true
  try {
    showBots(unwrap(await setBotSettings({ body })))
    bsErrors.value = {}
    message.success(t('rootSettings.bots.saved'))
  } catch (err) {
    const refused: Partial<Record<BsField | 'recycle_days', string>> = {}
    for (const f of BS_FIELDS) if (fieldCode(err, f)) refused[f] = t('retention.range', BS_RANGE[f])
    if (fieldCode(err, 'recycle_days')) refused.recycle_days = t('retention.range', RECYCLE_RANGE)
    bsErrors.value = refused
    if (!Object.keys(refused).length) bsError.value = failed(err)
  } finally {
    bsSaving.value = false
  }
}

function sizeText(bytes: number, unit: SizeUnit) {
  return String(bytes / (unit === 'gb' ? GB : MB))
}

function bytesOf(size: string, unit: SizeUnit) {
  const v = size.trim()
  if (!/^\d+(\.\d+)?$/.test(v)) return NaN
  return Math.round(Number(v) * (unit === 'gb' ? GB : MB))
}

function intOf(v: string) {
  return /^\d+$/.test(v.trim()) ? Number(v.trim()) : NaN
}

function showExports(r: RecordExportSettingsBody) {
  re.value = r
  const unit: SizeUnit = r.max_bytes % GB === 0 ? 'gb' : 'mb'
  reDraft.value = {
    window_start: r.window_start,
    window_end: r.window_end,
    concurrency: String(r.concurrency),
    batch_gap_minutes: String(r.batch_gap_minutes),
    count: draftOf(r.limit_count === -1 ? null : r.limit_count),
    limit_period: r.limit_period === 'week' ? 'week' : 'day',
    ttl_days: String(r.ttl_days),
    size: sizeText(r.max_bytes, unit),
    unit,
  }
}

function exportsBody(d: ReDraft): RecordExportSettingsInputBody {
  const count = valueOf(d.count)
  return {
    window_start: d.window_start,
    window_end: d.window_end,
    concurrency: intOf(d.concurrency),
    batch_gap_minutes: intOf(d.batch_gap_minutes),
    limit_count: count ?? -1,
    limit_period: d.limit_period,
    ttl_days: intOf(d.ttl_days),
    max_bytes: bytesOf(d.size, d.unit),
  }
}

const reDirty = computed(() => {
  const cur = re.value
  const d = reDraft.value
  if (!cur || !d) return false
  const next = exportsBody(d)
  return RE_FIELDS.some((f) => next[f] !== cur[f])
})

function setUnit(unit: SizeUnit) {
  const d = reDraft.value
  if (!d || d.unit === unit) return
  const bytes = bytesOf(d.size, d.unit)
  reDraft.value = { ...d, unit, size: Number.isFinite(bytes) ? sizeText(bytes, unit) : d.size }
}

function discardExports() {
  if (re.value) showExports(re.value)
  reErrors.value = {}
  reError.value = null
}

async function loadExports() {
  reLoading.value = true
  try {
    showExports(unwrap(await getRecordExportSettings()))
    reLoadFailed.value = false
  } catch (err) {
    failed(err)
    reLoadFailed.value = true
  } finally {
    reLoading.value = false
  }
}

function checkExports(body: RecordExportSettingsInputBody, d: ReDraft) {
  const errors: Partial<Record<ReField, string>> = {}
  for (const f of ['window_start', 'window_end'] as const) if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(body[f])) errors[f] = t(RE_ERROR[f])
  for (const f of ['concurrency', 'batch_gap_minutes', 'ttl_days'] as const) {
    const r = RE_INT[f]
    if (!inRange(body[f], r)) errors[f] = t(r.error)
  }
  if (!d.count.unlimited && d.count.value.trim() === '') errors.limit_count = t('retention.required')
  else if (!d.count.unlimited && !inRange(body.limit_count, { min: 0, max: 100 })) errors.limit_count = t(RE_ERROR.limit_count)
  if (!inRange(body.max_bytes, RE_BYTES)) errors.max_bytes = t(RE_ERROR.max_bytes)
  return errors
}

async function saveExports() {
  const d = reDraft.value
  if (!d || reSaving.value) return
  reError.value = null
  const body = exportsBody(d)
  const errors = checkExports(body, d)
  reErrors.value = errors
  if (Object.keys(errors).length) {
    reError.value = t('rootSettings.recordExports.invalid')
    return
  }
  reSaving.value = true
  try {
    showExports(unwrap(await setRecordExportSettings({ body })))
    reErrors.value = {}
    message.success(t('rootSettings.recordExports.saved'))
  } catch (err) {
    const refused: Partial<Record<ReField, string>> = {}
    for (const f of RE_FIELDS) {
      const code = fieldCode(err, f)
      if (code) refused[f] = t(code === 'invalid_format' ? 'rootSettings.recordExports.invalidFormat' : RE_ERROR[f])
    }
    reErrors.value = refused
    if (Object.keys(refused).length) reError.value = t('rootSettings.recordExports.invalid')
    else {
      failed(err)
      reError.value = statusOf(err) === 503 ? t('common.unavailable') : t('rootSettings.recordExports.saveFailed')
    }
  } finally {
    reSaving.value = false
  }
}

function backendText(r: RecordExportSettingsBody) {
  if (!r.backend) return t('rootSettings.recordExports.backendNone')
  const type = r.backend.type
  return t('rootSettings.recordExports.backendIs', {
    id: r.backend.id,
    type: te(`rootSettings.recordExports.backendType.${type}`) ? t(`rootSettings.recordExports.backendType.${type}`) : type,
  })
}

async function loadPreview() {
  gcError.value = null
  previewing.value = true
  try {
    preview.value = unwrap(await previewAllBlueprintGc())
  } catch (err) {
    gcError.value = failed(err)
  } finally {
    previewing.value = false
  }
}

async function askRun() {
  const p = preview.value
  if (!p?.versions) return
  try {
    await confirm({
      tone: 'danger',
      title: t('rootSettings.gcTitle'),
      content: () =>
        h('div', { class: 'dialog-body' }, [
          h('p', t('rootSettings.gcConfirm', { groups: p.groups, versions: p.versions })),
          h('p', { class: 'dialog-warn' }, t('blueprints.gcIrreversible')),
        ]),
      positiveText: t('rootSettings.gcRun'),
      action: run,
    })
  } catch (err) {
    gcError.value = failed(err)
  }
}

async function run() {
  gcError.value = null
  running.value = true
  try {
    results.value = unwrap(await runAllBlueprintGc()).results ?? []
    preview.value = null
  } catch (err) {
    gcError.value = failed(err)
  } finally {
    running.value = false
  }
}

async function loadCache() {
  cacheLoading.value = true
  try {
    kinds.value = unwrap(await getProfileCache()).kinds ?? []
    ttlDrafts.value = Object.fromEntries(kinds.value.map((k) => [k.kind, ttlDraft(k.ttl_seconds)]))
    cacheLoadFailed.value = false
  } catch (err) {
    failed(err)
    cacheLoadFailed.value = true
  } finally {
    cacheLoading.value = false
  }
}

function ttlDirty(k: ProfileCacheKind) {
  return ttlSecondsOf(ttlDrafts.value[k.kind]) !== k.ttl_seconds
}

function ttlRange(k: ProfileCacheKind) {
  return t('rootSettings.ttlRange', { max: seconds(k.max_seconds) })
}

async function saveTtl(k: ProfileCacheKind) {
  ttlErrors.value = { ...ttlErrors.value, [k.kind]: '' }
  const n = ttlSecondsOf(ttlDrafts.value[k.kind])
  if (!Number.isInteger(n) || n < 0 || n > k.max_seconds) {
    ttlErrors.value = { ...ttlErrors.value, [k.kind]: ttlRange(k) }
    return
  }
  cacheBusy.value = `ttl:${k.kind}`
  try {
    const next = unwrap(await setProfileCache({ body: { kinds: [{ kind: k.kind, ttl_seconds: n }] } })).kinds ?? []
    kinds.value = next
    ttlDrafts.value = { ...ttlDrafts.value, ...Object.fromEntries(next.map((x) => [x.kind, ttlDraft(x.ttl_seconds)])) }
    message.success(t('rootSettings.ttlSaved', { kind: kindName(k.kind) }))
  } catch (err) {
    ttlErrors.value = {
      ...ttlErrors.value,
      [k.kind]: err instanceof HttpError && err.status === 422 ? ttlRange(k) : failed(err),
    }
  } finally {
    cacheBusy.value = null
  }
}

async function askClear(kind: string | null) {
  try {
    await confirm({
      tone: 'warning',
      title: kind ? t('rootSettings.clearTitle', { kind: kindName(kind) }) : t('rootSettings.clearAllTitle'),
      content: kind ? t('rootSettings.clearConfirm', { kind: kindName(kind) }) : t('rootSettings.clearAllConfirm'),
      positiveText: kind ? t('rootSettings.clear') : t('rootSettings.clearAll'),
      action: () => clear(kind),
    })
  } catch (err) {
    cacheError.value = failed(err)
  }
}

async function clear(kind: string | null) {
  cacheError.value = null
  cacheBusy.value = `clear:${kind ?? 'all'}`
  try {
    const res = await clearProfileCache({ body: { kind } })
    if (res.response?.status !== 204) unwrap(res)
    message.success(kind ? t('rootSettings.cleared', { kind: kindName(kind) }) : t('rootSettings.clearedAll'))
  } catch (err) {
    cacheError.value = failed(err)
  } finally {
    cacheBusy.value = null
  }
}

const anyDirty = computed(() => limitDirty.value || budgetDirty.value || rsDirty.value || reDirty.value || kvDirty.value || bsDirty.value || shownKinds.value.some(ttlDirty))
useUnsavedGuard(anyDirty)

function jump(id: string) {
  document.getElementById(id)?.scrollIntoView?.({ block: 'start' })
}

onMounted(() => {
  void loadLimit()
  void loadGrants()
  void loadBudget()
  void loadRetention()
  void loadExports()
  void loadKV()
  void loadBots()
  void loadPreview()
  void loadCache()
})
</script>

<template>
  <PageHead
    index="08"
    :section="t('nav.root')"
    :title="t('rootSettings.title')"
  >
    {{ t('rootSettings.desc') }}
  </PageHead>

  <section
    v-if="notFound"
    class="rg-state"
    data-testid="not-found"
  >
    <AppIcon
      name="search"
      :size="22"
    />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('common.notFoundDesc') }}</p>
  </section>

  <div
    v-else
    class="settings"
  >
    <nav
      class="toc"
      data-testid="settings-toc"
      :aria-label="t('rootSettings.toc')"
    >
      <a
        v-for="sec in SECTIONS"
        :key="sec.id"
        class="rg-link"
        :href="`#${sec.id}`"
        @click.prevent="jump(sec.id)"
      >{{ t(sec.title) }}</a>
    </nav>
    <section
      id="settings-limit"
      class="rg-panel"
      data-testid="limit-panel"
      :aria-busy="limitLoading"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              name="blueprint"
              :size="16"
            />{{ t('rootSettings.limitTitle') }}
          </h2>
          <p class="rg-panel-desc">
            {{ t('rootSettings.limitDesc') }}
          </p>
        </div>
        <RouterLink
          to="/root/groups"
          class="rg-link meta"
        >{{ t('rootSettings.perGroup') }}<AppIcon
          name="arrow"
          :size="12"
        /></RouterLink>
      </div>
      <div
        v-if="limitLoadFailed"
        class="rg-notice tone-red"
        role="alert"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('common.loadFailed') }}</span>
        <NButton
          size="small"
          :loading="limitLoading"
          @click="loadLimit"
        >
          {{ t('common.retry') }}
        </NButton>
      </div>
      <form
        v-else
        class="rg-panel-body rs"
        @submit.prevent="saveLimit"
      >
        <div
          v-if="limitFormError"
          class="rg-notice tone-red"
          role="alert"
          data-testid="limit-form-error"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ limitFormError }}</span>
        </div>
        <div class="rs-fields">
          <label class="rg-field">
            <span class="label">{{ t('rootSettings.limitInput') }}</span>
            <span class="row">
              <input
                v-model="limitValue"
                class="rg-input mono num"
                inputmode="numeric"
                autocomplete="off"
                :disabled="limit === null"
                :aria-invalid="!!limitError"
                :aria-describedby="msgId('limit')"
                data-testid="limit-input"
              >
              <span class="muted unit">{{ t('rootSettings.limitUnit') }}</span>
            </span>
            <span
              v-if="limitError"
              :id="msgId('limit')"
              class="error"
              role="alert"
              data-testid="limit-error"
            >{{ limitError }}</span>
            <span
              v-else
              :id="msgId('limit')"
              class="hint"
            >{{ t('rootSettings.limitHint') }}</span>
          </label>
          <label class="rg-field">
            <span class="label">{{ t('rootSettings.sendInput') }}</span>
            <span class="row">
              <input
                v-model="sendValue"
                class="rg-input mono num"
                inputmode="numeric"
                autocomplete="off"
                :disabled="send === null"
                :aria-invalid="!!sendError"
                :aria-describedby="msgId('send')"
                data-testid="send-input"
              >
              <span class="muted unit">{{ t('rootSettings.sendUnit') }}</span>
            </span>
            <span
              v-if="sendError"
              :id="msgId('send')"
              class="error"
              role="alert"
              data-testid="send-error"
            >{{ sendError }}</span>
            <span
              v-else
              :id="msgId('send')"
              class="hint"
            >{{ t('rootSettings.sendHint') }}</span>
          </label>
          <label class="rg-field">
            <span class="label">{{ t('rootSettings.dryRunInput') }}</span>
            <span class="row">
              <input
                v-model="dryRunValue"
                class="rg-input mono num"
                inputmode="numeric"
                autocomplete="off"
                :disabled="dryRun === null"
                :aria-invalid="!!dryRunError"
                :aria-describedby="msgId('dry-run')"
                data-testid="dry-run-input"
              >
              <span class="muted unit">{{ t('rootSettings.dryRunUnit') }}</span>
            </span>
            <span
              v-if="dryRunError"
              :id="msgId('dry-run')"
              class="error"
              role="alert"
              data-testid="dry-run-error"
            >{{ dryRunError }}</span>
            <span
              v-else
              :id="msgId('dry-run')"
              class="hint"
            >{{ t('rootSettings.dryRunHint') }}</span>
          </label>
        </div>
        <div class="rs-foot re-foot">
          <SaveRow
            :dirty="limitDirty"
            :saving="limitSaving"
            :save-label="t('rootSettings.save')"
            save-testid="limit-save"
            @discard="discardLimit"
          />
        </div>
      </form>
    </section>

    <section
      id="settings-grants"
      class="rg-panel"
      data-testid="grants-panel"
      :aria-busy="grantsLoading || grantsSaving"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              name="lock"
              :size="16"
            />{{ t('rootSettings.grantsTitle') }}<span
              class="badge compact instant"
              data-testid="instant"
            >{{ t('rootSettings.instant') }}</span>
          </h2>
          <p class="rg-panel-desc">
            {{ t('rootSettings.grantsDesc') }}
          </p>
        </div>
        <RouterLink
          to="/root/groups"
          class="rg-link meta"
        >{{ t('rootSettings.perGroup') }}<AppIcon
          name="arrow"
          :size="12"
        /></RouterLink>
      </div>
      <div
        v-if="grantsLoadFailed"
        class="rg-notice tone-red"
        role="alert"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('common.loadFailed') }}</span>
        <NButton
          size="small"
          :loading="grantsLoading"
          @click="loadGrants"
        >
          {{ t('common.retry') }}
        </NButton>
      </div>
      <div
        v-else-if="!shownGrants"
        class="rg-more"
      >
        <NSpin size="small" />
      </div>
      <template v-else>
        <div
          v-if="grantsError"
          class="rg-notice tone-red"
          role="alert"
          data-testid="grants-error"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ grantsError }}</span>
        </div>
        <ul class="grants">
          <li
            v-for="item in GRANT_ITEMS"
            :key="item"
            :class="{ 'grant-storage': item === 'image_storage' }"
          >
            <label class="rg-toggle">
              <input
                type="checkbox"
                role="switch"
                class="rg-switch"
                :checked="shownGrants[item]"
                :disabled="grantsSaving"
                :data-testid="`grant-${item}`"
                @change="toggleGrant(item, ($event.target as HTMLInputElement).checked)"
              >
              <span>
                <b>{{ t(`blueprintTerms.grant.${item}`) }}</b>
                <small>{{ t(`rootSettings.grantDesc.${item}`) }}</small>
              </span>
            </label>
            <span
              class="badge compact"
              :class="shownGrants[item] ? 'tone-good' : ''"
              :data-testid="`grant-state-${item}`"
            >
              {{ shownGrants[item] ? t('rootSettings.grantAllowed') : t('rootSettings.grantDenied') }}
            </span>
          </li>
        </ul>
      </template>
      <div
        class="budget"
        data-testid="budget-panel"
        :aria-busy="budgetLoading || budgetSaving"
      >
        <div class="budget-head">
          <b>{{ t('rootSettings.budgetTitle') }}</b>
          <small>{{ t('rootSettings.budgetDesc') }}</small>
        </div>
        <div
          v-if="budgetLoadFailed"
          class="rg-notice tone-red"
          role="alert"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ t('common.loadFailed') }}</span>
          <NButton
            size="small"
            :loading="budgetLoading"
            @click="loadBudget"
          >
            {{ t('common.retry') }}
          </NButton>
        </div>
        <div
          v-else-if="!budget"
          class="rg-more"
        >
          <NSpin size="small" />
        </div>
        <form
          v-else
          class="rs"
          data-testid="budget-form"
          @submit.prevent="saveBudget"
        >
          <div
            v-if="budgetFormError"
            class="rg-notice tone-red"
            role="alert"
            data-testid="budget-form-error"
          >
            <AppIcon
              name="warn"
              :size="16"
            /><span>{{ budgetFormError }}</span>
          </div>
          <div class="rs-fields">
            <label
              v-for="f in BUDGET_FIELDS"
              :key="f"
              class="rg-field"
            >
              <span class="label">{{ t(f === 'lookups' ? 'rootSettings.budgetLookups' : 'rootSettings.budgetWindow') }}</span>
              <span class="row">
                <input
                  v-model="budgetDraft[f]"
                  class="rg-input mono num"
                  inputmode="numeric"
                  autocomplete="off"
                  :disabled="budgetSaving"
                  :aria-invalid="!!budgetErrors[f]"
                  :aria-describedby="msgId(`budget-${f}`)"
                  :data-testid="f === 'lookups' ? 'budget-lookups-input' : 'budget-window-input'"
                >
                <span class="muted unit">{{ t(f === 'lookups' ? 'rootSettings.budgetLookupsUnit' : 'rootSettings.budgetWindowUnit') }}</span>
              </span>
              <span
                v-if="budgetErrors[f]"
                :id="msgId(`budget-${f}`)"
                class="error"
                role="alert"
                :data-testid="f === 'lookups' ? 'budget-lookups-error' : 'budget-window-error'"
              >{{ budgetErrors[f] }}</span>
              <span
                v-else
                :id="msgId(`budget-${f}`)"
                class="hint"
              >{{
                t(f === 'lookups' ? 'rootSettings.budgetLookupsHint' : 'rootSettings.budgetWindowHint')
              }}</span>
            </label>
          </div>
          <div class="rs-foot re-foot">
            <SaveRow
              :dirty="budgetDirty"
              :saving="budgetSaving"
              :save-label="t('rootSettings.save')"
              save-testid="budget-save"
              @discard="discardBudget"
            />
          </div>
        </form>
      </div>
    </section>

    <section
      id="settings-retention"
      class="rg-panel"
      data-testid="retention-panel"
      :aria-busy="rsLoading || rsSaving"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              name="clock"
              :size="16"
            />{{ t('rootSettings.rsTitle') }}
          </h2>
          <p class="rg-panel-desc">
            {{ t('rootSettings.rsDesc') }}
          </p>
        </div>
        <RouterLink
          to="/root/groups"
          class="rg-link meta"
        >{{ t('rootSettings.rsPerGroup') }}<AppIcon
          name="arrow"
          :size="12"
        /></RouterLink>
      </div>
      <div
        v-if="rsLoadFailed"
        class="rg-notice tone-red"
        role="alert"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('common.loadFailed') }}</span>
        <NButton
          size="small"
          :loading="rsLoading"
          @click="loadRetention"
        >
          {{ t('common.retry') }}
        </NButton>
      </div>
      <div
        v-else-if="!rs"
        class="rg-more"
      >
        <NSpin size="small" />
      </div>
      <form
        v-else
        class="rg-panel-body rs"
        @submit.prevent="askSaveRetention"
      >
        <div
          v-if="rsError"
          class="rg-notice tone-red"
          role="alert"
          data-testid="rs-error"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ rsError }}</span>
        </div>
        <div class="rs-fields">
          <LimitInput
            v-for="f in RS_FIELDS"
            :key="f"
            v-model="rsDraft[f]"
            :class="{ 'rs-usage': f === 'usage_days' }"
            :label="t(RS_LABEL[f])"
            :unit="t(RS_UNIT[f])"
            :error="rsErrors[f]"
            :disabled="rsSaving"
            :testid="RS_TESTID[f]"
          >
            <template #hint>
              <span class="hint">{{ f === 'usage_days' ? t('rootSettings.rsUsageHint') : t('rootSettings.rsDefaultHint') }}</span>
            </template>
          </LimitInput>
        </div>
        <div class="rs-foot">
          <p
            class="rs-worker"
            data-testid="rs-worker"
          >
            <AppIcon
              name="warn"
              :size="12"
            />{{ t('rootSettings.rsWorker') }}
          </p>
          <SaveRow
            :dirty="rsDirty"
            :saving="rsSaving"
            :save-label="t('rootSettings.save')"
            save-testid="rs-save"
            @discard="discardRetention"
          />
        </div>
      </form>
    </section>

    <section
      id="settings-exports"
      class="rg-panel"
      data-testid="re-panel"
      :aria-busy="reLoading || reSaving"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              name="box"
              :size="16"
            />{{ t('rootSettings.recordExports.title') }}
          </h2>
          <p class="rg-panel-desc">
            {{ t('rootSettings.recordExports.desc') }}
          </p>
        </div>
      </div>
      <div
        v-if="reLoadFailed"
        class="rg-notice tone-red"
        role="alert"
        data-testid="re-load-failed"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('rootSettings.recordExports.loadFailed') }}</span>
        <NButton
          size="small"
          :loading="reLoading"
          data-testid="re-retry"
          @click="loadExports"
        >
          {{ t('common.retry') }}
        </NButton>
      </div>
      <div
        v-else-if="!re || !reDraft"
        class="rg-more"
      >
        <NSpin size="small" />
      </div>
      <form
        v-else
        class="rg-panel-body rs"
        novalidate
        @submit.prevent="saveExports"
      >
        <div
          v-if="reError"
          class="rg-notice tone-red"
          role="alert"
          data-testid="re-error"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ reError }}</span>
        </div>
        <div class="rs-fields">
          <div class="rg-field re-window">
            <span
              id="re-window-label"
              class="label"
            >{{ t('rootSettings.recordExports.window') }}</span>
            <span class="row">
              <input
                v-model="reDraft.window_start"
                type="time"
                class="rg-input mono re-time"
                aria-describedby="re-window-label"
                :aria-label="t('rootSettings.recordExports.windowStart')"
                :disabled="reSaving"
                :aria-invalid="!!reErrors.window_start"
                data-testid="re-window-start"
              >
              <span
                class="muted"
                aria-hidden="true"
              >–</span>
              <input
                v-model="reDraft.window_end"
                type="time"
                class="rg-input mono re-time"
                aria-describedby="re-window-label"
                :aria-label="t('rootSettings.recordExports.windowEnd')"
                :disabled="reSaving"
                :aria-invalid="!!reErrors.window_end"
                data-testid="re-window-end"
              >
              <span
                class="badge compact re-tz"
                data-testid="re-timezone"
              >{{ t('rootSettings.recordExports.timezone', { tz: re.timezone }) }}</span>
            </span>
            <span
              v-if="reErrors.window_start"
              class="error"
              role="alert"
              data-testid="re-window-start-error"
            >{{ reErrors.window_start }}</span>
            <span
              v-if="reErrors.window_end"
              class="error"
              role="alert"
              data-testid="re-window-end-error"
            >{{ reErrors.window_end }}</span>
            <span
              v-if="!reErrors.window_start && !reErrors.window_end"
              class="hint"
            >{{ t('rootSettings.recordExports.windowHint') }}</span>
          </div>
          <label
            v-for="n in RE_NUMBERS"
            :key="n.field"
            class="rg-field"
          >
            <span class="label">{{ t(`rootSettings.recordExports.${n.key}`) }}</span>
            <span class="row">
              <input
                v-model="reDraft[n.field]"
                class="rg-input mono num"
                inputmode="numeric"
                autocomplete="off"
                :disabled="reSaving"
                :aria-invalid="!!reErrors[n.field]"
                :aria-describedby="msgId(n.testid)"
                :data-testid="n.testid"
              >
              <span class="muted unit">{{ t(`rootSettings.recordExports.${n.key}Unit`) }}</span>
            </span>
            <span
              v-if="reErrors[n.field]"
              :id="msgId(n.testid)"
              class="error"
              role="alert"
              :data-testid="`${n.testid}-error`"
            >{{ reErrors[n.field] }}</span>
            <span
              v-else
              :id="msgId(n.testid)"
              class="hint"
            >{{ t(`rootSettings.recordExports.${n.key}Hint`) }}</span>
          </label>
          <div class="re-frequency">
            <LimitInput
              v-model="reDraft.count"
              :label="t('rootSettings.recordExports.frequency')"
              :unit="t('rootSettings.recordExports.countUnit')"
              :error="reErrors.limit_count ?? reErrors.limit_period"
              :disabled="reSaving"
              testid="re-count"
            >
              <template #hint>
                <span class="hint">{{ t('rootSettings.recordExports.frequencyHint') }}</span>
              </template>
              <template #after>
                <SegControl
                  v-model="reDraft.limit_period"
                  class="re-seg"
                  :options="[
                    { value: 'day', label: t('rootSettings.recordExports.perDay'), testid: 're-period-day' },
                    { value: 'week', label: t('rootSettings.recordExports.perWeek'), testid: 're-period-week' },
                  ]"
                  :aria-label="t('rootSettings.recordExports.frequency')"
                  :disabled="reSaving || reDraft.count.unlimited"
                />
              </template>
            </LimitInput>
          </div>
          <div class="rg-field">
            <label
              class="label"
              :for="`${uid}-max-bytes`"
            >{{ t('rootSettings.recordExports.maxBytes') }}</label>
            <span class="row">
              <input
                :id="`${uid}-max-bytes`"
                v-model="reDraft.size"
                class="rg-input mono num"
                inputmode="decimal"
                autocomplete="off"
                :disabled="reSaving"
                :aria-invalid="!!reErrors.max_bytes"
                :aria-describedby="msgId('max-bytes')"
                data-testid="re-max-bytes"
              >
              <SegControl
                :model-value="reDraft.unit"
                class="re-seg"
                :options="[
                  { value: 'mb', label: t('rootSettings.recordExports.mb'), testid: 're-unit-mb' },
                  { value: 'gb', label: t('rootSettings.recordExports.gb'), testid: 're-unit-gb' },
                ]"
                :aria-label="t('rootSettings.recordExports.maxBytes')"
                :disabled="reSaving"
                @update:model-value="setUnit"
              />
            </span>
            <span
              v-if="reErrors.max_bytes"
              :id="msgId('max-bytes')"
              class="error"
              role="alert"
              data-testid="re-max-bytes-error"
            >{{ reErrors.max_bytes }}</span>
            <span
              v-else
              :id="msgId('max-bytes')"
              class="hint"
            >{{ t('rootSettings.recordExports.maxBytesHint') }}</span>
          </div>
          <div class="rg-field">
            <span class="label">{{ t('rootSettings.recordExports.backend') }}</span>
            <span class="row">
              <span
                class="badge re-backend"
                :class="re.backend ? 'tone-good' : 'tone-warning'"
                data-testid="re-backend"
              >
                <AppIcon
                  :name="re.backend ? 'check' : 'warn'"
                  :size="12"
                />{{ backendText(re) }}
              </span>
            </span>
            <span class="hint">{{ t('rootSettings.recordExports.backendHint') }}</span>
          </div>
        </div>
        <div class="rs-foot re-foot">
          <SaveRow
            :dirty="reDirty"
            :saving="reSaving"
            :save-label="t('rootSettings.save')"
            save-testid="re-save"
            @discard="discardExports"
          />
        </div>
      </form>
    </section>

    <section
      id="settings-kv"
      class="rg-panel"
      data-testid="kv-panel"
      :aria-busy="kvLoading || kvSaving"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              name="stack"
              :size="16"
            />{{ t('rootSettings.kvTitle') }}
          </h2>
          <p class="rg-panel-desc">
            {{ t('rootSettings.kvDesc') }}
          </p>
        </div>
        <RouterLink
          to="/root/groups"
          class="rg-link meta"
        >{{ t('rootSettings.rsPerGroup') }}<AppIcon
          name="arrow"
          :size="12"
        /></RouterLink>
      </div>
      <div
        v-if="kvLoadFailed"
        class="rg-notice tone-red"
        role="alert"
        data-testid="kv-load-failed"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('common.loadFailed') }}</span>
        <NButton
          size="small"
          :loading="kvLoading"
          data-testid="kv-retry"
          @click="loadKV"
        >
          {{ t('common.retry') }}
        </NButton>
      </div>
      <div
        v-else-if="!kv"
        class="rg-more"
      >
        <NSpin size="small" />
      </div>
      <form
        v-else
        class="rg-panel-body rs"
        @submit.prevent="saveKV"
      >
        <div
          v-if="kvError"
          class="rg-notice tone-red"
          role="alert"
          data-testid="kv-error"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ kvError }}</span>
        </div>
        <div class="rs-fields">
          <LimitInput
            v-for="f in KV_FIELDS"
            :key="f"
            :model-value="kvDraft[f]"
            :class="{ 'rs-usage': f === 'rate' }"
            :label="t(KV_LABEL[f])"
            :unit="t(KV_UNIT[f])"
            :error="kvErrors[f]"
            :disabled="kvSaving"
            :testid="KV_TESTID[f]"
            @update:model-value="(d: LimitDraft) => setKV(f, d)"
          >
            <template #hint>
              <span class="hint">{{ f === 'item_limit' ? t('rootSettings.kvItemHint') : t('rootSettings.kvRateHint') }}</span>
            </template>
          </LimitInput>
        </div>
        <p
          v-if="kvDraft.rate.unlimited"
          class="rg-fieldset-warn"
          role="status"
          data-testid="kv-unlimited-warning"
        >
          <AppIcon
            name="warn"
            :size="12"
          />{{ t('group.kvLimits.risk') }}
        </p>
        <div class="rs-foot">
          <p
            class="rs-worker kv-note"
            data-testid="kv-queue-note"
          >
            <AppIcon
              name="clock"
              :size="12"
            />{{ kvQueueNote }}
          </p>
          <SaveRow
            :dirty="kvDirty"
            :saving="kvSaving"
            :save-label="t('rootSettings.save')"
            save-testid="kv-save"
            @discard="discardKV"
          />
        </div>
      </form>
    </section>

    <section
      id="settings-bots"
      class="rg-panel"
      data-testid="bots-panel"
      :aria-busy="bsLoading || bsSaving"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              name="telegram"
              :size="16"
            />{{ t('rootSettings.bots.title') }}
          </h2>
          <p class="rg-panel-desc">
            {{ t('rootSettings.bots.desc') }}
          </p>
        </div>
        <RouterLink
          to="/root/bots"
          class="rg-link meta"
        >{{ t('rootSettings.bots.viewAll') }}<AppIcon
          name="arrow"
          :size="12"
        /></RouterLink>
      </div>
      <div
        v-if="bsLoadFailed"
        class="rg-notice tone-red"
        role="alert"
        data-testid="bs-load-failed"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('common.loadFailed') }}</span>
        <NButton
          size="small"
          :loading="bsLoading"
          data-testid="bs-retry"
          @click="loadBots"
        >
          {{ t('common.retry') }}
        </NButton>
      </div>
      <div
        v-else-if="!bs"
        class="rg-more"
      >
        <NSpin size="small" />
      </div>
      <form
        v-else
        class="rg-panel-body rs"
        novalidate
        @submit.prevent="saveBots"
      >
        <div
          v-if="bsError"
          class="rg-notice tone-red"
          role="alert"
          data-testid="bs-error"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ bsError }}</span>
        </div>
        <div class="rs-fields">
          <label
            v-for="f in BS_FIELDS"
            :key="f"
            class="rg-field"
          >
            <span class="label">{{ t(`rootSettings.bots.${BS_KEY[f]}`) }}</span>
            <span class="row">
              <input
                v-model="bsDraft[f]"
                class="rg-input mono num"
                inputmode="numeric"
                autocomplete="off"
                :disabled="bsSaving"
                :aria-invalid="!!bsErrors[f]"
                :aria-describedby="msgId(BS_TESTID[f])"
                :data-testid="BS_TESTID[f]"
              >
              <span class="muted unit">{{ t(`rootSettings.bots.${BS_KEY[f]}Unit`) }}</span>
            </span>
            <span
              v-if="bsErrors[f]"
              :id="msgId(BS_TESTID[f])"
              class="error"
              role="alert"
              :data-testid="`${BS_TESTID[f]}-error`"
            >{{ bsErrors[f] }}</span>
            <span
              v-else
              :id="msgId(BS_TESTID[f])"
              class="hint"
            >{{ t(`rootSettings.bots.${BS_KEY[f]}Hint`) }}</span>
          </label>
        </div>
        <div class="bs-recycle">
          <LimitInput
            v-model="bsRecycle"
            :label="t('rootSettings.bots.recycle')"
            :unit="t('rootSettings.bots.recycleUnit')"
            :off-label="t('rootSettings.bots.recycleOff')"
            :error="bsErrors.recycle_days"
            :disabled="bsSaving"
            testid="bs-recycle"
          >
            <template #hint>
              <span class="hint">{{ t('rootSettings.bots.recycleHint') }}</span>
            </template>
          </LimitInput>
          <p
            v-if="bsRecycle.unlimited"
            class="rg-fieldset-warn"
            role="status"
            data-testid="bs-recycle-warning"
          >
            <AppIcon
              name="warn"
              :size="12"
            />{{ t('rootSettings.bots.recycleOffWarn') }}
          </p>
        </div>
        <div class="rs-foot re-foot">
          <SaveRow
            :dirty="bsDirty"
            :saving="bsSaving"
            :save-label="t('rootSettings.save')"
            save-testid="bs-save"
            @discard="discardBots"
          />
        </div>
      </form>
    </section>

    <section
      id="settings-gc"
      class="rg-panel"
      data-testid="gc-panel"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              name="sweep"
              :size="16"
            />{{ t('rootSettings.gcTitle') }}
          </h2>
          <p class="rg-panel-desc">
            {{ t('rootSettings.gcDesc') }}
          </p>
        </div>
      </div>
      <div class="rg-panel-body gc">
        <div
          v-if="gcError"
          class="rg-notice tone-red"
          role="alert"
          data-testid="gc-error"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ gcError }}</span>
        </div>
        <div
          class="gc-preview"
          data-testid="gc-preview"
        >
          <template v-if="previewing">
            <NSpin size="small" /><span class="muted">{{ t('common.loading') }}</span>
          </template>
          <template v-else-if="preview">
            <span class="gc-figure"><b class="mono">{{ preview.groups }}</b>{{ t('rootSettings.gcGroups') }}</span>
            <span class="gc-figure"><b class="mono">{{ preview.versions }}</b>{{ t('rootSettings.gcVersions') }}</span>
            <span
              v-if="!preview.versions"
              class="muted"
            >{{ t('blueprints.gcNothing') }}</span>
          </template>
          <span class="gc-actions">
            <NButton
              size="small"
              class="rg-subtle"
              :loading="previewing"
              data-testid="gc-refresh"
              @click="loadPreview"
            >
              <AppIcon
                name="refresh"
                :size="13"
              />{{ t('rootSettings.gcPreview') }}
            </NButton>
            <NButton
              size="small"
              class="rg-danger"
              :loading="running"
              :disabled="!preview?.versions || running"
              data-testid="gc-run"
              @click="askRun"
            >
              {{ t('rootSettings.gcRun') }}
            </NButton>
          </span>
        </div>
        <template v-if="results">
          <p
            class="gc-summary"
            data-testid="gc-summary"
          >
            {{ t('rootSettings.gcResult', { n: resultTotal, groups: results.length }) }}
            <span
              v-if="resultFailed"
              class="badge compact tone-red"
            >{{ t('rootSettings.gcFailedGroups', { n: resultFailed }) }}</span>
          </p>
          <div
            v-if="results.length"
            class="rg-table-wrap bordered"
          >
            <table
              class="rg-table"
              data-testid="gc-results"
            >
              <thead>
                <tr>
                  <th scope="col">
                    {{ t('groupTerms.title') }}
                  </th>
                  <th
                    scope="col"
                    class="end"
                  >
                    {{ t('rootSettings.gcDeleted') }}
                  </th>
                  <th scope="col">
                    {{ t('rootSettings.gcStatus') }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="r in results"
                  :key="r.group_id"
                  :data-testid="`gc-result-${r.group_id}`"
                >
                  <td class="lead">
                    <RouterLink
                      :to="`/groups/${r.group_id}/blueprints`"
                      class="title"
                    >{{ r.title || t('groupTerms.untitled') }}</RouterLink>
                    <small class="mono">#{{ r.group_id }}</small>
                  </td>
                  <td
                    class="end mono"
                    :data-label="t('rootSettings.gcDeleted')"
                  >
                    {{ r.deleted }}
                  </td>
                  <td :data-label="t('rootSettings.gcStatus')">
                    <span
                      v-if="r.error"
                      class="badge compact tone-red"
                    >{{ t('rootSettings.gcGroupError') }}</span>
                    <span
                      v-else
                      class="badge compact tone-good"
                    >{{ t('rootSettings.gcGroupOk') }}</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
    </section>

    <section
      id="settings-cache"
      class="rg-panel"
      data-testid="cache-panel"
      :aria-busy="cacheLoading"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              name="clock"
              :size="16"
            />{{ t('rootSettings.cacheTitle') }}
          </h2>
          <p class="rg-panel-desc">
            {{ t('rootSettings.cacheDesc') }}
          </p>
        </div>
        <NButton
          size="small"
          class="rg-danger"
          :disabled="!kinds"
          :loading="cacheBusy === 'clear:all'"
          data-testid="clear-all"
          @click="askClear(null)"
        >
          {{ t('rootSettings.clearAll') }}
        </NButton>
      </div>
      <div
        v-if="cacheLoadFailed"
        class="rg-notice tone-red"
        role="alert"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('common.loadFailed') }}</span>
        <NButton
          size="small"
          :loading="cacheLoading"
          @click="loadCache"
        >
          {{ t('common.retry') }}
        </NButton>
      </div>
      <div
        v-if="cacheError"
        class="rg-notice tone-red"
        role="alert"
        data-testid="cache-error"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ cacheError }}</span>
      </div>
      <div
        v-if="!cacheLoadFailed && !kinds"
        class="rg-more"
      >
        <NSpin size="small" />
      </div>
      <form
        v-for="k in cacheLoadFailed ? [] : shownKinds"
        :key="k.kind"
        class="rg-panel-body cache-kind"
        :data-testid="`kind-${k.kind}`"
        @submit.prevent="saveTtl(k)"
      >
        <div class="cache-name">
          <strong>{{ kindName(k.kind) }}</strong>
          <span class="muted">{{ t(`rootSettings.kindDesc.${k.kind}`) }}</span>
        </div>
        <div class="rg-field">
          <label
            class="label"
            :for="`${uid}-ttl-${k.kind}`"
          >{{ t('rootSettings.ttl') }}</label>
          <span class="row">
            <input
              :id="`${uid}-ttl-${k.kind}`"
              :value="ttlDrafts[k.kind]?.value"
              class="rg-input mono num"
              inputmode="numeric"
              autocomplete="off"
              :aria-invalid="!!ttlErrors[k.kind]"
              :aria-describedby="msgId(`ttl-${k.kind}`)"
              :data-testid="`ttl-${k.kind}`"
              @input="setTtlValue(k.kind, ($event.target as HTMLInputElement).value)"
            >
            <SegControl
              :model-value="ttlDrafts[k.kind]?.unit ?? 's'"
              size="small"
              :options="ttlUnitOptions(k.kind)"
              :aria-label="t('rootSettings.ttlUnitLabel')"
              @update:model-value="(u: TtlUnit) => setTtlUnit(k.kind, u)"
            />
            <NButton
              attr-type="submit"
              type="primary"
              size="small"
              :loading="cacheBusy === `ttl:${k.kind}`"
              :disabled="!ttlDirty(k)"
              :data-testid="`ttl-save-${k.kind}`"
            >
              {{ t('rootSettings.save') }}
            </NButton>
          </span>
          <span
            v-if="ttlErrors[k.kind]"
            :id="msgId(`ttl-${k.kind}`)"
            class="error"
            role="alert"
            :data-testid="`ttl-error-${k.kind}`"
          >{{ ttlErrors[k.kind] }}</span>
          <span
            v-else
            :id="msgId(`ttl-${k.kind}`)"
            class="hint"
            :data-testid="`ttl-hint-${k.kind}`"
          >
            {{ t('rootSettings.ttlHint', { now: seconds(k.ttl_seconds), def: seconds(k.default_seconds), max: seconds(k.max_seconds) }) }}
          </span>
        </div>
        <NButton
          size="small"
          class="rg-danger cache-clear"
          :loading="cacheBusy === `clear:${k.kind}`"
          :data-testid="`clear-${k.kind}`"
          @click="askClear(k.kind)"
        >
          {{ t('rootSettings.clear') }}
        </NButton>
      </form>
    </section>
  </div>
</template>

<style scoped>
.settings {
  display: grid;
  gap: 15px;
}
.settings .rg-panel + .rg-panel {
  margin-top: 0;
}
.meta {
  font-size: 12px;
}
.toc {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 16px;
  font-size: 12px;
}
.toc a::before {
  content: '§';
  margin-right: 3px;
  color: var(--muted);
  font-family: var(--display);
}
.instant {
  margin-left: 8px;
  font-weight: 500;
}
.row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.num {
  width: 110px;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.unit {
  font-size: 12px;
}
.rs {
  display: grid;
  gap: 14px;
}
.rs .rg-notice {
  margin: 0;
}
.rs-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(250px, 1fr));
  gap: 14px 24px;
}
.rs-usage {
  padding-left: 24px;
  border-left: 1px dashed var(--edge);
}
.rs-foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px 16px;
  padding-top: 12px;
  border-top: 1px solid var(--edge);
}
.rs-worker {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  max-width: 620px;
  margin: 0;
  color: var(--muted);
  font-size: 11.5px;
  line-height: 1.4;
}
.rs-worker .icon {
  flex: none;
  margin-top: 2px;
  color: var(--warning);
}
.rs-worker.kv-note .icon {
  color: var(--muted);
}
.bs-recycle {
  display: grid;
  gap: 8px;
  max-width: 620px;
  padding-top: 12px;
  border-top: 1px dashed var(--edge);
}
.bs-recycle .rg-fieldset-warn {
  margin: 0;
}
.re-time {
  width: 112px;
  font-variant-numeric: tabular-nums;
}
.re-tz {
  color: var(--muted);
  font-family: var(--mono);
}
.re-frequency {
  display: grid;
  align-content: start;
  gap: 6px;
}
@media (min-width: 901px) {
  .re-frequency {
    grid-column: span 2;
  }
}
.re-seg {
  justify-self: start;
}
.re-backend {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.re-foot {
  justify-content: flex-end;
}
.gc {
  display: grid;
  gap: 13px;
}
.gc .rg-notice {
  margin: 0;
}
.gc-preview {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px 22px;
  min-height: 46px;
  padding: 10px 13px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--surface-2);
}
.gc-figure {
  display: inline-flex;
  align-items: baseline;
  gap: 6px;
  color: var(--muted);
  font-size: 12px;
}
.gc-figure b {
  color: var(--ink);
  font-size: 22px;
  font-weight: 650;
  line-height: 1;
}
.gc-actions {
  display: flex;
  gap: 8px;
  margin-left: auto;
}
.gc-summary {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  color: var(--soft);
  font-size: 12px;
}
.bordered {
  border: 1px solid var(--edge);
  border-radius: 6px;
}
.budget {
  display: grid;
  gap: 12px;
  padding: 14px 15px;
  border-top: 1px solid var(--edge);
}
.budget-head b {
  display: block;
  color: var(--ink);
}
.budget-head small {
  display: block;
  margin-top: 2px;
  color: var(--muted);
}
@media (max-width: 650px) {
  .budget {
    padding-inline: 9px;
  }
}
.grants {
  display: grid;
  margin: 0;
  padding: 0;
  list-style: none;
}
.grants li {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 15px;
}
.grants li + li {
  border-top: 1px solid var(--edge);
}
.grants li.grant-storage {
  border-top-style: dashed;
}
.cache-kind {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) minmax(0, 2fr) auto;
  align-items: start;
  gap: 12px 20px;
}
.cache-name {
  display: grid;
  gap: 3px;
  font-size: 12px;
}
.cache-name strong {
  color: var(--ink);
  font-size: 13px;
}
.cache-clear {
  margin-top: 20px;
}
@media (max-width: 650px) {
  .rs-usage {
    padding-left: 0;
    border-left: 0;
  }
  .cache-kind {
    grid-template-columns: 1fr;
  }
  .cache-clear {
    margin-top: 0;
    justify-self: start;
  }
  .gc-actions {
    margin-left: 0;
  }
}
</style>
