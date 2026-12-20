<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, useMessage } from 'naive-ui'
import { refreshGroupInfo, setGroupSettings } from '../api/gen/sdk.gen'
import type { GroupAdminItem, GroupSettingsInputBody } from '../api/gen/types.gen'
import { useAuthStore } from '../stores/auth'
import { unwrap } from '../api/result'
import { useGroup } from '../composables/useGroup'
import { dateTime, minutesSince, relativeTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'

type RefreshNotice = 'cooldown' | 'failed' | 'forbidden' | 'unavailable' | 'error'

type ServiceKind = GroupSettingsInputBody['delete_service_messages'][number]

const REFRESH_ACTION = 'group.info.refresh'
const SERVICE_KINDS: ServiceKind[] = ['join', 'leave', 'pin', 'chat_info', 'video_chat', 'auto_delete_timer']

const { t, locale } = useI18n()
const message = useMessage()
const auth = useAuthStore()
const { group, setGroup, reload } = useGroup()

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

onBeforeUnmount(() => clearInterval(waitTimer))
</script>

<template>
  <PageHead index="04" :section="t('group.section')" :title="group.title || t('groupTerms.untitled')">
    <span class="mono">{{ group.chat_id }}</span> · {{ t(`groupTerms.${group.type}`) }}
    <template v-if="canRefresh" #actions>
      <NButton
        type="primary"
        data-testid="refresh"
        :loading="refreshing"
        :disabled="refreshing || wait > 0"
        :title="t('group.refreshDesc')"
        @click="refresh"
      >
        <template #icon><AppIcon name="refresh" :size="15" /></template>
        {{ t('group.refresh') }}
        <span v-if="wait > 0" class="mono wait" data-testid="wait">· {{ t('group.waitSeconds', { n: wait }) }}</span>
      </NButton>
    </template>
  </PageHead>

  <div v-if="notice" class="rg-notice" :class="notice === 'cooldown' ? 'tone-warning' : 'tone-red'" role="alert" data-testid="refresh-notice">
    <AppIcon :name="notice === 'cooldown' ? 'clock' : 'warn'" :size="16" />
    <span v-if="notice === 'cooldown'">{{ t('group.cooldown', { n: wait }) }}</span>
    <span v-else-if="notice === 'failed'">{{ t('group.failed', { n: wait }) }}</span>
    <span v-else-if="notice === 'forbidden'">{{ t('group.forbidden') }}</span>
    <span v-else-if="notice === 'unavailable'">{{ t('group.refreshUnavailable') }}</span>
    <span v-else>{{ t('common.actionFailed') }}</span>
  </div>

  <div v-if="group.bot_status === 'left'" class="rg-notice tone-warning" role="status" data-testid="left-notice">
    <AppIcon name="warn" :size="16" />
    <span>{{ t('group.leftNotice') }}</span>
  </div>

  <section class="rg-panel">
    <div class="rg-panel-head">
      <h2 class="rg-panel-title"><AppIcon name="box" :size="16" />{{ t('group.info') }}</h2>
      <span class="badge" :class="group.serving ? 'tone-good' : group.bot_status === 'present' ? 'tone-warning' : ''" data-testid="serving">
        <i class="dot" />{{ group.serving ? t('groupTerms.serving') : t('groupTerms.notServing') }}
      </span>
    </div>
    <dl class="rg-dl">
      <div>
        <dt>{{ t('groupTerms.chatId') }}</dt>
        <dd class="mono" data-testid="chat-id">{{ group.chat_id }}</dd>
      </div>
      <div>
        <dt>{{ t('group.type') }}</dt>
        <dd>{{ t(`groupTerms.${group.type}`) }}</dd>
      </div>
      <div>
        <dt>{{ t('groupTerms.botStatus') }}</dt>
        <dd>{{ t(`groupTerms.${group.bot_status}`) }}</dd>
      </div>
      <div>
        <dt>{{ t('group.yourType') }}</dt>
        <dd data-testid="your-type">{{ yourType }}</dd>
      </div>
      <div>
        <dt>{{ t('groupTerms.addedBy') }}</dt>
        <dd>
          <template v-if="group.added_by">
            {{ group.added_by.display_name || group.added_by.telegram_id }}
            <span class="mono muted">{{ group.added_by.telegram_id }}</span>
          </template>
          <span v-else class="muted">{{ t('common.unknown') }}</span>
        </dd>
      </div>
      <div>
        <dt>{{ t('groupTerms.joinedAt') }}</dt>
        <dd class="mono">{{ dateTime(group.joined_at) }}</dd>
      </div>
      <div v-if="group.left_at">
        <dt>{{ t('group.leftAt') }}</dt>
        <dd class="mono">{{ dateTime(group.left_at) }}</dd>
      </div>
    </dl>
  </section>

  <section class="rg-panel">
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title"><AppIcon name="groups" :size="16" />{{ t('group.admins') }}</h2>
        <p class="rg-panel-desc">{{ t('group.adminsDesc') }}</p>
      </div>
      <span class="sync mono" data-testid="synced-at" :title="group.admins_synced_at ? dateTime(group.admins_synced_at) : undefined">
        <AppIcon name="clock" :size="13" />
        <template v-if="group.admins_synced_at">{{ t('group.syncedAt', { time: relativeTime(group.admins_synced_at, locale) }) }}</template>
        <template v-else>{{ t('group.neverSynced') }}</template>
      </span>
    </div>
    <div v-if="staleMinutes !== null" class="rg-notice tone-warning" role="status" data-testid="stale">
      <AppIcon name="clock" :size="16" />
      <span>{{ t('group.stale', { n: staleMinutes }) }}</span>
    </div>
    <div class="rg-table-wrap">
      <table class="rg-table">
        <thead>
          <tr>
            <th scope="col">{{ t('group.displayName') }}</th>
            <th scope="col">{{ t('group.telegramId') }}</th>
            <th scope="col" class="end">{{ t('groupTerms.adminType') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="a in admins" :key="a.telegram_id" :data-testid="`admin-${a.telegram_id}`">
            <td class="lead">
              <span class="person">
                <span class="avatar" aria-hidden="true">{{ Array.from(a.display_name || '?')[0]?.toUpperCase() }}</span>
                <span class="title">{{ a.display_name || a.telegram_id }}</span>
              </span>
            </td>
            <td class="mono" :data-label="t('group.telegramId')">{{ a.telegram_id }}</td>
            <td class="end">
              <span class="badge" :class="a.admin_type === 'owner' ? 'tone-accent' : ''">{{ t(`groupTerms.${a.admin_type}`) }}</span>
            </td>
          </tr>
          <tr v-if="admins.length === 0" class="placeholder" data-testid="no-admins">
            <td colspan="3">{{ t('group.noAdmins') }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <section class="rg-panel" data-testid="group-settings">
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title"><AppIcon name="settings" :size="16" />{{ t('groupSettings.title') }}</h2>
        <p class="rg-panel-desc">{{ t('groupSettings.desc') }}</p>
      </div>
    </div>
    <div v-if="!canManageSettings" class="rg-notice" role="status" data-testid="settings-readonly">
      <AppIcon name="lock" :size="16" /><span>{{ t('groupSettings.readonly') }}</span>
    </div>
    <div v-if="settingsFailed" class="rg-notice tone-red" role="alert" data-testid="settings-failed">
      <AppIcon name="warn" :size="16" /><span>{{ t('groupSettings.saveFailed') }}</span>
    </div>
    <fieldset class="gs-group">
      <legend>
        <b>{{ t('groupSettings.deleteService') }}</b>
        <small>{{ t('groupSettings.deleteServiceDesc') }}</small>
      </legend>
      <div class="gs-kinds">
        <label v-for="k in SERVICE_KINDS" :key="k" class="gs-toggle">
          <input
            type="checkbox"
            role="switch"
            class="rg-switch"
            :checked="settings.delete_service_messages.includes(k)"
            :disabled="!canManageSettings || savingSettings"
            :data-testid="`service-${k}`"
            @change="toggleKind(k, ($event.target as HTMLInputElement).checked)"
          />
          <span>{{ t(`actions.serviceKind.${k}`) }}</span>
        </label>
      </div>
    </fieldset>
    <label class="gs-toggle gs-single">
      <input
        type="checkbox"
        role="switch"
        class="rg-switch"
        :checked="settings.mute_channel_as_ban"
        :disabled="!canManageSettings || savingSettings"
        data-testid="mute-channel-as-ban"
        @change="toggleMuteAsBan(($event.target as HTMLInputElement).checked)"
      />
      <span>
        <b>{{ t('groupSettings.muteChannelAsBan') }}</b>
        <small>{{ t('groupSettings.muteChannelAsBanDesc') }}</small>
      </span>
    </label>
  </section>
</template>

<style scoped>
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
.avatar {
  display: grid;
  place-items: center;
  flex: none;
  width: 26px;
  height: 26px;
  border-radius: 5px;
  font: 650 11px var(--mono);
  background: color-mix(in srgb, var(--violet) 15%, var(--surface));
  color: var(--violet);
  border: 1px solid color-mix(in srgb, var(--violet) 25%, var(--edge));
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
}
.gs-group legend small,
.gs-single small {
  display: block;
  margin-top: 2px;
  color: var(--muted);
}
.gs-kinds {
  clear: both;
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
  gap: 8px 16px;
  margin-top: 10px;
}
.gs-toggle {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  cursor: pointer;
}
.gs-toggle:has(input:disabled) {
  cursor: default;
}
.gs-single {
  padding: 12px 15px;
}
</style>
