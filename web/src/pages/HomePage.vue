<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { NEmpty } from 'naive-ui'
import { useAuthStore } from '../stores/auth'

const { t } = useI18n()
const auth = useAuthStore()
</script>

<template>
  <NEmpty :description="t('home.welcome', { name: auth.me?.display_name ?? '' })">
    <template v-if="auth.me?.is_root" #extra>{{ t('home.isRoot') }}</template>
  </NEmpty>
</template>
