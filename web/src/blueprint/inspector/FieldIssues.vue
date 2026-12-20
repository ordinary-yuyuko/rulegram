<script setup lang="ts">
import { useIssueText, type IssueLike } from '../text'

defineProps<{ codes: IssueLike[]; id?: string }>()
const text = useIssueText()
</script>

<template>
  <p v-if="codes.length" :id="id" class="error" role="alert">
    {{ codes.map((c) => text.error(c)).join(' · ') }}
  </p>
</template>
