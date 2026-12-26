<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { NButton, NSpin } from 'naive-ui'
import { listMyBots } from '../api/gen/sdk.gen'
import type { MyBotItem, MyBotsBody } from '../api/gen/types.gen'
import { statusOf, unwrap } from '../api/result'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import { useRowLink } from '../composables/useRowLink'
import { dateTime, relativeTime } from '../format'
import { useAuthStore } from '../stores/auth'

const { t, locale } = useI18n()
const openRow = useRowLink()
const auth = useAuthStore()

const body = ref<MyBotsBody | null>(null)
const loading = ref(false)
const loaded = ref(false)
const error = ref<number | null>(null)

const bots = computed<MyBotItem[]>(() => body.value?.items ?? [])
const ready = computed(() => loaded.value && error.value === null && body.value !== null)
const unlimited = computed(() => (body.value?.limit ?? -1) < 0)
const inUseTotal = computed(() => bots.value.reduce((n, b) => n + b.groups_in_use, 0))
const meter = computed(() => {
  const b = body.value
  if (!b || b.limit <= 0) return 0
  return Math.min(100, Math.round((b.used / b.limit) * 100))
})

const REASONS = ['bots_only', 'banned', 'at_limit'] as const

const reason = computed(() => {
  const b = body.value
  if (!b) return null
  if (!b.can_register) return b.cannot_register
  return auth.scope === 'bots' ? 'bots_only' : null
})
const canRegister = computed(() => ready.value && reason.value === null && body.value?.can_register === true)

const cannotRegister = computed(() => {
  const b = body.value
  if (!b || canRegister.value || !ready.value) return null
  const r = reason.value
  const key = (REASONS as readonly string[]).includes(r ?? '') ? r : 'unknown'
  return t(`myBots.cannotRegister.${key}`, { n: b.limit })
})

const STATE_TONE: Record<MyBotItem['state'], string> = {
  ok: 'tone-good',
  token_invalid: 'tone-red',
  occupied: 'tone-warning',
  disabled: 'tone-red',
}

const pad = (n: number) => String(n).padStart(2, '0')

async function load() {
  if (loading.value) return
  loading.value = true
  try {
    body.value = unwrap(await listMyBots())
    error.value = null
  } catch (err) {
    error.value = statusOf(err)
  } finally {
    loading.value = false
    loaded.value = true
  }
}

function onVisible() {
  if (document.visibilityState === 'visible') void load()
}

onMounted(() => {
  void load()
  document.addEventListener('visibilitychange', onVisible)
})
onBeforeUnmount(() => { document.removeEventListener('visibilitychange', onVisible); })
</script>

