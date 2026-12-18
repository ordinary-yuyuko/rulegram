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
  lightTheme,
  zhCN,
} from 'naive-ui'
import { usePrefsStore } from './stores/prefs'

const { locale } = useI18n()
const prefs = usePrefsStore()
const naiveLocale = computed(() => (locale.value === 'zh-CN' ? zhCN : enUS))
const naiveDateLocale = computed(() => (locale.value === 'zh-CN' ? dateZhCN : dateEnUS))
const theme = computed(() => (prefs.effectiveTheme === 'dark' ? darkTheme : null))

watchEffect(() => {
  const dark = prefs.effectiveTheme === 'dark'
  const bodyColor = (dark ? darkTheme : lightTheme).common.bodyColor
  document.documentElement.style.colorScheme = dark ? 'dark' : 'light'
  document.documentElement.style.backgroundColor = bodyColor
  document.body.style.backgroundColor = bodyColor
})
</script>

<template>
  <NConfigProvider :locale="naiveLocale" :date-locale="naiveDateLocale" :theme="theme">
    <NMessageProvider>
      <NDialogProvider>
        <RouterView />
      </NDialogProvider>
    </NMessageProvider>
  </NConfigProvider>
</template>
