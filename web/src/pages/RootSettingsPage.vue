<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { NButton, NSpin, useDialog, useMessage } from 'naive-ui'
import {
  clearProfileCache,
  getBlueprintSettings,
  getGrantDefaults,
  getProfileCache,
  getRetentionSettings,
  previewAllBlueprintGc,
  runAllBlueprintGc,
  setBlueprintSettings,
  setGrantDefaults,
  setProfileCache,
  setRetentionSettings,
} from '../api/gen/sdk.gen'
import type { AllBlueprintGcPreview, BlueprintSettings, GrantSet, GroupGcResult, ProfileCacheKind, RetentionSettings } from '../api/gen/types.gen'
import { HttpError, statusOf, unwrap } from '../api/result'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import LimitInput from '../components/retention/LimitInput.vue'
import { DAYS_RANGE, RECORDS_RANGE, USAGE_DAYS_RANGE, draftOf, fieldCode, inRange, valueOf, type LimitDraft } from '../components/retention/limits'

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

const { t, te } = useI18n()
const dialog = useDialog()
const message = useMessage()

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

const kinds = ref<ProfileCacheKind[] | null>(null)
const ttlValues = ref<Record<string, string>>({})
const ttlErrors = ref<Record<string, string>>({})
const cacheLoading = ref(false)
const cacheLoadFailed = ref(false)
const cacheBusy = ref<string | null>(null)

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

