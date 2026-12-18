<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '../stores/auth'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'

const { t } = useI18n()
const auth = useAuthStore()
</script>

<template>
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
