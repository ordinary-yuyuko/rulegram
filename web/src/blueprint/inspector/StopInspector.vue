<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { issuesUnder, type Issue } from '../issues'
import FieldIssues from './FieldIssues.vue'

defineProps<{ issues?: Issue[] }>()
const { t } = useI18n()
</script>

<template>
  <div class="bp-fields">
    <p class="muted bp-note">
      {{ t('blueprintEditor.stop.desc') }}
    </p>
    <FieldIssues :codes="issuesUnder(issues, 'config').map((i) => i.code)" />
  </div>
</template>
