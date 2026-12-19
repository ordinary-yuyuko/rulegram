<script setup lang="ts">
import { useIssueText } from '../text'

defineProps<{ codes: string[]; id?: string }>()
const text = useIssueText()
</script>

<template>
  <p v-if="codes.length" :id="id" class="error" role="alert">
    {{ codes.map((c) => text.error(c)).join(' · ') }}
  </p>
</template>
