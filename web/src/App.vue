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
import { navProgress } from './router'

const { locale, t } = useI18n()
const prefs = usePrefsStore()
const naiveLocale = computed(() => (locale.value === 'zh-CN' ? zhCN : enUS))
const naiveDateLocale = computed(() => (locale.value === 'zh-CN' ? dateZhCN : dateEnUS))
const theme = computed(() => (prefs.effectiveTheme === 'dark' ? darkTheme : null))
const overrides = computed(() => themeOverrides(prefs.effectiveTheme))

watchEffect(() => { applyTokens(prefs.effectiveTheme); })
</script>

<template>
  <NConfigProvider
    :locale="naiveLocale"
    :date-locale="naiveDateLocale"
    :theme="theme"
    :theme-overrides="overrides"
  >
    <NMessageProvider
      placement="bottom-right"
      :duration="3300"
      :keep-alive-on-hover="true"
    >
      <NDialogProvider>
        <div
          v-if="navProgress"
          class="nav-progress"
          role="progressbar"
          :aria-label="t('common.loading')"
          data-testid="nav-progress"
        />
        <RouterView />
      </NDialogProvider>
    </NMessageProvider>
  </NConfigProvider>
</template>

<style scoped>
.nav-progress {
  position: fixed;
  top: 0;
  left: 0;
  z-index: 3000;
  width: 100%;
  height: 2px;
  overflow: hidden;
  pointer-events: none;
}
.nav-progress::before {
  content: '';
  position: absolute;
  inset: 0 auto 0 0;
  width: 40%;
  background: var(--accent);
  animation: nav-progress 1.1s ease-in-out infinite;
}
@keyframes nav-progress {
  from {
    transform: translateX(-100%);
  }
  to {
    transform: translateX(250%);
  }
}
@media (prefers-reduced-motion: reduce) {
  .nav-progress::before {
    width: 100%;
    opacity: 0.6;
  }
}
</style>
