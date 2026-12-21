<script setup lang="ts">
import { computed, h, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useDialog, useMessage } from 'naive-ui'
import { deleteLlmUpstreamGroupQuota, listAllGroups, listLlmUpstreamGroupQuotas, setLlmUpstreamGroupQuota } from '../../api/gen/sdk.gen'
import type { LlmUpstreamGroupQuota, LlmUpstreamQuota, RootGroupItem } from '../../api/gen/types.gen'
import { HttpError, unwrap } from '../../api/result'
import { dateTime } from '../../format'
import {
  QUOTA_PERIODS,
  QUOTA_UNITS,
  UNLIMITED_QUOTA,
  asQuota,
  describeError,
  parseQuotaLimit,
  quotaBody,
  quotaErrors,
  quotaLimited,
  quotaText,
  type ErrorText,
  type Quota,
  type QuotaErrors,
  type QuotaPeriod,
  type QuotaUnit,
} from '../../llmUpstreams'
import AppIcon from '../AppIcon.vue'

type Kind = 'unlimited' | 'zero' | 'limited'

const KINDS: Kind[] = ['unlimited', 'zero', 'limited']
const GROUP_PAGE = 100

const props = defineProps<{ llmUpstreamId: number; defaultQuota?: LlmUpstreamQuota | Quota | null }>()

const { t, locale } = useI18n()
const dialog = useDialog()
const message = useMessage()

const items = ref<LlmUpstreamGroupQuota[]>([])
const loading = ref(false)
const loadError = ref<string | null>(null)
const listNotice = ref<string | null>(null)

const editing = ref<LlmUpstreamGroupQuota | 'new' | null>(null)
const groupId = ref<number | null>(null)
const groups = ref<RootGroupItem[]>([])
const groupsMore = ref(false)
const groupsLoading = ref(false)
const groupsError = ref<string | null>(null)
const search = ref('')
const kind = ref<Kind>('unlimited')
const limit = ref('')
const unit = ref<QuotaUnit>('calls')
const period = ref<QuotaPeriod>('week')
const saving = ref(false)
const formError = ref<ErrorText | null>(null)
const fieldErrors = ref<QuotaErrors>({})

const taken = computed(() => new Set(items.value.map((i) => i.group_id)))
const editingId = computed(() => (editing.value && editing.value !== 'new' ? editing.value.group_id : null))

async function load() {
  loading.value = true
  try {
    items.value = unwrap(await listLlmUpstreamGroupQuotas({ path: { llm_upstream_id: props.llmUpstreamId } })).items ?? []
    loadError.value = null
  } catch (err) {
    loadError.value = describeError(t, err).summary
  } finally {
    loading.value = false
  }
}

watch(
  () => props.llmUpstreamId,
  () => {
    close()
    items.value = []
    void load()
  },
  { immediate: true },
)

async function findGroups() {
  groupsLoading.value = true
  groupsError.value = null
  try {
    const q = search.value.trim()
    const page = unwrap(await listAllGroups({ query: { ...(q ? { q } : {}), limit: GROUP_PAGE } }))
    groups.value = page.items ?? []
    groupsMore.value = page.next_cursor !== null
    if (groupId.value !== null && !groups.value.some((g) => g.id === groupId.value)) groupId.value = null
  } catch (err) {
    groups.value = []
    groupsError.value = describeError(t, err).summary
  } finally {
    groupsLoading.value = false
  }
}

function startFrom(q: Quota) {
  const base = asQuota(props.defaultQuota)
  if (q.limit === null) kind.value = 'unlimited'
  else if (q.limit === 0) kind.value = 'zero'
  else kind.value = 'limited'
  const own = quotaLimited(q) && q.limit > 0
  limit.value = own ? String(q.limit) : ''
  unit.value = own ? q.unit! : (base.unit ?? 'calls')
  period.value = own ? q.period! : (base.period ?? 'week')
}

function open(target: LlmUpstreamGroupQuota | 'new') {
  editing.value = target
  formError.value = null
  fieldErrors.value = {}
  listNotice.value = null
  if (target === 'new') {
    groupId.value = null
    search.value = ''
    startFrom(UNLIMITED_QUOTA)
    void findGroups()
  } else {
    groupId.value = target.group_id
    startFrom(asQuota(target.quota))
  }
}

