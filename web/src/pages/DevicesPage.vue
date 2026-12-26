<script setup lang="ts">
import { computed, h, nextTick, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { NButton, useMessage } from 'naive-ui'
import { deleteAllSessions, deleteSession, listSessions } from '../api/gen/sdk.gen'
import type { SessionItem } from '../api/gen/types.gen'
import { HttpError, statusOf, unwrap } from '../api/result'
import { useConfirm } from '../composables/useConfirm'
import { dateTime, relativeTime } from '../format'
import { useAuthStore } from '../stores/auth'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import LoadingLine from '../components/LoadingLine.vue'

const { t, locale } = useI18n()
const router = useRouter()
const { confirm } = useConfirm()
const message = useMessage()
const auth = useAuthStore()

const sessions = ref<SessionItem[]>([])
const loading = ref(false)
const loaded = ref(false)
const hasData = ref(false)
const loadStatus = ref<number | null>(null)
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
const loadErrorText = computed(() => (loadStatus.value === 503 ? t('common.unavailable') : t('devices.loadFailed')))
const showCounts = computed(() => hasData.value && loadStatus.value === null)

const pad = (n: number) => String(n).padStart(2, '0')
const datePart = (iso: string) => dateTime(iso).split(' ')[0]
const timePart = (iso: string) => dateTime(iso).split(' ')[1]

async function load() {
  loading.value = true
  try {
    const data = unwrap(await listSessions())
    loadStatus.value = null
    hasData.value = true
    sessions.value = data.sessions ?? []
    if (!sessions.value.some((s) => s.id === selectedId.value)) {
      selectedId.value = sessions.value.find((s) => s.current)?.id ?? sessions.value[0]?.id ?? null
    }
  } catch (err) {
    loadStatus.value = statusOf(err)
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

function ensureOk(res: { response?: Response }) {
  if (!res.response?.ok) throw new HttpError(res.response?.status ?? 0)
}

async function askRevoke(s: SessionItem) {
  actionError.value = false
  let gone = false
  try {
    const done = await confirm({
      tone: 'danger',
      title: t('devices.logout'),
      content: confirmContent(t(s.current ? 'devices.confirmLogoutCurrent' : 'devices.confirmLogout'), s),
      positiveText: t('devices.logoutAction'),
      action: async () => {
        const res = await deleteSession({ path: { id: s.id } })
        if (res.response?.status === 404) gone = true
        else ensureOk(res)
      },
    })
    if (!done) return
    if (gone) message.info(t('devices.alreadyGone'))
    else if (s.current) { await toLogin(); return; }
    else message.success(t('devices.loggedOut'))
  } catch {
    actionError.value = true
  }
  await load()
}

async function askRevokeAll() {
  actionError.value = false
  try {
    const done = await confirm({
      tone: 'danger',
      title: t('devices.logoutAll'),
      content: confirmContent(t('devices.confirmLogoutAll')),
      positiveText: t('devices.logoutAction'),
      action: async () => { ensureOk(await deleteAllSessions()); },
    })
    if (done) await toLogin()
  } catch {
    actionError.value = true
  }
}

onMounted(load)
</script>

<template>
  <PageHead
    index="03"
    :section="t('nav.access')"
    :title="t('devices.title')"
  >
    {{ t('devices.desc') }}
    <template #actions>
      <NButton
        class="rg-danger"
        data-testid="logout-all"
        :disabled="!loaded"
        @click="askRevokeAll"
      >
        <template #icon>
          <AppIcon
            name="logout"
            :size="15"
          />
        </template>
        {{ t('devices.logoutAll') }}
      </NButton>
    </template>
  </PageHead>

  <div
    v-if="loadStatus !== null && hasData"
    class="rg-notice tone-red"
    role="alert"
    data-testid="load-error"
  >
    <AppIcon
      name="warn"
      :size="16"
    />
    <span>{{ loadErrorText }}</span>
    <NButton
      size="small"
      :loading="loading"
      @click="load"
    >
      {{ t('common.retry') }}
    </NButton>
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
    <span>{{ t('devices.actionFailed') }}</span>
  </div>

  <div class="summary rg-panel">
    <div>
      <AppIcon
        name="devices"
        :size="18"
      />
      <b
        class="mono"
        data-testid="count-all"
      >{{ showCounts ? pad(sessions.length) : '--' }}</b>
      {{ t('devices.signedIn') }}
    </div>
    <div>
      <i class="dot live" />
      <b
        class="mono"
        data-testid="count-others"
      >{{ showCounts ? pad(others) : '--' }}</b>
      {{ t('devices.others') }}
    </div>
    <span><AppIcon
      name="clock"
      :size="14"
    />{{ t('devices.expiresRule') }}</span>
  </div>

  <section
    v-if="loadStatus !== null && !hasData"
    class="rg-state tone-red load-state"
    role="alert"
    data-testid="load-error"
  >
    <AppIcon
      name="warn"
      :size="22"
    />
    <h2>{{ loadErrorText }}</h2>
    <NButton
      size="small"
      :loading="loading"
      @click="load"
    >
      {{ t('common.retry') }}
    </NButton>
  </section>

  <section
    v-else
    class="sessions rg-panel"
    :aria-busy="loading"
  >
    <div class="rg-panel-head">
      <label class="rg-search">
        <AppIcon
          name="search"
          :size="16"
        />
        <input
          v-model="filter"
          type="search"
          :aria-label="t('devices.search')"
          :placeholder="t('devices.search')"
          data-testid="filter"
        >
      </label>
      <span class="mono muted count">{{ t('devices.records', { n: visible.length }) }}</span>
    </div>
    <div class="rg-table-wrap">
      <table class="rg-table">
        <thead>
          <tr>
            <th scope="col">
              {{ t('devices.browser') }}
            </th>
            <th scope="col">
              {{ t('devices.ip') }}
            </th>
            <th scope="col">
              {{ t('devices.lastUsed') }}
            </th>
            <th scope="col">
              {{ t('devices.created') }}
            </th>
            <th
              scope="col"
              class="end"
            >
              {{ t('devices.actions') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="s in visible"
            :key="s.id"
            :class="{ 'is-selected': s.id === selectedId }"
            :data-testid="`session-${s.id}`"
          >
            <td class="lead">
              <button
                type="button"
                class="device-select"
                :aria-pressed="s.id === selectedId"
                aria-controls="session-detail"
                :aria-label="t('devices.viewDetails', { name: s.browser })"
                @click="select(s)"
              >
                <span class="client-icon"><AppIcon
                  name="desktop"
                  :size="19"
                /></span>
                <span>
                  <b>{{ s.browser }}</b>
                  <small v-if="s.current">
                    <span
                      class="badge compact tone-good"
                      data-testid="current"
                    ><i class="dot" />{{ t('devices.current') }}</span>
                  </small>
                </span>
                <AppIcon
                  name="chevron"
                  :size="12"
                />
              </button>
            </td>
            <td
              class="mono"
              :data-label="t('devices.ip')"
            >
              {{ s.ip }}
            </td>
            <td :data-label="t('devices.lastUsed')">
              {{ relativeTime(s.last_used_at, locale) }}
              <small class="mono">{{ dateTime(s.last_used_at) }}</small>
            </td>
            <td
              class="mono"
              :data-label="t('devices.created')"
            >
              {{ datePart(s.created_at) }}
              <small>{{ timePart(s.created_at) }}</small>
            </td>
            <td class="end">
              <NButton
                size="small"
                class="rg-danger"
                :data-testid="`logout-${s.id}`"
                @click="askRevoke(s)"
              >
                {{ t('devices.logout') }}
              </NButton>
            </td>
          </tr>
          <tr
            v-if="loading && !loaded"
            class="placeholder"
          >
            <td colspan="5">
              <LoadingLine />
            </td>
          </tr>
          <tr
            v-else-if="hasData && visible.length === 0"
            class="placeholder"
            data-testid="empty"
          >
            <td colspan="5">
              {{ sessions.length === 0 ? t('devices.empty') : t('devices.noMatch') }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <section
    v-if="selected"
    id="session-detail"
    ref="detail"
    class="detail rg-panel"
    tabindex="-1"
    :aria-label="`${t('devices.details')}: ${selected.browser}`"
    data-testid="detail"
  >
    <div class="rg-panel-head">
      <h2 class="rg-panel-title">
        <AppIcon
          name="lines"
          :size="16"
        />{{ t('devices.details') }}
      </h2>
      <span class="mono muted detail-name">{{ selected.browser }}</span>
    </div>
    <dl class="rg-dl">
      <div>
        <dt>{{ t('devices.sessionId') }}</dt>
        <dd class="mono">
          {{ selected.id }}
        </dd>
      </div>
      <div>
        <dt>{{ t('devices.ip') }}</dt>
        <dd class="mono">
          {{ selected.ip }}
        </dd>
      </div>
      <div>
        <dt>{{ t('devices.lastUsed') }}</dt>
        <dd class="mono">
          {{ dateTime(selected.last_used_at) }}
        </dd>
      </div>
      <div>
        <dt>{{ t('devices.created') }}</dt>
        <dd class="mono">
          {{ dateTime(selected.created_at) }}
        </dd>
      </div>
    </dl>
  </section>
</template>

<style scoped>
.summary {
  display: flex;
  align-items: center;
  min-height: 63px;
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
.load-state {
  margin-top: 15px;
}
.count {
  font-size: 11px;
  white-space: nowrap;
}
.sessions .rg-table td {
  height: 71px;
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
.detail-name {
  font-size: 11px;
}
.detail .rg-dl dd {
  font-size: 11px;
}
@media (max-width: 1150px) {
  .sessions .n-button {
    white-space: normal;
  }
}
@media (max-width: 650px) {
  .summary {
    flex-wrap: wrap;
    min-height: 0;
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
  .count {
    font-size: 10px;
  }
  .sessions .rg-table td {
    height: auto;
  }
  .device-select {
    min-height: 38px;
  }
}
</style>
