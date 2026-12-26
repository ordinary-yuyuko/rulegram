<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { getGroupUsage } from '../api/gen/sdk.gen'
import { unwrap } from '../api/result'
import { useGroup } from '../composables/useGroup'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import UsageTable, { type UsageRange } from '../components/usage/UsageTable.vue'

const { t } = useI18n()
const { group } = useGroup()

async function load(range: UsageRange) {
  return unwrap(await getGroupUsage({ path: { group_id: group.value.id }, query: range }))
}
</script>

<template>
  <PageHead
    index="04"
    :section="group.title || t('groupTerms.untitled')"
    :title="t('usage.title')"
  >
    {{ t('usage.groupDesc') }}
    <template #actions>
      <RouterLink
        :to="`/groups/${group.id}/llm-upstreams`"
        class="rg-link"
        data-testid="back-to-upstreams"
      >
        <AppIcon
          name="plug"
          :size="14"
        />{{ t('usage.backToUpstreams') }}<AppIcon
          name="arrow"
          :size="13"
        />
      </RouterLink>
    </template>
  </PageHead>
  <UsageTable
    :key="group.id"
    :load="load"
  >
    <template #not-found>
      <p>{{ t('records.noAccessDesc') }}</p>
      <RouterLink
        :to="`/groups/${group.id}`"
        class="rg-link"
      >{{ t('records.backToGroupHome') }}<AppIcon
        name="arrow"
        :size="13"
      /></RouterLink>
    </template>
  </UsageTable>
</template>
