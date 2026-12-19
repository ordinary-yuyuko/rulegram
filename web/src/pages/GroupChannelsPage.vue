<script setup lang="ts">
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
</script>

<template>
  <section data-testid="group-channels">
    <h2>{{ t('groupChannels.title') }}</h2>
  </section>
</template>
