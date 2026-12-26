<script setup lang="ts">
import { computed, h, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { NButton, NSpin, useMessage } from 'naive-ui'
import { clearGroupKv, editGroupKv, getGroupKv, listGroupKvEntries } from '../api/gen/sdk.gen'
import type { GroupKvEntry, GroupKvStatus } from '../api/gen/types.gen'
import { statusOf, unwrap } from '../api/result'
import { useConfirm } from '../composables/useConfirm'
import { useGroup } from '../composables/useGroup'
import { queryInt, queryString, useQueryState } from '../composables/useQueryState'
import { dateTime, relativeTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import ListPager from '../components/ListPager.vue'
import PageHead from '../components/PageHead.vue'
import KVCreateDialog from '../components/kv/KVCreateDialog.vue'
import KVEntryDialog from '../components/kv/KVEntryDialog.vue'
import { kvFailure } from '../components/kv/kvErrors'

const PAGE_SIZE = 50
const DEBOUNCE_MS = 300

const { t, locale } = useI18n()
const { group } = useGroup()
const { confirm } = useConfirm()
const message = useMessage()

const groupId = computed(() => group.value.id)
const actions = computed(() => group.value.allowed_actions ?? [])
const canView = computed(() => actions.value.includes('group.kv.view'))
const canManage = computed(() => canView.value && actions.value.includes('group.kv.manage'))

const { values: q, set } = useQueryState({ prefix: queryString(), page: queryInt(1, 1) })
const prefix = computed(() => q.prefix)
const prefixInput = ref(q.prefix)
const items = shallowRef<GroupKvEntry[]>([])
const total = ref(0)
const status = shallowRef<GroupKvStatus | null>(null)
const loading = ref(false)
const loaded = ref(false)
const error = shallowRef<unknown>(null)
const statusError = shallowRef<unknown>(null)
const actionError = ref<string | null>(null)
const entryError = ref<string | null>(null)
const busy = ref(false)
const selected = ref<string | null>(null)
const creating = ref(false)
const panel = ref<HTMLElement | null>(null)
const wrap = ref<HTMLElement | null>(null)

const errorStatus = computed(() => (error.value ? statusOf(error.value) : null))
const hidden = (s: number | null) => s === 403 || s === 404
const notFound = computed(() => !canView.value || hidden(errorStatus.value) || hidden(statusError.value ? statusOf(statusError.value) : null))

const usageText = computed(() => {
  const s = status.value
  if (!s) return ''
  return s.limit < 0 ? t('groupKV.usageUnlimited', { used: s.used }) : t('groupKV.usage', { used: s.used, limit: s.limit })
})

interface Section {
  label: string | null
  rows: GroupKvEntry[]
}

const sections = computed<Section[]>(() => {
  const named = new Map<string, GroupKvEntry[]>()
  const rest: GroupKvEntry[] = []
  for (const e of items.value) {
    const i = e.name.indexOf(':')
    if (i <= 0) {
      rest.push(e)
      continue
    }
    const label = e.name.slice(0, i)
    const rows = named.get(label)
    if (rows) rows.push(e)
    else named.set(label, [e])
  }
  const out: Section[] = [...named].map(([label, rows]) => ({ label, rows }))
  if (rest.length) out.push({ label: null, rows: rest })
  return out
})

let generation = 0
let alive = true
let debounce: ReturnType<typeof setTimeout> | undefined

async function loadStatus() {
  if (!alive || !canView.value) return
  try {
    const s = unwrap(await getGroupKv({ path: { group_id: groupId.value } }))
    if (!alive) return
    status.value = s
    statusError.value = null
  } catch (err) {
    if (alive) statusError.value = err
  }
}

async function load() {
  if (!alive || !canView.value) return
  const gen = ++generation
  const page = q.page
  loading.value = true
  try {
    const r = unwrap(await listGroupKvEntries({ path: { group_id: groupId.value }, query: { prefix: prefix.value, page, limit: PAGE_SIZE } }))
    if (gen !== generation || !alive) return
    const last = Math.max(1, Math.ceil(r.total / PAGE_SIZE))
    if (!r.items?.length && page > last) {
      set({ page: last })
      return
    }
    items.value = r.items ?? []
    total.value = r.total
    error.value = null
    loaded.value = true
  } catch (err) {
    if (gen !== generation || !alive) return
    error.value = err
    items.value = []
    total.value = 0
    loaded.value = false
  } finally {
    if (gen === generation && alive) loading.value = false
  }
}

function retry() {
  void load()
  if (!status.value) void loadStatus()
}

function refresh() {
  void loadStatus()
  void load()
}

watch(prefixInput, (v) => {
  clearTimeout(debounce)
  debounce = setTimeout(() => {
    if (v === q.prefix) return
    set({ prefix: v, page: 1 })
  }, DEBOUNCE_MS)
})

watch(
  () => q.prefix,
  (v) => {
    if (prefixInput.value !== v) prefixInput.value = v
  },
)

watch(
  () => [q.prefix, q.page],
  () => void load().then(() => wrap.value?.scrollTo?.({ top: 0 })),
)

watch(
  groupId,
  () => {
    void loadStatus()
    void load()
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  alive = false
  generation++
  clearTimeout(debounce)
})

async function turnPage(n: number) {
  set({ page: n })
  await nextTick()
  panel.value?.scrollIntoView?.({ block: 'start', behavior: 'smooth' })
}

function expiryText(iso: string | null): string {
  return iso === null ? t('groupKV.never') : relativeTime(iso, locale.value)
}

async function refreshAfterChange(next: GroupKvStatus | undefined) {
  if (next) status.value = next
  await load()
}

async function remove(name: string) {
  const inDialog = selected.value === name
  actionError.value = null
  entryError.value = null
  busy.value = true
  try {
    const r = unwrap(await editGroupKv({ path: { group_id: groupId.value }, body: { op: 'delete', name } }))
    message.success(t('groupKV.deleted'))
    if (selected.value === name) selected.value = null
    await refreshAfterChange(r.status)
  } catch (err) {
    const text = kvFailure(t, err, t('groupKV.deleteFailed'))
    if (inDialog && selected.value === name) entryError.value = text
    else actionError.value = text
  } finally {
    busy.value = false
  }
}

function closeEntry() {
  selected.value = null
  entryError.value = null
}

function askDelete(name: string) {
  return confirm({
    tone: 'danger',
    title: t('groupKV.deleteTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('groupKV.deleteConfirm')),
        h('p', { class: 'dialog-warn' }, t('groupKV.deleteIrreversible')),
        h('div', { class: 'dialog-target mono' }, name),
      ]),
    positiveText: t('groupKV.delete'),
    action: () => remove(name),
  })
}

async function clearAll() {
  actionError.value = null
  busy.value = true
  try {
    const r = unwrap(await clearGroupKv({ path: { group_id: groupId.value }, body: {} }))
    message.success(t('groupKV.cleared', { n: r.deleted_items }))
    selected.value = null
    await refreshAfterChange(r.status)
  } catch (err) {
    actionError.value = kvFailure(t, err, t('groupKV.clearFailed'))
  } finally {
    busy.value = false
  }
}

function askClear() {
  return confirm({
    tone: 'danger',
    title: t('groupKV.clearTitle'),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('groupKV.clearConfirm', { n: status.value?.used ?? 0 })),
        h('p', { class: 'dialog-warn' }, t('groupKV.deleteIrreversible')),
      ]),
    positiveText: t('groupKV.clear'),
    action: () => clearAll(),
  })
}
</script>

