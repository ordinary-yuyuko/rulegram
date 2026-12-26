<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Locale } from '../i18n'
import { usePrefsStore } from '../stores/prefs'
import AppIcon from './AppIcon.vue'

const { t } = useI18n()
const prefs = usePrefsStore()

const options: { label: string; value: Locale }[] = [
  { label: '中文', value: 'zh-CN' },
  { label: 'English', value: 'en' },
]

function onChange(e: Event) {
  prefs.setLocale((e.target as HTMLSelectElement).value as Locale)
}
</script>

<template>
  <label class="locale">
    <select
      :value="prefs.locale"
      :aria-label="t('topbar.localeSlot')"
      data-testid="locale-switch"
      @change="onChange"
    >
      <option
        v-for="o in options"
        :key="o.value"
        :value="o.value"
      >{{ o.label }}</option>
    </select>
    <AppIcon
      name="down"
      :size="11"
    />
  </label>
</template>

<style scoped>
.locale {
  position: relative;
  display: flex;
  align-items: center;
}
select {
  height: 29px;
  appearance: none;
  background: var(--surface);
  border: 1px solid var(--edge);
  border-radius: 4px;
  padding: 0 21px 0 8px;
  font-size: 11px;
  cursor: pointer;
}
select:hover {
  border-color: var(--edge-strong);
}
.locale > .icon {
  position: absolute;
  right: 7px;
  pointer-events: none;
  color: var(--muted);
}
</style>
