<script setup lang="ts">
import { computed, h, nextTick, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { NButton, NSpin, useDialog, useMessage } from 'naive-ui'
import { deleteAllSessions, deleteSession, listSessions } from '../api/gen/sdk.gen'
import type { SessionItem } from '../api/gen/types.gen'
import { useAuthStore } from '../stores/auth'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'

const { t, locale } = useI18n()
const router = useRouter()
const dialog = useDialog()
const message = useMessage()
const auth = useAuthStore()

const sessions = ref<SessionItem[]>([])
const loading = ref(false)
const loaded = ref(false)
const loadError = ref(false)
const actionError = ref(false)
const filter = ref('')
const selectedId = ref<string | null>(null)
const detail = ref<HTMLElement | null>(null)

const others = computed(() => sessions.value.filter((s) => !s.current).length)
const visible = computed(() => {
  const q = filter.value.trim().toLowerCase()
  if (!q) return sessions.value
  return sessions.value.filter((s) => [s.browser, s.ip, s.id].join(' ').toLowerCase().includes(q))
})
const selected = computed(() => visible.value.find((s) => s.id === selectedId.value) ?? null)

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 365 * 24 * 3600],
  ['month', 30 * 24 * 3600],
  ['day', 24 * 3600],
  ['hour', 3600],
  ['minute', 60],
  ['second', 1],
]

function relativeTime(iso: string): string {
  const diff = (Date.parse(iso) - Date.now()) / 1000
  const fmt = new Intl.RelativeTimeFormat(locale.value, { numeric: 'auto' })
  for (const [unit, sec] of UNITS) {
    if (Math.abs(diff) >= sec || unit === 'second') return fmt.format(Math.round(diff / sec), unit)
  }
  return ''
}

const pad = (n: number) => String(n).padStart(2, '0')

