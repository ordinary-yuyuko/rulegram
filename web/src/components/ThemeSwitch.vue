<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { NButton, NButtonGroup, NTooltip } from 'naive-ui'
import { usePrefsStore, type ThemePref } from '../stores/prefs'

const { t } = useI18n()
const prefs = usePrefsStore()

const options: { value: ThemePref; label: string; path: string }[] = [
  {
    value: 'light',
    label: 'theme.light',
    path: 'M12 7a5 5 0 1 0 0 10a5 5 0 0 0 0-10zM12 1v3M12 20v3M4.2 4.2l2.1 2.1M17.7 17.7l2.1 2.1M1 12h3M20 12h3M4.2 19.8l2.1-2.1M17.7 6.3l2.1-2.1',
  },
  { value: 'dark', label: 'theme.dark', path: 'M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z' },
  { value: 'system', label: 'theme.system', path: 'M3 4h18v12H3zM8 20h8M12 16v4' },
]
</script>

<template>
  <NButtonGroup size="small" role="radiogroup" :aria-label="t('topbar.themeSlot')" data-testid="theme-switch">
    <NTooltip v-for="o in options" :key="o.value">
      <template #trigger>
        <NButton
          :type="prefs.themePref === o.value ? 'primary' : 'default'"
          :secondary="prefs.themePref === o.value"
          role="radio"
          :aria-checked="prefs.themePref === o.value"
          :aria-label="t(o.label)"
          :data-testid="`theme-${o.value}`"
          @click="prefs.setThemePref(o.value)"
        >
          <svg
            viewBox="0 0 24 24"
            width="16"
            height="16"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path :d="o.path" />
          </svg>
        </NButton>
      </template>
      {{ t(o.label) }}
    </NTooltip>
  </NButtonGroup>
</template>
