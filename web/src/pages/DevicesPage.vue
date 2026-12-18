<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { NButton, NCard, NEmpty, NList, NListItem, NPopconfirm, NSpace, NTag, NText, useDialog } from 'naive-ui'
import { deleteAllSessions, deleteSession, listSessions } from '../api/gen/sdk.gen'
import type { SessionItem } from '../api/gen/types.gen'
import { useAuthStore } from '../stores/auth'

const { t, locale } = useI18n()
const router = useRouter()
const dialog = useDialog()
const auth = useAuthStore()

const sessions = ref<SessionItem[]>([])
const loading = ref(false)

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

async function load() {
  loading.value = true
  try {
    const { data } = await listSessions()
    sessions.value = data?.sessions ?? []
  } finally {
    loading.value = false
  }
}

async function toLogin() {
  auth.clear()
  await router.replace('/login')
}

async function revoke(s: SessionItem) {
  const { response } = await deleteSession({ path: { id: s.id } })
  if (response?.status === 204 && s.current) {
    await toLogin()
    return
  }
  await load()
}

function revokeAll() {
  dialog.warning({
    title: t('devices.logoutAll'),
    content: t('devices.confirmLogoutAll'),
    positiveText: t('devices.confirm'),
    negativeText: t('devices.cancel'),
    onPositiveClick: async () => {
      const { response } = await deleteAllSessions()
      if (response?.status === 204) await toLogin()
    },
  })
}

onMounted(load)
</script>

<template>
  <NCard :title="t('devices.title')">
    <template #header-extra>
      <NButton type="error" secondary size="small" data-testid="logout-all" @click="revokeAll">
        {{ t('devices.logoutAll') }}
      </NButton>
    </template>
    <NEmpty v-if="!loading && sessions.length === 0" :description="t('devices.empty')" />
    <NList v-else>
      <NListItem v-for="s in sessions" :key="s.id" :data-testid="`session-${s.id}`">
        <NSpace vertical :size="4">
          <NSpace align="center">
            <NText strong>{{ s.browser }}</NText>
            <NTag v-if="s.current" type="success" size="small" data-testid="current">{{ t('devices.current') }}</NTag>
          </NSpace>
          <NText depth="3">{{ t('devices.ip') }}: {{ s.ip }}</NText>
          <NText depth="3">{{ t('devices.lastUsed') }}: {{ relativeTime(s.last_used_at) }}</NText>
        </NSpace>
        <template #suffix>
          <NPopconfirm
            :positive-text="t('devices.confirm')"
            :negative-text="t('devices.cancel')"
            @positive-click="revoke(s)"
          >
            <template #trigger>
              <NButton size="small" :data-testid="`logout-${s.id}`">{{ t('devices.logout') }}</NButton>
            </template>
            {{ s.current ? t('devices.confirmLogoutCurrent') : t('devices.confirmLogout') }}
          </NPopconfirm>
        </template>
      </NListItem>
    </NList>
  </NCard>
</template>