async function saveLimit() {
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
    else limitError.value = field === 'limit' ? t('rootSettings.limitRange') : failed(err)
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

function askSaveRetention() {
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
  dialog.warning({
    title: t('rootSettings.rsShrinkTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('rootSettings.rsShrinkConfirm', { n: body.usage_days })),
        h('p', { class: 'dialog-warn' }, t('rootSettings.rsShrinkIrreversible')),
      ]),
    positiveText: t('rootSettings.rsShrinkRun'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => {
      void saveRetention(body)
    },
  })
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

function askRun() {
  const p = preview.value
  if (!p?.versions) return
  dialog.warning({
    title: t('rootSettings.gcTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('rootSettings.gcConfirm', { groups: p.groups, versions: p.versions })),
        h('p', { class: 'dialog-warn' }, t('blueprints.gcIrreversible')),
      ]),
    positiveText: t('rootSettings.gcRun'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => {
      void run()
    },
  })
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
    ttlValues.value = Object.fromEntries(kinds.value.map((k) => [k.kind, String(k.ttl_seconds)]))
    cacheLoadFailed.value = false
  } catch (err) {
    failed(err)
    cacheLoadFailed.value = true
  } finally {
    cacheLoading.value = false
  }
}

function ttlDirty(k: ProfileCacheKind) {
  return ttlValues.value[k.kind]?.trim() !== String(k.ttl_seconds)
}

async function saveTtl(k: ProfileCacheKind) {
  ttlErrors.value = { ...ttlErrors.value, [k.kind]: '' }
  const raw = ttlValues.value[k.kind]?.trim() ?? ''
  const n = /^\d+$/.test(raw) ? Number(raw) : NaN
  if (!Number.isInteger(n) || n < 0 || n > k.max_seconds) {
    ttlErrors.value = { ...ttlErrors.value, [k.kind]: t('rootSettings.ttlRange', { max: k.max_seconds }) }
    return
  }
  cacheBusy.value = `ttl:${k.kind}`
  try {
    const next = unwrap(await setProfileCache({ body: { kinds: [{ kind: k.kind, ttl_seconds: n }] } })).kinds ?? []
    kinds.value = next
    ttlValues.value = { ...ttlValues.value, ...Object.fromEntries(next.map((x) => [x.kind, String(x.ttl_seconds)])) }
    message.success(t('rootSettings.ttlSaved', { kind: kindName(k.kind) }))
  } catch (err) {
    ttlErrors.value = {
      ...ttlErrors.value,
      [k.kind]: err instanceof HttpError && err.status === 422 ? t('rootSettings.ttlRange', { max: k.max_seconds }) : failed(err),
    }
  } finally {
    cacheBusy.value = null
  }
}

function askClear(kind: string | null) {
  dialog.warning({
    title: kind ? t('rootSettings.clearTitle', { kind: kindName(kind) }) : t('rootSettings.clearAllTitle'),
    content: kind ? t('rootSettings.clearConfirm', { kind: kindName(kind) }) : t('rootSettings.clearAllConfirm'),
    positiveText: kind ? t('rootSettings.clear') : t('rootSettings.clearAll'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => {
      void clear(kind)
    },
  })
}

async function clear(kind: string | null) {
  cacheBusy.value = `clear:${kind ?? 'all'}`
  try {
    const res = await clearProfileCache({ body: { kind } })
    if (res.response?.status !== 204) unwrap(res)
    message.success(kind ? t('rootSettings.cleared', { kind: kindName(kind) }) : t('rootSettings.clearedAll'))
  } catch (err) {
    message.error(failed(err))
  } finally {
    cacheBusy.value = null
  }
}

onMounted(() => {
  void loadLimit()
  void loadGrants()
  void loadRetention()
  void loadPreview()
  void loadCache()
})
</script>

<template>
  <PageHead index="08" :section="t('nav.root')" :title="t('rootSettings.title')">
    {{ t('rootSettings.desc') }}
  </PageHead>

  <section v-if="notFound" class="rg-state" data-testid="not-found">
    <AppIcon name="search" :size="22" />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('common.notFoundDesc') }}</p>
  </section>

  <div v-else class="settings">
    <section class="rg-panel" data-testid="limit-panel" :aria-busy="limitLoading">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title"><AppIcon name="blueprint" :size="16" />{{ t('rootSettings.limitTitle') }}</h2>
          <p class="rg-panel-desc">{{ t('rootSettings.limitDesc') }}</p>
        </div>
        <RouterLink to="/root/groups" class="rg-link meta">{{ t('rootSettings.perGroup') }}<AppIcon name="arrow" :size="12" /></RouterLink>
      </div>
      <div v-if="limitLoadFailed" class="rg-panel-body">
        <div class="rg-notice tone-red" role="alert">
          <AppIcon name="warn" :size="16" /><span>{{ t('common.loadFailed') }}</span>
          <NButton size="small" :loading="limitLoading" @click="loadLimit">{{ t('common.retry') }}</NButton>
        </div>
      </div>
      <form v-else class="rg-panel-body" @submit.prevent="saveLimit">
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
              data-testid="limit-input"
            />
            <span class="muted unit">{{ t('rootSettings.limitUnit') }}</span>
            <NButton attr-type="submit" type="primary" :loading="limitSaving" :disabled="limitSaving || !limitDirty" data-testid="limit-save">{{ t('rootSettings.save') }}</NButton>
          </span>
          <span v-if="limitError" class="error" role="alert" data-testid="limit-error">{{ limitError }}</span>
          <span v-else class="hint">{{ t('rootSettings.limitHint') }}</span>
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
              data-testid="send-input"
            />
            <span class="muted unit">{{ t('rootSettings.sendUnit') }}</span>
          </span>
          <span v-if="sendError" class="error" role="alert" data-testid="send-error">{{ sendError }}</span>
          <span v-else class="hint">{{ t('rootSettings.sendHint') }}</span>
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
              data-testid="dry-run-input"
            />
            <span class="muted unit">{{ t('rootSettings.dryRunUnit') }}</span>
          </span>
          <span v-if="dryRunError" class="error" role="alert" data-testid="dry-run-error">{{ dryRunError }}</span>
          <span v-else class="hint">{{ t('rootSettings.dryRunHint') }}</span>
        </label>
      </form>
    </section>

    <section class="rg-panel" data-testid="grants-panel" :aria-busy="grantsLoading || grantsSaving">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title"><AppIcon name="lock" :size="16" />{{ t('rootSettings.grantsTitle') }}</h2>
          <p class="rg-panel-desc">{{ t('rootSettings.grantsDesc') }}</p>
        </div>
        <RouterLink to="/root/groups" class="rg-link meta">{{ t('rootSettings.perGroup') }}<AppIcon name="arrow" :size="12" /></RouterLink>
      </div>
      <div v-if="grantsLoadFailed" class="rg-panel-body">
        <div class="rg-notice tone-red" role="alert">
          <AppIcon name="warn" :size="16" /><span>{{ t('common.loadFailed') }}</span>
          <NButton size="small" :loading="grantsLoading" @click="loadGrants">{{ t('common.retry') }}</NButton>
        </div>
      </div>
      <div v-else-if="!shownGrants" class="rg-more"><NSpin size="small" /></div>
      <template v-else>
        <div v-if="grantsError" class="rg-panel-body">
          <div class="rg-notice tone-red" role="alert" data-testid="grants-error">
            <AppIcon name="warn" :size="16" /><span>{{ grantsError }}</span>
          </div>
        </div>
        <ul class="grants">
          <li v-for="item in GRANT_ITEMS" :key="item" :class="{ 'grant-storage': item === 'image_storage' }">
            <label class="grant-toggle">
              <input
                type="checkbox"
                role="switch"
                class="rg-switch"
                :checked="shownGrants[item]"
                :disabled="grantsSaving"
                :data-testid="`grant-${item}`"
                @change="toggleGrant(item, ($event.target as HTMLInputElement).checked)"
              />
              <span>
                <b>{{ t(`blueprintTerms.grant.${item}`) }}</b>
                <small>{{ t(`rootSettings.grantDesc.${item}`) }}</small>
              </span>
            </label>
            <span class="badge compact" :class="shownGrants[item] ? 'tone-good' : ''" :data-testid="`grant-state-${item}`">
              {{ shownGrants[item] ? t('rootSettings.grantAllowed') : t('rootSettings.grantDenied') }}
            </span>
          </li>
        </ul>
      </template>
    </section>

    <section class="rg-panel" data-testid="retention-panel" :aria-busy="rsLoading || rsSaving">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title"><AppIcon name="clock" :size="16" />{{ t('rootSettings.rsTitle') }}</h2>
          <p class="rg-panel-desc">{{ t('rootSettings.rsDesc') }}</p>
        </div>
        <RouterLink to="/root/groups" class="rg-link meta">{{ t('rootSettings.rsPerGroup') }}<AppIcon name="arrow" :size="12" /></RouterLink>
      </div>
      <div v-if="rsLoadFailed" class="rg-panel-body">
        <div class="rg-notice tone-red" role="alert">
          <AppIcon name="warn" :size="16" /><span>{{ t('common.loadFailed') }}</span>
          <NButton size="small" :loading="rsLoading" @click="loadRetention">{{ t('common.retry') }}</NButton>
        </div>
      </div>
      <div v-else-if="!rs" class="rg-more"><NSpin size="small" /></div>
      <form v-else class="rg-panel-body rs" @submit.prevent="askSaveRetention">
        <div v-if="rsError" class="rg-notice tone-red" role="alert" data-testid="rs-error">
          <AppIcon name="warn" :size="16" /><span>{{ rsError }}</span>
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
          <p class="rs-worker" data-testid="rs-worker"><AppIcon name="warn" :size="12" />{{ t('rootSettings.rsWorker') }}</p>
          <NButton attr-type="submit" type="primary" :loading="rsSaving" :disabled="rsSaving || !rsDirty" data-testid="rs-save">{{ t('rootSettings.save') }}</NButton>
        </div>
      </form>
    </section>

    <section class="rg-panel" data-testid="gc-panel">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title"><AppIcon name="sweep" :size="16" />{{ t('rootSettings.gcTitle') }}</h2>
          <p class="rg-panel-desc">{{ t('rootSettings.gcDesc') }}</p>
        </div>
      </div>
      <div class="rg-panel-body gc">
        <div v-if="gcError" class="rg-notice tone-red" role="alert" data-testid="gc-error">
          <AppIcon name="warn" :size="16" /><span>{{ gcError }}</span>
        </div>
        <div class="gc-preview" data-testid="gc-preview">
          <template v-if="previewing"><NSpin size="small" /><span class="muted">{{ t('common.loading') }}</span></template>
          <template v-else-if="preview">
            <span class="gc-figure"><b class="mono">{{ preview.groups }}</b>{{ t('rootSettings.gcGroups') }}</span>
            <span class="gc-figure"><b class="mono">{{ preview.versions }}</b>{{ t('rootSettings.gcVersions') }}</span>
            <span v-if="!preview.versions" class="muted">{{ t('blueprints.gcNothing') }}</span>
          </template>
          <span class="gc-actions">
            <NButton size="small" class="rg-subtle" :loading="previewing" data-testid="gc-refresh" @click="loadPreview">
              <AppIcon name="refresh" :size="13" />{{ t('rootSettings.gcPreview') }}
            </NButton>
            <NButton size="small" class="rg-danger" :loading="running" :disabled="!preview?.versions || running" data-testid="gc-run" @click="askRun">
              {{ t('rootSettings.gcRun') }}
            </NButton>
          </span>
        </div>
        <template v-if="results">
          <p class="gc-summary" data-testid="gc-summary">
            {{ t('rootSettings.gcResult', { n: resultTotal, groups: results.length }) }}
            <span v-if="resultFailed" class="badge compact tone-red">{{ t('rootSettings.gcFailedGroups', { n: resultFailed }) }}</span>
          </p>
          <div v-if="results.length" class="rg-table-wrap bordered">
            <table class="rg-table" data-testid="gc-results">
              <thead>
                <tr>
                  <th scope="col">{{ t('groupTerms.title') }}</th>
                  <th scope="col" class="end">{{ t('rootSettings.gcDeleted') }}</th>
                  <th scope="col">{{ t('rootSettings.gcStatus') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="r in results" :key="r.group_id" :data-testid="`gc-result-${r.group_id}`">
                  <td class="lead">
                    <RouterLink :to="`/groups/${r.group_id}/blueprints`" class="title">{{ r.title || t('groupTerms.untitled') }}</RouterLink>
                    <small class="mono">#{{ r.group_id }}</small>
                  </td>
                  <td class="end mono" :data-label="t('rootSettings.gcDeleted')">{{ r.deleted }}</td>
                  <td :data-label="t('rootSettings.gcStatus')">
                    <span v-if="r.error" class="badge compact tone-red">{{ t('rootSettings.gcGroupError') }}</span>
                    <span v-else class="badge compact tone-good">{{ t('rootSettings.gcGroupOk') }}</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
    </section>

    <section class="rg-panel" data-testid="cache-panel" :aria-busy="cacheLoading">
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title"><AppIcon name="clock" :size="16" />{{ t('rootSettings.cacheTitle') }}</h2>
          <p class="rg-panel-desc">{{ t('rootSettings.cacheDesc') }}</p>
        </div>
        <NButton size="small" class="rg-danger" :disabled="!kinds" :loading="cacheBusy === 'clear:all'" data-testid="clear-all" @click="askClear(null)">
          {{ t('rootSettings.clearAll') }}
        </NButton>
      </div>
      <div v-if="cacheLoadFailed" class="rg-panel-body">
        <div class="rg-notice tone-red" role="alert">
          <AppIcon name="warn" :size="16" /><span>{{ t('common.loadFailed') }}</span>
          <NButton size="small" :loading="cacheLoading" @click="loadCache">{{ t('common.retry') }}</NButton>
        </div>
      </div>
      <div v-else-if="!kinds" class="rg-more"><NSpin size="small" /></div>
      <form v-for="k in shownKinds" v-else :key="k.kind" class="rg-panel-body cache-kind" :data-testid="`kind-${k.kind}`" @submit.prevent="saveTtl(k)">
        <div class="cache-name">
          <strong>{{ kindName(k.kind) }}</strong>
          <span class="muted">{{ t(`rootSettings.kindDesc.${k.kind}`) }}</span>
        </div>
        <label class="rg-field">
          <span class="label">{{ t('rootSettings.ttl') }}</span>
          <span class="row">
            <input
              v-model="ttlValues[k.kind]"
              class="rg-input mono num"
              inputmode="numeric"
              autocomplete="off"
              :aria-invalid="!!ttlErrors[k.kind]"
              :data-testid="`ttl-${k.kind}`"
            />
            <span class="muted unit">{{ t('rootSettings.secondsUnit') }}</span>
            <NButton attr-type="submit" type="primary" size="small" :loading="cacheBusy === `ttl:${k.kind}`" :disabled="!ttlDirty(k)" :data-testid="`ttl-save-${k.kind}`">
              {{ t('rootSettings.save') }}
            </NButton>
          </span>
          <span v-if="ttlErrors[k.kind]" class="error" role="alert" :data-testid="`ttl-error-${k.kind}`">{{ ttlErrors[k.kind] }}</span>
          <span v-else class="hint" :data-testid="`ttl-hint-${k.kind}`">
            {{ t('rootSettings.ttlHint', { now: seconds(k.ttl_seconds), def: seconds(k.default_seconds), max: seconds(k.max_seconds) }) }}
          </span>
        </label>
        <NButton size="small" class="rg-subtle cache-clear" :loading="cacheBusy === `clear:${k.kind}`" :data-testid="`clear-${k.kind}`" @click="askClear(k.kind)">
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
.grant-toggle {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  cursor: pointer;
}
.grant-toggle:has(input:disabled) {
  cursor: default;
}
.grant-toggle b {
  display: block;
  color: var(--ink);
}
.grant-toggle small {
  display: block;
  margin-top: 2px;
  color: var(--muted);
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
