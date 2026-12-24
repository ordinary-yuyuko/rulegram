<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useDialog, useMessage } from 'naive-ui'
import { clearGroupServiceBot, getGroupServiceBot, setGroupServiceBot, setSendNodesDelegation, setServiceBotDelegation } from '../../api/gen/sdk.gen'
import type { ServiceBotBody, ServiceBotCandidate, ServiceBotCurrent } from '../../api/gen/types.gen'
import { HttpError, unwrap } from '../../api/result'
import { useGroup } from '../../composables/useGroup'
import { dateTime, relativeTime } from '../../format'
import AppIcon from '../AppIcon.vue'

type Bot = Pick<ServiceBotCandidate, 'kind' | 'bot_id' | 'username' | 'name'>

const { t, te, locale } = useI18n()
const message = useMessage()
const dialog = useDialog()
const { group, setGroup } = useGroup()

const view = ref<ServiceBotBody | null>(null)
const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const choiceDraft = ref<string | null>(null)
const actionError = ref<string | null>(null)

const actions = computed(() => group.value.allowed_actions ?? [])
const canManage = computed(() => actions.value.includes('group.service_bot.manage'))
const canDelegate = computed(() => actions.value.includes('group.service_bot.delegate'))

function keyOf(b: Pick<Bot, 'kind' | 'bot_id'>) {
  return b.kind === 'instance' ? 'instance' : `user:${b.bot_id}`
}

function nameOf(b: Bot) {
  if (b.kind === 'instance') return t('serviceBot.instanceBot')
  if (b.username) return `@${b.username}`
  return b.name || String(b.bot_id)
}

function optionText(c: ServiceBotCandidate) {
  const base = c.kind === 'instance' && c.username ? `${nameOf(c)} · @${c.username}` : c.kind === 'user' && c.name && c.username ? `${nameOf(c)} · ${c.name}` : nameOf(c)
  if (c.selectable) return base
  return t('serviceBot.optionUnavailable', { name: base, why: reasonText(c.why) })
}

function reasonText(why: string | null | undefined) {
  if (why && te(`serviceBot.reason.${why}`)) return t(`serviceBot.reason.${why}`)
  return t('common.unknown')
}

function presenceText(status: string | null | undefined) {
  return status === 'present' ? t('serviceBot.present') : status === 'left' ? t('serviceBot.left') : t('serviceBot.statusUnknown')
}

function presenceTone(status: string | null | undefined) {
  return status === 'present' ? 'tone-good' : status === 'left' ? 'tone-warning' : ''
}

const candidates = computed(() => view.value?.candidates ?? [])
const current = computed<ServiceBotCurrent | undefined>(() => view.value?.current)
const currentKey = computed(() => (current.value ? keyOf(current.value) : ''))
const choice = computed(() => choiceDraft.value ?? currentKey.value)
const mainBotUsername = computed(() => candidates.value.find((c) => c.kind === 'instance')?.username ?? null)
const reason = computed(() => (view.value && !view.value.serving ? view.value.not_serving_reason : null))
const inGroup = computed(() => !!current.value && current.value.status !== 'left')
const notAdmin = computed(() => inGroup.value && current.value?.is_admin === false)
const privacyOn = computed(() => notAdmin.value && current.value?.reads_all_messages === false)
const dmLink = computed(() => (inGroup.value ? current.value?.dm_link || null : null))
const currentHandle = computed(() => {
  const c = current.value
  if (!c) return ''
  return c.username ? `@${c.username}` : nameOf(c)
})
const unboundReason = computed(() => {
  const r = view.value?.unbound_reason
  if (!r) return null
  return te(`serviceBot.unboundReason.${r}`) ? t(`serviceBot.unboundReason.${r}`) : r
})

function syncGroup(body: ServiceBotBody) {
  view.value = body
  setGroup({
    ...group.value,
    serving: body.serving,
    not_serving_reason: body.not_serving_reason,
    service_bot: {
      ...group.value.service_bot,
      kind: body.current?.kind ?? null,
      bot_id: body.current?.bot_id ?? null,
      username: body.current?.username ?? null,
      implicit: body.implicit,
    },
  })
}

