<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { NAlert, NButton, NCard, NQrCode, NSpace } from 'naive-ui'
import { createLoginRequest, pollLoginRequest } from '../api/gen/sdk.gen'
import type { LoginRequestBody } from '../api/gen/types.gen'
import { useAuthStore } from '../stores/auth'
import { safeNext } from '../router'
import LocaleSwitch from '../components/LocaleSwitch.vue'
import ThemeSwitch from '../components/ThemeSwitch.vue'

type Phase = 'idle' | 'waiting' | 'cancelled' | 'expired' | 'unavailable'

const POLL_MS = 4000

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const phase = ref<Phase>('idle')
const request = ref<LoginRequestBody | null>(null)
const secondsLeft = ref(0)
const retryAfter = ref(0)
const starting = ref(false)

let pollTimer: ReturnType<typeof setInterval> | undefined
let countdownTimer: ReturnType<typeof setInterval> | undefined
let retryTimer: ReturnType<typeof setInterval> | undefined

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
    pollTimer = setInterval(poll, POLL_MS)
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
    const { data } = await pollLoginRequest()
    if (!data) {
      stopWaiting()
      phase.value = 'unavailable'
      return
    }
    status = data.status
  } catch {
    stopWaiting()
    phase.value = 'unavailable'
    return
  }
  if (phase.value !== 'waiting') return
  if (status === 'confirmed') {
    stopWaiting()
    await auth.fetchMe()
    await router.replace(safeNext(route.query.next))
  } else if (status === 'cancelled' || status === 'expired') {
    stopWaiting()
    phase.value = status
  }
}

function onVisibilityChange() {
  if (document.visibilityState === 'visible') void poll()
}

onMounted(() => document.addEventListener('visibilitychange', onVisibilityChange))
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', onVisibilityChange)
  stopWaiting()
  clearInterval(retryTimer)
})
</script>

<template>
  <div class="login">
    <NSpace class="prefs" align="center">
      <LocaleSwitch />
      <ThemeSwitch />
    </NSpace>
    <NCard :title="t('login.title')" class="card">
      <div class="body">
        <template v-if="phase === 'waiting' && request">
          <div class="digits" data-testid="digits">{{ request.digits }}</div>
          <p>{{ t('login.hint') }}</p>
          <NButton tag="a" type="primary" :href="request.deep_link" target="_blank" rel="noopener">
            {{ t('login.openTelegram') }}
          </NButton>
          <!-- 暗色主题下也不能反色：很多扫码器识别不了浅码深底的反色二维码。padding 留出至少 4 个模块宽的静区 -->
          <NQrCode
            :value="request.deep_link"
            color="#000"
            background-color="#fff"
            :size="200"
            :padding="32"
            data-testid="qrcode"
          />
          <span data-testid="countdown">{{ t('login.expiresIn', { time: countdown }) }}</span>
        </template>
        <template v-else>
          <NAlert v-if="phase === 'cancelled'" type="warning" data-testid="cancelled">{{ t('login.cancelled') }}</NAlert>
          <NAlert v-if="phase === 'expired'" type="warning" data-testid="expired">{{ t('login.expired') }}</NAlert>
          <NAlert v-if="phase === 'unavailable'" type="error" data-testid="unavailable">
            {{ t('login.unavailable') }}
          </NAlert>
          <NAlert v-if="retryAfter > 0" type="warning" data-testid="rate-limited">
            {{ t('login.tooManyRequests', { seconds: retryAfter }) }}
          </NAlert>
          <NButton
            type="primary"
            data-testid="start"
            :loading="starting"
            :disabled="retryAfter > 0 || starting"
            @click="start"
          >
            {{ phase === 'idle' ? t('login.start') : t('login.retry') }}
          </NButton>
        </template>
      </div>
    </NCard>
  </div>
</template>

<style scoped>
.login {
  position: relative;
  display: flex;
  justify-content: center;
  padding: 64px 16px;
}
.prefs {
  position: absolute;
  top: 16px;
  right: 16px;
}
.card {
  max-width: 400px;
}
.body {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
}
.digits {
  font-size: 4rem;
  font-weight: 700;
  line-height: 1;
}
</style>