<template>
  <PageHead
    index="04"
    :section="group.title || t('groupTerms.untitled')"
    :title="t('groupKV.title')"
  >
    {{ t('groupKV.desc') }}
    <template
      v-if="canManage && !notFound"
      #actions
    >
      <NButton
        type="primary"
        size="small"
        data-testid="kv-create"
        @click="creating = true"
      >
        <AppIcon
          name="plus"
          :size="13"
        />{{ t('groupKV.create') }}
      </NButton>
    </template>
  </PageHead>

  <section
    v-if="notFound"
    class="rg-state"
    data-testid="kv-not-found"
  >
    <AppIcon
      name="search"
      :size="22"
    />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('records.noAccessDesc') }}</p>
    <RouterLink
      :to="`/groups/${groupId}`"
      class="rg-link"
    >{{ t('records.backToGroupHome') }}<AppIcon
      name="arrow"
      :size="13"
    /></RouterLink>
  </section>

  <template v-else>
    <div
      v-if="errorStatus !== null"
      class="rg-notice tone-red"
      role="alert"
      data-testid="kv-load-error"
    >
      <AppIcon
        name="warn"
        :size="16"
      />
      <span>{{ errorStatus === 429 || errorStatus === 503 ? kvFailure(t, error, '') : t('groupKV.loadFailed') }}</span>
      <NButton
        size="small"
        :loading="loading"
        @click="retry"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>
    <div
      v-if="status?.full"
      class="rg-notice tone-warning"
      data-testid="kv-full"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ t('groupKV.full') }}</span>
    </div>
    <div
      v-if="status?.disabled"
      class="rg-notice tone-warning"
      data-testid="kv-disabled"
    >
      <AppIcon
        name="lock"
        :size="16"
      /><span>{{ t('groupKV.disabled') }}</span>
    </div>

    <section
      ref="panel"
      class="rg-panel rg-fill"
      :aria-busy="loading"
    >
      <div class="kv-top">
        <p
          v-if="status"
          class="kv-usage"
          :class="{ 'tone-warning': status.full }"
          data-testid="kv-usage"
        >
          {{ usageText }}
        </p>
        <span
          v-if="canManage"
          class="rg-actions kv-top-actions"
        >
          <NButton
            size="small"
            class="rg-danger"
            :disabled="busy || !status"
            data-testid="kv-clear"
            @click="askClear().catch(() => undefined)"
          >
            <AppIcon
              name="trash"
              :size="13"
            />{{ t('groupKV.clear') }}
          </NButton>
        </span>
      </div>

      <details
        class="kv-notes"
        data-testid="kv-notes"
      >
        <summary>
          <AppIcon
            name="chevron"
            :size="11"
            class="kv-notes-chevron"
          /><AppIcon
            name="key"
            :size="12"
          />{{ t('groupKV.notes.title') }}
        </summary>
        <ul>
          <li>{{ t('groupKV.notes.keyNames') }}</li>
          <li>{{ t('groupKV.notes.shared') }}</li>
          <li>{{ t('groupKV.notes.atomic') }}</li>
        </ul>
      </details>

      <div class="kv-filter">
        <label class="rg-search kv-search">
          <AppIcon
            name="search"
            :size="14"
          />
          <input
            v-model="prefixInput"
            class="mono"
            type="search"
            autocomplete="off"
            spellcheck="false"
            :aria-label="t('groupKV.prefix')"
            :placeholder="t('groupKV.prefixPlaceholder')"
            data-testid="kv-prefix"
          >
        </label>
        <NButton
          size="small"
          class="rg-subtle"
          :loading="loading"
          data-testid="kv-refresh"
          @click="refresh"
        >
          <AppIcon
            name="refresh"
            :size="13"
          />{{ t('groupKV.refresh') }}
        </NButton>
      </div>

      <div
        v-if="actionError"
        class="rg-notice tone-red"
        role="alert"
        data-testid="kv-action-error"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ actionError }}</span>
        <NButton
          size="tiny"
          quaternary
          :aria-label="t('common.close')"
          @click="actionError = null"
        >
          <AppIcon
            name="cross"
            :size="12"
          />
        </NButton>
      </div>

      <div
        ref="wrap"
        class="rg-table-wrap kv-wrap"
      >
        <table class="rg-table kv-table">
          <thead>
            <tr>
              <th scope="col">
                {{ t('groupKV.name') }}
              </th>
              <th scope="col">
                {{ t('groupKV.type') }}
              </th>
              <th
                scope="col"
                class="end"
              >
                {{ t('groupKV.items') }}
              </th>
              <th scope="col">
                {{ t('groupKV.expiry') }}
              </th>
              <th
                v-if="canManage"
                scope="col"
                class="end"
              >
                {{ t('groupKV.actions') }}
              </th>
            </tr>
          </thead>
          <tbody
            v-for="s in sections"
            :key="s.label ?? ''"
            class="kv-section"
          >
            <tr class="kv-group-row">
              <th
                :colspan="canManage ? 5 : 4"
                scope="colgroup"
                :class="{ mono: s.label !== null }"
                data-testid="kv-group"
              >
                {{ s.label ?? t('groupKV.other') }}
              </th>
            </tr>
            <tr
              v-for="e in s.rows"
              :key="e.name"
              :data-testid="`kv-row-${e.name}`"
            >
              <td class="lead">
                <button
                  type="button"
                  class="kv-open mono"
                  :title="e.name"
                  :aria-label="t('groupKV.open', { name: e.name })"
                  :data-testid="`kv-open-${e.name}`"
                  @click="selected = e.name"
                >
                  {{ e.name }}
                </button>
              </td>
              <td :data-label="t('groupKV.type')">
                <span class="badge compact">{{ t(`groupKV.types.${e.type}`) }}</span>
              </td>
              <td
                class="end mono"
                :data-label="t('groupKV.items')"
                data-testid="kv-items"
              >
                {{ e.items }}
              </td>
              <td
                :data-label="t('groupKV.expiry')"
                class="kv-nowrap"
              >
                <span
                  :class="e.expires_at === null ? 'muted' : 'mono'"
                  :title="e.expires_at ? dateTime(e.expires_at) : undefined"
                  data-testid="kv-expiry"
                >{{ expiryText(e.expires_at) }}</span>
              </td>
              <td
                v-if="canManage"
                class="end"
              >
                <span class="rg-actions">
                  <NButton
                    size="small"
                    class="rg-danger"
                    :disabled="busy"
                    :data-testid="`kv-delete-${e.name}`"
                    @click="askDelete(e.name).catch(() => undefined)"
                  >
                    <AppIcon
                      name="trash"
                      :size="13"
                    />{{ t('groupKV.delete') }}
                  </NButton>
                </span>
              </td>
            </tr>
          </tbody>
          <tbody v-if="loaded && items.length === 0">
            <tr
              class="placeholder"
              data-testid="kv-empty"
            >
              <td :colspan="canManage ? 5 : 4">
                <template v-if="prefix">
                  <strong class="kv-empty">{{ t('groupKV.emptyPrefix', { prefix }) }}</strong>
                </template>
                <template v-else>
                  <strong class="kv-empty">{{ t('groupKV.empty') }}</strong>
                  <span>{{ t('groupKV.emptyHint') }}</span>
                </template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div
        v-if="!loaded && loading"
        class="rg-more"
      >
        <NSpin size="small" />{{ t('common.loading') }}
      </div>
      <ListPager
        v-else-if="loaded"
        :page="q.page"
        :total="total"
        :page-size="PAGE_SIZE"
        :disabled="loading"
        @update:page="turnPage"
      />
    </section>

    <KVEntryDialog
      :group-id="groupId"
      :name="selected"
      :can-manage="canManage"
      :delete-error="entryError"
      :deleting="busy"
      @close="closeEntry"
      @delete="(name) => askDelete(name).catch(() => undefined)"
      @changed="refreshAfterChange"
    />
    <KVCreateDialog
      v-if="canManage"
      :open="creating"
      :group-id="groupId"
      @close="creating = false"
      @created="refreshAfterChange"
    />
  </template>