async function load() {
  const id = group.value.id
  loading.value = true
  try {
    const body = unwrap(await getGroupServiceBot({ path: { group_id: id } }))
    if (id !== group.value.id) return
    view.value = body
    loadFailed.value = false
  } catch {
    if (id === group.value.id) loadFailed.value = true
  } finally {
    loading.value = false
  }
}

function errorText(err: unknown, fallback: string) {
  if (!(err instanceof HttpError)) return t(fallback)
  if (err.status === 403) return t('serviceBot.forbidden')
  if (err.status === 503 && err.reason === 'bot_check_failed') return t('serviceBot.checkFailed')
  if (err.status === 409 && err.reason && te(`serviceBot.reason.${err.reason}`)) return t('serviceBot.conflict', { why: t(`serviceBot.reason.${err.reason}`) })
  return t(fallback)
}

async function choose(key: string) {
  const c = candidates.value.find((x) => keyOf(x) === key)
  if (!c || !c.selectable || saving.value || key === currentKey.value) return
  choiceDraft.value = key
  actionError.value = null
  saving.value = true
  try {
    const body = unwrap(await setGroupServiceBot({ path: { group_id: group.value.id }, body: { kind: c.kind, bot_id: c.kind === 'instance' ? null : c.bot_id } }))
    syncGroup(body)
    message.success(t('serviceBot.saved', { name: nameOf(c) }))
  } catch (err) {
    actionError.value = errorText(err, 'serviceBot.saveFailed')
    if (err instanceof HttpError && err.status === 409) void load()
  } finally {
    choiceDraft.value = null
    saving.value = false
  }
}

async function unbind() {
  actionError.value = null
  saving.value = true
  try {
    syncGroup(unwrap(await clearGroupServiceBot({ path: { group_id: group.value.id } })))
    message.success(t('serviceBot.unbound'))
  } catch (err) {
    actionError.value = errorText(err, 'serviceBot.unbindFailed')
  } finally {
    saving.value = false
  }
}

