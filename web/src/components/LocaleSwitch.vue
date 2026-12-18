<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { NSelect } from 'naive-ui'
import type { Locale } from '../i18n'
import { usePrefsStore } from '../stores/prefs'

const { t } = useI18n()
const prefs = usePrefsStore()

const options: { label: string; value: Locale }[] = [
  { label: '中文', value: 'zh-CN' },
  { label: 'English', value: 'en' },
]
</script>

<template>
  <NSelect
    :value="prefs.locale"
    :options="options"
    size="small"
    class="locale-switch"
    :aria-label="t('topbar.localeSlot')"
    data-testid="locale-switch"
    @update:value="(v: Locale) => prefs.setLocale(v)"
  />
</template>

<style scoped>
.locale-switch {
  width: 110px;
}
</style>
