<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { RouterLink, RouterView, useRouter } from 'vue-router'
import { NButton, NLayout, NLayoutContent, NLayoutHeader, NSpace, NTag } from 'naive-ui'
import { logout as logoutApi } from '../api/gen/sdk.gen'
import { useAuthStore } from '../stores/auth'

const { t } = useI18n()
const auth = useAuthStore()
const router = useRouter()

async function logout() {
  try {
    await logoutApi()
  } finally {
    auth.clear()
    await router.replace('/login')
  }
}
</script>

<template>
  <NLayout>
    <NLayoutHeader bordered class="topbar">
      <NSpace align="center">
        <strong>{{ t('app.title') }}</strong>
        <RouterLink to="/">{{ t('nav.home') }}</RouterLink>
        <RouterLink to="/devices">{{ t('nav.devices') }}</RouterLink>
      </NSpace>
      <NSpace align="center">
        <span v-if="auth.me">{{ auth.me.display_name }}</span>
        <NTag v-if="auth.me?.is_root" type="warning" size="small">{{ t('topbar.root') }}</NTag>
        <span class="slot" :aria-label="t('topbar.localeSlot')" />
        <span class="slot" :aria-label="t('topbar.themeSlot')" />
        <NButton size="small" @click="logout">{{ t('topbar.logout') }}</NButton>
      </NSpace>
    </NLayoutHeader>
    <NLayoutContent class="content">
      <RouterView />
    </NLayoutContent>
  </NLayout>
</template>

<style scoped>
.topbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 0 16px;
  height: 56px;
}
.content {
  padding: 16px;
}
</style>