</template>

<style scoped>
.kv-top {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 9px 20px;
  min-height: 51px;
  padding: 10px 15px;
  border-bottom: 1px solid var(--edge);
}
.kv-usage {
  color: var(--ink);
  font: 600 13px var(--mono);
  font-variant-numeric: tabular-nums;
}
.kv-usage.tone-warning {
  color: var(--warning);
}
.kv-top-actions {
  margin-left: auto;
}
.kv-notes {
  padding: 8px 15px;
  border-bottom: 1px solid var(--edge);
  background: var(--surface-2);
  color: var(--muted);
  font-size: 11px;
}
.kv-notes summary {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  font-weight: 550;
}
.kv-notes summary:hover {
  color: var(--soft);
}
.kv-notes summary::-webkit-details-marker {
  display: none;
}
.kv-notes summary {
  list-style: none;
}
.kv-notes-chevron {
  transition: transform 0.15s;
}
.kv-notes[open] .kv-notes-chevron {
  transform: rotate(90deg);
}
@media (prefers-reduced-motion: reduce) {
  .kv-notes-chevron {
    transition: none;
  }
}
.kv-notes ul {
  display: grid;
  gap: 3px;
  margin: 7px 0 2px;
  padding-left: 18px;
  color: var(--soft);
  font-size: 11.5px;
}
.kv-filter {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 9px 12px;
  padding: 12px 15px;
  border-bottom: 1px solid var(--edge);
}
.kv-search {
  width: min(100%, 390px);
}
.kv-group-row th {
  padding-top: 11px;
  padding-bottom: 5px;
  background: var(--surface);
  color: var(--muted);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.04em;
  text-align: left;
}
.kv-section + .kv-section .kv-group-row th {
  border-top: 1px solid var(--edge);
}
.kv-open {
  display: block;
  max-width: 420px;
  padding: 0;
  overflow: hidden;
  border: 0;
  background: none;
  color: var(--ink);
  font-size: 12px;
  font-weight: 550;
  text-align: left;
  text-overflow: ellipsis;
  white-space: nowrap;
  cursor: pointer;
}
.kv-open:hover {
  color: var(--accent);
  text-decoration: underline;
  text-underline-offset: 3px;
}
.kv-open:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 3px;
  border-radius: 2px;
}
.kv-nowrap {
  white-space: nowrap;
}
.kv-empty {
  display: block;
  margin-bottom: 3px;
  color: var(--ink);
  font-weight: 550;
}
@media (max-width: 650px) {
  .kv-top,
  .kv-filter,
  .kv-notes {
    padding-inline: 9px;
  }
  .kv-group-row {
    display: block;
    padding: 0;
    border-bottom: 0;
  }
  .kv-group-row th {
    display: block;
    padding: 11px 9px 5px;
    border-top: 0;
  }
  .kv-section + .kv-section .kv-group-row th {
    border-top: 1px solid var(--edge);
  }
  .kv-open {
    max-width: 100%;
    white-space: normal;
    overflow-wrap: anywhere;
  }
}
</style>
