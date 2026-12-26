<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { I18nT, useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { NButton, NQrCode } from 'naive-ui'
import { createLoginRequest, pollLoginRequest } from '../api/gen/sdk.gen'
import type { LoginRequestBody } from '../api/gen/types.gen'
import { useAuthStore } from '../stores/auth'
import { copyText } from '../composables/copyText'
import { safeNext } from '../router'
import AppIcon from '../components/AppIcon.vue'
import ArcaneSigil from '../components/ArcaneSigil.vue'
import BrandMark from '../components/BrandMark.vue'
import BuildStamp from '../components/BuildStamp.vue'
import LoginSteps from '../components/LoginSteps.vue'
import LocaleSwitch from '../components/LocaleSwitch.vue'
import ThemeSwitch from '../components/ThemeSwitch.vue'

type Phase = 'idle' | 'waiting' | 'confirmed' | 'confirmedLoadFailed' | 'cancelled' | 'expired' | 'not_eligible' | 'unavailable'

const POLL_MS = 4000
const UNSTABLE_AFTER = 2

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const logoutReason = auth.takeLogoutReason()
const lostEligibility = ref(logoutReason === 'not_eligible')
const sessionExpired = ref(logoutReason === 'expired')

const phase = ref<Phase>('idle')
const request = ref<LoginRequestBody | null>(null)
const secondsLeft = ref(0)
const retryAfter = ref(0)
const starting = ref(false)
const pollFailures = ref(0)
const loadingAccount = ref(false)

let pollTimer: ReturnType<typeof setInterval> | undefined
let countdownTimer: ReturnType<typeof setInterval> | undefined
let retryTimer: ReturnType<typeof setInterval> | undefined

const instance = location.host
const step = computed(() => (phase.value === 'confirmed' || phase.value === 'confirmedLoadFailed' ? 2 : phase.value === 'waiting' ? 1 : 0))

const manual = computed(() => {
  if (!request.value) return null
  try {
    const url = new URL(request.value.deep_link)
    const bot = url.pathname.replace(/^\//, '')
    const payload = url.searchParams.get('start')
    return bot && payload ? { bot: `@${bot}`, command: `/start ${payload}` } : null
  } catch {
    return null
  }
})

const copied = ref<{ what: 'bot' | 'command'; ok: boolean } | null>(null)
let copiedTimer: ReturnType<typeof setTimeout> | undefined

async function copy(what: 'bot' | 'command') {
  if (!manual.value) return
  const ok = await copyText(manual.value[what])
  copied.value = { what, ok }
  clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => (copied.value = null), 2000)
}

function copyIcon(what: 'bot' | 'command') {
  if (copied.value?.what !== what) return 'copy'
  return copied.value.ok ? 'check' : 'warn'
}

const countdown = computed(() => {
  const m = Math.floor(secondsLeft.value / 60)
  const s = secondsLeft.value % 60
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
})

function stopWaiting() {
  clearInterval(pollTimer)
  clearInterval(countdownTimer)
  pollTimer = countdownTimer = undefined
}

function updateSecondsLeft() {
  if (!request.value) return
  secondsLeft.value = Math.max(0, Math.ceil((Date.parse(request.value.expires_at) - Date.now()) / 1000))
  if (secondsLeft.value === 0) {
    stopWaiting()
    phase.value = 'expired'
  }
}

function startRetryCountdown(seconds: number) {
  clearInterval(retryTimer)
  retryAfter.value = seconds
  retryTimer = setInterval(() => {
    retryAfter.value = Math.max(0, retryAfter.value - 1)
    if (retryAfter.value === 0) clearInterval(retryTimer)
  }, 1000)
}

async function start() {
  stopWaiting()
  lostEligibility.value = false
  sessionExpired.value = false
  pollFailures.value = 0
  starting.value = true
  try {
    const { data, response } = await createLoginRequest()
    if (response?.status === 429) {
      const seconds = Number(response.headers.get('Retry-After'))
      startRetryCountdown(Number.isFinite(seconds) && seconds > 0 ? Math.ceil(seconds) : 60)
      phase.value = 'idle'
      return
    }
    if (!data) {
      phase.value = 'unavailable'
      return
    }
    request.value = data
    phase.value = 'waiting'
    updateSecondsLeft()
    if (phase.value !== 'waiting') return
    countdownTimer = setInterval(updateSecondsLeft, 1000)
    pollTimer = setInterval(() => void poll(), POLL_MS)
  } catch {
    phase.value = 'unavailable'
  } finally {
    starting.value = false
  }
}

async function poll() {
  if (phase.value !== 'waiting') return
  let status: string | undefined
  try {
    const { data, response } = await pollLoginRequest()
    if (!data) {
      if (isPermanent(response?.status ?? 0)) {
        stopWaiting()
        phase.value = 'unavailable'
      } else {
        pollFailures.value++
      }
      return
    }
    status = data.status
  } catch {
    pollFailures.value++
    return
  }
  pollFailures.value = 0
  if (phase.value !== 'waiting') return
  if (status === 'confirmed') {
    stopWaiting()
    phase.value = 'confirmed'
    await loadAccount()
  } else if (status === 'cancelled' || status === 'expired' || status === 'not_eligible') {
    stopWaiting()
    phase.value = status
  }
}

function isPermanent(status: number) {
  return status >= 400 && status < 500 && status !== 408 && status !== 429
}

async function loadAccount() {
  loadingAccount.value = true
  try {
    await auth.fetchMe()
  } finally {
    loadingAccount.value = false
  }
  if (!auth.me) {
    phase.value = 'confirmedLoadFailed'
    return
  }
  phase.value = 'confirmed'
  await router.replace(safeNext(route.query.next))
}

function onVisibilityChange() {
  if (document.visibilityState === 'visible') void poll()
}

onMounted(() => { document.addEventListener('visibilitychange', onVisibilityChange); })
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', onVisibilityChange)
  stopWaiting()
  clearInterval(retryTimer)
  clearTimeout(copiedTimer)
})
</script>