function close() {
  editing.value = null
  formError.value = null
  fieldErrors.value = {}
}

function chosen(): Quota | null {
  if (kind.value === 'unlimited') return UNLIMITED_QUOTA
  if (kind.value === 'zero') return { unit: null, period: null, limit: 0 }
  const r = parseQuotaLimit(t, limit.value)
  if (r.error !== null) {
    fieldErrors.value = { limit: r.error }
    return null
  }
  return r.limit === 0 ? { unit: null, period: null, limit: 0 } : { unit: unit.value, period: period.value, limit: r.limit }
}

async function save() {
  formError.value = null
  fieldErrors.value = {}
  const gid = groupId.value
  if (gid === null) {
    formError.value = { status: 0, summary: t('llmUpstreams.groupQuotas.pickGroup'), fields: {}, extra: [] }
    return
  }
  const quota = chosen()
  if (!quota) return
  saving.value = true
  try {
    unwrap(await setLlmUpstreamGroupQuota({ path: { llm_upstream_id: props.llmUpstreamId, group_id: gid }, body: quotaBody(quota) }))
    message.success(t('llmUpstreams.groupQuotas.saved'))
    close()
    await load()
  } catch (err) {
    formError.value = describeError(t, err, ['limit', 'unit', 'period'])
    fieldErrors.value = quotaErrors(t, err, '')
    if (err instanceof HttpError && err.status === 404) await load()
  } finally {
    saving.value = false
  }
}

function askDelete(item: LlmUpstreamGroupQuota) {
  dialog.error({
    title: t('llmUpstreams.groupQuotas.removeTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('llmUpstreams.groupQuotas.removeConfirm')),
        h('div', { class: 'dialog-target' }, `${item.group_title} · ${quotaText(t, locale.value, item.quota)}`),
      ]),
    positiveText: t('llmUpstreams.groupQuotas.remove'),
    negativeText: t('common.cancel'),
    onPositiveClick: async () => {
      listNotice.value = null
      const { response } = await deleteLlmUpstreamGroupQuota({ path: { llm_upstream_id: props.llmUpstreamId, group_id: item.group_id } })
      if (response?.status === 204) message.success(t('llmUpstreams.groupQuotas.removed'))
      else listNotice.value = describeError(t, new HttpError(response?.status ?? 0)).summary
      if (editingId.value === item.group_id) close()
      await load()
    },
  })
}

function who(item: LlmUpstreamGroupQuota) {
  return item.updated_by?.display_name || String(item.updated_by?.telegram_id ?? '')
}

function valueTone(item: LlmUpstreamGroupQuota) {
  const q = asQuota(item.quota)
  if (q.limit === 0) return 'zero'
  if (q.limit === null) return 'open'
  return 'set'
}
</script>

