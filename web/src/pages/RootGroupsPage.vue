<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { useRowLink } from '../composables/useRowLink'
import { NButton, NModal, NSpin, useMessage } from 'naive-ui'
import { listAllGroups, setGroupLimits } from '../api/gen/sdk.gen'
import type { GroupLimit, RootGroupItem } from '../api/gen/types.gen'
import { HttpError, statusOf, unwrap } from '../api/result'
import { useCursorList } from '../composables/useCursorList'
import { queryString, useQueryState, type QueryField } from '../composables/useQueryState'
import { dateTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import SegControl from '../components/SegControl.vue'

type BotFilter = 'all' | 'present' | 'left'
type ServingFilter = 'all' | 'true' | 'false'

const SEARCH_DELAY_MS = 300

const { t } = useI18n()
const openRow = useRowLink()
const message = useMessage()

type LimitKey = 'blueprint_limit' | 'llm_upstream_limit'
type LimitDraft = { custom: boolean; value: string }
const LIMIT_FIELDS: { key: LimitKey; item: 'blueprints' | 'group_llm_upstreams'; label: string }[] = [
  { key: 'blueprint_limit', item: 'blueprints', label: 'rootGroups.blueprintLimit' },
  { key: 'llm_upstream_limit', item: 'group_llm_upstreams', label: 'rootGroups.llmUpstreamLimit' },
]

const editing = ref<RootGroupItem | null>(null)
const limitsOpen = ref(false)
const drafts = ref<Record<LimitKey, LimitDraft>>({ blueprint_limit: { custom: false, value: '' }, llm_upstream_limit: { custom: false, value: '' } })
const limitErrors = ref<Partial<Record<LimitKey, string>>>({})
const limitSummary = ref<string | null>(null)
const savingLimits = ref(false)

function queryEnum<T extends string>(allowed: readonly T[], def: T): QueryField<T> {
  const base = queryString(def)
  return { default: def, parse: (raw) => { const v = base.parse(raw); return (allowed as readonly string[]).includes(v) ? (v as T) : def }, format: (v) => v }
}

const { values: filters, set: setFilters } = useQueryState({
  q: queryString(),
  bot: queryEnum<BotFilter>(['all', 'present', 'left'], 'all'),
  serving: queryEnum<ServingFilter>(['all', 'true', 'false'], 'all'),
})
const query = ref(filters.q)
const applied = computed(() => filters.q)
const botStatus = computed(() => filters.bot)
const serving = computed(() => filters.serving)

const list = useCursorList<RootGroupItem>(async (cursor) =>
  unwrap(
    await listAllGroups({
      query: {
        cursor,
        q: applied.value || undefined,
        bot_status: botStatus.value === 'all' ? undefined : botStatus.value,
        serving: serving.value === 'all' ? undefined : serving.value,
      },
    }),
  ),
)
const { items, loading, done, sentinel } = list

const errorStatus = computed(() => (list.error.value ? statusOf(list.error.value) : null))
const notFound = computed(() => errorStatus.value === 404)
const filtered = computed(() => applied.value !== '' || botStatus.value !== 'all' || serving.value !== 'all')

const botOptions: { value: BotFilter; label: string }[] = [
  { value: 'all', label: 'rootGroups.all' },
  { value: 'present', label: 'groupTerms.present' },
  { value: 'left', label: 'groupTerms.left' },
]
const servingOptions: { value: ServingFilter; label: string }[] = [
  { value: 'all', label: 'rootGroups.all' },
  { value: 'true', label: 'groupTerms.serving' },
  { value: 'false', label: 'groupTerms.notServing' },
]

let searchTimer: ReturnType<typeof setTimeout> | undefined

function applySearch() {
  clearTimeout(searchTimer)
  const q = query.value.trim()
  if (q !== applied.value) setFilters({ q })
}

function clearFilters() {
  clearTimeout(searchTimer)
  query.value = ''
  setFilters({ q: '', bot: 'all', serving: 'all' })
}

watch(query, (v) => {
  clearTimeout(searchTimer)
  if (v.trim() === applied.value) return
  searchTimer = setTimeout(applySearch, SEARCH_DELAY_MS)
})
watch(applied, (q) => {
  if (query.value.trim() !== q) query.value = q
})
watch([applied, botStatus, serving], () => void list.reset())

function purgeOf(g: RootGroupItem) {
  if (g.purged_at) return { kind: 'purged' as const, at: g.purged_at }
  if (!g.purge_at) return null
  return { kind: Date.parse(g.purge_at) <= Date.now() ? ('soon' as const) : ('at' as const), at: g.purge_at }
}

function servingTone(g: RootGroupItem) {
  if (g.serving) return 'tone-good'
  return g.bot_status === 'present' ? 'tone-warning' : ''
}

function botName(g: RootGroupItem) {
  const b = g.service_bot
  return b.username ? `@${b.username}` : String(b.bot_id ?? t('common.unknown'))
}

function openLimits(g: RootGroupItem) {
  editing.value = g
  limitsOpen.value = true
  limitErrors.value = {}
  limitSummary.value = null
  drafts.value = {
    blueprint_limit: { custom: g.blueprints?.custom ?? false, value: String(g.blueprints?.limit ?? '') },
    llm_upstream_limit: { custom: g.group_llm_upstreams?.custom ?? false, value: String(g.group_llm_upstreams?.limit ?? '') },
  }
}

function setCustom(key: LimitKey, custom: boolean) {
  drafts.value[key].custom = custom
  if (custom) void nextTick(() => document.querySelector<HTMLInputElement>(`[data-testid="limit-${key}"]`)?.focus())
}

function limitValue(key: LimitKey): number | null | undefined {
  const d = drafts.value[key]
  if (!d.custom) return null
  const raw = d.value.trim()
  const n = /^\d+$/.test(raw) ? Number(raw) : NaN
  return Number.isInteger(n) && n >= 1 && n <= 1000 ? n : undefined
}

async function saveLimits() {
  const g = editing.value
  if (!g) return
  limitErrors.value = {}
  limitSummary.value = null
  const body = { blueprint_limit: limitValue('blueprint_limit'), llm_upstream_limit: limitValue('llm_upstream_limit') }
  for (const f of LIMIT_FIELDS) if (body[f.key] === undefined) limitErrors.value[f.key] = t('rootGroups.limitRange')
  if (Object.keys(limitErrors.value).length) return
  savingLimits.value = true
  try {
    const next = unwrap(await setGroupLimits({ path: { group_id: g.id }, body: body as { blueprint_limit: number | null; llm_upstream_limit: number | null } }))
    list.patch((x) => x.id === g.id, (x) => ({ ...x, blueprints: next.blueprints, group_llm_upstreams: next.group_llm_upstreams }))
    limitsOpen.value = false
    message.success(t('rootGroups.limitsSaved', { title: g.title || t('groupTerms.untitled') }))
  } catch (err) {
    if (err instanceof HttpError && err.status === 422) {
      for (const e of err.errors) {
        const key = e.location.replace(/^body\./, '') as LimitKey
        if (key in drafts.value) limitErrors.value[key] = t('rootGroups.limitRange')
      }
      limitSummary.value = t('rootGroups.limitInvalid')
    } else if (statusOf(err) === 404) {
      limitSummary.value = t('rootGroups.limitGone')
    } else {
      limitSummary.value = statusOf(err) === 503 ? t('common.unavailable') : t('common.actionFailed')
    }
  } finally {
    savingLimits.value = false
  }
}

function usageTone(l: GroupLimit | undefined) {
  if (!l) return ''
  if (l.count > l.limit) return 'tone-red'
  return l.count >= l.limit ? 'tone-warning' : ''
}

function kvTone(g: RootGroupItem) {
  return g.kv.limit !== -1 && g.kv.used >= g.kv.limit ? 'tone-warning' : ''
}

onMounted(() => void list.reset())
onBeforeUnmount(() => { clearTimeout(searchTimer); })
</script>

<template>
  <PageHead
    index="05"
    :section="t('nav.root')"
    :title="t('rootGroups.title')"
  >
    {{ t('rootGroups.desc') }}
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

  <template v-else>
    <div
      v-if="errorStatus !== null"
      class="rg-notice tone-red"
      role="alert"
      data-testid="load-error"
    >
      <AppIcon
        name="warn"
        :size="16"
      />
      <span>{{ errorStatus === 503 ? t('common.unavailable') : t('rootGroups.loadFailed') }}</span>
      <NButton
        size="small"
        :loading="loading"
        @click="list.retry()"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>

    <section
      class="rg-panel"
      :aria-busy="loading"
    >
      <div class="rg-panel-head">
        <label class="rg-search">
          <AppIcon
            name="search"
            :size="16"
          />
          <input
            v-model="query"
            type="search"
            :aria-label="t('rootGroups.search')"
            :placeholder="t('rootGroups.search')"
            data-testid="search"
            @keydown.enter="applySearch"
          >
        </label>
        <div class="rg-panel-tools">
          <div
            class="rg-seg"
            role="group"
            :aria-label="t('groupTerms.botStatus')"
          >
            <span aria-hidden="true">{{ t('groupTerms.botStatus') }}</span>
            <button
              v-for="o in botOptions"
              :key="o.value"
              type="button"
              :aria-pressed="botStatus === o.value"
              :data-testid="`bot-${o.value}`"
              @click="setFilters({ bot: o.value })"
            >
              {{ t(o.label) }}
            </button>
          </div>
          <div
            class="rg-seg"
            role="group"
            :aria-label="t('groupTerms.servingStatus')"
          >
            <span aria-hidden="true">{{ t('groupTerms.servingStatus') }}</span>
            <button
              v-for="o in servingOptions"
              :key="o.value"
              type="button"
              :aria-pressed="serving === o.value"
              :data-testid="`serving-${o.value}`"
              @click="setFilters({ serving: o.value })"
            >
              {{ t(o.label) }}
            </button>
          </div>
          <NButton
            v-if="filtered"
            size="small"
            class="rg-subtle"
            data-testid="clear-filters"
            @click="clearFilters"
          >
            {{ t('rootGroups.clearFilters') }}
          </NButton>
          <NButton
            size="small"
            class="rg-subtle"
            :disabled="loading"
            data-testid="refresh"
            @click="list.reload()"
          >
            <template #icon>
              <AppIcon
                name="refresh"
                :size="14"
              />
            </template>
            {{ t('rootGroups.refresh') }}
          </NButton>
        </div>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">
                {{ t('groupTerms.title') }}
              </th>
              <th scope="col">
                {{ t('rootGroups.status') }}
              </th>
              <th scope="col">
                {{ t('rootGroups.serviceBot') }}
              </th>
              <th scope="col">
                {{ t('rootGroups.limits') }}
              </th>
              <th scope="col">
                {{ t('rootGroups.kvUsed') }}
              </th>
              <th
                scope="col"
                class="end"
                :title="t('rootGroups.kvBusyHint')"
              >
                {{ t('rootGroups.kvBusy') }}
              </th>
              <th scope="col">
                {{ t('groupTerms.addedBy') }}
              </th>
              <th
                scope="col"
                class="end"
              >
                {{ t('rootGroups.actions') }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="g in items"
              :key="g.id"
              class="rg-row-link"
              :data-testid="`group-${g.id}`"
              @click="openRow($event, `/groups/${g.id}`)"
            >
              <td class="lead">
                <RouterLink
                  :to="`/groups/${g.id}`"
                  class="title row-title"
                  :data-testid="`open-${g.id}`"
                >{{ g.title || t('groupTerms.untitled') }}</RouterLink>
                <small>{{ t(`groupTerms.${g.type}`) }} · <span class="mono">{{ g.chat_id }}</span></small>
              </td>
              <td :data-label="t('rootGroups.status')">
                <span class="statuses">
                  <span
                    class="badge"
                    :class="g.bot_status === 'present' ? 'tone-good' : ''"
                  >
                    <i class="dot" />{{ t(`groupTerms.${g.bot_status}`) }}
                  </span>
                  <small
                    v-if="purgeOf(g)"
                    class="purge"
                    :class="purgeOf(g)!.kind"
                    :title="dateTime(purgeOf(g)!.at)"
                    :data-testid="`purge-${g.id}`"
                  >
                    <AppIcon
                      :name="purgeOf(g)!.kind === 'purged' ? 'trash' : 'clock'"
                      :size="10"
                    /><span>{{
                      purgeOf(g)!.kind === 'purged'
                        ? t('rootGroups.purged')
                        : purgeOf(g)!.kind === 'soon'
                          ? t('rootGroups.purgeSoon')
                          : t('rootGroups.purgeAt', { time: dateTime(purgeOf(g)!.at) })
                    }}</span>
                  </small>
                  <span
                    class="badge"
                    :class="servingTone(g)"
                  >{{ g.serving ? t('groupTerms.serving') : t('groupTerms.notServing') }}</span>
                </span>
              </td>
              <td
                :data-label="t('rootGroups.serviceBot')"
                :data-testid="`service-bot-${g.id}`"
              >
                <span
                  v-if="g.service_bot.kind === 'instance'"
                  class="service-bot"
                >
                  <span class="badge compact tone-accent">{{ t('rootGroups.serviceBotInstance') }}</span>
                  <small
                    v-if="!g.instance_bot_granted"
                    class="not-granted"
                    :data-testid="`instance-not-granted-${g.id}`"
                  >
                    <AppIcon
                      name="lock"
                      :size="10"
                    />{{ t('rootGroups.instanceNotGranted') }}
                  </small>
                </span>
                <span
                  v-else-if="g.service_bot.kind === 'user'"
                  class="service-bot"
                >
                  <span class="mono bot-name">{{ botName(g) }}</span>
                  <small>{{ t('rootGroups.serviceBotUser') }}</small>
                </span>
                <span
                  v-else
                  class="muted"
                >{{ t('rootGroups.serviceBotNone') }}</span>
              </td>
              <td
                :data-label="t('rootGroups.limits')"
                :data-testid="`limits-${g.id}`"
              >
                <ul class="usage">
                  <li
                    v-for="f in LIMIT_FIELDS"
                    :key="f.key"
                    :data-testid="`usage-${f.item}-${g.id}`"
                  >
                    <span class="usage-name">{{ t(f.label) }}</span>
                    <span
                      class="mono usage-n"
                      :class="usageTone(g[f.item])"
                    >{{ g[f.item]?.count ?? 0 }} / {{ g[f.item]?.limit ?? '—' }}</span>
                    <span
                      v-if="g[f.item]?.custom"
                      class="badge compact tone-accent"
                    >{{ t('rootGroups.custom') }}</span>
                  </li>
                  <li v-if="g.grants_custom">
                    <RouterLink
                      :to="`/groups/${g.id}`"
                      class="badge compact tone-warning grants-custom"
                      :title="t('rootGroups.grantsCustomHint')"
                      :data-testid="`grants-custom-${g.id}`"
                    >
                      <AppIcon
                        name="lock"
                        :size="10"
                      />{{ t('rootGroups.grantsCustom') }}
                    </RouterLink>
                  </li>
                </ul>
              </td>
              <td
                :data-label="t('rootGroups.kvUsed')"
                :data-testid="`kv-used-${g.id}`"
              >
                <span class="kv-used">
                  <span
                    class="mono usage-n"
                    :class="kvTone(g)"
                  >{{ g.kv.used }} / {{ g.kv.limit === -1 ? t('retention.unlimited') : g.kv.limit }}</span>
                  <span
                    v-if="g.kv.disabled"
                    class="badge compact tone-warning"
                    :title="t('rootGroups.kvDisabledHint')"
                    :data-testid="`kv-disabled-${g.id}`"
                  >{{
                    t('rootGroups.kvDisabled')
                  }}</span>
                </span>
              </td>
              <td
                class="mono end kv-busy"
                :class="{ muted: g.kv.busy_24h === 0 }"
                :data-label="t('rootGroups.kvBusy')"
                :data-testid="`kv-busy-${g.id}`"
              >
                {{
                  g.kv.busy_24h
                }}
              </td>
              <td :data-label="t('groupTerms.addedBy')">
                <template v-if="g.added_by">
                  {{ g.added_by.display_name || g.added_by.telegram_id }}
                  <small class="mono">{{ g.added_by.telegram_id }}</small>
                </template>
                <span
                  v-else
                  class="muted"
                >{{ t('common.unknown') }}</span>
                <small
                  class="mono joined"
                  :title="t('groupTerms.joinedAt')"
                >{{ dateTime(g.joined_at) }}</small>
              </td>
              <td class="end">
                <span class="rg-actions">
                  <NButton
                    size="small"
                    class="rg-subtle"
                    :data-testid="`edit-limits-${g.id}`"
                    @click="openLimits(g)"
                  >{{ t('rootGroups.editLimits') }}</NButton>
                </span>
              </td>
            </tr>
            <tr
              v-if="done && items.length === 0"
              class="placeholder"
              data-testid="empty"
            >
              <td colspan="8">
                {{ filtered ? t('rootGroups.noMatch') : t('rootGroups.empty') }}
                <NButton
                  v-if="filtered"
                  size="small"
                  class="rg-subtle empty-clear"
                  data-testid="empty-clear-filters"
                  @click="clearFilters"
                >
                  {{ t('rootGroups.clearFilters') }}
                </NButton>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div
        v-if="!done || items.length > 0"
        ref="sentinel"
        class="rg-more"
        data-testid="more"
      >
        <template v-if="loading">
          <NSpin size="small" />{{ t('common.loading') }}
        </template>
        <template v-else-if="done">
          {{ t('rootGroups.loaded', { n: items.length }) }} · {{ t('common.loadedAll') }}
        </template>
        <NButton
          v-else-if="errorStatus === null"
          size="small"
          class="rg-subtle"
          @click="list.loadMore()"
        >
          {{ t('common.loadMore') }}
        </NButton>
      </div>
    </section>
  </template>

  <!-- NModal 的焦点陷阱只把默认插槽里第一个 div 当作弹窗内容；根节点换成 form 等其他元素，里面的输入框一获得焦点就会被抢走 -->
  <NModal
    :show="limitsOpen"
    :auto-focus="false"
    :mask-closable="!savingLimits"
    @update:show="(v: boolean) => (limitsOpen = v)"
  >
    <div
      v-if="editing"
      class="limits-dialog"
      role="dialog"
      aria-modal="true"
      aria-labelledby="limits-title"
    >
      <form
        data-testid="limits-form"
        @submit.prevent="saveLimits"
      >
        <h2 id="limits-title">
          {{ t('rootGroups.limitsTitle') }}
        </h2>
        <p class="limits-target">
          {{ editing.title || t('groupTerms.untitled') }} <span class="mono muted">{{ editing.chat_id }}</span>
        </p>
        <div
          v-if="limitSummary"
          class="rg-notice tone-red"
          role="alert"
          data-testid="limits-error"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ limitSummary }}</span>
        </div>
        <fieldset
          v-for="f in LIMIT_FIELDS"
          :key="f.key"
          class="rg-fieldset rg-field limit-field"
        >
          <legend>
            {{ t(f.label) }}
            <span class="muted mono">{{ t('rootGroups.inUse', { n: editing[f.item]?.count ?? 0 }) }}</span>
          </legend>
          <SegControl
            :model-value="drafts[f.key].custom ? 'custom' : 'default'"
            :options="[
              { value: 'default', label: t('rootGroups.followDefault'), testid: `default-${f.key}` },
              { value: 'custom', label: t('rootGroups.setCustom'), testid: `custom-${f.key}` },
            ]"
            :aria-label="t(f.label)"
            size="small"
            @update:model-value="(v: string) => setCustom(f.key, v === 'custom')"
          />
          <span
            v-if="drafts[f.key].custom"
            class="limit-row"
          >
            <input
              v-model="drafts[f.key].value"
              class="rg-input mono"
              inputmode="numeric"
              autocomplete="off"
              :aria-label="t(f.label)"
              :aria-invalid="!!limitErrors[f.key]"
              :data-testid="`limit-${f.key}`"
            >
          </span>
          <span
            v-if="limitErrors[f.key]"
            class="error"
            :data-testid="`limit-error-${f.key}`"
          >{{ limitErrors[f.key] }}</span>
          <p
            v-else-if="drafts[f.key].custom && Number(drafts[f.key].value) < (editing[f.item]?.count ?? 0)"
            class="rg-fieldset-warn"
          >
            <AppIcon
              name="warn"
              :size="12"
            />{{ t('rootGroups.belowCount', { n: editing[f.item]?.count ?? 0 }) }}
          </p>
          <span
            v-else-if="!drafts[f.key].custom"
            class="hint"
          >{{ t('rootGroups.followDefaultHint') }}</span>
        </fieldset>
        <div class="rg-form-actions">
          <NButton
            class="rg-subtle"
            :disabled="savingLimits"
            @click="limitsOpen = false"
          >
            {{ t('common.cancel') }}
          </NButton>
          <NButton
            attr-type="submit"
            type="primary"
            :loading="savingLimits"
            data-testid="limits-save"
          >
            {{ t('rootGroups.saveLimits') }}
          </NButton>
        </div>
      </form>
    </div>
  </NModal>
