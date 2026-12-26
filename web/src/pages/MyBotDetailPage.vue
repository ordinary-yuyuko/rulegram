<script setup lang="ts">
import { computed, h, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { NButton, NSpin, useMessage } from 'naive-ui'
import { deleteMyBot, getMyBot, getMyBotImpact, retryMyBot, setMyBotGrant, unbindMyBot } from '../api/gen/sdk.gen'
import type { MyBotChat, MyBotDetail, MyBotGroup } from '../api/gen/types.gen'
import { HttpError, REASON_HEADER, statusOf, unwrap } from '../api/result'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import { useConfirm } from '../composables/useConfirm'
import { dateTime, relativeTime } from '../format'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const { confirm } = useConfirm()
const message = useMessage()

const bot = ref<MyBotDetail | null>(null)
const loading = ref(false)
const loaded = ref(false)
const error = ref<number | null>(null)
const busy = ref<string | null>(null)
const notice = ref<{ tone: string; text: string } | null>(null)

const botId = computed(() => Number(route.params.botId))
const chats = computed<MyBotChat[]>(() => bot.value?.chats ?? [])

const STATE_TONE: Record<MyBotDetail['state'], string> = {
  ok: 'tone-good',
  token_invalid: 'tone-red',
  occupied: 'tone-warning',
  disabled: 'tone-red',
}
const STATE_ICON = { ok: 'check', token_invalid: 'key', occupied: 'lock', disabled: 'stop' } as const

interface Result {
  response?: Response
}

function expectOk(result: Result) {
  const r = result.response
  if (r?.ok) return
  const after = r?.headers.get('Retry-After')?.trim()
  throw new HttpError(r?.status ?? 0, r?.headers.get(REASON_HEADER) ?? null, [], null, after && /^\d+$/.test(after) ? Number(after) : null)
}

const reasonOf = (err: unknown) => (err instanceof HttpError ? err.reason : null)

async function load() {
  loading.value = true
  try {
    bot.value = unwrap(await getMyBot({ path: { bot_id: botId.value } }))
    error.value = null
  } catch (err) {
    error.value = statusOf(err)
    if (error.value === 404) bot.value = null
  } finally {
    loading.value = false
    loaded.value = true
  }
}

function chatTitle(c: MyBotChat) {
  return c.title || t('groupTerms.untitled')
}

function locked(c: MyBotChat) {
  return c.group_id === null || c.unavailable === 'main_bot_absent'
}

function roleText(c: MyBotChat) {
  if (c.my_admin_type === 'owner' || c.my_admin_type === 'admin') return t(`groupTerms.${c.my_admin_type}`)
  return t('myBots.notAdmin')
}

function notes(c: MyBotChat): { tone: string; icon: 'lock' | 'warn' | 'clock'; text: string; key: string }[] {
  const out: { tone: string; icon: 'lock' | 'warn' | 'clock'; text: string; key: string }[] = []
  if (locked(c)) out.push({ key: 'locked', tone: 'tone-warning', icon: 'lock', text: t('myBots.unavailable.main_bot_absent') })
  else if (c.unavailable === 'admins_unknown') out.push({ key: 'admins', tone: '', icon: 'clock', text: t('myBots.unavailable.admins_unknown') })
  if (!c.allowed && c.auto_off_reason === 'lost_admin') out.push({ key: 'auto', tone: 'tone-warning', icon: 'warn', text: t('myBots.autoOff') })
  if (c.status === 'left') out.push({ key: 'left', tone: '', icon: 'warn', text: t('myBots.botLeft') })
  return out
}

async function writeGrant(c: MyBotChat, allowed: boolean) {
  if (c.group_id === null) return
  notice.value = null
  busy.value = `grant:${c.chat_id}`
  try {
    expectOk(await setMyBotGrant({ path: { bot_id: botId.value }, body: { group_id: c.group_id, allowed } }))
    message.success(t(allowed ? 'myBots.allowed' : 'myBots.disallowed', { title: chatTitle(c) }))
  } catch (err) {
    notice.value = { tone: 'tone-red', text: reasonOf(err) === 'main_bot_absent' ? t('myBots.mainBotAbsent') : t('myBots.grantFailed') }
  } finally {
    busy.value = null
  }
  await load()
}

function toggle(c: MyBotChat, e: Event) {
  const input = e.target as HTMLInputElement
  const allowed = input.checked
  input.checked = c.allowed
  if (!allowed && c.in_use) {
    void confirm({
      tone: 'warning',
      title: t('myBots.turnOffTitle'),
      content: () => h('div', [h('p', t('myBots.turnOffConfirm')), h('div', { class: 'dialog-target' }, `${chatTitle(c)} · ${c.chat_id}`)]),
      positiveText: t('myBots.turnOff'),
      action: () => writeGrant(c, false),
    })
    return
  }
  void writeGrant(c, allowed)
}

function askUnbind(c: MyBotChat) {
  if (c.group_id === null) return
  const groupId = c.group_id
  void confirm({
    tone: 'warning',
    title: t('myBots.unbindTitle'),
    content: () => h('div', [h('p', t('myBots.unbindConfirm')), h('div', { class: 'dialog-target' }, `${chatTitle(c)} · ${c.chat_id}`)]),
    positiveText: t('myBots.unbind'),
    action: async () => {
      notice.value = null
      busy.value = `unbind:${c.chat_id}`
      try {
        expectOk(await unbindMyBot({ path: { bot_id: botId.value }, body: { group_id: groupId } }))
        message.success(t('myBots.unbound', { title: chatTitle(c) }))
      } catch (err) {
        notice.value = reasonOf(err) === 'not_bound' ? { tone: 'tone-warning', text: t('myBots.notBound') } : { tone: 'tone-red', text: t('myBots.unbindFailed') }
      } finally {
        busy.value = null
      }
      await load()
    },
  })
}

async function retry() {
  notice.value = null
  busy.value = 'retry'
  try {
    expectOk(await retryMyBot({ path: { bot_id: botId.value } }))
    message.success(t('myBots.retried'))
    await load()
  } catch (err) {
    const status = statusOf(err)
    const reason = reasonOf(err)
    if (status === 409 && reason === 'not_occupied') {
      notice.value = { tone: 'tone-good', text: t('myBots.notOccupied') }
      await load()
    } else if (status === 429) {
      const after = err instanceof HttpError ? err.retryAfter : null
      notice.value = { tone: 'tone-warning', text: after ? t('myBots.retryLimitedIn', { n: after }) : t('myBots.retryLimited') }
    } else {
      notice.value = { tone: 'tone-red', text: t('myBots.retryFailed') }
    }
  } finally {
    busy.value = null
  }
}

function impactContent(groups: MyBotGroup[]) {
  return () =>
    h('div', [
      h('p', t('myBots.deleteConfirm')),
      groups.length
        ? h('div', { class: 'dialog-target', 'data-testid': 'delete-impact' }, [
            h('p', { class: 'muted' }, t('myBots.deleteImpact')),
            h('ul', { class: 'impact-list' }, groups.map((g) => h('li', { key: g.group_id }, g.title || t('groupTerms.untitled')))),
          ])
        : h('div', { class: 'dialog-target', 'data-testid': 'delete-impact' }, t('myBots.deleteNoImpact')),
    ])
}

async function askDelete() {
  const b = bot.value
  if (!b) return
  notice.value = null
  busy.value = 'impact'
  let groups: MyBotGroup[]
  try {
    groups = unwrap(await getMyBotImpact({ path: { bot_id: b.bot_id } })).groups ?? []
  } catch {
    notice.value = { tone: 'tone-red', text: t('myBots.impactFailed') }
    return
  } finally {
    busy.value = null
  }
  void confirm({
    tone: 'danger',
    title: t('myBots.deleteTitle'),
    content: impactContent(groups),
    positiveText: t('myBots.deleteRun'),
    action: async () => {
      busy.value = 'delete'
      try {
        expectOk(await deleteMyBot({ path: { bot_id: b.bot_id } }))
        message.success(t('myBots.deleted', { name: `@${b.username}` }))
        await router.push('/my/bots')
      } catch {
        notice.value = { tone: 'tone-red', text: t('myBots.deleteFailed') }
        await load()
      } finally {
        busy.value = null
      }
    },
  })
}

function onVisible() {
  if (document.visibilityState === 'visible' && !loading.value) void load()
}

onMounted(() => {
  void load()
  document.addEventListener('visibilitychange', onVisible)
})
onBeforeUnmount(() => { document.removeEventListener('visibilitychange', onVisible); })
watch(botId, () => {
  bot.value = null
  loaded.value = false
  notice.value = null
  void load()
})
</script>

<template>
  <PageHead
    index="02"
    :section="t('myBots.title')"
    :title="bot ? `@${bot.username}` : t('myBots.title')"
  >
    <template v-if="bot">
      {{ bot.name }}
    </template>
    <template #actions>
      <RouterLink
        to="/my/bots"
        class="rg-link back"
        data-testid="back"
      ><AppIcon
        name="arrow"
        :size="13"
        class="flip"
      />{{ t('myBots.back') }}</RouterLink>
      <NButton
        v-if="bot"
        class="rg-danger"
        :loading="busy === 'impact' || busy === 'delete'"
        :disabled="busy !== null"
        data-testid="delete"
        @click="askDelete"
      >
        <template #icon>
          <AppIcon
            name="trash"
            :size="15"
          />
        </template>
        {{ t('myBots.delete') }}
      </NButton>
    </template>
  </PageHead>

  <section
    v-if="loaded && error === 404"
    class="rg-state tone-warning"
    data-testid="not-found"
  >
    <AppIcon
      name="warn"
      :size="22"
    />
    <h2>{{ t('myBots.notFound') }}</h2>
    <p>{{ t('myBots.notFoundDesc') }}</p>
  </section>

  <div
    v-else-if="error !== null"
    class="rg-notice tone-red"
    role="alert"
    data-testid="load-error"
  >
    <AppIcon
      name="warn"
      :size="16"
    />
    <span>{{ error === 503 ? t('common.unavailable') : t('common.loadFailed') }}</span>
    <NButton
      size="small"
      :loading="loading"
      @click="load"
    >
      {{ t('common.retry') }}
    </NButton>
  </div>

  <div
    v-if="!loaded"
    class="rg-state"
    aria-busy="true"
  >
    <NSpin size="small" />
  </div>

  <template v-if="bot">
    <div
      v-if="notice"
      class="rg-notice"
      :class="notice.tone"
      role="status"
      data-testid="notice"
    >
      <AppIcon
        :name="notice.tone === 'tone-good' ? 'check' : 'warn'"
        :size="16"
      />
      <span>{{ notice.text }}</span>
    </div>

    <section
      class="rg-panel status"
      :class="STATE_TONE[bot.state]"
      data-testid="status"
    >
      <div class="status-main">
        <span
          class="status-mark"
          aria-hidden="true"
        ><AppIcon
          :name="STATE_ICON[bot.state]"
          :size="18"
        /></span>
        <div class="status-text">
          <p class="eyebrow">
            {{ t('myBots.status') }}
          </p>
          <h2 data-testid="state">
            {{ t(`myBots.states.${bot.state}`) }}
          </h2>
          <p
            class="explain"
            data-testid="state-desc"
          >
            {{ t(`myBots.stateDesc.${bot.state}`) }}
          </p>
          <p
            v-if="bot.state === 'occupied'"
            class="explain muted"
            data-testid="occupied-hint"
          >
            {{ t('myBots.occupiedHint') }}
          </p>
        </div>
        <NButton
          v-if="bot.state === 'occupied'"
          type="primary"
          :loading="busy === 'retry'"
          :disabled="busy !== null"
          data-testid="retry"
          @click="retry"
        >
          <template #icon>
            <AppIcon
              name="refresh"
              :size="15"
            />
          </template>
          {{ t('myBots.retry') }}
        </NButton>
      </div>
      <dl class="rg-dl facts">
        <div data-testid="privacy">
          <dt>{{ t('myBots.privacy') }}</dt>
          <dd>
            <b>{{ bot.reads_all_messages ? t('myBots.privacyOff') : t('myBots.privacyOn') }}</b>
            <small>{{ bot.reads_all_messages ? t('myBots.privacyOffDesc') : t('myBots.privacyOnDesc') }}</small>
          </dd>
        </div>
        <div>
          <dt>{{ t('myBots.groupsInUse') }}</dt>
          <dd class="mono">
            {{ t('myBots.groupsN', { n: bot.groups_in_use }) }}
          </dd>
        </div>
        <div>
          <dt>{{ t('myBots.idle') }}</dt>
          <dd>
            <template v-if="bot.idle_since">
              {{ t('myBots.idleFor', { time: relativeTime(bot.idle_since, locale) }) }}
              <small class="mono">{{ dateTime(bot.idle_since) }}</small>
            </template>
            <template v-else>
              {{ t('myBots.inUseNow') }}
            </template>
          </dd>
        </div>
        <div>
          <dt>{{ t('myBots.registeredAt') }}</dt>
          <dd class="mono">
            {{ dateTime(bot.registered_at) }}
          </dd>
        </div>
      </dl>
    </section>

    <section
      class="rg-panel chats"
      :aria-busy="loading"
    >
      <div class="rg-panel-head">
        <h2 class="rg-panel-title">
          <AppIcon
            name="groups"
            :size="16"
          />{{ t('myBots.chats') }}
        </h2>
        <div class="rg-panel-tools">
          <span class="mono muted count">{{ t('myBots.chatsN', { n: chats.length }) }}</span>
          <NButton
            size="small"
            class="rg-subtle"
            :loading="loading"
            :disabled="loading"
            data-testid="refresh"
            @click="load"
          >
            <template #icon>
              <AppIcon
                name="refresh"
                :size="13"
              />
            </template>
            {{ t('myBots.refresh') }}
          </NButton>
        </div>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">
                {{ t('myBots.group') }}
              </th>
              <th scope="col">
                {{ t('myBots.myRole') }}
              </th>
              <th scope="col">
                {{ t('myBots.inUse') }}
              </th>
              <th
                scope="col"
                class="end"
              >
                {{ t('myBots.allow') }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="c in chats"
              :key="c.chat_id"
              :class="{ off: locked(c) }"
              :data-testid="`chat-${c.chat_id}`"
            >
              <td class="lead">
                <span class="title">{{ chatTitle(c) }}</span>
                <small class="mono">{{ c.chat_id }}</small>
                <span
                  v-for="n in notes(c)"
                  :key="n.key"
                  class="row-note"
                  :class="n.tone"
                  :data-testid="`chat-note-${n.key}`"
                >
                  <AppIcon
                    :name="n.icon"
                    :size="11"
                  />{{ n.text }}
                </span>
              </td>
              <td :data-label="t('myBots.myRole')">
                <span
                  class="badge"
                  :class="c.my_admin_type === 'owner' ? 'tone-accent' : ''"
                >{{ roleText(c) }}</span>
              </td>
              <td :data-label="t('myBots.inUse')">
                <span
                  v-if="c.in_use"
                  class="badge tone-good"
                  data-testid="in-use"
                ><i class="dot" />{{ t('myBots.inUseYes') }}</span>
                <span
                  v-else
                  class="muted"
                >{{ t('myBots.inUseNo') }}</span>
              </td>
              <td
                class="end"
                :data-label="t('myBots.allow')"
              >
                <div class="row-actions">
                  <NButton
                    v-if="c.in_use && c.group_id !== null"
                    size="small"
                    class="rg-subtle"
                    :aria-label="t('myBots.unbindFor', { title: chatTitle(c) })"
                    :loading="busy === `unbind:${c.chat_id}`"
                    :disabled="busy !== null"
                    :data-testid="`unbind-${c.chat_id}`"
                    @click="askUnbind(c)"
                  >
                    {{ t('myBots.unbind') }}
                  </NButton>
                  <input
                    type="checkbox"
                    role="switch"
                    class="rg-switch"
                    :checked="c.allowed"
                    :disabled="locked(c) || busy !== null"
                    :aria-label="t('myBots.allowFor', { title: chatTitle(c) })"
                    :data-testid="`grant-${c.chat_id}`"
                    @change="toggle(c, $event)"
                  >
                </div>
              </td>
            </tr>
            <tr
              v-if="chats.length === 0"
              class="placeholder"
              data-testid="chats-empty"
            >
              <td colspan="4">
                {{ t('myBots.chatsEmpty') }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p
        class="chats-hint"
        data-testid="chats-hint"
      >
        <AppIcon
          name="lines"
          :size="12"
        />{{ t('myBots.chatsHint') }}
      </p>
    </section>
  </template>
</template>

<style scoped>
.back {
  font-size: 12px;
  min-height: 34px;
  margin-right: 14px;
}
.back :deep(.flip) {
  transform: scaleX(-1);
}
.status {
  margin-bottom: 15px;
  border-color: color-mix(in srgb, var(--tone) 32%, var(--edge));
  border-left: 3px solid var(--tone);
  overflow: hidden;
}
.status::before,
.status::after {
  content: none;
}
.status-main {
  display: flex;
  align-items: flex-start;
  gap: 14px;
  padding: 16px 16px 15px;
  background: linear-gradient(100deg, color-mix(in srgb, var(--tone) 9%, var(--surface)) 0%, var(--surface) 62%);
  border-bottom: 1px solid var(--edge);
}
.status-mark {
  display: grid;
  place-items: center;
  flex: none;
  width: 38px;
  height: 38px;
  border-radius: 7px;
  border: 1px solid color-mix(in srgb, var(--tone) 34%, var(--edge));
  background: color-mix(in srgb, var(--tone) 12%, var(--surface));
  color: var(--tone);
}
.status-text {
  flex: 1;
  min-width: 0;
}
.status-text .eyebrow {
  color: var(--muted);
  font: 10px var(--mono);
  letter-spacing: 0.06em;
  text-transform: uppercase;
}
.status-text h2 {
  margin-top: 2px;
  color: var(--tone);
  font-size: 18px;
  line-height: 1.3;
  font-weight: 650;
  letter-spacing: -0.01em;
}
.explain {
  margin-top: 5px;
  max-width: 720px;
  color: var(--soft);
  font-size: 12.5px;
  line-height: 1.5;
}
.explain.muted {
  color: var(--muted);
  font-size: 12px;
}
.facts dd b {
  display: block;
  color: var(--ink);
  font-weight: 600;
}
.facts dd small {
  display: block;
  margin-top: 3px;
  color: var(--muted);
  font-size: 11px;
  line-height: 1.45;
}
.count {
  font-size: 11px;
}
.chats td.lead {
  max-width: 460px;
}
.chats td.lead > small {
  display: inline;
  margin-left: 8px;
}
.row-note {
  display: flex;
  align-items: flex-start;
  gap: 5px;
  margin-top: 5px;
  color: var(--tone, var(--muted));
  font-size: 11px;
  line-height: 1.4;
}
.row-note > .icon {
  flex: none;
  margin-top: 2px;
}
tr.off .title {
  color: var(--muted);
}
.row-actions {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 12px;
}
.chats-hint {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 10px 15px;
  border-top: 1px solid var(--edge);
  color: var(--muted);
  font-size: 11px;
}
:global(.impact-list) {
  margin: 6px 0 0;
  padding-left: 16px;
  color: var(--ink);
}
@media (max-width: 1150px) {
  .facts {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 650px) {
  .status-main {
    flex-wrap: wrap;
    padding: 13px 11px 12px 13px;
  }
  .status-main > .n-button {
    width: 100%;
  }
  .facts {
    grid-template-columns: 1fr;
    padding: 11px;
    gap: 10px;
  }
}
</style>
