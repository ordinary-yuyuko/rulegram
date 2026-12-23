<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import PageHead from '../components/PageHead.vue'

const { t } = useI18n()
</script>

<template>
  <PageHead index="10" :section="t('nav.root')" :title="t('nav.rootBots')" />
</template>
