<script setup lang="ts">
import { computed, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  NConfigProvider,
  NDialogProvider,
  NMessageProvider,
  darkTheme,
  dateEnUS,
  dateZhCN,
  enUS,
  zhCN,
} from 'naive-ui'
import { usePrefsStore } from './stores/prefs'
import { applyTokens, themeOverrides } from './theme/tokens'

const { locale } = useI18n()
const prefs = usePrefsStore()
const naiveLocale = computed(() => (locale.value === 'zh-CN' ? zhCN : enUS))
const naiveDateLocale = computed(() => (locale.value === 'zh-CN' ? dateZhCN : dateEnUS))
const theme = computed(() => (prefs.effectiveTheme === 'dark' ? darkTheme : null))
const overrides = computed(() => themeOverrides(prefs.effectiveTheme))

watchEffect(() => applyTokens(prefs.effectiveTheme))
</script>

<template>
  <NConfigProvider
    :locale="naiveLocale"
    :date-locale="naiveDateLocale"
    :theme="theme"
    :theme-overrides="overrides"
  >
    <NMessageProvider placement="bottom-right" :duration="3300" :keep-alive-on-hover="true">
      <NDialogProvider>
        <RouterView />
      </NDialogProvider>
    </NMessageProvider>
  </NConfigProvider>
</template>