<template>
  <div class="login-shell">
    <ArcaneSigil class="login-sigil spin" />
    <header class="login-header">
      <BrandMark to="/login" />
      <div class="prefs">
        <LocaleSwitch />
        <ThemeSwitch />
      </div>
    </header>
    <main class="login-main">
      <div class="access-form">
        <LoginSteps :step="step" />
        <section class="auth-card">
          <div class="auth-head">
            <p class="eyebrow">
              <AppIcon
                name="lock"
                :size="13"
              /><i
                class="sep"
                aria-hidden="true"
              >◆</i>{{ t('login.eyebrow') }}
            </p>
            <h1>{{ t('login.title') }}</h1>
            <p class="desc">
              {{ t('login.desc') }}
            </p>
          </div>
          <div class="auth-body">
            <template v-if="phase === 'waiting' && request">
              <div class="rg-notice login-state tone-warning">
                <span
                  class="login-state-text"
                  role="status"
                ><i class="dot" />{{ t('login.waiting') }}</span>
                <span
                  class="mono countdown"
                  data-testid="countdown"
                  :title="t('login.expiresIn', { time: countdown })"
                >{{ countdown }}</span>
              </div>
              <div
                v-if="pollFailures >= UNSTABLE_AFTER"
                class="rg-notice login-state tone-warning"
                role="status"
                data-testid="unstable"
              >
                <AppIcon
                  name="warn"
                  :size="15"
                />{{ t('login.unstable') }}
              </div>
              <div class="factors">
                <div>
                  <b class="factor-label">{{ t('login.digits') }}</b>
                  <strong
                    class="digits mono"
                    data-testid="digits"
                  >{{ request.digits }}</strong>
                  <p>{{ t('login.hint') }}</p>
                </div>
                <div>
                  <b class="factor-label">{{ t('login.loginLink') }}</b>
                  <!-- 暗色主题下也不能反色：很多扫码器识别不了浅码深底的反色二维码。padding 留出至少 4 个模块宽的静区 -->
                  <NQrCode
                    class="qr"
                    :value="request.deep_link"
                    color="#000"
                    background-color="#fff"
                    :size="100"
                    :padding="16"
                    data-testid="qrcode"
                  />
                  <p>{{ t('login.scan') }}</p>
                </div>
              </div>
              <NButton
                tag="a"
                type="primary"
                size="large"
                block
                class="login-action"
                :href="request.deep_link"
                target="_blank"
                rel="noopener"
              >
                <AppIcon
                  name="telegram"
                  :size="17"
                />{{ t('login.openTelegram') }}<AppIcon
                  class="trail"
                  name="arrow"
                  :size="15"
                />
              </NButton>
              <div
                v-if="manual"
                class="manual"
                data-testid="manual"
              >
                <I18nT
                  keypath="login.manual"
                  tag="p"
                >
                  <template #bot>
                    <button
                      type="button"
                      class="bot-name mono"
                      data-testid="bot-name"
                      :title="t('login.copyBot')"
                      @click="copy('bot')"
                    >
                      {{ manual.bot }}<AppIcon
                        :name="copyIcon('bot')"
                        :size="12"
                      />
                    </button>
                  </template>
                </I18nT>
                <p
                  v-if="copied?.what === 'bot' && !copied.ok"
                  class="copy-failed"
                  role="status"
                >
                  {{ t('login.copyFailed') }}
                </p>
                <div class="command">
                  <code
                    class="mono"
                    data-testid="start-command"
                  >{{ manual.command }}</code>
                  <NButton
                    quaternary
                    size="small"
                    data-testid="copy-command"
                    @click="copy('command')"
                  >
                    <AppIcon
                      :name="copyIcon('command')"
                      :size="14"
                    />{{ copied?.what === 'command' ? (copied.ok ? t('login.copied') : t('login.copyFailed')) : t('login.copy') }}
                  </NButton>
                </div>
              </div>
            </template>
            <template v-else>
              <div
                v-if="phase === 'confirmed'"
                class="feedback tone-good"
                role="status"
              >
                <AppIcon
                  name="check"
                  :size="25"
                />
                <div><h3>{{ t('login.confirmed') }}</h3></div>
              </div>
              <div
                v-else-if="phase === 'confirmedLoadFailed'"
                class="feedback tone-warning"
                role="alert"
                data-testid="confirmed-load-failed"
              >
                <AppIcon
                  name="warn"
                  :size="24"
                />
                <div>
                  <h3>{{ t('login.confirmedLoadFailed') }}</h3>
                  <NButton
                    size="small"
                    class="reload-account"
                    :loading="loadingAccount"
                    data-testid="reload-account"
                    @click="loadAccount"
                  >
                    {{ t('common.retry') }}
                  </NButton>
                </div>
              </div>
              <div
                v-else-if="phase === 'cancelled'"
                class="feedback tone-warning"
                role="status"
                data-testid="cancelled"
              >
                <AppIcon
                  name="warn"
                  :size="24"
                />
                <div><h3>{{ t('login.cancelled') }}</h3></div>
              </div>
              <div
                v-else-if="phase === 'expired'"
                class="feedback tone-warning"
                role="status"
                data-testid="expired"
              >
                <AppIcon
                  name="clock"
                  :size="24"
                />
                <div><h3>{{ t('login.expired') }}</h3></div>
              </div>
              <div
                v-else-if="phase === 'not_eligible'"
                class="feedback tone-red"
                role="alert"
                data-testid="not-eligible"
              >
                <AppIcon
                  name="lock"
                  :size="24"
                />
                <div>
                  <h3>{{ t('login.notEligible') }}</h3>
                  <p>{{ t('login.notEligibleHint') }}</p>
                </div>
              </div>
              <div
                v-else-if="lostEligibility"
                class="feedback tone-warning"
                role="alert"
                data-testid="lost-eligibility"
              >
                <AppIcon
                  name="lock"
                  :size="24"
                />
                <div>
                  <h3>{{ t('login.lostEligibility') }}</h3>
                  <p>{{ t('login.lostEligibilityHint') }}</p>
                </div>
              </div>
              <div
                v-else-if="sessionExpired"
                class="feedback tone-warning"
                role="alert"
                data-testid="session-expired"
              >
                <AppIcon
                  name="clock"
                  :size="24"
                />
                <div><h3>{{ t('login.sessionExpired') }}</h3></div>
              </div>
              <div
                v-else-if="phase === 'unavailable'"
                class="feedback tone-red"
                role="alert"
                data-testid="unavailable"
              >
                <AppIcon
                  name="warn"
                  :size="24"
                />
                <div><h3>{{ t('login.unavailable') }}</h3></div>
              </div>
              <div
                v-else
                class="feedback"
              >
                <AppIcon
                  name="lock"
                  :size="23"
                />
                <div>
                  <h3>{{ t('login.loginBrowser') }}</h3>
                  <p>{{ t('login.loginBrowserHint') }}</p>
                </div>
              </div>
              <div
                v-if="retryAfter > 0"
                class="rg-notice login-state tone-warning"
                role="status"
                data-testid="rate-limited"
              >
                <AppIcon
                  name="clock"
                  :size="15"
                />{{ t('login.tooManyRequests', { seconds: retryAfter }) }}
              </div>
              <NButton
                v-if="phase !== 'confirmed' && phase !== 'confirmedLoadFailed'"
                type="primary"
                size="large"
                block
                class="login-action"
                data-testid="start"
                :loading="starting"
                :disabled="retryAfter > 0 || starting"
                @click="start"
              >
                <AppIcon
                  v-if="phase === 'idle'"
                  name="telegram"
                  :size="17"
                />{{ phase === 'idle' ? t('login.start') : t('login.retry') }}<AppIcon
                  class="trail"
                  name="arrow"
                  :size="15"
                />
              </NButton>
            </template>
          </div>
        </section>
      </div>
    </main>
    <footer class="login-footer">
      <span class="mono">Madoumaki<span class="slash"> / </span>AUTH</span>
      <span class="login-footer-right">
        <span class="mono">{{ instance }}</span>
        <BuildStamp />
      </span>
    </footer>
  </div>
