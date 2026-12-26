<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { getRootUsage } from '../api/gen/sdk.gen'
import type { GetRootUsageData, UsageBody, UsageGroup, UsageLlmUpstream } from '../api/gen/types.gen'
import { unwrap } from '../api/result'
import { queryString, useQueryState } from '../composables/useQueryState'
import PageHead from '../components/PageHead.vue'
import UsageTable, { type UsageRange } from '../components/usage/UsageTable.vue'

const { t } = useI18n()

const { values: q, set } = useQueryState({ group: queryString(), llm_upstream: queryString() })
const groupFilter = computed({
  get: () => (/^\d+$/.test(q.group) ? q.group : ''),
  set: (v: string) => { set({ group: v }); },
})
const upstreamFilter = computed({
  get: () => (/^(platform|group):\d+$/.test(q.llm_upstream) ? q.llm_upstream : ''),
  set: (v: string) => { set({ llm_upstream: v }); },
})
const knownGroups = ref(new Map<number, UsageGroup>())
const knownUpstreams = ref(new Map<string, UsageLlmUpstream>())

const groupOptions = computed(() => [...knownGroups.value.values()].sort((a, b) => a.title.localeCompare(b.title)))
const upstreamOptions = computed(() =>
  [...knownUpstreams.value.entries()].sort(([, a], [, b]) => (a.kind === b.kind ? a.name.localeCompare(b.name) : a.kind === 'platform' ? -1 : 1)),
)

const load = computed(() => {
  const groupId = groupFilter.value ? Number(groupFilter.value) : undefined
  const [kind, id] = upstreamFilter.value.split(':')
  return async (range: UsageRange) => {
    const query: GetRootUsageData['query'] = { ...range }
    if (groupId !== undefined) query.group_id = groupId
    if (kind === 'platform' || kind === 'group') {
      query.llm_upstream_kind = kind
      query.llm_upstream_id = Number(id)
    }
    return unwrap(await getRootUsage({ query }))
  }
})

function remember(body: UsageBody) {
  const groups = new Map(knownGroups.value)
  for (const g of body.groups ?? []) groups.set(g.id, g)
  knownGroups.value = groups
  const upstreams = new Map(knownUpstreams.value)
  for (const u of body.llm_upstreams ?? []) upstreams.set(`${u.kind}:${u.id}`, u)
  knownUpstreams.value = upstreams
}
</script>

<template>
  <PageHead
    index="09"
    :section="t('nav.root')"
    :title="t('usage.title')"
  >
    {{ t('usage.rootDesc') }}
  </PageHead>
  <UsageTable
    :load="load"
    show-group
    @loaded="remember"
  >
    <template #not-found>
      <p>{{ t('usage.rootOnly') }}</p>
    </template>
    <template #filters>
      <label class="rg-field">
        <span class="label">{{ t('usage.filterGroup') }}</span>
        <select
          v-model="groupFilter"
          class="rg-input"
          data-testid="usage-filter-group"
        >
          <option value="">{{ t('usage.allGroups') }}</option>
          <option
            v-for="g in groupOptions"
            :key="g.id"
            :value="String(g.id)"
          >{{ g.title }}</option>
        </select>
      </label>
      <label class="rg-field">
        <span class="label">{{ t('usage.filterUpstream') }}</span>
        <select
          v-model="upstreamFilter"
          class="rg-input"
          data-testid="usage-filter-upstream"
        >
          <option value="">{{ t('usage.allUpstreams') }}</option>
          <option
            v-for="[key, u] in upstreamOptions"
            :key="key"
            :value="key"
          >{{ u.kind === 'group' ? `${u.name} · BYOK` : u.name }}</option>
        </select>
      </label>
    </template>
  </UsageTable>
</template>
