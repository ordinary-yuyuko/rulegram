<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { RouterLink, RouterView, useRouter } from 'vue-router'
import { NButton, NLayout, NLayoutContent, NLayoutHeader, NSpace, NTag, NText, useThemeVars } from 'naive-ui'
import { logout as logoutApi } from '../api/gen/sdk.gen'
import { useAuthStore } from '../stores/auth'
import LocaleSwitch from '../components/LocaleSwitch.vue'
import ThemeSwitch from '../components/ThemeSwitch.vue'

const { t } = useI18n()
const auth = useAuthStore()
const router = useRouter()
const themeVars = useThemeVars()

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
        <NText v-if="auth.me" data-testid="display-name">{{ auth.me.display_name }}</NText>
        <NTag v-if="auth.me?.is_root" type="warning" size="small" data-testid="root-tag">{{ t('topbar.root') }}</NTag>
        <LocaleSwitch />
        <ThemeSwitch />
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
.topbar a {
  color: v-bind('themeVars.textColor2');
  text-decoration: none;
}
.topbar a.router-link-exact-active {
  color: v-bind('themeVars.primaryColor');
}
.content {
  padding: 16px;
}
</style>
