<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { NEmpty, NSpace, NText } from 'naive-ui'
import { useAuthStore } from '../stores/auth'

const { t } = useI18n()
const auth = useAuthStore()
</script>

<template>
  <NSpace vertical align="center">
    <NText strong data-testid="welcome">{{ t('home.welcome', { name: auth.me?.display_name ?? '' }) }}</NText>
    <NText v-if="auth.me?.is_root" depth="3" data-testid="is-root">{{ t('home.isRoot') }}</NText>
    <NEmpty :description="t('home.empty')" data-testid="empty" />
  </NSpace>
</template>