<template>
  <section class="group-quotas" data-testid="group-quotas" :aria-busy="loading">
    <div class="head">
      <div>
        <h3><AppIcon name="groups" :size="14" />{{ t('llmUpstreams.groupQuotas.title') }}<span class="count mono">{{ items.length }}</span></h3>
        <p>{{ t('llmUpstreams.groupQuotas.desc') }}</p>
      </div>
      <NButton v-if="editing !== 'new'" size="small" data-testid="group-quota-add" @click="open('new')">
        <template #icon><AppIcon name="plus" :size="14" /></template>
        {{ t('llmUpstreams.groupQuotas.add') }}
      </NButton>
    </div>

    <div v-if="loadError" class="rg-notice tone-red flush" role="alert" data-testid="group-quotas-error">
      <AppIcon name="warn" :size="16" /><span>{{ loadError }}</span>
      <NButton size="small" @click="load">{{ t('common.retry') }}</NButton>
    </div>
    <div v-if="listNotice" class="rg-notice tone-red flush" role="alert"><AppIcon name="warn" :size="16" /><span>{{ listNotice }}</span></div>

    <form v-if="editing" class="quota-form" data-testid="group-quota-form" @submit.prevent="save">
      <b class="form-title">{{ editing === 'new' ? t('llmUpstreams.groupQuotas.add') : t('llmUpstreams.groupQuotas.edit', { name: editing.group_title }) }}</b>
      <div v-if="formError" class="rg-notice tone-red flush" role="alert" data-testid="group-quota-error">
        <AppIcon name="warn" :size="16" />
        <span>
          {{ formError.summary }}
          <template v-for="line in formError.extra" :key="line"><br /><span class="mono">{{ line }}</span></template>
        </span>
      </div>

      <div v-if="editing === 'new'" class="rg-field">
        <label class="label" for="group-quota-search">{{ t('llmUpstreams.groupQuotas.group') }}</label>
        <div class="search-row">
          <input
            id="group-quota-search"
            v-model="search"
            class="rg-input"
            type="search"
            autocomplete="off"
            :placeholder="t('llmUpstreams.groupQuotas.searchPlaceholder')"
            data-testid="group-quota-search"
            @keydown.enter.prevent="findGroups"
          />
          <NButton size="small" class="rg-subtle" :loading="groupsLoading" data-testid="group-quota-search-run" @click="findGroups">
            {{ t('llmUpstreams.groupQuotas.search') }}
          </NButton>
        </div>
        <select
          :value="groupId ?? ''"
          class="rg-input"
          :aria-label="t('llmUpstreams.groupQuotas.group')"
          :disabled="groupsLoading"
          data-testid="group-quota-group"
          @change="groupId = Number(($event.target as HTMLSelectElement).value) || null"
        >
          <option value="" disabled>{{ t(groups.length ? 'llmUpstreams.groupQuotas.pickGroup' : 'llmUpstreams.groupQuotas.noGroups') }}</option>
          <option v-for="g in groups" :key="g.id" :value="g.id">
            {{ g.title }}{{ taken.has(g.id) ? ` (${t('llmUpstreams.groupQuotas.hasException')})` : '' }}
          </option>
        </select>
        <span v-if="groupsError" class="error">{{ groupsError }}</span>
        <span v-else-if="groupsMore" class="hint">{{ t('llmUpstreams.groupQuotas.more', { n: GROUP_PAGE }) }}</span>
      </div>
      <div v-else class="rg-field">
        <span class="label">{{ t('llmUpstreams.groupQuotas.group') }}</span>
        <div class="rg-readonly"><AppIcon name="lock" :size="13" />{{ editing.group_title }}</div>
      </div>

      <div class="rg-field">
        <span id="group-quota-kind-label" class="label">{{ t('llmUpstreams.groupQuotas.quota') }}</span>
        <div class="rg-seg kind-seg" role="group" aria-labelledby="group-quota-kind-label">
          <button v-for="k in KINDS" :key="k" type="button" :aria-pressed="kind === k" :data-testid="`group-quota-kind-${k}`" @click="kind = k">
            {{ t(`llmUpstreams.groupQuotas.kind.${k}`) }}
          </button>
        </div>
        <span v-if="kind === 'zero'" class="hint warn-hint"><AppIcon name="warn" :size="11" />{{ t('llmUpstreams.groupQuotas.zeroHint') }}</span>
      </div>

      <div v-if="kind === 'limited'" class="rg-fieldset-grid">
        <label class="rg-field">
          <span class="label">{{ t('llmUpstreams.quota.limit') }}</span>
          <input
            v-model="limit"
            class="rg-input mono"
            type="text"
            inputmode="numeric"
            autocomplete="off"
            spellcheck="false"
            :aria-invalid="!!fieldErrors.limit"
            data-testid="group-quota-limit"
          />
          <span v-if="fieldErrors.limit" class="error" data-testid="group-quota-limit-error">{{ fieldErrors.limit }}</span>
        </label>
        <label class="rg-field">
          <span class="label">{{ t('llmUpstreams.quota.unit') }}</span>
          <select v-model="unit" class="rg-input" :aria-invalid="!!fieldErrors.unit" data-testid="group-quota-unit">
            <option v-for="u in QUOTA_UNITS" :key="u" :value="u">{{ t(`llmUpstreams.quota.units.${u}`) }}</option>
          </select>
          <span v-if="fieldErrors.unit" class="error">{{ fieldErrors.unit }}</span>
        </label>
        <label class="rg-field">
          <span class="label">{{ t('llmUpstreams.quota.period') }}</span>
          <select v-model="period" class="rg-input" :aria-invalid="!!fieldErrors.period" data-testid="group-quota-period">
            <option v-for="p in QUOTA_PERIODS" :key="p" :value="p">{{ t(`llmUpstreams.quota.per.${p}`) }}</option>
          </select>
          <span v-if="fieldErrors.period" class="error">{{ fieldErrors.period }}</span>
        </label>
      </div>

      <div class="rg-form-actions">
        <NButton class="rg-subtle" :disabled="saving" @click="close">{{ t('common.cancel') }}</NButton>
        <NButton attr-type="submit" type="primary" :loading="saving" :disabled="saving" data-testid="group-quota-save">
          {{ t('llmUpstreams.save') }}
        </NButton>
      </div>
    </form>

    <div class="rg-table-wrap list">
      <table class="rg-table">
        <thead>
          <tr>
            <th scope="col">{{ t('llmUpstreams.groupQuotas.group') }}</th>
            <th scope="col">{{ t('llmUpstreams.groupQuotas.quota') }}</th>
            <th scope="col">{{ t('llmUpstreams.groupQuotas.changed') }}</th>
            <th scope="col" class="end"><span class="sr-only">{{ t('llmUpstreams.actions') }}</span></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in items" :key="item.group_id" :class="{ selected: editingId === item.group_id }" :data-testid="`group-quota-${item.group_id}`">
            <td class="lead"><span class="title">{{ item.group_title }}</span></td>
            <td :data-label="t('llmUpstreams.groupQuotas.quota')">
              <span class="value mono" :class="valueTone(item)" :data-testid="`group-quota-value-${item.group_id}`">{{ quotaText(t, locale, item.quota) }}</span>
            </td>
            <td class="changed" :data-label="t('llmUpstreams.groupQuotas.changed')">
              {{ who(item) }}<span class="muted mono" :title="item.updated_at">{{ dateTime(item.updated_at) }}</span>
            </td>
            <td class="end">
              <span class="rg-actions">
                <NButton size="small" class="rg-subtle" :data-testid="`group-quota-edit-${item.group_id}`" @click="open(item)">{{ t('llmUpstreams.edit') }}</NButton>
                <NButton size="small" class="rg-danger" :data-testid="`group-quota-delete-${item.group_id}`" @click="askDelete(item)">{{ t('llmUpstreams.groupQuotas.remove') }}</NButton>
              </span>
            </td>
          </tr>
          <tr v-if="!loading && !loadError && items.length === 0" class="placeholder" data-testid="group-quotas-empty">
            <td colspan="4">{{ t('llmUpstreams.groupQuotas.empty') }}</td>
          </tr>
          <tr v-if="loading && items.length === 0" class="placeholder">
            <td colspan="4"><NSpin size="small" /> {{ t('common.loading') }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<style scoped>
.group-quotas {
  border-top: 1px solid var(--edge);
}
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
  max-width: 46ch;
  margin-top: 2px;
  color: var(--muted);
  font-size: 12px;
}
.rg-notice.flush {
  margin: 0 15px 11px;
}
.quota-form .rg-notice.flush {
  margin: 0;
}
.quota-form {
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
.search-row {
  display: flex;
  gap: 6px;
}
.search-row .rg-input {
  flex: 1;
  min-width: 0;
}
.kind-seg {
  align-self: start;
}
.warn-hint {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--warning);
}
.list {
  border-top: 1px solid var(--edge);
}
.value {
  font-size: 11.5px;
  white-space: nowrap;
}
.value.open {
  color: var(--muted);
}
.value.zero {
  color: var(--warning);
}
.changed {
  font-size: 11.5px;
}
.changed .muted {
  display: block;
  font-size: 10.5px;
}
.rg-table tr.selected {
  background: color-mix(in srgb, var(--accent-soft) 58%, var(--surface));
  box-shadow: inset 2px 0 var(--accent);
}
@keyframes enter {
  from {
    opacity: 0;
    transform: translateY(-5px);
  }
}
@media (prefers-reduced-motion: reduce) {
  .quota-form {
    animation: none;
  }
}
@media (max-width: 650px) {
  .head {
    flex-direction: column;
    padding: 9px;
  }
  .quota-form {
    margin: 0 9px 9px;
  }
}
</style>
