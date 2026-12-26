<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { usePrefsStore, type ThemePref } from '../stores/prefs'
import AppIcon from './AppIcon.vue'
import type { IconName } from './icons'

const { t } = useI18n()
const prefs = usePrefsStore()

const options: { value: ThemePref; label: string; icon: IconName }[] = [
  { value: 'light', label: 'theme.light', icon: 'sun' },
  { value: 'dark', label: 'theme.dark', icon: 'moon' },
  { value: 'system', label: 'theme.system', icon: 'system' },
]
</script>

<template>
  <div
    class="themes"
    role="group"
    :aria-label="t('topbar.themeSlot')"
    data-testid="theme-switch"
  >
    <button
      v-for="o in options"
      :key="o.value"
      type="button"
      :aria-pressed="prefs.themePref === o.value"
      :aria-label="t(o.label)"
      :title="t(o.label)"
      :data-testid="`theme-${o.value}`"
      @click="prefs.setThemePref(o.value)"
    >
      <AppIcon
        :name="o.icon"
        :size="14"
      />
    </button>
  </div>
</template>

<style scoped>
.themes {
  display: flex;
  align-items: center;
  padding: 2px;
  gap: 1px;
  border: 1px solid var(--edge);
  border-radius: 4px;
  background: var(--surface);
}
button {
  display: grid;
  place-items: center;
  width: 25px;
  height: 23px;
  padding: 0;
  border: 0;
  border-radius: 3px;
  background: none;
  color: var(--muted);
  cursor: pointer;
  transition: background-color 0.16s;
}
button:hover {
  background: var(--hover);
  color: var(--ink);
}
button[aria-pressed='true'] {
  background: var(--accent-soft);
  color: var(--accent);
}
@media (max-width: 650px) {
  button {
    width: 22px;
  }
}
</style>
