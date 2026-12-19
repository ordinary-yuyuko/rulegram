<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getBotStatus } from '../api/gen/sdk.gen'
import type { BotStatus } from '../api/gen/types.gen'
import { unwrap } from '../api/result'
import { useAuthStore } from '../stores/auth'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'

const { t } = useI18n()
const auth = useAuthStore()
const bot = ref<BotStatus | null>(null)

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
  <div v-if="bot && !bot.can_read_all_group_messages" class="rg-notice tone-warning privacy" role="status" data-testid="privacy-mode">
    <AppIcon name="warn" :size="16" />
    <span>
      <strong>{{ t('home.privacyTitle', { bot: `@${bot.username}` }) }}</strong>
      {{ t('home.privacyHint') }}
    </span>
  </div>
  <PageHead index="01" :section="t('nav.workspace')" :title="t('home.title')">
    <span data-testid="welcome">{{ t('home.welcome', { name: auth.me?.display_name ?? '' }) }}</span>
    <template v-if="auth.me?.is_root">
      ·
      <span data-testid="is-root">{{ t('home.isRoot') }}</span>
    </template>
  </PageHead>
  <section class="empty" data-testid="empty">
    <AppIcon name="lines" :size="20" />
    <p>{{ t('home.empty') }}</p>
  </section>
</template>

<style scoped>
.privacy strong {
  margin-right: 4px;
  color: var(--ink);
}
.empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  min-height: 220px;
  background: var(--surface);
  border: 1px solid var(--edge);
  border-radius: var(--radius);
  color: var(--muted);
  font-size: 13px;
}
.empty > .icon {
  color: var(--accent);
}
</style>