</template>

<style scoped>
.login-shell {
  position: relative;
  overflow: hidden;
  display: grid;
  grid-template-rows: 63px minmax(0, 1fr) 42px;
  min-height: 100svh;
}
:root[data-theme='dark'] .login-shell {
  background-color: var(--bg);
  background-image:
    var(--stars),
    radial-gradient(900px 600px at 50% 45%, color-mix(in srgb, var(--violet) 10%, transparent), transparent 70%),
    radial-gradient(600px 380px at 50% 48%, color-mix(in srgb, var(--accent) 7%, transparent), transparent 70%);
  background-size: 173px 181px, 211px 197px, 239px 223px, auto, auto;
}
:root[data-theme='light'] .login-shell {
  background:
    var(--paper-grain),
    radial-gradient(800px 560px at 50% 45%, color-mix(in srgb, var(--accent) 10%, transparent), transparent 70%),
    var(--bg);
}
.login-sigil {
  position: absolute;
  left: 50%;
  top: 50%;
  width: 860px;
  height: 860px;
  margin: -430px 0 0 -430px;
  color: var(--accent);
  opacity: 0.16;
  pointer-events: none;
  z-index: 0;
}
:root[data-theme='light'] .login-sigil {
  opacity: 0.2;
}
.login-header,
.login-main,
.login-footer {
  position: relative;
  z-index: 1;
}
.login-header,
.login-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 max(22px, calc((100vw - 1130px) / 2));
  background: color-mix(in srgb, var(--side) 88%, transparent);
}
.login-footer-right {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.login-header {
  border-bottom: 1px solid var(--edge);
}
.prefs {
  display: flex;
  align-items: center;
  gap: 8px;
}
.login-main {
  width: min(500px, calc(100% - 44px));
  display: grid;
  align-content: center;
  justify-self: center;
  padding: 28px 0;
}
.access-form {
  display: flex;
  flex-direction: column;
  min-width: 0;
  justify-content: center;
  gap: 13px;
}
.auth-card {
  position: relative;
  background: color-mix(in srgb, var(--surface) 92%, transparent);
  backdrop-filter: blur(10px);
  border: 1px solid var(--edge-strong);
  border-radius: 6px;
  box-shadow: var(--shadow);
}
.auth-card::before {
  content: '';
  position: absolute;
  inset: 6px;
  pointer-events: none;
  background:
    linear-gradient(var(--accent), var(--accent)) left top / 16px 1px,
    linear-gradient(var(--accent), var(--accent)) left top / 1px 16px,
    linear-gradient(var(--accent), var(--accent)) right top / 16px 1px,
    linear-gradient(var(--accent), var(--accent)) right top / 1px 16px,
    linear-gradient(var(--accent), var(--accent)) left bottom / 16px 1px,
    linear-gradient(var(--accent), var(--accent)) left bottom / 1px 16px,
    linear-gradient(var(--accent), var(--accent)) right bottom / 16px 1px,
    linear-gradient(var(--accent), var(--accent)) right bottom / 1px 16px;
  background-repeat: no-repeat;
}
.auth-head {
  padding: 24px 23px 18px;
  border-bottom: 1px solid var(--edge);
}
.eyebrow {
  display: flex;
  align-items: center;
  gap: 7px;
  color: var(--muted);
  font: 11px var(--mono);
  letter-spacing: 0.16em;
  margin-bottom: 9px;
}
.eyebrow .icon {
  color: var(--accent);
}
.eyebrow .sep {
  font-style: normal;
  font-size: 7px;
  color: color-mix(in srgb, var(--accent) 65%, var(--muted));
}
.auth-head h1 {
  font-size: 28px;
}
.desc {
  margin-top: 9px;
  font-size: 13px;
  color: var(--muted);
}
.auth-body {
  padding: 16px 23px 21px;
  display: flex;
  flex-direction: column;
  gap: 13px;
  min-height: 240px;
  justify-content: center;
}
.login-state {
  margin: 0;
}
.login-state-text {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
.countdown {
  margin-left: auto;
  letter-spacing: 0.04em;
}
.copy-failed {
  color: var(--red);
  font-size: 11px;
}
.reload-account {
  margin-top: 8px;
}
.factors {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  border: 1px solid var(--edge);
  border-radius: 4px;
  overflow: hidden;
  background: var(--bg);
}
.factors > div {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 184px;
  padding: 9px 8px;
  text-align: center;
}
.factors > div + div {
  border-left: 1px solid var(--edge);
}
.factor-label {
  color: var(--soft);
  font-size: 11px;
  font-weight: 600;
}
.digits {
  font-family: var(--display);
  font-size: 61px;
  line-height: 1.22;
  letter-spacing: 0.08em;
  color: var(--accent);
  font-weight: 600;
  text-shadow: 0 0 24px color-mix(in srgb, var(--accent) 35%, transparent);
  margin: 14px 0 12px;
}
.factors p {
  font-size: 10px;
  color: var(--muted);
}
/* 全局 border-box 会把 NQrCode 的 padding 算进 size，静区就压到码上了 */
.qr {
  box-sizing: content-box;
  border-radius: 4px;
}
.login-action {
  position: relative;
  min-height: 41px;
  font-size: 13px;
}
.login-action :deep(.n-button__content) {
  gap: 8px;
}
.login-action .trail {
  position: absolute;
  right: 12px;
}
.manual {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
  color: var(--muted);
}
.bot-name {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 0 3px;
  margin: 0 1px;
  border: 0;
  border-radius: 3px;
  background: none;
  color: var(--ink);
  font-weight: 600;
  font-size: inherit;
  cursor: pointer;
}
.bot-name:hover,
.bot-name:focus-visible {
  background: var(--hover);
}
.bot-name .icon {
  color: var(--muted);
}
.command {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 4px 4px 9px;
  background: var(--side);
  border: 1px solid var(--edge);
  border-radius: 4px;
}
.command code {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
  user-select: all;
  color: var(--ink);
  font-size: 11px;
}
.command :deep(.n-button__content) {
  gap: 5px;
}
.feedback {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 19px 11px;
  background: color-mix(in srgb, var(--tone, var(--muted)) 8%, var(--side));
  border: 1px solid color-mix(in srgb, var(--tone, var(--muted)) 25%, var(--edge));
  border-radius: 4px;
  color: var(--tone, var(--soft));
  min-height: 88px;
}
.feedback h3 {
  margin: 0;
  font-size: 15px;
}
.feedback p {
  font-size: 12px;
  color: var(--muted);
  margin-top: 3px;
}
.login-footer {
  border-top: 1px solid var(--edge);
  color: var(--muted);
  font-size: 11px;
  gap: 9px;
}
.slash {
  color: var(--accent);
}
@media (max-width: 900px) {
  .login-header,
  .login-footer {
    padding-inline: 18px;
  }
  .auth-head,
  .auth-body {
    padding-inline: 15px;
  }
}
@media (max-width: 650px) {
  .login-shell {
    grid-template-rows: 54px minmax(0, 1fr) auto;
  }
  .login-header,
  .login-footer {
    padding-inline: 12px;
  }
  .login-main {
    width: 100%;
    padding: 15px 12px;
    align-content: start;
  }
  .access-form {
    gap: 8px;
  }
  .auth-body {
    min-height: 0;
    padding-block: 12px 15px;
  }
  .auth-head {
    padding-block: 14px 11px;
  }
  .login-sigil {
    width: 620px;
    height: 620px;
    margin: -310px 0 0 -310px;
  }
  .auth-head h1 {
    font-size: 25px;
  }
  .factors > div {
    min-height: 151px;
  }
  .digits {
    font-size: 48px;
    margin: 12px 0;
  }
  .login-footer {
    padding-block: 8px;
    flex-wrap: wrap;
  }
}
</style>