function confirmUnbind() {
  dialog.warning({
    title: t('serviceBot.unbindTitle'),
    content: t('serviceBot.unbindConfirm'),
    positiveText: t('serviceBot.unbind'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => unbind(),
  })
}

type SwitchKey = 'serviceBot' | 'sendNodes'

const SWITCHES: { key: SwitchKey; testid: string; text: string }[] = [
  { key: 'serviceBot', testid: 'service-bot-delegation', text: 'delegation' },
  { key: 'sendNodes', testid: 'send-nodes-delegation', text: 'sendNodesDelegation' },
]

const switchDraft = ref<Partial<Record<SwitchKey, boolean>>>({})
const switchSaving = ref<Partial<Record<SwitchKey, boolean>>>({})
const switchFailed = ref<Partial<Record<SwitchKey, boolean>>>({})

function switchValue(key: SwitchKey) {
  const saved = key === 'serviceBot' ? group.value.service_bot?.delegation : group.value.send_nodes?.delegation
  return switchDraft.value[key] ?? !!saved
}

async function writeSwitch(key: SwitchKey, enabled: boolean) {
  const path = { group_id: group.value.id }
  if (key === 'serviceBot') {
    const body = unwrap(await setServiceBotDelegation({ path, body: { enabled } }))
    setGroup({ ...group.value, service_bot: { ...group.value.service_bot, delegation: body.enabled } })
    return body.enabled
  }
  const body = unwrap(await setSendNodesDelegation({ path, body: { enabled } }))
  setGroup({ ...group.value, send_nodes: { ...group.value.send_nodes, delegation: body.enabled } })
  return body.enabled
}

async function toggleSwitch(key: SwitchKey, text: string, enabled: boolean) {
  switchDraft.value = { ...switchDraft.value, [key]: enabled }
  switchFailed.value = { ...switchFailed.value, [key]: false }
  switchSaving.value = { ...switchSaving.value, [key]: true }
  try {
    const on = await writeSwitch(key, enabled)
    message.success(t(`serviceBot.${text}${on ? 'On' : 'Off'}`))
  } catch {
    switchFailed.value = { ...switchFailed.value, [key]: true }
  } finally {
    switchDraft.value = { ...switchDraft.value, [key]: undefined }
    switchSaving.value = { ...switchSaving.value, [key]: false }
  }
}

watch(
  () => group.value.id,
  () => {
    view.value = null
    actionError.value = null
    void load()
  },
  { immediate: true },
)

defineExpose({ load })
</script>

<template>
  <section class="rg-panel" data-testid="service-bot" :aria-busy="loading || saving">
    <div class="rg-panel-head">
      <div>
        <h2 class="rg-panel-title"><AppIcon name="bolt" :size="16" />{{ t('serviceBot.title') }}</h2>
        <p class="rg-panel-desc">{{ t('serviceBot.desc') }}</p>
      </div>
    </div>

    <div v-if="loadFailed" class="rg-notice tone-red" role="alert" data-testid="service-bot-load-failed">
      <AppIcon name="warn" :size="16" /><span>{{ t('serviceBot.loadFailed') }}</span>
      <NButton size="small" :loading="loading" data-testid="service-bot-retry" @click="load">{{ t('common.retry') }}</NButton>
    </div>

    <template v-else-if="view">
      <div v-if="reason" class="rg-notice tone-warning sb-notice" role="status" data-testid="service-bot-not-serving">
        <AppIcon name="warn" :size="16" />
        <div class="sb-notice-body">
          <b>{{ t('serviceBot.notServing', { reason: reasonText(reason) }) }}</b>
          <span v-if="te(`serviceBot.hint.${reason}`)">{{ t(`serviceBot.hint.${reason}`) }}</span>
          <span v-if="unboundReason" class="sb-unbound" data-testid="service-bot-unbound">
            {{ t('serviceBot.unboundLine', { reason: unboundReason }) }}
            <time v-if="view.unbound_at" :datetime="view.unbound_at" :title="dateTime(view.unbound_at)">· {{ relativeTime(view.unbound_at, locale) }}</time>
          </span>
        </div>
      </div>
      <div v-else-if="view.implicit" class="rg-notice" role="status" data-testid="service-bot-implicit">
        <AppIcon name="shield" :size="16" /><span>{{ t('serviceBot.implicit') }}</span>
      </div>

      <div class="sb-bots">
        <div class="sb-bot" data-testid="service-bot-main">
          <span class="sb-role">{{ t('serviceBot.mainBot') }}</span>
          <span class="sb-name">
            <b v-if="mainBotUsername" class="mono">@{{ mainBotUsername }}</b>
            <b v-else>{{ t('serviceBot.mainBot') }}</b>
          </span>
          <span class="badge" :class="presenceTone(view.main_bot.status)" data-testid="service-bot-main-status"><i class="dot" />{{ presenceText(view.main_bot.status) }}</span>
        </div>
        <div class="sb-bot" data-testid="service-bot-current">
          <span class="sb-role">{{ t('serviceBot.serviceBot') }}</span>
          <span v-if="current" class="sb-name">
            <b>{{ nameOf(current) }}</b>
            <span v-if="current.kind === 'instance' && current.username" class="mono muted">@{{ current.username }}</span>
            <span v-else-if="current.kind === 'user' && current.name" class="muted">{{ current.name }}</span>
            <small v-if="current.owner" class="muted" data-testid="service-bot-registrant">{{
              t('serviceBot.registrant', { name: current.owner.display_name || current.owner.telegram_id })
            }}</small>
          </span>
          <span v-else-if="view.implicit" class="sb-name">
            <b>{{ t('serviceBot.instanceBot') }}</b>
            <span class="badge compact">{{ t('serviceBot.implicitTag') }}</span>
          </span>
          <span v-else class="sb-name muted">{{ t('serviceBot.noneSelected') }}</span>
          <span
            v-if="current"
            class="badge"
            :class="presenceTone(current.status)"
            data-testid="service-bot-current-status"
          ><i class="dot" />{{ presenceText(current.status) }}</span>
        </div>
      </div>

      <div v-if="notAdmin || dmLink" class="sb-checks">
        <div v-if="notAdmin" class="sb-check tone-warning" role="status" data-testid="service-bot-not-admin">
          <AppIcon name="shield" :size="14" />
          <p>
            <b>{{ t('serviceBot.notAdminTitle', { bot: currentHandle }) }}</b>
            <span>{{ t('serviceBot.notAdminHint') }}</span>
          </p>
        </div>
        <div v-if="privacyOn" class="sb-check tone-warning" role="status" data-testid="service-bot-privacy">
          <AppIcon name="eye" :size="14" />
          <p>
            <b>{{ t('serviceBot.privacyTitle', { bot: currentHandle }) }}</b>
            <span>{{ t('serviceBot.privacyHint') }}</span>
          </p>
        </div>
        <div v-if="dmLink" class="sb-check sb-dm" data-testid="service-bot-dm">
          <AppIcon name="telegram" :size="14" />
          <p>
            <a class="rg-link" :href="dmLink" target="_blank" rel="noopener noreferrer" data-testid="service-bot-dm-link">{{ t('serviceBot.dmLink', { bot: currentHandle }) }}<AppIcon name="arrow" :size="12" /></a>
            <span>{{ t('serviceBot.dmHint') }}</span>
          </p>
        </div>
      </div>

      <div class="sb-choose">
        <label class="rg-field sb-field">
          <span class="label">{{ t('serviceBot.choose') }}</span>
          <select
            class="rg-input"
            :value="choice"
            :disabled="!canManage || saving"
            data-testid="service-bot-select"
            @change="choose(($event.target as HTMLSelectElement).value)"
          >
            <option v-if="!current" value="" disabled>{{ view.implicit ? t('serviceBot.implicitOption') : t('serviceBot.placeholder') }}</option>
            <option
              v-for="c in candidates"
              :key="keyOf(c)"
              :value="keyOf(c)"
              :disabled="!c.selectable"
              :data-testid="`service-bot-option-${keyOf(c)}`"
            >{{ optionText(c) }}</option>
          </select>
        </label>
        <NButton v-if="canManage && current" :disabled="saving" data-testid="service-bot-unbind" @click="confirmUnbind">{{ t('serviceBot.unbind') }}</NButton>
        <NSpin v-if="saving" size="small" />
      </div>
      <div v-if="actionError" class="rg-notice tone-red" role="alert" data-testid="service-bot-error">
        <AppIcon name="warn" :size="16" /><span>{{ actionError }}</span>
      </div>
      <div v-if="!canManage" class="rg-notice" role="status" data-testid="service-bot-readonly">
        <AppIcon name="lock" :size="16" /><span>{{ t('serviceBot.readonly') }}</span>
      </div>
    </template>
    <div v-else class="rg-more"><NSpin size="small" /></div>

    <div v-for="sw in SWITCHES" :key="sw.key" class="sb-delegation" :data-testid="`${sw.testid}-row`">
      <div v-if="switchFailed[sw.key]" class="rg-notice tone-red" role="alert" :data-testid="`${sw.testid}-failed`">
        <AppIcon name="warn" :size="16" /><span>{{ t('serviceBot.delegationFailed') }}</span>
      </div>
      <label v-if="canDelegate" class="rg-toggle sb-single">
        <input
          type="checkbox"
          role="switch"
          class="rg-switch"
          :checked="switchValue(sw.key)"
          :disabled="!!switchSaving[sw.key]"
          :data-testid="sw.testid"
          @change="toggleSwitch(sw.key, sw.text, ($event.target as HTMLInputElement).checked)"
        />
        <span>
          <b>{{ t(`serviceBot.${sw.text}`) }}</b>
          <small>{{ t(`serviceBot.${sw.text}Desc`) }}</small>
        </span>
      </label>
      <div v-else class="sb-single sb-readonly">
        <b>{{ t(`serviceBot.${sw.text}`) }}</b>
        <small>{{ t(`serviceBot.${sw.text}Desc`) }}</small>
        <p class="sb-state" :data-testid="`${sw.testid}-state`">
          <AppIcon :name="switchValue(sw.key) ? 'check' : 'lock'" :size="13" />
          <span>{{ t(`serviceBot.${sw.text}${switchValue(sw.key) ? 'StateOn' : 'StateOff'}`) }}</span>
          <span class="sb-who">· {{ t('serviceBot.delegationReadonly') }}</span>
        </p>
      </div>
    </div>
  </section>
</template>

<style scoped>
.sb-notice {
  align-items: flex-start;
}
.sb-notice > .icon {
  margin-top: 1px;
}
.sb-notice-body {
  display: grid;
  gap: 2px;
  min-width: 0;
}
.sb-notice-body b {
  font-weight: 600;
}
.sb-notice-body > span {
  color: var(--soft);
}
.sb-unbound time {
  color: var(--tone);
}
.sb-bots {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  border-bottom: 1px solid var(--edge);
}
.sb-bot {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  grid-template-areas:
    'role status'
    'name status';
  align-items: center;
  gap: 4px 12px;
  padding: 12px 15px;
}
.sb-bot + .sb-bot {
  border-left: 1px solid var(--edge);
}
.sb-role {
  grid-area: role;
  color: var(--muted);
  font-size: 11px;
}
.sb-name {
  grid-area: name;
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 8px;
  min-width: 0;
  font-size: 13px;
}
.sb-name b {
  color: var(--ink);
  font-weight: 600;
}
.sb-name small {
  flex-basis: 100%;
  font-size: 11px;
}
.sb-name span.mono {
  font-size: 11px;
}
.sb-bot > .badge {
  grid-area: status;
}
.muted {
  color: var(--muted);
}
.sb-checks {
  display: grid;
  gap: 8px;
  padding: 12px 15px 0;
}
.sb-check {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 8px 10px;
  border: 1px solid color-mix(in srgb, var(--tone) 30%, var(--edge));
  border-left-width: 3px;
  border-radius: 5px;
  background: color-mix(in srgb, var(--tone) 8%, var(--surface));
}
.sb-check > .icon {
  flex: none;
  margin-top: 2px;
  color: var(--tone);
}
.sb-check p {
  display: grid;
  gap: 2px;
  min-width: 0;
  margin: 0;
  font-size: 12px;
  line-height: 1.45;
}
.sb-check b {
  color: var(--ink);
  font-weight: 600;
}
.sb-check span {
  color: var(--soft);
}
.sb-dm {
  --tone: var(--accent);
  border-style: dashed;
  border-left-style: solid;
  background: var(--surface-2);
}
.sb-dm a {
  justify-self: start;
  font-size: 12.5px;
}
.sb-choose {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: 10px;
  padding: 12px 15px;
}
.sb-field {
  flex: 0 1 380px;
  min-width: 0;
}
.sb-field select {
  width: 100%;
}
.sb-choose > .n-spin-body {
  align-self: center;
}
.sb-delegation {
  border-top: 1px solid var(--edge);
}
.sb-single {
  padding: 12px 15px;
}
.sb-readonly b {
  display: block;
  color: var(--ink);
  font-weight: 600;
}
.sb-readonly small {
  display: block;
  margin-top: 2px;
  color: var(--muted);
}
.sb-state {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin: 8px 0 0;
  color: var(--soft);
  font-size: 12px;
}
.sb-who {
  color: var(--muted);
}
@media (max-width: 650px) {
  .sb-bots {
    grid-template-columns: 1fr;
  }
  .sb-bot + .sb-bot {
    border-left: 0;
    border-top: 1px solid var(--edge);
  }
}
</style>
