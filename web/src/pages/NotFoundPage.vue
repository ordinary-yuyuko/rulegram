<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AppIcon from '../components/AppIcon.vue'

const { t } = useI18n()
const route = useRoute()
const groupId = computed(() => route.params.groupId as string | undefined)
</script>

<template>
  <section
    class="rg-state"
    data-testid="not-found"
  >
    <AppIcon
      name="search"
      :size="22"
    />
    <h2>{{ t('common.pageNotFound') }}</h2>
    <p>{{ t('common.pageNotFoundDesc') }}</p>
    <RouterLink
      v-if="groupId"
      :to="`/groups/${groupId}`"
      class="rg-link"
    >{{ t('groupNav.home') }}<AppIcon
      name="arrow"
      :size="13"
    /></RouterLink>
    <RouterLink
      v-else
      to="/"
      class="rg-link"
    >{{ t('common.backHome') }}<AppIcon
      name="arrow"
      :size="13"
    /></RouterLink>
  </section>
</template>
