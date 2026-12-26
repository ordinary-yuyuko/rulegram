<script setup lang="ts">
import { NSpin } from 'naive-ui'
import { useI18n } from 'vue-i18n'

defineProps<{ label?: string }>()
const { t } = useI18n()
</script>

<template>
  <div
    class="rg-more"
    role="status"
  >
    <NSpin size="small" />{{ label ?? t('common.loading') }}
  </div>
</template>