</template>

<style scoped>
.row-title {
  display: block;
}
.row-title:hover {
  color: var(--accent);
}
.statuses {
  display: grid;
  justify-items: start;
  gap: 4px;
}
.joined {
  display: block;
}
.empty-clear {
  margin-left: 8px;
}
.purge {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: 4px;
  font-size: 10.5px;
  white-space: nowrap;
}
.purge .icon {
  flex: none;
}
.purge.at,
.purge.soon {
  color: var(--warning);
}
.purge.soon {
  font-weight: 600;
}
.purge.purged {
  color: var(--muted);
}
.service-bot {
  display: grid;
  justify-items: start;
  gap: 3px;
}
.service-bot small {
  white-space: nowrap;
}
.bot-name {
  color: var(--ink);
  font-size: 12px;
}
.not-granted {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--warning);
  font-size: 10.5px;
}
.usage {
  display: grid;
  gap: 3px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.usage li {
  display: flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
}
.grants-custom {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  text-decoration: none;
}
.grants-custom:hover {
  border-color: var(--tone);
}
.usage-name {
  min-width: 82px;
  color: var(--muted);
  font-size: 11px;
}
.usage-n {
  color: var(--ink);
  font-size: 12px;
}
.usage-n.tone-warning,
.usage-n.tone-red {
  color: var(--tone);
  font-weight: 650;
}
.kv-used {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
}
.kv-busy {
  color: var(--ink);
  font-size: 12px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.kv-busy.muted {
  color: var(--muted);
  font-weight: 400;
}
.limits-dialog {
  width: min(440px, calc(100vw - 30px));
  padding: 17px 19px 19px;
  border: 1px solid var(--edge-strong);
  border-radius: 11px;
  background: var(--surface);
  box-shadow: var(--shadow);
}
.limits-dialog > form {
  display: grid;
  gap: 14px;
}
.limits-dialog h2 {
  font-size: 18px;
}
.limits-target {
  margin-top: -8px;
  color: var(--soft);
  font-size: 12px;
}
.limits-dialog .rg-notice {
  margin: 0;
}
.limit-field {
  justify-items: start;
}
.limit-field legend .muted {
  font-weight: 400;
}
.limit-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}
.limit-row .rg-input {
  width: 100px;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
</style>
