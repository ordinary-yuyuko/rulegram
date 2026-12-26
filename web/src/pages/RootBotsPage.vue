<script setup lang="ts">
import { computed, h, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { NButton, NDrawer, NDrawerContent, NSpin, useMessage } from 'naive-ui'
import { getBotLeader, getBotRegistrant, getBotSettings, listUserBots, setBotRegistrant, setUserBotDisabled } from '../api/gen/sdk.gen'
import type { BotLeaderOutputBody, BotOwnerBody, BotRegistrantBody, RootUserBotItem } from '../api/gen/types.gen'
import { HttpError, statusOf, unwrap } from '../api/result'
import { useConfirm } from '../composables/useConfirm'
import { queryInt, queryString, useQueryState } from '../composables/useQueryState'
import { dateTime, relativeTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import ListPager from '../components/ListPager.vue'
import PageHead from '../components/PageHead.vue'
import SegControl from '../components/SegControl.vue'

type State = RootUserBotItem['state']
type StateFilter = '' | State

const STATES: State[] = ['ok', 'token_invalid', 'occupied', 'disabled']
const STATE_TONE: Record<State, string> = { ok: 'tone-good', token_invalid: 'tone-red', occupied: 'tone-warning', disabled: 'tone-red' }
const PAGE_SIZE = 50
const SEARCH_DELAY_MS = 300
const SHOWN_GROUPS = 2
const LIMIT_RANGE = { min: 0, max: 100 }

const { t, locale } = useI18n()
const { confirm } = useConfirm()
const message = useMessage()

const leader = shallowRef<BotLeaderOutputBody | null>(null)
const leaderFailed = ref(false)

const { values: filters, set: setFilters } = useQueryState({
  q: queryString(),
  state: { ...queryString(), parse: (raw) => { const v = queryString().parse(raw); return (STATES as string[]).includes(v) ? v : '' } },
  page: queryInt(1),
})
const query = ref(filters.q)
const applied = computed(() => filters.q)
const state = computed(() => filters.state as StateFilter)
const pageNo = computed(() => filters.page)
const actionError = ref<string | null>(null)
const expanded = ref(new Set<number>())
const items = shallowRef<RootUserBotItem[]>([])
const total = ref(0)
const limitTotal = ref(0)
const loading = ref(false)
const loaded = ref(false)
const error = shallowRef<unknown>(null)
const busy = ref<number | null>(null)
const panel = ref<HTMLElement | null>(null)

const errorStatus = computed(() => (error.value ? statusOf(error.value) : null))
const notFound = computed(() => errorStatus.value === 404)
const filtered = computed(() => applied.value !== '' || state.value !== '')

const drawerOpen = ref(false)
const owner = shallowRef<BotOwnerBody | null>(null)
const registrant = shallowRef<BotRegistrantBody | null>(null)
const regLoading = ref(false)
const regFailed = ref(false)
const regSaving = ref(false)
const regError = ref<string | null>(null)
const limitError = ref<string | null>(null)
const draftBanned = ref(false)
const draftCustom = ref(false)
const draftLimit = ref('')
const defaultLimit = ref<number | null>(null)

let generation = 0
let regGeneration = 0
let searchTimer: ReturnType<typeof setTimeout> | undefined

function ago(iso: string) {
  return relativeTime(iso, locale.value)
}

function botName(b: { username: string; bot_id: number }) {
  return b.username ? `@${b.username}` : String(b.bot_id)
}

function ownerName(o: { display_name: string | null; telegram_id: number }) {
   
  return o.display_name || String(o.telegram_id)
}

async function loadLeader() {
  try {
    leader.value = unwrap(await getBotLeader())
    leaderFailed.value = false
  } catch {
    leaderFailed.value = true
  }
}

async function load() {
  const gen = ++generation
  const page = pageNo.value
  loading.value = true
  try {
    const r = unwrap(await listUserBots({ query: { page, limit: PAGE_SIZE, q: applied.value || undefined, state: state.value || undefined } }))
    if (gen !== generation) return
    const last = Math.max(1, Math.ceil(r.total / PAGE_SIZE))
    if (!r.items?.length && page > last) {
      setFilters({ page: last })
      return
    }
    items.value = r.items ?? []
    total.value = r.total
    limitTotal.value = r.limit_total
    error.value = null
    loaded.value = true
  } catch (err) {
    if (gen === generation) error.value = err
  } finally {
    if (gen === generation) loading.value = false
  }
}

function refresh() {
  void load()
  void loadLeader()
}

function applySearch() {
  clearTimeout(searchTimer)
  const q = query.value.trim()
  if (q !== applied.value) setFilters({ q, page: 1 })
}

function setState(s: StateFilter) {
  if (s !== state.value) setFilters({ state: s, page: 1 })
}

function clearFilters() {
  clearTimeout(searchTimer)
  query.value = ''
  setFilters({ q: '', state: '', page: 1 })
}

function toggleGroups(id: number) {
  const next = new Set(expanded.value)
  if (!next.delete(id)) next.add(id)
  expanded.value = next
}

async function turnPage(n: number) {
  setFilters({ page: n })
  await nextTick()
  panel.value?.scrollIntoView?.({ block: 'start', behavior: 'smooth' })
}

watch(query, (v) => {
  clearTimeout(searchTimer)
  if (v.trim() === applied.value) return
  searchTimer = setTimeout(applySearch, SEARCH_DELAY_MS)
})
watch(applied, (q) => {
  if (query.value.trim() !== q) query.value = q
})
watch([applied, state, pageNo], () => void load())

function askDisable(b: RootUserBotItem) {
  const groups = b.groups ?? []
  void confirm({
    tone: 'warning',
    title: t('rootBots.disableTitle', { name: botName(b) }),
    content: () =>
      h('div', { class: 'dialog-body' }, [
        h('p', t('rootBots.disableConfirm')),
        groups.length
          ? h('div', { class: 'dialog-target' }, [h('p', t('rootBots.disableGroups')), h('ul', groups.map((g) => h('li', g.title || t('groupTerms.untitled'))))])
          : h('p', { class: 'muted' }, t('rootBots.disableNoGroups')),
      ]),
    positiveText: t('rootBots.disable'),
    action: () => toggle(b, true),
  })
}

async function toggle(b: RootUserBotItem, disabled: boolean) {
  busy.value = b.bot_id
  actionError.value = null
  try {
    unwrap(await setUserBotDisabled({ path: { bot_id: b.bot_id }, body: { disabled } }))
    message.success(t(disabled ? 'rootBots.disabled' : 'rootBots.enabled', { name: botName(b) }))
    await load()
  } catch (err) {
    actionError.value = statusOf(err) === 503 ? t('common.unavailable') : t('rootBots.toggleFailed')
  } finally {
    busy.value = null
  }
}

const limitValue = computed(() => {
  if (!draftCustom.value) return null
  const v = draftLimit.value.trim()
  return /^\d+$/.test(v) ? Number(v) : NaN
})

const regDirty = computed(() => {
  const r = registrant.value
  if (!r) return false
  const next = limitValue.value
  return draftBanned.value !== r.banned || draftCustom.value !== (r.bot_limit !== null) || (next !== null && next !== r.bot_limit)
})

function showRegistrant(r: BotRegistrantBody) {
  registrant.value = r
  draftBanned.value = r.banned
  draftCustom.value = r.bot_limit !== null
  draftLimit.value = r.bot_limit === null ? '' : String(r.bot_limit)
}

async function loadRegistrant() {
  const o = owner.value
  if (!o) return
  const gen = ++regGeneration
  regLoading.value = true
  try {
    const r = unwrap(await getBotRegistrant({ path: { tg_id: o.telegram_id } }))
    if (gen !== regGeneration) return
    showRegistrant(r)
    regFailed.value = false
  } catch {
    if (gen === regGeneration) regFailed.value = true
  } finally {
    if (gen === regGeneration) regLoading.value = false
  }
}

async function loadDefaultLimit() {
  if (defaultLimit.value !== null) return
  try {
    defaultLimit.value = unwrap(await getBotSettings()).per_user_limit
  } catch {
    defaultLimit.value = null
  }
}

function openRegistrant(o: BotOwnerBody) {
  owner.value = o
  registrant.value = null
  regError.value = null
  limitError.value = null
  regFailed.value = false
  drawerOpen.value = true
  void loadRegistrant()
  void loadDefaultLimit()
}

function askSaveRegistrant() {
  const r = registrant.value
  if (!r || regSaving.value) return
  regError.value = null
  limitError.value = null
  const limit = limitValue.value
  if (limit !== null && !(Number.isInteger(limit) && limit >= LIMIT_RANGE.min && limit <= LIMIT_RANGE.max)) {
    limitError.value = t('rootBots.drawer.limitRange')
    return
  }
  const body = { banned: draftBanned.value, bot_limit: limit }
  if (!body.banned || r.banned) return void saveRegistrant(body)
  void confirm({
    tone: 'warning',
    title: t('rootBots.drawer.banTitle'),
    content: t('rootBots.drawer.banConfirm', { name: ownerName(r), n: r.bots?.length ?? 0 }),
    positiveText: t('rootBots.drawer.banRun'),
    action: () => saveRegistrant(body),
  })
}

let askingClose = false

async function setDrawer(open: boolean) {
  if (open || !regDirty.value) {
    drawerOpen.value = open
    return
  }
  if (askingClose || regSaving.value) return
  askingClose = true
  try {
    await confirm({
      tone: 'warning',
      title: t('common.discardTitle'),
      content: t('common.discardBody'),
      positiveText: t('common.discard'),
      negativeText: t('common.keepEditing'),
      action: () => {
        drawerOpen.value = false
        return Promise.resolve()
      },
    })
  } finally {
    askingClose = false
  }
}

async function saveRegistrant(body: { banned: boolean; bot_limit: number | null }) {
  const r = registrant.value
  if (!r) return
  regSaving.value = true
  try {
    showRegistrant(unwrap(await setBotRegistrant({ path: { tg_id: r.telegram_id }, body })))
    message.success(t('rootBots.drawer.saved'))
    void load()
  } catch (err) {
    if (err instanceof HttpError && err.status === 409 && err.reason === 'no_account') limitError.value = t('rootBots.drawer.noAccount')
    else if (err instanceof HttpError && err.status === 422) limitError.value = t('rootBots.drawer.limitRange')
    else regError.value = statusOf(err) === 503 ? t('common.unavailable') : t('rootBots.drawer.saveFailed')
  } finally {
    regSaving.value = false
  }
}

function setCustom(custom: boolean) {
  draftCustom.value = custom
  limitError.value = null
  if (custom) void nextTick(() => document.querySelector<HTMLInputElement>('[data-testid="reg-limit"]')?.focus())
}

onMounted(() => {
  void load()
  void loadLeader()
})
onBeforeUnmount(() => { clearTimeout(searchTimer); })
</script>

<template>
  <PageHead
    index="10"
    :section="t('nav.root')"
    :title="t('nav.rootBots')"
  >
    {{ t('rootBots.desc') }}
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
      class="leader"
      :class="{ off: leader && !leader.held, failed: leaderFailed }"
      role="status"
      data-testid="leader"
    >
      <span class="leader-label">{{ t('rootBots.leader.label') }}</span>
      <template v-if="leaderFailed">
        <AppIcon
          name="warn"
          :size="12"
        /><span class="leader-note">{{ t('rootBots.leader.failed') }}</span>
      </template>
      <template v-else-if="leader && leader.held">
        <i
          class="leader-dot"
          aria-hidden="true"
        />
        <span
          class="leader-host mono"
          :title="t('rootBots.leader.host')"
          data-testid="leader-host"
        >{{ leader.host }}</span>
        <span
          class="leader-id mono"
          :title="t('rootBots.leader.id')"
        >{{ leader.id }}</span>
        <time
          v-if="leader.since"
          class="leader-since"
          :datetime="leader.since"
          :title="dateTime(leader.since)"
        >{{ t('rootBots.leader.since', { time: ago(leader.since) }) }}</time>
      </template>
      <template v-else-if="leader">
        <AppIcon
          name="warn"
          :size="12"
        /><span
          class="leader-note"
          data-testid="leader-none"
        >{{ t('rootBots.leader.none') }}</span>
      </template>
      <NSpin
        v-else
        size="small"
      />
    </div>

    <div
      v-if="actionError"
      class="rg-notice tone-red"
      role="alert"
      data-testid="action-error"
    >
      <AppIcon
        name="warn"
        :size="16"
      />
      <span>{{ actionError }}</span>
    </div>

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
      <span>{{ errorStatus === 503 ? t('common.unavailable') : t('rootBots.loadFailed') }}</span>
      <NButton
        size="small"
        :loading="loading"
        @click="load"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>

    <section
      ref="panel"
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
            :aria-label="t('rootBots.search')"
            :placeholder="t('rootBots.search')"
            data-testid="search"
            @keydown.enter="applySearch"
          >
        </label>
        <div class="rg-panel-tools">
          <div
            class="rg-seg"
            role="group"
            :aria-label="t('rootBots.stateFilter')"
          >
            <span aria-hidden="true">{{ t('rootBots.stateFilter') }}</span>
            <button
              type="button"
              :aria-pressed="state === ''"
              data-testid="state-all"
              @click="setState('')"
            >
              {{ t('rootBots.state.all') }}
            </button>
            <button
              v-for="s in STATES"
              :key="s"
              type="button"
              :aria-pressed="state === s"
              :data-testid="`state-${s}`"
              @click="setState(s)"
            >
              {{ t(`rootBots.state.${s}`) }}
            </button>
          </div>
          <NButton
            v-if="filtered"
            size="small"
            class="rg-subtle"
            data-testid="clear-filters"
            @click="clearFilters"
          >
            <AppIcon
              name="cross"
              :size="12"
            />{{ t('rootBots.clearFilters') }}
          </NButton>
          <NButton
            size="small"
            class="rg-subtle"
            :loading="loading"
            data-testid="refresh"
            @click="refresh"
          >
            <AppIcon
              name="refresh"
              :size="13"
            />{{ t('rootBots.refresh') }}
          </NButton>
        </div>
      </div>
      <div
        v-if="loaded && !filtered"
        class="used"
        :class="{ full: limitTotal > 0 && total >= limitTotal }"
        data-testid="used"
      >
        <AppIcon
          name="stack"
          :size="12"
        />{{ t('rootBots.used', { n: total, limit: limitTotal }) }}
      </div>

      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">
                {{ t('rootBots.col.bot') }}
              </th>
              <th scope="col">
                {{ t('rootBots.col.registrant') }}
              </th>
              <th scope="col">
                {{ t('rootBots.col.groups') }}
              </th>
              <th scope="col">
                {{ t('rootBots.col.state') }}
              </th>
              <th scope="col">
                {{ t('rootBots.col.lastUpdate') }}
              </th>
              <th
                scope="col"
                class="end"
              >
                {{ t('rootBots.col.actions') }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="b in items"
              :key="b.bot_id"
              :data-testid="`bot-${b.bot_id}`"
            >
              <td class="lead">
                <span class="bot-name mono">{{ botName(b) }}</span>
                <small>{{ b.name }} · <span class="mono">{{ b.bot_id }}</span></small>
                <small
                  class="mono"
                  :title="dateTime(b.registered_at)"
                >{{ t('rootBots.registeredAt', { time: dateTime(b.registered_at) }) }}</small>
              </td>
              <td :data-label="t('rootBots.col.registrant')">
                <button
                  type="button"
                  class="reg-open"
                  :aria-label="t('rootBots.openRegistrant', { name: ownerName(b.owner) })"
                  :data-testid="`registrant-${b.bot_id}`"
                  @click="openRegistrant(b.owner)"
                >
                  <AppIcon
                    name="user"
                    :size="12"
                  /><span>{{ ownerName(b.owner) }}</span>
                </button>
                <small class="mono">{{ b.owner.telegram_id }}</small>
              </td>
              <td
                :data-label="t('rootBots.col.groups')"
                :data-testid="`groups-${b.bot_id}`"
              >
                <ul
                  v-if="b.groups?.length"
                  class="groups"
                >
                  <li
                    v-for="g in expanded.has(b.bot_id) ? b.groups : b.groups.slice(0, SHOWN_GROUPS)"
                    :key="g.group_id"
                  >
                    <RouterLink
                      :to="`/groups/${g.group_id}`"
                      class="group-link"
                    >{{ g.title || t('groupTerms.untitled') }}</RouterLink>
                  </li>
                  <li v-if="b.groups.length > SHOWN_GROUPS">
                    <button
                      type="button"
                      class="more"
                      :aria-expanded="expanded.has(b.bot_id)"
                      :data-testid="`more-groups-${b.bot_id}`"
                      @click="toggleGroups(b.bot_id)"
                    >
                      {{ expanded.has(b.bot_id) ? t('rootBots.fewerGroups') : t('rootBots.moreGroups', { n: b.groups.length - SHOWN_GROUPS }) }}
                    </button>
                  </li>
                </ul>
                <template v-else>
                  <span class="muted">{{ t('rootBots.noGroups') }}</span>
                  <small
                    v-if="b.idle_since"
                    :title="dateTime(b.idle_since)"
                  >{{ t('rootBots.idleSince', { time: ago(b.idle_since) }) }}</small>
                </template>
              </td>
              <td :data-label="t('rootBots.col.state')">
                <span
                  class="badge compact state"
                  :class="STATE_TONE[b.state]"
                  :data-testid="`state-badge-${b.bot_id}`"
                >
                  <AppIcon
                    v-if="b.state === 'disabled'"
                    name="stop"
                    :size="10"
                  />{{ t(`rootBots.state.${b.state}`) }}
                </span>
                <small
                  v-if="b.state === 'disabled' && !b.disabled"
                  class="banned"
                  :data-testid="`banned-${b.bot_id}`"
                >{{ t('rootBots.registrantBanned') }}</small>
                <small class="muted">{{ b.reads_all_messages ? t('rootBots.readsAll') : t('rootBots.privacyOn') }}</small>
              </td>
              <td
                :data-label="t('rootBots.col.lastUpdate')"
                :data-testid="`last-${b.bot_id}`"
              >
                <time
                  v-if="b.last_update_at"
                  class="mono last"
                  :datetime="b.last_update_at"
                  :title="dateTime(b.last_update_at)"
                >{{ ago(b.last_update_at) }}</time>
                <span
                  v-else
                  class="muted"
                >{{ t('rootBots.never') }}</span>
              </td>
              <td class="end">
                <span class="rg-actions">
                  <NButton
                    v-if="b.disabled"
                    size="small"
                    class="rg-subtle"
                    :loading="busy === b.bot_id"
                    :disabled="busy !== null"
                    :data-testid="`enable-${b.bot_id}`"
                    @click="toggle(b, false)"
                  >
                    {{ t('rootBots.enable') }}
                  </NButton>
                  <NButton
                    v-else
                    size="small"
                    class="rg-danger"
                    :loading="busy === b.bot_id"
                    :disabled="busy !== null"
                    :data-testid="`disable-${b.bot_id}`"
                    @click="askDisable(b)"
                  >
                    {{ t('rootBots.disable') }}
                  </NButton>
                </span>
              </td>
            </tr>
            <tr
              v-if="loaded && items.length === 0"
              class="placeholder"
              data-testid="empty"
            >
              <td colspan="6">
                {{ filtered ? t('rootBots.noMatch') : t('rootBots.empty') }}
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
        :page="pageNo"
        :total="total"
        :page-size="PAGE_SIZE"
        :disabled="loading"
        @update:page="turnPage"
      />
    </section>
  </template>

  <NDrawer
    :show="drawerOpen"
    width="min(440px, 100vw)"
    placement="right"
    class="reg-drawer"
    :auto-focus="false"
    @update:show="setDrawer"
  >
    <NDrawerContent
      closable
      :title="t('rootBots.drawer.title')"
      :body-content-style="{ padding: '16px 19px 20px' }"
    >
      <div
        class="reg"
        data-testid="registrant-drawer"
      >
        <div
          v-if="owner"
          class="reg-who"
        >
          <span
            class="reg-avatar"
            aria-hidden="true"
          ><AppIcon
            name="user"
            :size="16"
          /></span>
          <span>
            <b data-testid="registrant-name">{{ registrant ? ownerName(registrant) : ownerName(owner) }}</b>
            <small class="mono">{{ owner.telegram_id }}</small>
          </span>
          <span
            v-if="registrant?.banned"
            class="badge compact tone-red reg-banned"
          >{{ t('rootBots.registrantBanned') }}</span>
        </div>

        <div
          v-if="regFailed"
          class="rg-notice tone-red"
          role="alert"
          data-testid="registrant-load-failed"
        >
          <AppIcon
            name="warn"
            :size="16"
          /><span>{{ t('rootBots.drawer.loadFailed') }}</span>
          <NButton
            size="small"
            :loading="regLoading"
            @click="loadRegistrant"
          >
            {{ t('common.retry') }}
          </NButton>
        </div>
        <div
          v-else-if="!registrant"
          class="rg-more"
        >
          <NSpin size="small" />
        </div>
        <template v-else>
          <dl class="reg-stats">
            <div>
              <dt>{{ t('rootBots.drawer.today') }}</dt>
              <dd
                class="mono"
                data-testid="registered-today"
              >
                {{ t('rootBots.drawer.todayN', { n: registrant.registered_today }) }}
              </dd>
            </div>
            <div>
              <dt>{{ t('rootBots.drawer.bots') }}</dt>
              <dd class="mono">
                {{ registrant.bots?.length ?? 0 }}
              </dd>
            </div>
          </dl>

          <form
            class="reg-form"
            novalidate
            data-testid="registrant-form"
            @submit.prevent="askSaveRegistrant"
          >
            <div
              v-if="regError"
              class="rg-notice tone-red"
              role="alert"
              data-testid="registrant-error"
            >
              <AppIcon
                name="warn"
                :size="16"
              /><span>{{ regError }}</span>
            </div>
            <label class="rg-toggle">
              <input
                v-model="draftBanned"
                type="checkbox"
                role="switch"
                class="rg-switch"
                :disabled="regSaving"
                data-testid="reg-banned"
              >
              <span>
                <b>{{ t('rootBots.drawer.ban') }}</b>
                <small>{{ t('rootBots.drawer.banDesc') }}</small>
              </span>
            </label>
            <fieldset class="rg-fieldset rg-field reg-limit">
              <legend>{{ t('rootBots.drawer.limit') }}</legend>
              <SegControl
                :model-value="draftCustom ? 'custom' : 'default'"
                :options="[
                  {
                    value: 'default',
                    label: defaultLimit === null ? t('rootBots.drawer.followDefault') : t('rootBots.drawer.followDefaultIs', { n: defaultLimit }),
                    testid: 'reg-limit-default',
                  },
                  { value: 'custom', label: t('rootBots.drawer.custom'), testid: 'reg-limit-custom' },
                ]"
                :aria-label="t('rootBots.drawer.limit')"
                :disabled="regSaving"
                size="small"
                @update:model-value="(v: string) => setCustom(v === 'custom')"
              />
              <span
                v-if="draftCustom"
                class="reg-limit-row"
              >
                <input
                  v-model="draftLimit"
                  class="rg-input mono"
                  inputmode="numeric"
                  autocomplete="off"
                  :aria-label="t('rootBots.drawer.limit')"
                  :aria-invalid="!!limitError"
                  :disabled="regSaving"
                  data-testid="reg-limit"
                >
                <span class="muted">{{ t('rootBots.drawer.unit') }}</span>
              </span>
              <span
                v-if="limitError"
                class="error"
                role="alert"
                data-testid="reg-limit-error"
              >{{ limitError }}</span>
              <span
                v-else
                class="hint"
              >{{ t('rootBots.drawer.limitHint') }}</span>
            </fieldset>
            <div class="rg-form-actions">
              <NButton
                attr-type="submit"
                type="primary"
                :loading="regSaving"
                :disabled="regSaving || !regDirty"
                data-testid="reg-save"
              >
                {{ t('rootBots.drawer.save') }}
              </NButton>
            </div>
          </form>

          <section class="reg-bots">
            <h3>{{ t('rootBots.drawer.bots') }}</h3>
            <ul
              v-if="registrant.bots?.length"
              data-testid="registrant-bots"
            >
              <li
                v-for="rb in registrant.bots"
                :key="rb.bot_id"
              >
                <span class="mono bot-name">{{ botName(rb) }}</span>
                <span
                  class="badge compact"
                  :class="STATE_TONE[rb.state]"
                >{{ t(`rootBots.state.${rb.state}`) }}</span>
                <small class="muted">{{ rb.groups_in_use ? t('rootBots.drawer.inUse', { n: rb.groups_in_use }) : t('rootBots.noGroups') }}</small>
              </li>
            </ul>
            <p
              v-else
              class="muted"
            >
              {{ t('rootBots.drawer.noBots') }}
            </p>
          </section>
        </template>
      </div>
    </NDrawerContent>
  </NDrawer>
</template>

<style scoped>
.leader {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 10px;
  min-height: 38px;
  margin-bottom: 15px;
  padding: 8px 14px;
  border: 1px solid var(--edge);
  border-left: 3px solid color-mix(in srgb, var(--good) 55%, var(--edge));
  border-radius: 6px;
  background: var(--surface);
  font-size: 12px;
}
.leader.off,
.leader.failed {
  border-color: color-mix(in srgb, var(--warning) 30%, var(--edge));
  border-left-color: var(--warning);
  background: color-mix(in srgb, var(--warning) 8%, var(--surface));
  color: var(--warning);
}
.leader-label {
  color: var(--muted);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.04em;
}
.leader.off .leader-label,
.leader.failed .leader-label {
  color: inherit;
}
.leader-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--good);
  box-shadow: 0 0 0 0 color-mix(in srgb, var(--good) 45%, transparent);
  animation: leader-pulse 2.4s ease-out infinite;
}
@keyframes leader-pulse {
  0% {
    box-shadow: 0 0 0 0 color-mix(in srgb, var(--good) 45%, transparent);
  }
  70%,
  100% {
    box-shadow: 0 0 0 6px color-mix(in srgb, var(--good) 0%, transparent);
  }
}
@media (prefers-reduced-motion: reduce) {
  .leader-dot {
    animation: none;
  }
}
.leader-host {
  color: var(--ink);
  font-weight: 600;
}
.leader-id {
  color: var(--muted);
  font-size: 11px;
}
.leader-since {
  color: var(--soft);
  font-size: 11.5px;
}
.leader-note {
  font-size: 11.5px;
}
.used {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 15px;
  border-bottom: 1px solid var(--edge);
  background: var(--surface-2);
  color: var(--muted);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}
