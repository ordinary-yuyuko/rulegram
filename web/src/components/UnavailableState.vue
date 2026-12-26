<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { NButton } from 'naive-ui'
import AppIcon from './AppIcon.vue'

defineProps<{ desc: string; loading?: boolean }>()
defineEmits<{ retry: [] }>()

const { t } = useI18n()
</script>

<template>
  <section
    class="rg-state tone-warning"
    role="alert"
    data-testid="unavailable"
  >
    <AppIcon
      name="warn"
      :size="22"
    />
    <h2>{{ t('common.unavailable') }}</h2>
    <p>{{ desc }}</p>
    <NButton
      size="small"
      :loading="loading"
      :disabled="loading"
      data-testid="retry"
      @click="$emit('retry')"
    >
      {{ t('common.retry') }}
    </NButton>
  </section>
</template>
