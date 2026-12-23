<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import PageHead from '../components/PageHead.vue'

const { t } = useI18n()
</script>

<template>
  <PageHead index="02" :section="t('nav.workspace')" :title="t('nav.myBots')" />
</template>