<template>
  <PageHead
    index="02"
    :section="t('nav.workspace')"
    :title="t('myBots.title')"
  >
    {{ t('myBots.desc') }}
  </PageHead>

  <div
    v-if="error !== null"
    class="rg-notice tone-red"
    role="alert"
    data-testid="load-error"
  >
    <AppIcon
      name="warn"
      :size="16"
    />
    <span>{{ error === 503 ? t('common.unavailable') : t('myBots.loadFailed') }}</span>
    <NButton
      size="small"
      :loading="loading"
      @click="load"
    >
      {{ t('common.retry') }}
    </NButton>
  </div>

  <div class="top">
    <section
      class="rg-panel add"
      :class="{ locked: ready && !canRegister }"
      data-testid="add-panel"
    >
      <div class="rg-panel-head">
        <h2 class="rg-panel-title">
          <AppIcon
            name="plus"
            :size="16"
          />{{ t('myBots.add.title') }}
        </h2>
        <NButton
          v-if="canRegister"
          tag="a"
          type="primary"
          :href="body!.add_link"
          target="_blank"
          rel="noopener"
          :title="t('myBots.add.newWindow')"
          data-testid="add-bot"
        >
          <template #icon>
            <AppIcon
              name="telegram"
              :size="15"
            />
          </template>
          {{ t('myBots.add.open') }}
        </NButton>
      </div>
      <ol class="steps">
        <li><span class="mono">01</span>{{ t('myBots.add.step1') }}</li>
        <li data-testid="add-hint-forward">
          <span class="mono">02</span>{{ t('myBots.add.step2') }}
        </li>
        <li data-testid="add-hint-delete">
          <span class="mono">03</span>{{ t('myBots.add.step3') }}
        </li>
      </ol>
      <p
        v-if="cannotRegister"
        class="rg-fieldset-warn locked-reason"
        role="note"
        data-testid="cannot-register"
      >
        <AppIcon
          name="lock"
          :size="12"
        />{{ cannotRegister }}
      </p>
    </section>

    <section
      class="rg-panel quota"
      data-testid="quota"
    >
      <div class="figure">
        <b
          class="mono"
          data-testid="used"
        >{{ ready ? pad(body!.used) : '--' }}</b>
        <span class="mono slash">/</span>
        <span
          class="mono cap"
          data-testid="limit"
        >{{ ready ? (unlimited ? '∞' : pad(body!.limit)) : '--' }}</span>
      </div>
      <p class="caption">
        {{ t('myBots.used') }} · {{ ready ? (unlimited ? t('myBots.unlimited') : t('myBots.limit', { n: body!.limit })) : '' }}
      </p>
      <div
        v-if="ready && !unlimited"
        class="meter"
        :class="{ full: reason === 'at_limit' }"
        role="presentation"
      >
        <i :style="{ width: `${meter}%` }" />
      </div>
      <p class="in-use">
        <i class="dot" /><b class="mono">{{ ready ? pad(inUseTotal) : '--' }}</b>{{ t('myBots.inUseTotal') }}
      </p>
    </section>
  </div>

  <section
    v-if="ready && bots.length === 0"
    class="rg-state"
    data-testid="empty"
  >
    <AppIcon
      name="telegram"
      :size="22"
    />
    <h2>{{ t('myBots.empty') }}</h2>
    <p>{{ t('myBots.emptyHint') }}</p>
  </section>

  <section
    v-else-if="body || error === null"
    class="rg-panel list"
    :aria-busy="loading"
  >
    <div class="rg-panel-head">
      <h2 class="rg-panel-title">
        <AppIcon
          name="stack"
          :size="16"
        />{{ t('myBots.title') }}
      </h2>
      <div class="rg-panel-tools">
        <span class="mono muted count">{{ body ? t('myBots.count', { n: bots.length }) : '--' }}</span>
        <NButton
          size="small"
          class="rg-subtle"
          :loading="loading && loaded"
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
              {{ t('myBots.bot') }}
            </th>
            <th scope="col">
              {{ t('myBots.state') }}
            </th>
            <th scope="col">
              {{ t('myBots.groupsInUse') }}
            </th>
            <th scope="col">
              {{ t('myBots.idle') }}
            </th>
            <th scope="col">
              {{ t('myBots.registeredAt') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="b in bots"
            :key="b.bot_id"
            class="rg-row-link"
            :data-testid="`bot-${b.bot_id}`"
            @click="openRow($event, `/my/bots/${b.bot_id}`)"
          >
            <td class="lead">
              <RouterLink
                :to="`/my/bots/${b.bot_id}`"
                class="bot-link"
              >
                <span
                  class="bot-mark"
                  :class="STATE_TONE[b.state]"
                  aria-hidden="true"
                ><AppIcon
                  name="telegram"
                  :size="16"
                /></span>
                <span>
                  <span class="title mono">@{{ b.username }}</span>
                  <small>{{ b.name }}</small>
                </span>
              </RouterLink>
            </td>
            <td :data-label="t('myBots.state')">
              <span
                class="badge"
                :class="STATE_TONE[b.state]"
                :data-testid="`state-${b.bot_id}`"
              ><AppIcon
                v-if="b.state === 'disabled'"
                name="stop"
                :size="10"
              /><i
                v-else
                class="dot"
              />{{ t(`myBots.states.${b.state}`) }}</span>
            </td>
            <td
              class="mono"
              :data-label="t('myBots.groupsInUse')"
              :data-testid="`in-use-${b.bot_id}`"
            >
              {{ b.groups_in_use }}
            </td>
            <td
              :data-label="t('myBots.idle')"
              :data-testid="`idle-${b.bot_id}`"
            >
              <template v-if="b.idle_since">
                {{ t('myBots.idleFor', { time: relativeTime(b.idle_since, locale) }) }}
                <small class="mono">{{ dateTime(b.idle_since) }}</small>
              </template>
              <span
                v-else
                class="muted"
              >{{ t('myBots.inUseNow') }}</span>
            </td>
            <td
              class="mono"
              :data-label="t('myBots.registeredAt')"
            >
              {{ dateTime(b.registered_at) }}
            </td>
          </tr>
          <tr
            v-if="loading && !loaded"
            class="placeholder"
          >
            <td colspan="5">
              <NSpin size="small" />
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<style scoped>
.top {
  display: grid;
  grid-template-columns: minmax(0, 2.2fr) minmax(220px, 1fr);
  gap: 12px;
  margin-bottom: 15px;
}
.top > .rg-panel {
  margin-top: 0;
}
.steps {
  list-style: none;
  margin: 0;
  padding: 13px 15px 15px;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}
.steps li {
  position: relative;
  display: grid;
  gap: 6px;
  padding: 0 0 0 12px;
  border-left: 1px solid var(--edge);
  color: var(--soft);
  font-size: 12px;
  line-height: 1.45;
}
.steps li > .mono {
  color: var(--accent);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.06em;
}
.steps li:nth-child(2) {
  border-left-color: var(--accent);
  color: var(--ink);
}
.add.locked .steps li {
  color: var(--muted);
  border-left-color: var(--edge);
}
.add.locked .steps li > .mono {
  color: var(--muted);
}
.locked-reason {
  margin: 0 15px 15px;
}
.quota {
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 7px;
  padding: 15px 16px;
}
.figure {
  display: flex;
  align-items: baseline;
  gap: 6px;
  line-height: 1;
}
.figure b {
  font-size: clamp(26px, 2.6vw, 38px);
  font-weight: 600;
  color: var(--ink);
  letter-spacing: -0.03em;
}
.figure .slash {
  color: var(--edge-strong);
  font-size: 22px;
}
.figure .cap {
  color: var(--muted);
  font-size: 18px;
  font-weight: 600;
}
.caption {
  color: var(--muted);
  font-size: 11px;
}
.meter {
  height: 4px;
  border-radius: 2px;
  background: var(--surface-2);
  /* 不用 border：非整数缩放下，边框内 2px 的填充会被取整成 2 或 3 个物理像素，几条额度条粗细不一 */
  box-shadow: inset 0 0 0 1px var(--edge);
  overflow: hidden;
}
.meter i {
  display: block;
  height: 100%;
  background: var(--accent);
  transition: width 0.16s;
}
.meter.full i {
  background: var(--warning);
}
.in-use {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-top: 4px;
  padding-top: 9px;
  border-top: 1px solid var(--edge);
  color: var(--soft);
  font-size: 12px;
}
.in-use .dot {
  color: var(--good);
}
.in-use b {
  color: var(--ink);
  font-size: 14px;
}
.count {
  font-size: 11px;
}
.bot-link {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.bot-link:hover .title {
  color: var(--accent);
}
.bot-mark {
  display: grid;
  place-items: center;
  flex: none;
  width: 32px;
  height: 32px;
  border-radius: 6px;
  border: 1px solid color-mix(in srgb, var(--tone) 30%, var(--edge));
  background: color-mix(in srgb, var(--tone) 10%, var(--surface));
  color: var(--tone);
}
.bot-link .title {
  font-size: 12.5px;
}
@media (prefers-reduced-motion: reduce) {
  .meter i {
    transition: none;
  }
}
@media (max-width: 900px) {
  .top {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 650px) {
  .steps {
    grid-template-columns: 1fr;
    gap: 9px;
    padding: 11px 9px 13px;
  }
  .locked-reason {
    margin: 0 9px 11px;
  }
  .add .rg-panel-head {
    padding-inline: 9px;
  }
}
</style>
