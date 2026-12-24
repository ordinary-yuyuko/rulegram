<script setup lang="ts">
import { computed, nextTick, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter, type LocationQuery } from 'vue-router'
import { NButton, NSpin } from 'naive-ui'
import { listActionLogs } from '../api/gen/sdk.gen'
import type { ActionLogItem, ListActionLogsData } from '../api/gen/types.gen'
import { statusOf, unwrap } from '../api/result'
import { useGroup } from '../composables/useGroup'
import { dateTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import ExecBotLabel from '../components/ExecBotLabel.vue'
import ListPager from '../components/ListPager.vue'
import PageHead from '../components/PageHead.vue'

type Query = NonNullable<ListActionLogsData['query']>
type Action = NonNullable<Query['action']>
type Result = NonNullable<Query['result']>
type Filters = { action: '' | Action; result: '' | Result }

const ACTIONS: Action[] = [
  'delete_message',
  'kick',
  'ban',
  'mute',
  'send_message',
  'dm_admins',
  'approve_join_request',
  'decline_join_request',
  'delete_service_message',
  'delete_sent_message',
] satisfies Action[]
const RESULTS: Result[] = ['ok', 'failed', 'undelivered', 'rate_limited'] satisfies Result[]
const PAGE_SIZE = 50

const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const { group } = useGroup()

const groupId = computed(() => group.value.id)

function str(v: LocationQuery[string]): string {
  return typeof v === 'string' ? v : ''
}

function fromQuery(q: LocationQuery): Filters {
  const action = str(q.action)
  const result = str(q.result)
  return {
    action: (ACTIONS as string[]).includes(action) ? (action as Action) : '',
    result: (RESULTS as string[]).includes(result) ? (result as Result) : '',
  }
}

function pageOf(q: LocationQuery): number {
  const n = Number(str(q.page))
  return Number.isSafeInteger(n) && n > 1 ? n : 1
}

const filters = ref<Filters>(fromQuery(route.query))
const pageNo = ref(pageOf(route.query))
const items = shallowRef<ActionLogItem[]>([])
const total = ref(0)
const loading = ref(false)
const loaded = ref(false)
const error = shallowRef<unknown>(null)
const panel = ref<HTMLElement | null>(null)
const wrap = ref<HTMLElement | null>(null)
const expanded = ref<Set<number>>(new Set())

const errorStatus = computed(() => (error.value ? statusOf(error.value) : null))
const filtered = computed(() => filters.value.action !== '' || filters.value.result !== '')

let generation = 0

async function load() {
  const gen = ++generation
  const f = filters.value
  const page = pageNo.value
  loading.value = true
  try {
    const r = unwrap(
      await listActionLogs({
        path: { group_id: groupId.value },
        query: { page, limit: PAGE_SIZE, action: f.action || undefined, result: f.result || undefined },
      }),
    )
    if (gen !== generation) return
    const last = Math.max(1, Math.ceil(r.total / PAGE_SIZE))
    if (!r.items?.length && page > last) {
      pageNo.value = last
      return
    }
    items.value = r.items ?? []
    total.value = r.total
    expanded.value = new Set()
    error.value = null
    loaded.value = true
  } catch (err) {
    if (gen === generation) error.value = err
  } finally {
    if (gen === generation) loading.value = false
  }
}

function setFilter<K extends keyof Filters>(key: K, value: Filters[K]) {
  if (filters.value[key] === value) return
  filters.value = { ...filters.value, [key]: value }
  pageNo.value = 1
}

function clearFilters() {
  filters.value = { action: '', result: '' }
  pageNo.value = 1
}

async function turnPage(n: number) {
  pageNo.value = n
  await nextTick()
  panel.value?.scrollIntoView?.({ block: 'start', behavior: 'smooth' })
}

watch(
  [filters, pageNo],
  ([f, page]) => {
    const query: Record<string, string> = Object.fromEntries(Object.entries(f).filter(([, v]) => v !== ''))
    if (page > 1) query.page = String(page)
    void router.replace({ query })
    void load().then(() => wrap.value?.scrollTo?.({ top: 0 }))
  },
  { deep: true },
)

watch(groupId, () => void load(), { immediate: true })

function pick(prefix: string, key: string | null | undefined): string {
  if (!key) return ''
  return te(`${prefix}.${key}`) ? t(`${prefix}.${key}`) : key
}

function sourceText(r: ActionLogItem): string {
  if (r.source === 'group_setting') return `${t('actions.source.group_setting')} · ${pick('actions.serviceKind', r.service_kind)}`
  const parts = [r.blueprint_name || t('actionLogs.deletedBlueprint')]
  if (r.version !== null) parts.push(`v${r.version}`)
  if (r.node_name) parts.push(r.node_name)
  return parts.join(' · ')
}

function openRecord(r: ActionLogItem) {
  if (r.record_id === null) return
  void router.push(`/groups/${groupId.value}/records/${r.record_id}`)
}

function toggleRaw(id: number) {
  const next = new Set(expanded.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  expanded.value = next
}
</script>

<template>
  <PageHead index="04" :section="group.title || t('groupTerms.untitled')" :title="t('actionLogs.title')">
    {{ t('actionLogs.desc') }}
  </PageHead>

  <section v-if="errorStatus === 404 || errorStatus === 403" class="rg-state" data-testid="logs-not-found">
    <AppIcon name="search" :size="22" />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('group.notFoundDesc') }}</p>
  </section>

  <template v-else>
    <div v-if="errorStatus !== null" class="rg-notice tone-red" role="alert" data-testid="logs-load-error">
      <AppIcon name="warn" :size="16" />
      <span>{{ errorStatus === 503 ? t('common.unavailable') : t('actionLogs.loadFailed') }}</span>
      <NButton size="small" :loading="loading" @click="load">{{ t('common.retry') }}</NButton>
    </div>

    <section ref="panel" class="rg-panel rg-fill" :aria-busy="loading">
      <div class="log-filters" role="search" data-testid="filters">
        <label class="rg-field">
          <span class="label">{{ t('actionLogs.filterAction') }}</span>
          <select
            class="rg-input"
            :value="filters.action"
            data-testid="filter-action"
            @change="setFilter('action', ($event.target as HTMLSelectElement).value as Filters['action'])"
          >
            <option value="">{{ t('actionLogs.allActions') }}</option>
            <option v-for="a in ACTIONS" :key="a" :value="a">{{ t(`actions.action.${a}`) }}</option>
          </select>
        </label>
        <label class="rg-field">
          <span class="label">{{ t('actionLogs.filterResult') }}</span>
          <select
            class="rg-input"
            :value="filters.result"
            data-testid="filter-result"
            @change="setFilter('result', ($event.target as HTMLSelectElement).value as Filters['result'])"
          >
            <option value="">{{ t('actionLogs.allResults') }}</option>
            <option v-for="r in RESULTS" :key="r" :value="r">{{ t(`actions.result.${r}`) }}</option>
          </select>
        </label>
        <span class="log-actions">
          <NButton v-if="filtered" size="small" class="rg-subtle" data-testid="clear-filters" @click="clearFilters">
            <AppIcon name="cross" :size="12" />{{ t('actionLogs.clear') }}
          </NButton>
          <NButton size="small" class="rg-subtle" :loading="loading" data-testid="logs-refresh" @click="load">
            <AppIcon name="refresh" :size="13" />{{ t('actionLogs.refresh') }}
          </NButton>
        </span>
      </div>

      <div ref="wrap" class="rg-table-wrap">
        <table class="rg-table log-table">
          <thead>
            <tr>
              <th scope="col">{{ t('actionLogs.time') }}</th>
              <th scope="col">{{ t('actionLogs.source') }}</th>
              <th scope="col">{{ t('actionLogs.action') }}</th>
              <th scope="col">{{ t('execBot.title') }}</th>
              <th scope="col">{{ t('actionLogs.target') }}</th>
              <th scope="col">{{ t('actionLogs.result') }}</th>
              <th scope="col">{{ t('actionLogs.reason') }}</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="r in items" :key="r.id">
              <tr
                :class="{ 'log-clickable': r.record_id !== null }"
                :data-testid="`log-${r.id}`"
                :tabindex="r.record_id !== null ? 0 : undefined"
                :aria-label="r.record_id !== null ? t('actionLogs.openRecord', { id: r.record_id }) : undefined"
                @click="openRecord(r)"
                @keydown.enter="openRecord(r)"
              >
                <td class="lead mono log-time">{{ dateTime(r.created_at) }}</td>
                <td :data-label="t('actionLogs.source')" :data-testid="`source-${r.id}`">
                  <span class="log-source" :title="sourceText(r)">{{ sourceText(r) }}</span>
                </td>
                <td :data-label="t('actionLogs.action')" :data-testid="`action-${r.id}`">
                  {{ t(`actions.action.${r.action}`) }}
                  <small v-if="r.effective && r.effective !== r.action" class="muted">
                    · {{ t('actionLogs.effective', { action: pick('actions.action', r.effective) }) }}
                  </small>
                </td>
                <td :data-label="t('execBot.title')">
                  <ExecBotLabel :bot="r.bot" :testid="`bot-${r.id}`" />
                </td>
                <td :data-label="t('actionLogs.target')">
                  <template v-if="r.target">
                    {{ r.target.name }} <small class="mono muted">{{ r.target.id }}</small>
                  </template>
                  <span v-else class="muted">—</span>
                </td>
                <td :data-label="t('actionLogs.result')">
                  <span
                    class="badge compact"
                    :class="r.result === 'ok' ? 'tone-good' : r.result === 'failed' ? 'tone-red' : 'tone-warning'"
                    :data-testid="`result-${r.id}`"
                    >{{ t(`actions.result.${r.result}`) }}</span
                  >
                </td>
                <td :data-label="t('actionLogs.reason')">
                  <span v-if="r.reason" :data-testid="`reason-${r.id}`">{{ pick('failure.reason', r.reason) }}</span>
                  <span v-else class="muted">—</span>
                  <button
                    v-if="r.raw"
                    type="button"
                    class="rg-link log-raw-toggle"
                    :aria-expanded="expanded.has(r.id)"
                    :data-testid="`raw-toggle-${r.id}`"
                    @click.stop="toggleRaw(r.id)"
                    @keydown.enter.stop
                  >
                    {{ expanded.has(r.id) ? t('actionLogs.hideRaw') : t('actionLogs.showRaw') }}
                  </button>
                </td>
              </tr>
              <tr v-if="r.raw && expanded.has(r.id)" class="log-raw-row">
                <td colspan="7">
                  <pre class="mono log-raw" :data-testid="`raw-${r.id}`">{{ r.raw }}</pre>
                </td>
              </tr>
            </template>
            <tr v-if="loaded && items.length === 0" class="placeholder" data-testid="logs-empty">
              <td colspan="7">{{ filtered ? t('actionLogs.noMatch') : t('actionLogs.empty') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="!loaded && loading" class="rg-more"><NSpin size="small" />{{ t('common.loading') }}</div>
      <ListPager v-else-if="loaded" :page="pageNo" :total="total" :page-size="PAGE_SIZE" :disabled="loading" @update:page="turnPage" />
    </section>
  </template>
</template>

<style scoped>
.log-filters {
  display: flex;
  flex-wrap: wrap;
  align-items: end;
  gap: 11px 14px;
  padding: 12px 15px;
  border-bottom: 1px solid var(--edge);
}
.log-filters select.rg-input {
  min-width: 150px;
}
.log-actions {
  display: flex;
  gap: 6px;
  margin-left: auto;
}
.log-time {
  white-space: nowrap;
  font-size: 12px;
}
.log-source {
  display: block;
  max-width: 260px;
  overflow: hidden;
  color: var(--ink);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.log-clickable {
  cursor: pointer;
}
.log-clickable:hover {
  background: var(--surface-2);
}
.log-raw-toggle {
  display: block;
  margin-top: 3px;
  padding: 0;
  border: 0;
  background: none;
  font-size: 11px;
  cursor: pointer;
}
.log-raw {
  max-height: 320px;
  margin: 0;
  padding: 9px 10px;
  overflow: auto;
  border: 1px solid var(--edge);
  border-radius: 5px;
  background: var(--bg);
  color: var(--soft);
  font-size: 11px;
  line-height: 1.5;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
@media (max-width: 650px) {
  .log-filters {
    padding: 10px 9px;
  }
  .log-filters .rg-field,
  .log-filters select.rg-input {
    width: 100%;
    flex-basis: 100%;
  }
  .log-actions {
    margin-left: 0;
  }
  .log-source {
    max-width: 100%;
  }
}
</style>