.used.full {
  color: var(--warning);
  font-weight: 600;
}
.bot-name {
  display: block;
  color: var(--ink);
  font-size: 12px;
  font-weight: 550;
}
.reg-open {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 0;
  border: 0;
  background: none;
  color: var(--ink);
  font: inherit;
  font-weight: 550;
  cursor: pointer;
  text-decoration: underline;
  text-decoration-color: color-mix(in srgb, var(--accent) 45%, transparent);
  text-underline-offset: 3px;
}
.reg-open .icon {
  color: var(--muted);
}
.reg-open:hover {
  color: var(--accent);
  text-decoration-color: var(--accent);
}
.reg-open:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 3px;
  border-radius: 3px;
}
.groups {
  display: grid;
  gap: 2px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.group-link {
  color: var(--soft);
}
.group-link:hover {
  color: var(--accent);
}
.groups .more {
  padding: 0;
  border: 0;
  background: none;
  color: var(--muted);
  font: inherit;
  font-size: 11px;
  cursor: pointer;
  text-decoration: underline;
  text-decoration-color: color-mix(in srgb, currentColor 45%, transparent);
  text-underline-offset: 3px;
}
.groups .more:hover {
  color: var(--accent);
}
.groups .more:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 3px;
  border-radius: 3px;
}
.state {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
.banned {
  color: var(--red);
}
.last {
  color: var(--soft);
  font-size: 12px;
  white-space: nowrap;
}
.reg {
  display: grid;
  gap: 16px;
}
.reg .rg-notice {
  margin: 0;
}
.reg-who {
  display: flex;
  align-items: center;
  gap: 10px;
}
.reg-who b {
  display: block;
  color: var(--ink);
  font-size: 16px;
  font-weight: 650;
  line-height: 1.25;
}
.reg-who small {
  color: var(--muted);
  font-size: 11px;
}
.reg-avatar {
  display: grid;
  flex: none;
  place-items: center;
  width: 34px;
  height: 34px;
  border-radius: 50%;
  background: var(--accent-soft);
  color: var(--accent);
}
.reg-banned {
  margin-left: auto;
}
.reg-stats {
  display: grid;
  grid-template-columns: 1fr 1fr;
  margin: 0;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--surface-2);
}
.reg-stats > div {
  padding: 9px 12px;
}
.reg-stats > div + div {
  border-left: 1px solid var(--edge);
}
.reg-stats dt {
  color: var(--muted);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.04em;
}
.reg-stats dd {
  margin: 3px 0 0;
  color: var(--ink);
  font-size: 18px;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
}
.reg-form {
  display: grid;
  gap: 14px;
}
.reg-limit {
  justify-items: start;
}
.reg-limit-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}
.reg-limit-row .rg-input {
  width: 100px;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.reg-bots h3 {
  margin: 0 0 8px;
  color: var(--muted);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.04em;
}
.reg-bots ul {
  display: grid;
  margin: 0;
  padding: 0;
  border: 1px solid var(--edge);
  border-radius: 6px;
  list-style: none;
}
.reg-bots li {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 8px;
  padding: 8px 12px;
}
.reg-bots li + li {
  border-top: 1px solid var(--edge);
}
.reg-bots li .bot-name {
  display: inline;
}
.reg-bots li small {
  margin-left: auto;
  font-size: 11px;
}
.reg-bots p {
  margin: 0;
  font-size: 12px;
}
</style>
