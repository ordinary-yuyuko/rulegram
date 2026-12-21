<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { getGroupUsage } from '../api/gen/sdk.gen'
import { unwrap } from '../api/result'
import { useGroup } from '../composables/useGroup'
import PageHead from '../components/PageHead.vue'
import UsageTable, { type UsageRange } from '../components/usage/UsageTable.vue'

const { t } = useI18n()
const { group } = useGroup()

async function load(range: UsageRange) {
  return unwrap(await getGroupUsage({ path: { group_id: group.value.id }, query: range }))
}
</script>

<template>
  <PageHead index="04" :section="group.title || t('groupTerms.untitled')" :title="t('usage.title')">
    {{ t('usage.groupDesc') }}
  </PageHead>
  <UsageTable :key="group.id" :load="load" />
</template>