function datePart(iso: string): string {
  const d = new Date(iso)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

function timePart(iso: string): string {
  const d = new Date(iso)
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function dateTime(iso: string): string {
  return `${datePart(iso)} ${timePart(iso)}`
}

async function load() {
  loading.value = true
  try {
    const { data } = await listSessions()
    if (!data) {
      loadError.value = true
      return
    }
    loadError.value = false
    sessions.value = data.sessions ?? []
    if (!sessions.value.some((s) => s.id === selectedId.value)) {
      selectedId.value = sessions.value.find((s) => s.current)?.id ?? sessions.value[0]?.id ?? null
    }
  } catch {
    loadError.value = true
  } finally {
    loading.value = false
    loaded.value = true
  }
}

async function select(s: SessionItem) {
  selectedId.value = s.id
  if (matchMedia('(max-width: 650px)').matches) {
    await nextTick()
    detail.value?.focus()
  }
}

async function toLogin() {
  auth.clear()
  await router.replace('/login')
}

function confirmContent(text: string, s?: SessionItem) {
  return () => [h('p', text), s ? h('div', { class: 'dialog-target mono' }, `${s.browser} · ${s.ip}`) : null]
}

async function revoke(s: SessionItem) {
  actionError.value = false
  try {
    const { response } = await deleteSession({ path: { id: s.id } })
    if (response?.status === 204) {
      if (s.current) {
        await toLogin()
        return
      }
      message.success(t('devices.loggedOut'))
    } else if (response?.status !== 404) {
      actionError.value = true
    }
  } catch {
    actionError.value = true
  }
  await load()
}

function askRevoke(s: SessionItem) {
  dialog.error({
    title: t('devices.logout'),
    content: confirmContent(t(s.current ? 'devices.confirmLogoutCurrent' : 'devices.confirmLogout'), s),
    positiveText: t('devices.confirm'),
    negativeText: t('devices.cancel'),
    onPositiveClick: () => revoke(s),
  })
}

function askRevokeAll() {
  dialog.error({
    title: t('devices.logoutAll'),
    content: confirmContent(t('devices.confirmLogoutAll')),
    positiveText: t('devices.confirm'),
    negativeText: t('devices.cancel'),
    onPositiveClick: async () => {
      actionError.value = false
      let ok = false
      try {
        ok = (await deleteAllSessions()).response?.status === 204
      } catch {
        ok = false
      }
      if (ok) await toLogin()
      else actionError.value = true
    },
  })
}

onMounted(load)
</script>

<template>
  <PageHead index="03" :section="t('nav.access')" :title="t('devices.title')">
    {{ t('devices.desc') }}
    <template #actions>
      <NButton class="rg-danger" data-testid="logout-all" :disabled="!loaded || loadError" @click="askRevokeAll">
        <template #icon><AppIcon name="logout" :size="15" /></template>
        {{ t('devices.logoutAll') }}
      </NButton>
    </template>
  </PageHead>

  <div v-if="loadError" class="notice tone-red" role="alert" data-testid="load-error">
    <AppIcon name="warn" :size="16" />
    <span>{{ t('devices.loadFailed') }}</span>
    <NButton size="small" :loading="loading" @click="load">{{ t('devices.retry') }}</NButton>
  </div>
  <div v-if="actionError" class="notice tone-red" role="alert" data-testid="action-error">
    <AppIcon name="warn" :size="16" />
    <span>{{ t('devices.actionFailed') }}</span>
  </div>

  <div class="summary panel">
    <div>
      <AppIcon name="devices" :size="18" />
      <b class="mono" data-testid="count-all">{{ loaded && !loadError ? pad(sessions.length) : '--' }}</b>
      {{ t('devices.signedIn') }}
    </div>
    <div>
      <i class="dot live" />
      <b class="mono" data-testid="count-others">{{ loaded && !loadError ? pad(others) : '--' }}</b>
      {{ t('devices.others') }}
    </div>
    <span><AppIcon name="clock" :size="14" />{{ t('devices.expiresRule') }}</span>
  </div>

  <section class="sessions panel" :aria-busy="loading">
    <div class="panel-head">
      <label class="search-box">
        <AppIcon name="search" :size="16" />
        <input v-model="filter" type="search" :aria-label="t('devices.search')" :placeholder="t('devices.search')" data-testid="filter" />
      </label>
      <span class="mono muted count">{{ t('devices.records', { n: visible.length }) }}</span>
    </div>
    <table>
      <thead>
        <tr>
          <th scope="col">{{ t('devices.browser') }}</th>
          <th scope="col">{{ t('devices.ip') }}</th>
          <th scope="col">{{ t('devices.lastUsed') }}</th>
          <th scope="col">{{ t('devices.created') }}</th>
          <th scope="col">{{ t('devices.actions') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="s in visible"
          :key="s.id"
          :class="{ selected: s.id === selectedId }"
          :data-testid="`session-${s.id}`"
        >
          <td :data-label="t('devices.browser')">
            <button
              type="button"
              class="device-select"
              :aria-pressed="s.id === selectedId"
              aria-controls="session-detail"
              :aria-label="t('devices.viewDetails', { name: s.browser })"
              @click="select(s)"
            >
              <span class="client-icon"><AppIcon name="desktop" :size="19" /></span>
              <span>
                <b>{{ s.browser }}</b>
                <small v-if="s.current">
                  <span class="badge compact tone-good" data-testid="current"><i class="dot" />{{ t('devices.current') }}</span>
                </small>
              </span>
              <AppIcon name="chevron" :size="12" />
            </button>
          </td>
          <td class="mono" :data-label="t('devices.ip')">{{ s.ip }}</td>
          <td :data-label="t('devices.lastUsed')">
            {{ relativeTime(s.last_used_at) }}
            <small class="mono muted">{{ dateTime(s.last_used_at) }}</small>
          </td>
          <td class="mono" :data-label="t('devices.created')">
            {{ datePart(s.created_at) }}
            <small class="muted">{{ timePart(s.created_at) }}</small>
          </td>
          <td :data-label="t('devices.actions')">
            <NButton class="rg-subtle" :data-testid="`logout-${s.id}`" @click="askRevoke(s)">{{ t('devices.logout') }}</NButton>
          </td>
        </tr>
        <tr v-if="loading && !loaded" class="placeholder">
          <td colspan="5"><NSpin size="small" /></td>
        </tr>
        <tr v-else-if="loaded && !loadError && visible.length === 0" class="placeholder" data-testid="empty">
          <td colspan="5">{{ sessions.length === 0 ? t('devices.empty') : t('devices.noMatch') }}</td>
        </tr>
      </tbody>
    </table>
  </section>

  <section
    v-if="selected"
    id="session-detail"
    ref="detail"
    class="detail panel"
    tabindex="-1"
    :aria-label="`${t('devices.details')}: ${selected.browser}`"
    data-testid="detail"
  >
    <div class="panel-head">
      <h2 class="detail-title"><AppIcon name="lines" :size="16" />{{ t('devices.details') }}</h2>
      <span class="mono muted">{{ selected.browser }}</span>
    </div>
    <dl>
      <div>
        <dt>{{ t('devices.sessionId') }}</dt>
        <dd class="mono">{{ selected.id }}</dd>
      </div>
      <div>
        <dt>{{ t('devices.ip') }}</dt>
        <dd class="mono">{{ selected.ip }}</dd>
      </div>
      <div>
        <dt>{{ t('devices.lastUsed') }}</dt>
        <dd class="mono">{{ dateTime(selected.last_used_at) }}</dd>
      </div>
      <div>
        <dt>{{ t('devices.created') }}</dt>
        <dd class="mono">{{ dateTime(selected.created_at) }}</dd>
      </div>
    </dl>
  </section>
</template>

<style scoped>
.panel {
  background: var(--surface);
  border: 1px solid var(--edge);
  border-radius: var(--radius);
  min-width: 0;
}
.panel-head {
  min-height: 51px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 11px 15px;
  border-bottom: 1px solid var(--edge);
}
.notice {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 15px;
  padding: 7px 9px;
  min-height: 36px;
  border-radius: 5px;
  font-size: 12px;
  color: var(--tone);
  background: color-mix(in srgb, var(--tone) 9%, var(--surface));
  border: 1px solid color-mix(in srgb, var(--tone) 26%, var(--edge));
}
.notice > .n-button {
  margin-left: auto;
}
.summary {
  display: flex;
  align-items: center;
  min-height: 63px;
  margin-bottom: 15px;
}
.summary > div {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 9px 16px;
  border-right: 1px solid var(--edge);
  color: var(--soft);
  font-size: 12px;
  white-space: nowrap;
}
.summary > div:last-of-type {
  border-right: 0;
}
.summary > div > .icon {
  color: var(--accent);
}
.summary .live {
  color: var(--good);
  margin: 0 5px 0 3px;
}
.summary b {
  font-size: 20px;
  color: var(--ink);
  line-height: 1;
}
.summary > span {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 0 14px;
  font-size: 11px;
  color: var(--muted);
}
.search-box {
  display: flex;
  align-items: center;
  gap: 7px;
  border: 1px solid var(--edge);
  padding: 0 8px;
  border-radius: 5px;
  min-height: 32px;
  color: var(--muted);
  background: var(--bg);
  min-width: 0;
  width: min(100%, 390px);
}
.search-box:focus-within {
  border-color: var(--accent);
  outline: 1px solid var(--accent);
}
.search-box input {
  padding: 5px 0;
  min-width: 0;
  width: 100%;
  outline: none;
  background: none;
  border: 0;
  color: var(--ink);
  font-size: 12px;
}
.search-box input::placeholder {
  color: var(--muted);
}
.count {
  font-size: 11px;
  white-space: nowrap;
}
.sessions {
  overflow: hidden;
  margin-bottom: 15px;
}
table {
  width: 100%;
  border-collapse: collapse;
  text-align: left;
  font-size: 12px;
}
th {
  background: var(--surface-2);
  font-weight: 550;
  color: var(--muted);
}
th,
td {
  padding: 8px 15px;
  border-bottom: 1px solid var(--edge);
  vertical-align: middle;
}
tbody tr:last-child td {
  border-bottom: 0;
}
th:last-child,
td:last-child {
  text-align: right;
}
td {
  height: 71px;
}
td:first-child {
  padding: 6px 12px;
}
td > small {
  display: block;
  margin-top: 4px;
  font-size: 11px;
}
tbody tr:hover {
  background: var(--surface-2);
}
tr.selected {
  background: color-mix(in srgb, var(--accent-soft) 58%, var(--surface));
  box-shadow: inset 2px 0 var(--accent);
}
tbody tr.selected:hover {
  background: var(--accent-soft);
}
.placeholder td {
  text-align: center;
  color: var(--muted);
}
.placeholder:hover {
  background: none;
}
.device-select {
  display: flex;
  align-items: center;
  gap: 10px;
  text-align: left;
  min-height: 49px;
  padding: 0;
  border: 0;
  border-radius: 5px;
  background: none;
  color: var(--ink);
  cursor: pointer;
}
.device-select b {
  font-size: 13px;
  white-space: nowrap;
}
.device-select > .icon {
  color: var(--muted);
}
.device-select:hover b,
.device-select:hover > .icon {
  color: var(--accent);
}
.device-select small {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 2px;
}
.device-select .badge .dot {
  width: 4px;
  height: 4px;
}
.client-icon {
  height: 34px;
  width: 34px;
  display: grid;
  place-items: center;
  flex: none;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--side);
  color: var(--accent);
}
.detail:focus-visible {
  outline-offset: 2px;
}
.detail-title {
  display: flex;
  align-items: center;
  gap: 8px;
}
.detail-title .icon {
  color: var(--accent);
}
.detail .panel-head > .mono {
  font-size: 11px;
}
.detail dl {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  padding: 15px;
  gap: 18px;
}
.detail dt {
  color: var(--muted);
  font-size: 11px;
  margin-bottom: 5px;
}
.detail dd {
  color: var(--soft);
  font-size: 11px;
  overflow-wrap: anywhere;
}
@media (max-width: 1150px) {
  .sessions .n-button {
    white-space: normal;
  }
  .detail dl {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 650px) {
  .summary {
    flex-wrap: wrap;
    min-height: 0;
    margin-bottom: 10px;
  }
  .summary > div {
    padding: 9px 8px;
    gap: 5px;
    min-height: 38px;
  }
  .summary b {
    font-size: 17px;
  }
  .summary > span {
    margin: 0;
    width: 100%;
    padding: 7px 8px;
    border-top: 1px solid var(--edge);
  }
  .panel-head {
    padding-inline: 9px;
    gap: 6px;
  }
  .count {
    font-size: 10px;
  }
  .search-box input {
    font-size: 11px;
  }
  table,
  tbody {
    display: block;
  }
  thead {
    position: absolute;
    clip-path: inset(50%);
    width: 1px;
    height: 1px;
    overflow: hidden;
  }
  tr {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 7px 12px;
    padding: 10px 8px;
    border-bottom: 1px solid var(--edge);
  }
  tbody tr:last-child {
    border-bottom: 0;
  }
  td,
  td:first-child {
    padding: 0;
    display: block;
    height: auto;
    min-width: 0;
    border: 0;
    text-align: left;
  }
  td:first-child,
  .placeholder td {
    grid-column: 1 / -1;
  }
  td:not(:first-child):not(:last-child)::before {
    content: attr(data-label);
    display: block;
    font: 10px var(--sans);
    color: var(--muted);
    margin-bottom: 2px;
    line-height: 1.4;
  }
  td small {
    margin-top: 1px;
    font-size: 10px;
  }
  td:last-child {
    align-self: end;
    text-align: right;
  }
  .placeholder td {
    text-align: center;
  }
  .device-select {
    min-height: 38px;
  }
  .detail dl {
    grid-template-columns: 1fr;
    padding: 9px;
    gap: 8px;
  }
}
</style>
