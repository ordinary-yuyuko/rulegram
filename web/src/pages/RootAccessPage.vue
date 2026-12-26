<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { NButton, NSpin, useMessage } from 'naive-ui'
import {
  addAllowlistEntry,
  approveAdmissionRequest,
  getAccessMode,
  listAdmissionRequests,
  listAllowlist,
  previewAccessMode,
  rejectAdmissionRequest,
  removeAllowlistEntry,
  restoreAdmissionRequest,
  setAccessMode,
} from '../api/gen/sdk.gen'
import type { AccessModeBody, AdmissionRequestItem, AllowlistItem, PreviewAccessModeOutputBody, RootRef } from '../api/gen/types.gen'
import { statusOf, unwrap } from '../api/result'
import { useConfirm } from '../composables/useConfirm'
import { useCursorList } from '../composables/useCursorList'
import { dateTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'

type Mode = AccessModeBody['mode']
type Notice = { tone: 'tone-red' | 'tone-warning'; text: string }

const { t } = useI18n()
const { confirm } = useConfirm()
const message = useMessage()

const mode = ref<AccessModeBody | null>(null)
const modeError = ref<number | null>(null)
const modeLoading = ref(false)
const modeNotice = ref<Notice | null>(null)
const previewing = ref(false)
const allowlistNotice = ref<Notice | null>(null)
const requestsNotice = ref<Notice | null>(null)

const chatIdInput = ref('')
const chatIdError = ref(false)
const adding = ref(false)
const busyKey = ref<string | null>(null)

const allowlist = useCursorList<AllowlistItem>(async (cursor) => unwrap(await listAllowlist({ query: { cursor } })))
const pending = useCursorList<AdmissionRequestItem>(async (cursor) =>
  unwrap(await listAdmissionRequests({ query: { status: 'pending', cursor } })),
)
const rejected = useCursorList<AdmissionRequestItem>(async (cursor) =>
  unwrap(await listAdmissionRequests({ query: { status: 'rejected', cursor } })),
)
const { sentinel: allowlistSentinel } = allowlist

const lists = { allowlist, pending, rejected }

function setSentinel(name: 'pending' | 'rejected', el: unknown) {
  lists[name].sentinel.value = el instanceof HTMLElement ? el : null
}
const listError = (l: typeof allowlist | typeof pending) => (l.error.value ? statusOf(l.error.value) : null)
const listErrorText = (l: typeof allowlist | typeof pending) => t(listError(l) === 503 ? 'common.unavailable' : 'common.loadFailed')

const notFound = computed(
  () => modeError.value === 404 || [allowlist, pending, rejected].some((l) => listError(l as typeof pending) === 404),
)

const modes: { value: Mode; icon: 'globe' | 'gate' }[] = [
  { value: 'open', icon: 'globe' },
  { value: 'allowlist', icon: 'gate' },
]

const SOURCE_LABEL: Record<AllowlistItem['source'], string> = {
  approved: 'access.sourceApproved',
  manual: 'access.sourceManual',
  mode_switch: 'access.sourceModeSwitch',
}

function rootName(r: RootRef | null | undefined): string {
  if (!r) return t('common.unknown')
  return r.display_name || String(r.telegram_id)
}

function paragraphs(...texts: string[]) {
  return () => h('div', { class: 'dialog-body' }, texts.map((text) => h('p', text)))
}

async function loadMode() {
  modeLoading.value = true
  try {
    mode.value = unwrap(await getAccessMode())
    modeError.value = null
  } catch (err) {
    modeError.value = statusOf(err)
  } finally {
    modeLoading.value = false
  }
}

async function previewAllowlist(): Promise<PreviewAccessModeOutputBody | null> {
  previewing.value = true
  try {
    return unwrap(await previewAccessMode({ query: { mode: 'allowlist' } }))
  } catch {
    return null
  } finally {
    previewing.value = false
  }
}

function allowlistContent(preview: PreviewAccessModeOutputBody | null) {
  const instance = !preview
    ? h('p', { class: 'muted', 'data-testid': 'preview-failed' }, t('access.confirmAllowlistPreviewFailed'))
    : preview.instance_bot_groups > 0
      ? h('p', { class: 'dialog-warn', 'data-testid': 'preview-instance' }, t('access.confirmAllowlistInstance', { n: preview.instance_bot_groups }))
      : h('p', { 'data-testid': 'preview-instance' }, t('access.confirmAllowlistInstanceNone'))
  return () =>
    h('div', { class: 'dialog-body' }, [
      h('p', t('access.confirmAllowlist')),
      instance,
      h('p', t('access.confirmAllowlistUnregistered')),
      h('p', t('access.confirmAllowlistLogin')),
    ])
}

async function askSwitch(target: Mode) {
  if (previewing.value) return
  const toAllowlist = target === 'allowlist'
  const content = toAllowlist ? allowlistContent(await previewAllowlist()) : paragraphs(t('access.confirmOpen'))
  await confirm({
    tone: 'warning',
    title: t(toAllowlist ? 'access.toAllowlist' : 'access.toOpen'),
    content,
    positiveText: t('access.switchConfirm'),
    action: () => switchMode(target),
  })
}

async function switchMode(target: Mode) {
  modeNotice.value = null
  try {
    const { data, response } = await setAccessMode({ body: { mode: target } })
    if (!response?.ok || !data) {
      modeNotice.value = { tone: 'tone-red', text: t('access.switchFailed') }
      return
    }
    message.success(data.mode === 'allowlist' ? t('access.switchedAllowlist', { n: data.added_to_allowlist }) : t('access.switchedOpen'))
    await loadMode()
    if (data.added_to_allowlist > 0) void allowlist.reload()
  } catch {
    modeNotice.value = { tone: 'tone-red', text: t('access.switchFailed') }
  }
}

async function addEntry() {
  allowlistNotice.value = null
  const raw = chatIdInput.value.trim()
  const chatId = Number(raw)
  if (!/^-?\d+$/.test(raw) || !Number.isSafeInteger(chatId) || chatId === 0) {
    chatIdError.value = true
    return
  }
  adding.value = true
  try {
    const { response } = await addAllowlistEntry({ body: { chat_id: chatId } })
    if (response?.status === 201) {
      chatIdInput.value = ''
      message.success(t('access.added'))
      void allowlist.reload()
      pending.removeWhere((r) => r.chat_id === chatId)
      rejected.removeWhere((r) => r.chat_id === chatId)
    } else if (response?.status === 409) {
      allowlistNotice.value = { tone: 'tone-warning', text: t('access.duplicate') }
    } else {
      allowlistNotice.value = { tone: 'tone-red', text: t('common.actionFailed') }
    }
  } catch {
    allowlistNotice.value = { tone: 'tone-red', text: t('common.actionFailed') }
  } finally {
    adding.value = false
  }
}

function askRemove(entry: AllowlistItem) {
  void confirm({
    tone: 'danger',
    title: t('access.removeTitle'),
    content: () => [
      h('p', t(mode.value?.mode === 'allowlist' ? 'access.confirmRemoveAllowlist' : 'access.confirmRemoveOpen')),
      h('div', { class: 'dialog-target mono' }, `${entry.title ?? t('groupTerms.untitled')} · ${entry.chat_id}`),
    ],
    positiveText: t('access.remove'),
    action: () => remove(entry),
  })
}

async function remove(entry: AllowlistItem) {
  allowlistNotice.value = null
  try {
    const { response } = await removeAllowlistEntry({ path: { chat_id: entry.chat_id } })
    if (response?.status === 204 || response?.status === 404) {
      allowlist.removeWhere((e) => e.chat_id === entry.chat_id)
      if (response.status === 204) message.success(t('access.removed'))
      else allowlistNotice.value = { tone: 'tone-warning', text: t('access.entryGone') }
    } else allowlistNotice.value = { tone: 'tone-red', text: t('common.actionFailed') }
  } catch {
    allowlistNotice.value = { tone: 'tone-red', text: t('common.actionFailed') }
  }
}

function askApprove(req: AdmissionRequestItem) {
  void confirm({
    tone: 'warning',
    title: t('access.approveTitle'),
    content: () => [
      h('p', t('access.confirmApprove')),
      h('div', { class: 'dialog-target mono' }, `${req.title || t('groupTerms.untitled')} · ${req.chat_id}`),
    ],
    positiveText: t('access.approve'),
    action: () => approve(req),
  })
}

async function runRequestAction(
  req: AdmissionRequestItem,
  kind: 'approve' | 'reject' | 'restore',
  call: () => Promise<{ response?: Response }>,
  success: string,
  from: 'pending' | 'rejected',
  reload: (keyof typeof lists)[],
) {
  let refresh = reload
  requestsNotice.value = null
  busyKey.value = `${kind}:${req.chat_id}`
  try {
    const { response } = await call()
    if (response?.ok) {
      message.success(success)
      lists[from].removeWhere((r) => r.chat_id === req.chat_id)
    } else if (response?.status === 409) {
      requestsNotice.value = { tone: 'tone-warning', text: t('access.approveConflict') }
      refresh = ['pending', 'rejected']
    } else if (response?.status === 404) {
      requestsNotice.value = { tone: 'tone-warning', text: t('access.requestGone') }
      refresh = ['pending', 'rejected']
    } else {
      requestsNotice.value = { tone: 'tone-red', text: t('common.actionFailed') }
      refresh = []
    }
  } catch {
    requestsNotice.value = { tone: 'tone-red', text: t('common.actionFailed') }
    refresh = []
  } finally {
    busyKey.value = null
  }
  for (const name of refresh) void lists[name].reload()
}

function approve(req: AdmissionRequestItem) {
  return runRequestAction(
    req,
    'approve',
    () => approveAdmissionRequest({ path: { chat_id: req.chat_id } }),
    t('access.approved'),
    'pending',
    ['allowlist'],
  )
}

function reject(req: AdmissionRequestItem) {
  return runRequestAction(
    req,
    'reject',
    () => rejectAdmissionRequest({ path: { chat_id: req.chat_id } }),
    t('access.rejected'),
    'pending',
    ['rejected'],
  )
}

function restore(req: AdmissionRequestItem) {
  return runRequestAction(
    req,
    'restore',
    () => restoreAdmissionRequest({ path: { chat_id: req.chat_id } }),
    t('access.restored'),
    'rejected',
    ['pending'],
  )
}

onMounted(() => {
  void loadMode()
  void allowlist.reset()
  void pending.reset()
  void rejected.reset()
})
</script>

<template>
  <PageHead
    index="06"
    :section="t('nav.root')"
    :title="t('access.title')"
  >
    {{ t('access.desc') }}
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
    <p>{{ t('access.notFoundDesc') }}</p>
  </section>

  <template v-else>
    <section
      class="rg-panel"
      data-testid="mode-panel"
      :aria-busy="modeLoading"
    >
      <div class="rg-panel-head">
        <h2 class="rg-panel-title">
          <AppIcon
            name="shield"
            :size="16"
          />{{ t('access.mode') }}
        </h2>
        <span
          v-if="mode"
          class="muted meta"
          data-testid="mode-updated"
        >
          <template v-if="mode.updated_by">{{ t('access.updatedBy', { name: rootName(mode.updated_by), time: dateTime(mode.updated_at) }) }}</template>
          <template v-else>{{ t('access.neverUpdated') }}</template>
        </span>
      </div>
      <div
        v-if="modeNotice"
        class="rg-notice"
        :class="modeNotice.tone"
        role="alert"
        data-testid="mode-notice"
      >
        <AppIcon
          name="warn"
          :size="16"
        />
        <span>{{ modeNotice.text }}</span>
      </div>
      <div
        v-if="modeError !== null"
        class="rg-notice tone-red"
        role="alert"
        data-testid="mode-error"
      >
        <AppIcon
          name="warn"
          :size="16"
        />
        <span>{{ modeError === 503 ? t('common.unavailable') : t('common.loadFailed') }}</span>
        <NButton
          size="small"
          :loading="modeLoading"
          @click="loadMode"
        >
          {{ t('common.retry') }}
        </NButton>
      </div>
      <div class="modes">
        <article
          v-for="m in modes"
          :key="m.value"
          class="mode"
          :class="{ active: mode?.mode === m.value }"
          :data-testid="`mode-${m.value}`"
        >
          <span class="mode-icon"><AppIcon
            :name="m.icon"
            :size="18"
          /></span>
          <div class="mode-text">
            <h3>
              {{ t(`access.${m.value}`) }}
              <span
                v-if="mode?.mode === m.value"
                class="badge compact tone-accent"
                data-testid="mode-current"
              >{{ t('access.current') }}</span>
            </h3>
            <p>{{ t(`access.${m.value}Desc`) }}</p>
          </div>
          <NButton
            v-if="mode && mode.mode !== m.value"
            :type="m.value === 'allowlist' ? 'primary' : 'default'"
            :class="m.value === 'open' ? 'rg-subtle' : undefined"
            :loading="m.value === 'allowlist' && previewing"
            :disabled="previewing"
            :data-testid="`switch-${m.value}`"
            @click="askSwitch(m.value)"
          >
            {{ t(m.value === 'allowlist' ? 'access.toAllowlist' : 'access.toOpen') }}
          </NButton>
        </article>
      </div>
    </section>

    <section
      class="rg-panel"
      data-testid="allowlist-panel"
      :aria-busy="allowlist.loading.value"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              name="gate"
              :size="16"
            />{{ t('access.allowlistTitle') }}
          </h2>
          <p class="rg-panel-desc">
            {{ t('access.allowlistPanelDesc') }}
          </p>
        </div>
        <form
          class="add"
          novalidate
          @submit.prevent="addEntry"
        >
          <div class="rg-field add-field">
            <label class="rg-search">
              <AppIcon
                name="plus"
                :size="15"
              />
              <input
                v-model="chatIdInput"
                class="mono"
                inputmode="numeric"
                autocomplete="off"
                :aria-label="t('access.chatIdInput')"
                :placeholder="t('access.chatIdPlaceholder')"
                :aria-invalid="chatIdError || undefined"
                :aria-describedby="chatIdError ? 'chat-id-error' : undefined"
                data-testid="chat-id-input"
                @input="chatIdError = false"
              >
            </label>
            <p
              v-if="chatIdError"
              id="chat-id-error"
              class="error"
              role="alert"
              data-testid="chat-id-error"
            >
              {{ t('access.invalidChatId') }}
            </p>
          </div>
          <NButton
            attr-type="submit"
            type="primary"
            :loading="adding"
            :disabled="adding || !chatIdInput.trim()"
            data-testid="add"
          >
            {{ t('access.add') }}
          </NButton>
        </form>
      </div>
      <div
        v-if="allowlistNotice"
        class="rg-notice"
        :class="allowlistNotice.tone"
        role="alert"
        data-testid="allowlist-notice"
      >
        <AppIcon
          name="warn"
          :size="16"
        />
        <span>{{ allowlistNotice.text }}</span>
      </div>
      <div
        v-if="listError(allowlist) !== null"
        class="rg-notice tone-red"
        role="alert"
        data-testid="allowlist-error"
      >
        <AppIcon
          name="warn"
          :size="16"
        />
        <span>{{ listErrorText(allowlist) }}</span>
        <NButton
          size="small"
          @click="allowlist.retry()"
        >
          {{ t('common.retry') }}
        </NButton>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">
                {{ t('groupTerms.title') }}
              </th>
              <th scope="col">
                {{ t('groupTerms.chatId') }}
              </th>
              <th scope="col">
                {{ t('access.source') }}
              </th>
              <th scope="col">
                {{ t('access.createdBy') }}
              </th>
              <th scope="col">
                {{ t('access.time') }}
              </th>
              <th scope="col">
                {{ t('groupTerms.botStatus') }}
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
              v-for="e in allowlist.items.value"
              :key="e.chat_id"
              :data-testid="`entry-${e.chat_id}`"
            >
              <td class="lead">
                <RouterLink
                  v-if="e.group"
                  :to="`/groups/${e.group.id}`"
                  class="title group-link"
                >{{ e.title || t('groupTerms.untitled') }}</RouterLink>
                <span
                  v-else
                  class="title"
                >{{ e.title || t('groupTerms.untitled') }}</span>
              </td>
              <td
                class="mono"
                :data-label="t('groupTerms.chatId')"
              >
                {{ e.chat_id }}
              </td>
              <td :data-label="t('access.source')">
                <span
                  class="badge"
                  :class="e.source === 'approved' ? 'tone-good' : e.source === 'manual' ? 'tone-accent' : ''"
                >{{ t(SOURCE_LABEL[e.source]) }}</span>
              </td>
              <td :data-label="t('access.createdBy')">
                {{ rootName(e.created_by) }}
                <small
                  v-if="e.created_by?.display_name"
                  class="mono"
                >{{ e.created_by.telegram_id }}</small>
              </td>
              <td
                class="mono"
                :data-label="t('access.time')"
              >
                {{ dateTime(e.created_at) }}
              </td>
              <td :data-label="t('groupTerms.botStatus')">
                <span
                  v-if="e.group"
                  class="badge"
                  :class="e.group.bot_status === 'present' ? 'tone-good' : ''"
                >
                  <i class="dot" />{{ t(`groupTerms.${e.group.bot_status}`) }}
                </span>
                <span
                  v-else
                  class="muted"
                >{{ t('access.unregistered') }}</span>
              </td>
              <td class="end">
                <NButton
                  size="small"
                  class="rg-danger"
                  :data-testid="`remove-${e.chat_id}`"
                  @click="askRemove(e)"
                >
                  {{ t('access.remove') }}
                </NButton>
              </td>
            </tr>
            <tr
              v-if="allowlist.done.value && allowlist.items.value.length === 0"
              class="placeholder"
              data-testid="allowlist-empty"
            >
              <td colspan="7">
                {{ t('access.allowlistEmpty') }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div
        v-if="!allowlist.done.value"
        ref="allowlistSentinel"
        class="rg-more"
      >
        <template v-if="allowlist.loading.value">
          <NSpin size="small" />{{ t('common.loading') }}
        </template>
        <NButton
          v-else-if="listError(allowlist) === null"
          size="small"
          class="rg-subtle"
          @click="allowlist.loadMore()"
        >
          {{ t('common.loadMore') }}
        </NButton>
      </div>
    </section>

    <div
      v-if="requestsNotice"
      class="rg-notice requests-notice"
      :class="requestsNotice.tone"
      role="alert"
      data-testid="requests-notice"
    >
      <AppIcon
        name="warn"
        :size="16"
      />
      <span>{{ requestsNotice.text }}</span>
    </div>

    <section
      v-for="section in (['pending', 'rejected'] as const)"
      :key="section"
      class="rg-panel"
      :data-testid="`${section}-panel`"
      :aria-busy="lists[section].loading.value"
    >
      <div class="rg-panel-head">
        <div>
          <h2 class="rg-panel-title">
            <AppIcon
              :name="section === 'pending' ? 'clock' : 'cross'"
              :size="16"
            />{{ t(`access.${section}Title`) }}
          </h2>
          <p class="rg-panel-desc">
            {{ t(`access.${section}Desc`) }}
          </p>
        </div>
        <span
          v-if="section === 'pending'"
          class="badge tone-warning"
          data-testid="approve-hint"
        >
          <AppIcon
            name="warn"
            :size="12"
          />{{ t('access.approveHint') }}
        </span>
      </div>
      <div
        v-if="listError(lists[section]) !== null"
        class="rg-notice tone-red"
        role="alert"
        :data-testid="`${section}-error`"
      >
        <AppIcon
          name="warn"
          :size="16"
        />
        <span>{{ listErrorText(lists[section]) }}</span>
        <NButton
          size="small"
          @click="lists[section].retry()"
        >
          {{ t('common.retry') }}
        </NButton>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">
                {{ t('groupTerms.title') }}
              </th>
              <th scope="col">
                {{ t('groupTerms.chatId') }}
              </th>
              <th scope="col">
                {{ t('groupTerms.addedBy') }}
              </th>
              <th scope="col">
                {{ t('access.count') }}
              </th>
              <th scope="col">
                {{ t('access.lastSeen') }}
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
              v-for="r in lists[section].items.value"
              :key="r.chat_id"
              :data-testid="`${section}-${r.chat_id}`"
            >
              <td class="lead">
                <span class="title">{{ r.title || t('groupTerms.untitled') }}</span>
              </td>
              <td
                class="mono"
                :data-label="t('groupTerms.chatId')"
              >
                {{ r.chat_id }}
              </td>
              <td :data-label="t('groupTerms.addedBy')">
                <template v-if="r.added_by">
                  {{ r.added_by.display_name || r.added_by.telegram_id }}
                  <small class="mono">{{ r.added_by.telegram_id }}</small>
                </template>
                <span
                  v-else
                  class="muted"
                >{{ t('common.unknown') }}</span>
              </td>
              <td
                class="mono"
                :data-label="t('access.count')"
              >
                {{ r.count }}
              </td>
              <td
                class="mono"
                :data-label="t('access.lastSeen')"
              >
                {{ dateTime(r.last_seen_at) }}
                <small>{{ t('access.firstSeen', { time: dateTime(r.first_seen_at) }) }}</small>
              </td>
              <td class="end">
                <span
                  v-if="section === 'pending'"
                  class="rg-actions"
                >
                  <NButton
                    size="small"
                    type="primary"
                    :loading="busyKey === `approve:${r.chat_id}`"
                    :data-testid="`approve-${r.chat_id}`"
                    @click="askApprove(r)"
                  >
                    {{ t('access.approve') }}
                  </NButton>
                  <NButton
                    size="small"
                    class="rg-subtle"
                    :loading="busyKey === `reject:${r.chat_id}`"
                    :data-testid="`reject-${r.chat_id}`"
                    @click="reject(r)"
                  >
                    {{ t('access.reject') }}
                  </NButton>
                </span>
                <NButton
                  v-else
                  size="small"
                  class="rg-subtle"
                  :loading="busyKey === `restore:${r.chat_id}`"
                  :data-testid="`restore-${r.chat_id}`"
                  @click="restore(r)"
                >
                  {{ t('access.restore') }}
                </NButton>
              </td>
            </tr>
            <tr
              v-if="lists[section].done.value && lists[section].items.value.length === 0"
              class="placeholder"
              :data-testid="`${section}-empty`"
            >
              <td colspan="6">
                {{ t(`access.${section}Empty`) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div
        v-if="!lists[section].done.value"
        :ref="(el) => setSentinel(section, el)"
        class="rg-more"
      >
        <template v-if="lists[section].loading.value">
          <NSpin size="small" />{{ t('common.loading') }}
        </template>
        <NButton
          v-else-if="listError(lists[section]) === null"
          size="small"
          class="rg-subtle"
          @click="lists[section].loadMore()"
        >
          {{ t('common.loadMore') }}
        </NButton>
      </div>
    </section>
  </template>
</template>

<style scoped>
.meta {
  font-size: 11px;
}
.modes {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  padding: 15px;
}
.mode {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 12px;
  align-content: start;
  padding: 14px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--surface-2);
}
.mode.active {
  background: color-mix(in srgb, var(--accent-soft) 58%, var(--surface));
  border-color: color-mix(in srgb, var(--accent) 34%, var(--edge));
  box-shadow: inset 2px 0 var(--accent);
}
.mode-icon {
  display: grid;
  place-items: center;
  width: 34px;
  height: 34px;
  border-radius: 6px;
  border: 1px solid var(--edge);
  background: var(--side);
  color: var(--muted);
}
.mode.active .mode-icon {
  color: var(--accent);
  border-color: color-mix(in srgb, var(--accent) 30%, var(--edge));
}
.mode h3 {
  display: flex;
  align-items: center;
  gap: 7px;
  margin: 0 0 4px;
  font-size: 14px;
  font-weight: 650;
}
.mode p {
  color: var(--soft);
  font-size: 12px;
}
.mode > .n-button {
  grid-column: 2;
  justify-self: start;
}
.add {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: min(100%, 360px);
}
.add {
  align-items: flex-start;
}
.add-field {
  flex: 1;
}
.add .rg-search input {
  font-size: 12px;
}
.group-link:hover {
  color: var(--accent);
}
.requests-notice {
  margin-top: 15px;
}
@media (max-width: 650px) {
  .modes {
    grid-template-columns: 1fr;
    padding: 9px;
  }
  .add {
    width: 100%;
  }
}
</style>
