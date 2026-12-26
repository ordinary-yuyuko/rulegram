<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { getBotStatus } from '../api/gen/sdk.gen'
import type { BotStatus } from '../api/gen/types.gen'
import { unwrap } from '../api/result'
import { useAuthStore } from '../stores/auth'
import { visibleNavGroups } from '../nav'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'

const { t } = useI18n()
const auth = useAuthStore()
const bot = ref<BotStatus | null>(null)

const ENTRY_DESC: Record<string, string> = {
  groups: 'home.entryGroups',
  myBots: 'home.entryMyBots',
  devices: 'home.entryDevices',
}
const entries = computed(() =>
  visibleNavGroups(false, auth.scope)
    .flatMap((g) => g.items)
    .filter((i) => ENTRY_DESC[i.name]),
)

watch(
  () => auth.me?.is_root,
  async (isRoot) => {
    bot.value = null
    if (!isRoot) return
    try {
      bot.value = unwrap(await getBotStatus())
    } catch {
      bot.value = null
    }
  },
  { immediate: true },
)
</script>

<template>
  <PageHead
    index="01"
    :section="t('nav.workspace')"
    :title="t('home.title')"
  >
    <span data-testid="welcome">{{ t('home.welcome', { name: auth.me?.display_name ?? '' }) }}</span>
    <template v-if="auth.me?.is_root">
      ·
      <span data-testid="is-root">{{ t('home.isRoot') }}</span>
    </template>
  </PageHead>
  <div
    v-if="bot && !bot.can_read_all_group_messages"
    class="rg-notice tone-warning privacy"
    role="status"
    data-testid="privacy-mode"
  >
    <AppIcon
      name="warn"
      :size="16"
    />
    <span>
      <strong>{{ t('home.privacyTitle', { bot: `@${bot.username}` }) }}</strong>
      {{ t('home.privacyHint') }}
    </span>
  </div>
  <nav
    class="entries"
    :aria-label="t('home.entries')"
    data-testid="home-entries"
  >
    <RouterLink
      v-for="e in entries"
      :key="e.name"
      :to="e.path"
      class="entry rg-panel"
    >
      <AppIcon
        :name="e.icon"
        :size="18"
      />
      <span>
        <b>{{ t(`nav.${e.name}`) }}</b>
        <small>{{ t(ENTRY_DESC[e.name]) }}</small>
      </span>
      <AppIcon
        class="entry-arrow"
        name="arrow"
        :size="14"
      />
    </RouterLink>
  </nav>
</template>

<style scoped>
.privacy strong {
  margin-right: 4px;
  color: var(--ink);
}
.entries {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
  gap: 12px;
}
.entry {
  display: flex;
  align-items: flex-start;
  gap: 11px;
  padding: 14px 15px;
  color: var(--soft);
  transition: border-color 0.16s;
}
.entry + .entry {
  margin-top: 0;
}
.entry:hover {
  border-color: var(--edge-strong);
}
.entry > .icon {
  flex: none;
  margin-top: 1px;
  color: var(--accent);
}
.entry b {
  display: block;
  color: var(--ink);
  font-size: 13px;
  font-weight: 600;
}
.entry small {
  display: block;
  margin-top: 3px;
  color: var(--muted);
  font-size: 12px;
}
.entry-arrow {
  margin-left: auto;
  flex: none;
  color: var(--muted);
}
.entry:hover .entry-arrow,
.entry:hover b {
  color: var(--accent);
}
</style>
