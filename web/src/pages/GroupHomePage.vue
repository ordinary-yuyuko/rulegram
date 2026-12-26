<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n, Translation } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { NButton, NSpin, useMessage } from 'naive-ui'
import { getGroupGrants, getGroupKv, getGroupRetention, listGroupKvBusyFailures, refreshGroupInfo, setGroupGrants, setGroupSettings, setRecordExportDelegation } from '../api/gen/sdk.gen'
import type { GrantExceptions, GrantSet, GroupAdminItem, GroupGrants, GroupKvBusyFailure, GroupKvStatus, GroupRetention as Retention, GroupSettingsInputBody, ServiceBotBody } from '../api/gen/types.gen'
import { useAuthStore } from '../stores/auth'
import { statusOf, unwrap } from '../api/result'
import { useGroup } from '../composables/useGroup'
import { dateTime, minutesSince, relativeTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import SegControl from '../components/SegControl.vue'
import GroupLLMUpstreamQuotas from '../components/llm-upstreams/GroupLLMUpstreamQuotas.vue'
import GroupRetention from '../components/retention/GroupRetention.vue'
import GroupRetentionCap from '../components/retention/GroupRetentionCap.vue'
import GroupKVLimits from '../components/kv/GroupKVLimits.vue'
import ServiceBotPanel from '../components/servicebot/ServiceBotPanel.vue'
import InstanceBotGrant from '../components/servicebot/InstanceBotGrant.vue'
import GroupLookupBudget from '../components/grants/GroupLookupBudget.vue'
import MainBotStrip from '../components/servicebot/MainBotStrip.vue'

type RefreshNotice = 'cooldown' | 'failed' | 'forbidden' | 'unavailable' | 'error'

type ServiceKind = GroupSettingsInputBody['delete_service_messages'][number]
type GrantItem = keyof GrantSet
type GrantChoice = 'default' | 'allow' | 'deny'

const REFRESH_ACTION = 'group.info.refresh'
const SERVICE_KINDS: ServiceKind[] = ['join', 'leave', 'pin', 'chat_info', 'video_chat', 'auto_delete_timer']
const GRANT_ITEMS: GrantItem[] = ['references', 'public_pages', 'images', 'personal_channel', 'image_storage']
const GRANT_CHOICES: { value: GrantChoice; label: string }[] = [
  { value: 'default', label: 'group.grantFollow' },
  { value: 'allow', label: 'group.grantAllow' },
  { value: 'deny', label: 'group.grantDeny' },
]

const i18n = useI18n()
const { t, locale } = i18n
const te = (key: string) => i18n.te(key)
const message = useMessage()
const auth = useAuthStore()
const { group, setGroup, reload } = useGroup()
const serviceBotPanel = ref<InstanceType<typeof ServiceBotPanel> | null>(null)
const serviceBotView = ref<ServiceBotBody | null>(null)

const refreshing = ref(false)
const wait = ref(0)
const notice = ref<RefreshNotice | null>(null)
let waitTimer: ReturnType<typeof setInterval> | undefined

const canRefresh = computed(() => (group.value.allowed_actions ?? []).includes(REFRESH_ACTION))
const admins = computed(() =>
  [...(group.value.admins ?? [])].sort(
    (a: GroupAdminItem, b: GroupAdminItem) =>
      Number(b.admin_type === 'owner') - Number(a.admin_type === 'owner') || a.display_name.localeCompare(b.display_name),
  ),
)
const yourType = computed(() => {
  const type = group.value.admin_type as GroupAdminItem['admin_type'] | null
  if (type) return t(`groupTerms.${type}`)
  return auth.me?.is_root ? t('group.rootViewer') : t('common.unknown')
})
const notServingReason = computed(() => {
  const r = group.value.serving ? null : group.value.not_serving_reason
  return r && te(`serviceBot.reason.${r}`) ? t(`serviceBot.reason.${r}`) : null
})
const staleMinutes = computed(() =>
  group.value.admins_stale && group.value.admins_synced_at ? minutesSince(group.value.admins_synced_at) : null,
)

function startWait(seconds: number) {
  clearInterval(waitTimer)
  wait.value = Math.max(0, Math.ceil(seconds))
  if (wait.value === 0) return
  waitTimer = setInterval(() => {
    wait.value = Math.max(0, wait.value - 1)
    if (wait.value > 0) return
    clearInterval(waitTimer)
    if (notice.value === 'cooldown' || notice.value === 'failed') notice.value = null
  }, 1000)
}

async function refresh() {
  refreshing.value = true
  notice.value = null
  try {
    const { data, response } = await refreshGroupInfo({ path: { group_id: group.value.id } })
    if (response?.status === 404) {
      await reload()
      return
    }
    if (!response?.ok || !data) {
      notice.value = response?.status === 403 ? 'forbidden' : response?.status === 503 ? 'unavailable' : 'error'
      return
    }
    setGroup(data.group)
    startWait(data.retry_after_seconds)
    if (data.result === 'refreshed') message.success(t('group.refreshed'))
    else notice.value = data.result
  } catch {
    notice.value = 'error'
  } finally {
    refreshing.value = false
  }
}

const canManageSettings = computed(() => (group.value.allowed_actions ?? []).includes('group.settings.manage'))
const savedSettings = computed<GroupSettingsInputBody>(() => ({
  delete_service_messages: group.value.settings?.delete_service_messages ?? [],
  mute_channel_as_ban: group.value.settings?.mute_channel_as_ban ?? false,
}))
const draft = ref<GroupSettingsInputBody | null>(null)
const settings = computed(() => draft.value ?? savedSettings.value)
const savingSettings = ref(false)
const settingsFailed = ref(false)

async function saveSettings(next: GroupSettingsInputBody) {
  draft.value = next
  settingsFailed.value = false
  savingSettings.value = true
  try {
    const body = unwrap(await setGroupSettings({ path: { group_id: group.value.id }, body: next }))
    setGroup({ ...group.value, settings: body })
    message.success(t('groupSettings.saved'))
  } catch {
    settingsFailed.value = true
  } finally {
    draft.value = null
    savingSettings.value = false
  }
}

function toggleKind(kind: ServiceKind, on: boolean) {
  const cur = settings.value.delete_service_messages
  const kinds = on ? SERVICE_KINDS.filter((k) => k === kind || cur.includes(k)) : cur.filter((k) => k !== kind)
  void saveSettings({ ...settings.value, delete_service_messages: kinds })
}

function toggleMuteAsBan(on: boolean) {
  void saveSettings({ ...settings.value, mute_channel_as_ban: on })
}

const exportsAvailable = computed(() => group.value.record_exports?.available ?? false)
const canDelegateExports = computed(() => (group.value.allowed_actions ?? []).includes('group.records.export.delegate'))
const delegationDraft = ref<boolean | null>(null)
const exportDelegation = computed(() => delegationDraft.value ?? group.value.record_exports?.delegation ?? false)
const savingDelegation = ref(false)
const delegationFailed = ref(false)

async function toggleExportDelegation(enabled: boolean) {
  delegationDraft.value = enabled
  delegationFailed.value = false
  savingDelegation.value = true
  try {
    const body = unwrap(await setRecordExportDelegation({ path: { group_id: group.value.id }, body: { enabled } }))
    setGroup({ ...group.value, record_exports: { ...group.value.record_exports, delegation: body.enabled } })
    message.success(t(body.enabled ? 'groupSettings.recordExportDelegationOn' : 'groupSettings.recordExportDelegationOff'))
  } catch {
    delegationFailed.value = true
  } finally {
    delegationDraft.value = null
    savingDelegation.value = false
  }
}

const isRoot = computed(() => !!auth.me?.is_root)
const grants = ref<GroupGrants | null>(null)
const grantsDraft = ref<GrantExceptions | null>(null)
const grantsLoading = ref(false)
const grantsLoadFailed = ref(false)
const grantsSaving = ref(false)
const grantsSaveFailed = ref(false)
const exceptions = computed(() => grantsDraft.value ?? grants.value?.exceptions ?? null)

function choiceOf(v: boolean | null | undefined): GrantChoice {
  return v === true ? 'allow' : v === false ? 'deny' : 'default'
}

function allowedText(v: boolean) {
  return v ? t('group.grantAllowed') : t('group.grantDenied')
}

async function loadGrants() {
  grantsLoading.value = true
  try {
    grants.value = unwrap(await getGroupGrants({ path: { group_id: group.value.id } }))
    grantsLoadFailed.value = false
  } catch {
    grantsLoadFailed.value = true
  } finally {
    grantsLoading.value = false
  }
}

async function chooseGrant(item: GrantItem, choice: GrantChoice) {
  const cur = exceptions.value
  if (!cur || grantsSaving.value || choiceOf(cur[item]) === choice) return
  const next: GrantExceptions = { ...cur, [item]: choice === 'default' ? null : choice === 'allow' }
  grantsDraft.value = next
  grantsSaveFailed.value = false
  grantsSaving.value = true
  try {
    grants.value = unwrap(await setGroupGrants({ path: { group_id: group.value.id }, body: next }))
    message.success(t('groupSettings.saved'))
  } catch {
    grantsSaveFailed.value = true
  } finally {
    grantsDraft.value = null
    grantsSaving.value = false
  }
}

function grantOptions(item: GrantItem) {
  return GRANT_CHOICES.map((c) => ({
    value: c.value,
    label: t(c.label),
    note: c.value === 'default' && grants.value ? t('group.grantFollowIs', { value: allowedText(grants.value.defaults[item]) }) : undefined,
    testid: `grant-${item}-${c.value}`,
  }))
}

watch(
  [isRoot, () => group.value.id],
  ([root]) => {
    grants.value = null
    if (root) void loadGrants()
  },
  { immediate: true },
)

const canManageRetention = computed(() => (group.value.allowed_actions ?? []).includes('group.retention.manage'))
const retention = ref<Retention | null>(null)
const retentionFailed = ref(false)
const retentionHidden = ref(false)

async function loadRetention() {
  const id = group.value.id
  retentionFailed.value = false
  try {
    const r = unwrap(await getGroupRetention({ path: { group_id: id } }))
    if (id === group.value.id) retention.value = r
  } catch (err) {
    if (id !== group.value.id) return
    const status = statusOf(err)
    if (status === 403 || status === 404) retentionHidden.value = true
    else retentionFailed.value = true
  }
}

watch(
  () => group.value.id,
  () => {
    retention.value = null
    retentionHidden.value = false
    void loadRetention()
  },
  { immediate: true },
)

onBeforeUnmount(() => { clearInterval(waitTimer); })

const busyFailures = ref<GroupKvBusyFailure[]>([])
const kvStatus = ref<GroupKvStatus | null>(null)
const canViewBlueprints = computed(() => (group.value.allowed_actions ?? []).includes('group.blueprints.view'))
const canViewKV = computed(() => (group.value.allowed_actions ?? []).includes('group.kv.view'))

async function loadBusyFailures() {
  const id = group.value.id
  try {
    const items = unwrap(await listGroupKvBusyFailures({ path: { group_id: id } })).items ?? []
    if (id === group.value.id) busyFailures.value = items
  } catch {
    if (id === group.value.id) busyFailures.value = []
  }
}

async function loadKVStatus() {
  const id = group.value.id
  try {
    const s = unwrap(await getGroupKv({ path: { group_id: id } }))
    if (id === group.value.id) kvStatus.value = s
  } catch {
    if (id === group.value.id) kvStatus.value = null
  }
}

watch(
  [() => group.value.id, canViewBlueprints],
  ([, can]) => {
    busyFailures.value = []
    if (can) void loadBusyFailures()
  },
  { immediate: true },
)

function onKVLimitsSaved() {
  if (canViewKV.value) void loadKVStatus()
}

const toc = computed(() =>
  [
    { id: 'group-info', label: t('group.info') },
    { id: 'group-service-bot', label: t('serviceBot.title') },
    { id: 'group-admins', label: t('group.admins') },
    { id: 'group-settings', label: t('groupSettings.title') },
    { id: 'group-retention', label: t('retention.title'), hidden: retentionHidden.value },
    { id: 'group-grants', label: t('group.grantsTitle') },
    { id: 'group-llm-quotas', label: t('llmUpstreams.groupQuotas.title') },
    { id: 'group-retention-cap', label: t('retention.capTitle'), hidden: retentionHidden.value },
    { id: 'group-kv-limits', label: t('group.kvLimits.title') },
  ].filter((s) => !s.hidden),
)

function jump(id: string) {
  const el = document.getElementById(id)
  if (!el) return
  el.scrollIntoView({ block: 'start' })
  const head = el.querySelector<HTMLElement>('.rg-panel-title')
  if (head) {
    head.tabIndex = -1
    head.focus({ preventScroll: true })
  }
}

watch(
  [() => group.value.id, canViewKV],
  ([, can]) => {
    kvStatus.value = null
    if (can) void loadKVStatus()
  },
  { immediate: true },
)
</script>

<template>
  <PageHead
    index="04"
    :section="t('group.section')"
    :title="group.title || t('groupTerms.untitled')"
  >
    <span class="mono">{{ group.chat_id }}</span> · {{ t(`groupTerms.${group.type}`) }}
    <template
      v-if="canRefresh"
      #actions
    >
      <NButton
        type="primary"
        data-testid="refresh"
        :loading="refreshing"
        :disabled="refreshing || wait > 0"
        :title="t('group.refreshDesc')"
        @click="refresh"
      >
        <template #icon>
          <AppIcon
            name="refresh"
            :size="15"
          />
        </template>
        {{ t('group.refresh') }}
        <span
          v-if="wait > 0"
          class="mono wait"
          data-testid="wait"
        >· {{ t('group.waitSeconds', { n: wait }) }}</span>
      </NButton>
    </template>
  </PageHead>

  <div
    v-if="notice"
    class="rg-notice"
    :class="notice === 'cooldown' ? 'tone-warning' : 'tone-red'"
    data-testid="refresh-notice"
  >
    <AppIcon
      :name="notice === 'cooldown' ? 'clock' : 'warn'"
      :size="16"
    />
    <template v-if="notice === 'cooldown' || notice === 'failed'">
      <span
        class="sr-only"
        role="alert"
      >{{ t(notice === 'cooldown' ? 'group.cooldownSr' : 'group.failedSr') }}</span>
      <span aria-hidden="true">{{ t(notice === 'cooldown' ? 'group.cooldown' : 'group.failed', { n: wait }) }}</span>
    </template>
    <span
      v-else
      role="alert"
    >{{ notice === 'forbidden' ? t('group.forbidden') : notice === 'unavailable' ? t('group.refreshUnavailable') : t('common.actionFailed') }}</span>
  </div>

  <div
    v-if="group.bot_status === 'left'"
    class="rg-notice tone-warning"
    role="status"
    data-testid="left-notice"
  >
    <AppIcon
      name="warn"
      :size="16"
    />
    <span>{{ t('group.leftNotice') }}</span>
  </div>

  <div
    v-if="busyFailures.length"
    class="rg-notice tone-warning kv-notice"
    role="status"
    data-testid="kv-busy-notice"
  >
    <AppIcon
      name="warn"
      :size="16"
    />
    <div class="kv-busy">
      <b>{{ t('group.kvBusyTitle') }}</b>
      <ul>
        <li
          v-for="(f, i) in busyFailures"
          :key="`${f.blueprint_id}-${f.node_id}`"
          :data-testid="`kv-busy-item-${i}`"
        >
          <Translation
            keypath="blueprints.kvBusyFailure"
            tag="span"
            scope="global"
          >
            <template #blueprint>
              <RouterLink
                :to="`/groups/${group.id}/blueprints/${f.blueprint_id}`"
                class="rg-link rg-link-inline"
                data-testid="kv-busy-blueprint"
              >{{ f.blueprint_name }}</RouterLink>
            </template>
            <template #node>
              {{ f.node_name || f.node_id }}
            </template>
            <template #time>
              <time
                :datetime="f.at"
                :title="dateTime(f.at)"
              >{{ relativeTime(f.at, locale) }}</time>
            </template>
          </Translation>
        </li>
      </ul>
    </div>
    <RouterLink
      :to="`/groups/${group.id}/kv`"
      class="rg-link kv-link"
      data-testid="kv-busy-link"
    >{{ t('group.kvOpen') }}<AppIcon
      name="arrow"
      :size="13"
    /></RouterLink>
  </div>

  <div
    v-if="kvStatus?.full"
    class="rg-notice tone-warning"
    role="status"
    data-testid="kv-full-notice"
  >
    <AppIcon
      name="warn"
      :size="16"
    />
    <span>{{ t('group.kvFull', { used: kvStatus.used, limit: kvStatus.limit }) }}</span>
    <RouterLink
      :to="`/groups/${group.id}/kv`"
      class="rg-link kv-link"
      data-testid="kv-full-link"
    >{{ t('group.kvOpen') }}<AppIcon
      name="arrow"
      :size="13"
    /></RouterLink>
  </div>

  <nav
    v-if="isRoot"
    class="home-toc"
    :aria-label="t('group.toc')"
    data-testid="home-toc"
  >
    <a
      v-for="s in toc"
      :key="s.id"
      :href="`#${s.id}`"
      class="rg-link"
      @click.prevent="jump(s.id)"
    >{{ s.label }}</a>
  </nav>

  <section
    id="group-info"
    class="rg-panel"
  >
    <div class="rg-panel-head">
      <h2 class="rg-panel-title">
        <AppIcon
          name="box"
          :size="16"
        />{{ t('group.info') }}
      </h2>
      <span
        class="badge"
        :class="group.serving ? 'tone-good' : group.bot_status === 'present' ? 'tone-warning' : ''"
        data-testid="serving"
      >
        <i class="dot" />{{ group.serving ? t('groupTerms.serving') : t('groupTerms.notServing') }}
        <template v-if="notServingReason">· {{ notServingReason }}</template>
      </span>
    </div>
    <dl class="rg-dl">
      <div>
        <dt>{{ t('groupTerms.chatId') }}</dt>
        <dd
          class="mono"
          data-testid="chat-id"
        >
          {{ group.chat_id }}
        </dd>
      </div>
      <div>
        <dt>{{ t('group.type') }}</dt>
        <dd>{{ t(`groupTerms.${group.type}`) }}</dd>
      </div>
      <div>
        <dt>{{ t('group.yourType') }}</dt>
        <dd data-testid="your-type">
          {{ yourType }}
        </dd>
      </div>
      <div>
        <dt>{{ t('groupTerms.addedBy') }}</dt>
        <dd>
          <template v-if="group.added_by">
            {{ group.added_by.display_name || group.added_by.telegram_id }}
            <span class="mono muted">{{ group.added_by.telegram_id }}</span>
          </template>
          <span
            v-else
            class="muted"
          >{{ t('common.unknown') }}</span>
        </dd>
      </div>
      <div>
        <dt>{{ t('groupTerms.joinedAt') }}</dt>
        <dd class="mono">
          {{ dateTime(group.joined_at) }}
        </dd>
      </div>
      <div v-if="group.left_at">
        <dt>{{ t('group.leftAt') }}</dt>
        <dd class="mono">
          {{ dateTime(group.left_at) }}
        </dd>
      </div>
    </dl>
    <MainBotStrip
      :status="group.bot_status"
      :view="serviceBotView"
    />
  </section>

  <ServiceBotPanel
    id="group-service-bot"
    ref="serviceBotPanel"
    @view="serviceBotView = $event"
  />

  <section
    id="group-admins"
    class="rg-panel"
  >
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title">
          <AppIcon
            name="groups"
            :size="16"
          />{{ t('group.admins') }}
        </h2>
        <p class="rg-panel-desc">
          {{ t('group.adminsDesc') }}
        </p>
      </div>
      <span
        class="sync mono"
        data-testid="synced-at"
        :title="group.admins_synced_at ? dateTime(group.admins_synced_at) : undefined"
      >
        <AppIcon
          name="clock"
          :size="13"
        />
        <template v-if="group.admins_synced_at">{{ t('group.syncedAt', { time: relativeTime(group.admins_synced_at, locale) }) }}</template>
        <template v-else>{{ t('group.neverSynced') }}</template>
      </span>
    </div>
    <div
      v-if="staleMinutes !== null"
      class="rg-notice tone-warning"
      role="status"
      data-testid="stale"
    >
      <AppIcon
        name="clock"
        :size="16"
      />
      <span>{{ t('group.stale', { n: staleMinutes }) }}</span>
    </div>
    <div class="rg-table-wrap">
      <table class="rg-table">
        <thead>
          <tr>
            <th scope="col">
              {{ t('group.displayName') }}
            </th>
            <th scope="col">
              {{ t('group.telegramId') }}
            </th>
            <th
              scope="col"
              class="end"
            >
              {{ t('groupTerms.adminType') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="a in admins"
            :key="a.telegram_id"
            :data-testid="`admin-${a.telegram_id}`"
          >
            <td class="lead">
              <span class="person">
                <span
                  class="rg-avatar"
                  aria-hidden="true"
                >{{ Array.from(a.display_name || '?')[0]?.toUpperCase() }}</span>
                <span class="title">{{ a.display_name || a.telegram_id }}</span>
              </span>
            </td>
            <td
              class="mono"
              :data-label="t('group.telegramId')"
            >
              {{ a.telegram_id }}
            </td>
            <td class="end">
              <span
                class="badge"
                :class="a.admin_type === 'owner' ? 'tone-accent' : ''"
              >{{ t(`groupTerms.${a.admin_type}`) }}</span>
            </td>
          </tr>
          <tr
            v-if="admins.length === 0"
            class="placeholder"
            data-testid="no-admins"
          >
            <td colspan="3">
              {{ t('group.noAdmins') }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <section
    id="group-settings"
    class="rg-panel"
    data-testid="group-settings"
  >
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title">
          <AppIcon
            name="settings"
            :size="16"
          />{{ t('groupSettings.title') }}
        </h2>
        <p class="rg-panel-desc">
          {{ t('groupSettings.desc') }}
        </p>
      </div>
    </div>
    <div
      v-if="!canManageSettings"
      class="rg-notice"
      role="status"
      data-testid="settings-readonly"
    >
      <AppIcon
        name="lock"
        :size="16"
      /><span>{{ t('groupSettings.readonly') }}</span>
    </div>
    <div
      v-if="settingsFailed"
      class="rg-notice tone-red"
      role="alert"
      data-testid="settings-failed"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ t('groupSettings.saveFailed') }}</span>
    </div>
    <fieldset class="gs-group">
      <legend>
        <b>{{ t('groupSettings.deleteService') }}</b>
        <small>{{ t('groupSettings.deleteServiceDesc') }}</small>
      </legend>
      <div class="gs-kinds">
        <label
          v-for="k in SERVICE_KINDS"
          :key="k"
          class="gs-toggle"
        >
          <input
            type="checkbox"
            role="switch"
            class="rg-switch"
            :checked="settings.delete_service_messages.includes(k)"
            :disabled="!canManageSettings || savingSettings"
            :data-testid="`service-${k}`"
            @change="toggleKind(k, ($event.target as HTMLInputElement).checked)"
          >
          <span>{{ t(`actions.serviceKind.${k}`) }}</span>
        </label>
      </div>
    </fieldset>
    <label class="rg-toggle gs-single">
      <input
        type="checkbox"
        role="switch"
        class="rg-switch"
        :checked="settings.mute_channel_as_ban"
        :disabled="!canManageSettings || savingSettings"
        data-testid="mute-channel-as-ban"
        @change="toggleMuteAsBan(($event.target as HTMLInputElement).checked)"
      >
      <span>
        <b>{{ t('groupSettings.muteChannelAsBan') }}</b>
        <small>{{ t('groupSettings.muteChannelAsBanDesc') }}</small>
      </span>
    </label>
    <div
      v-if="exportsAvailable"
      class="gs-export"
      data-testid="record-export-delegation-row"
    >
      <div
        v-if="delegationFailed"
        class="rg-notice tone-red"
        role="alert"
        data-testid="record-export-delegation-failed"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('groupSettings.recordExportDelegationFailed') }}</span>
      </div>
      <label
        v-if="canDelegateExports"
        class="rg-toggle gs-single"
      >
        <input
          type="checkbox"
          role="switch"
          class="rg-switch"
          :checked="exportDelegation"
          :disabled="savingDelegation"
          data-testid="record-export-delegation"
          @change="toggleExportDelegation(($event.target as HTMLInputElement).checked)"
        >
        <span>
          <b>{{ t('groupSettings.recordExportDelegation') }}</b>
          <small>{{ t('groupSettings.recordExportDelegationDesc') }}</small>
        </span>
      </label>
      <div
        v-else
        class="gs-single gs-readonly"
      >
        <b>{{ t('groupSettings.recordExportDelegation') }}</b>
        <small>{{ t('groupSettings.recordExportDelegationDesc') }}</small>
        <p
          class="gs-state"
          data-testid="record-export-delegation-state"
        >
          <AppIcon
            :name="exportDelegation ? 'check' : 'lock'"
            :size="13"
          />
          <span>{{ t(exportDelegation ? 'groupSettings.recordExportDelegationStateOn' : 'groupSettings.recordExportDelegationStateOff') }}</span>
          <span class="gs-who">· {{ t('groupSettings.recordExportDelegationReadonly') }}</span>
        </p>
      </div>
    </div>
  </section>
  <GroupRetention
    v-if="!retentionHidden"
    id="group-retention"
    v-model:retention="retention"
    :group-id="group.id"
    :failed="retentionFailed"
    :can-manage="canManageRetention"
    @retry="loadRetention"
  />
  <section
    v-if="isRoot"
    id="group-grants"
    class="rg-panel"
    data-testid="group-grants"
    :aria-busy="grantsLoading || grantsSaving"
  >
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title">
          <AppIcon
            name="lock"
            :size="16"
          />{{ t('group.grantsTitle') }}
        </h2>
        <p class="rg-panel-desc">
          {{ t('group.grantsDesc') }}
        </p>
      </div>
      <span
        v-if="grants?.custom"
        class="badge tone-warning"
        data-testid="grants-custom"
      >{{ t('group.grantsCustom') }}</span>
    </div>
    <div
      v-if="grantsLoadFailed"
      class="rg-notice tone-red"
      role="alert"
      data-testid="grants-load-failed"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ t('group.grantsLoadFailed') }}</span>
      <NButton
        size="small"
        :loading="grantsLoading"
        @click="loadGrants"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>
    <template v-else-if="grants && exceptions">
      <div
        v-if="grantsSaveFailed"
        class="rg-notice tone-red"
        role="alert"
        data-testid="grants-save-failed"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('group.grantsSaveFailed') }}</span>
      </div>
      <ul class="gg-list">
        <li
          v-for="item in GRANT_ITEMS"
          :key="item"
          class="gg-row"
          :data-testid="`grant-${item}`"
        >
          <div class="gg-name">
            <b :id="`gg-${item}`">{{ t(`blueprintTerms.grant.${item}`) }}</b>
            <small>{{ t(`rootSettings.grantDesc.${item}`) }}</small>
          </div>
          <SegControl
            :model-value="choiceOf(exceptions[item])"
            :options="grantOptions(item)"
            :aria-labelledby="`gg-${item}`"
            :disabled="grantsSaving"
            @update:model-value="(c: GrantChoice) => chooseGrant(item, c)"
          />
          <span class="gg-effective">
            <span class="gg-effective-h">{{ t('group.grantEffective') }}</span>
            <span
              class="badge compact"
              :class="grants.effective[item] ? 'tone-good' : ''"
              :data-testid="`grant-${item}-effective`"
            >{{
              allowedText(grants.effective[item])
            }}</span>
          </span>
        </li>
      </ul>
    </template>
    <div
      v-else
      class="rg-more"
    >
      <NSpin size="small" />
    </div>
    <GroupLookupBudget :group-id="group.id" />
    <InstanceBotGrant
      :group-id="group.id"
      @changed="serviceBotPanel?.load()"
    />
  </section>
  <GroupLLMUpstreamQuotas
    v-if="isRoot"
    id="group-llm-quotas"
    :group-id="group.id"
  />
  <GroupRetentionCap
    v-if="isRoot && !retentionHidden"
    id="group-retention-cap"
    v-model:retention="retention"
    :group-id="group.id"
    :failed="retentionFailed"
    @retry="loadRetention"
  />
  <GroupKVLimits
    v-if="isRoot"
    id="group-kv-limits"
    :group-id="group.id"
    @saved="onKVLimitsSaved"
  />
</template>

<style scoped>
.kv-notice {
  align-items: flex-start;
}
.kv-notice > .icon {
  margin-top: 1px;
}
.kv-busy {
  display: grid;
  gap: 3px;
  min-width: 0;
}
.kv-busy b {
  font-weight: 600;
}
.kv-busy ul {
  display: grid;
  gap: 2px;
  margin: 0;
  padding: 0;
  list-style: none;
  color: var(--soft);
}
.kv-busy time {
  color: var(--tone);
}
.kv-link {
  flex: none;
  margin-left: auto;
  white-space: nowrap;
}
.wait {
  margin-left: 6px;
  font-weight: 500;
  opacity: 0.85;
}
.sync {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--muted);
  font-size: 11px;
  white-space: nowrap;
}
.person {
  display: flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
}
.gs-group {
  margin: 0;
  padding: 12px 15px;
  border: 0;
  border-bottom: 1px solid var(--edge);
}
.gs-group legend {
  float: left;
  width: 100%;
  padding: 0;
}
.gs-group legend b,
.gs-single b {
  display: block;
  color: var(--ink);
  font-weight: 600;
}
.gs-group legend small,
.gs-single small {
  display: block;
  margin-top: 2px;
  color: var(--muted);
}
.gs-kinds {
  clear: both;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 12px;
}
.gs-toggle {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  cursor: pointer;
}
.gs-kinds .gs-toggle {
  align-items: center;
  padding: 6px 11px 6px 8px;
  border: 1px solid var(--edge);
  border-radius: 6px;
  background: var(--surface-2);
  color: var(--soft);
  font-size: 13px;
  transition: background-color 0.16s, border-color 0.16s, color 0.16s;
}
.gs-kinds .gs-toggle:hover:not(:has(input:disabled)) {
  border-color: var(--edge-strong);
}
.gs-kinds .gs-toggle:has(input:checked) {
  border-color: color-mix(in srgb, var(--accent) 45%, var(--edge));
  background: color-mix(in srgb, var(--accent-soft) 60%, var(--surface));
  color: var(--ink);
}
.gs-toggle:has(input:disabled) {
  cursor: default;
}
@media (prefers-reduced-motion: reduce) {
  .gs-kinds .gs-toggle {
    transition: none;
  }
}
.gs-single {
  padding: 12px 15px;
}
.gs-export {
  border-top: 1px solid var(--edge);
}
.home-toc {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 16px;
  margin: 0 0 12px;
  font-size: 12px;
}
.home-toc a::before {
  content: '§';
  margin-right: 3px;
  color: var(--muted);
  font-family: var(--display);
}
.gs-state {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin: 8px 0 0;
  color: var(--soft);
  font-size: 12px;
}
.gs-who {
  color: var(--muted);
}
.gg-list {
  margin: 0;
  padding: 0;
  list-style: none;
}
.gg-row {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) auto minmax(92px, auto);
  align-items: center;
  gap: 10px 18px;
  padding: 11px 15px;
}
.gg-row + .gg-row {
  border-top: 1px solid var(--edge);
}
@media (min-width: 651px) {
  .gg-list {
    display: grid;
    grid-template-columns: minmax(180px, 1fr) auto minmax(92px, auto);
  }
  .gg-row {
    grid-column: 1 / -1;
    grid-template-columns: subgrid;
    column-gap: 18px;
  }
}
.gg-name b {
  display: block;
  color: var(--ink);
}
.gg-name small {
  display: block;
  margin-top: 2px;
  color: var(--muted);
}
.gg-effective {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
}
.gg-effective-h {
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.03em;
}
@media (max-width: 650px) {
  .gs-group,
  .gs-single,
  .gg-row {
    padding-inline: 9px;
  }
  .gg-row {
    grid-template-columns: 1fr;
  }
  .gg-effective {
    justify-content: flex-start;
  }
}
</style>
