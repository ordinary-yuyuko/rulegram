<script setup lang="ts">
import { computed, onBeforeUnmount, provide, ref, watch, watchEffect, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import { NButton } from 'naive-ui'
import { getGroup } from '../api/gen/sdk.gen'
import type { GroupBody } from '../api/gen/types.gen'
import { statusOf, unwrap } from '../api/result'
import { groupKey } from '../composables/useGroup'
import { shellGroup } from '../composables/crumb'
import AppIcon from '../components/AppIcon.vue'
import UnavailableState from '../components/UnavailableState.vue'
import LoadingLine from '../components/LoadingLine.vue'

const { t } = useI18n()
const route = useRoute()

const group = ref<GroupBody | null>(null)
const loading = ref(false)
const errorStatus = ref<number | null>(null)
const refreshFailed = ref(false)

const canViewBlueprints = computed(() => (group.value?.allowed_actions ?? []).includes('group.blueprints.view'))
const inBlueprints = computed(() => route.name === 'groupBlueprints' || route.name === 'blueprintEditor' || route.name === 'blueprintImport')
const canViewRecords = computed(() => (group.value?.allowed_actions ?? []).includes('group.records.view'))
const canViewActionLogs = computed(() => (group.value?.allowed_actions ?? []).includes('group.actions.view'))
const canViewKV = computed(() => (group.value?.allowed_actions ?? []).includes('group.kv.view'))
const inRecords = computed(
  () => route.name === 'groupRecords' || route.name === 'executionRecord' || route.name === 'recordByTrace' || route.name === 'groupRecordExports',
)

let generation = 0

async function load() {
  const gen = ++generation
  const id = Number(route.params.groupId)
  refreshFailed.value = false
  if (!Number.isSafeInteger(id) || id <= 0) {
    group.value = null
    errorStatus.value = 404
    return
  }
  if (group.value?.id !== id) {
    group.value = null
    errorStatus.value = null
  }
  loading.value = true
  try {
    const g = unwrap(await getGroup({ path: { group_id: id } }))
    if (gen !== generation) return
    group.value = g
    errorStatus.value = null
  } catch (err) {
    if (gen !== generation) return
    const status = statusOf(err)
    if (group.value && status !== 404 && status !== 403) {
      refreshFailed.value = true
      return
    }
    group.value = null
    errorStatus.value = status
  } finally {
    if (gen === generation) loading.value = false
  }
}

provide(groupKey, {
  group: group as Ref<GroupBody>,
  setGroup: (g) => (group.value = g),
  reload: load,
})

watch(() => route.params.groupId, () => void load(), { immediate: true })

watchEffect(() => {
  const g = group.value
  shellGroup.value = g ? { id: g.id, title: g.title || t('groupTerms.untitled'), actions: g.allowed_actions ?? [] } : null
})
onBeforeUnmount(() => {
  if (shellGroup.value?.id === group.value?.id) shellGroup.value = null
})
</script>

<template>
  <template v-if="group">
    <nav
      class="group-subnav"
      :aria-label="t('groupNav.label')"
      data-testid="group-subnav"
    >
      <RouterLink
        :to="`/groups/${route.params.groupId}`"
        class="group-subnav-link"
        exact-active-class="is-current"
      >
        {{ t('groupNav.home') }}
      </RouterLink>
      <RouterLink
        :to="`/groups/${route.params.groupId}/llm-upstreams`"
        class="group-subnav-link"
        exact-active-class="is-current"
        data-testid="subnav-llm-upstreams"
      >
        {{ t('groupNav.llmUpstreams') }}
      </RouterLink>
      <RouterLink
        :to="`/groups/${route.params.groupId}/usage`"
        class="group-subnav-link"
        exact-active-class="is-current"
        data-testid="subnav-usage"
      >
        {{ t('groupNav.usage') }}
      </RouterLink>
      <RouterLink
        v-if="canViewBlueprints"
        :to="`/groups/${route.params.groupId}/blueprints`"
        class="group-subnav-link"
        :class="{ 'is-current': inBlueprints }"
        :aria-current="inBlueprints ? 'page' : undefined"
        data-testid="subnav-blueprints"
      >
        {{ t('groupNav.blueprints') }}
      </RouterLink>
      <RouterLink
        v-if="canViewRecords"
        :to="`/groups/${route.params.groupId}/records`"
        class="group-subnav-link"
        :class="{ 'is-current': inRecords }"
        :aria-current="inRecords ? 'page' : undefined"
        data-testid="subnav-records"
      >
        {{ t('groupNav.records') }}
      </RouterLink>
      <RouterLink
        v-if="canViewActionLogs"
        :to="`/groups/${route.params.groupId}/action-logs`"
        class="group-subnav-link"
        exact-active-class="is-current"
        data-testid="subnav-action-logs"
      >
        {{ t('groupNav.actionLogs') }}
      </RouterLink>
      <RouterLink
        v-if="canViewKV"
        :to="`/groups/${route.params.groupId}/kv`"
        class="group-subnav-link"
        exact-active-class="is-current"
        data-testid="subnav-kv"
      >
        {{ t('groupNav.kv') }}
      </RouterLink>
    </nav>
    <div
      v-if="refreshFailed"
      class="rg-notice tone-red"
      role="alert"
      data-testid="refresh-error"
    >
      <AppIcon
        name="warn"
        :size="16"
      />
      <span>{{ t('group.refreshFailed') }}</span>
      <NButton
        size="small"
        :loading="loading"
        @click="load"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>
    <RouterView :key="String(route.params.groupId)" />
  </template>

  <section
    v-else-if="errorStatus === 404 || errorStatus === 403"
    class="rg-state"
    data-testid="not-found"
  >
    <AppIcon
      name="search"
      :size="22"
    />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('group.notFoundDesc') }}</p>
    <RouterLink
      to="/groups"
      class="rg-link"
    >{{ t('group.backToGroups') }}<AppIcon
      name="arrow"
      :size="13"
    /></RouterLink>
  </section>

  <UnavailableState
    v-else-if="errorStatus === 503"
    :desc="t('group.unavailableDesc')"
    :loading="loading"
    @retry="load"
  />

  <section
    v-else-if="errorStatus !== null"
    class="rg-state tone-red"
    role="alert"
    data-testid="load-error"
  >
    <AppIcon
      name="warn"
      :size="22"
    />
    <h2>{{ t('group.loadFailed') }}</h2>
    <NButton
      size="small"
      :loading="loading"
      data-testid="retry"
      @click="load"
    >
      {{ t('common.retry') }}
    </NButton>
  </section>

  <section
    v-else
    class="rg-state"
    :aria-busy="true"
    data-testid="loading"
  >
    <LoadingLine />
  </section>
</template>

<style scoped>

.group-subnav {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  margin-bottom: 16px;
  border-bottom: 1px solid var(--edge);
}
.group-subnav-link {
  position: relative;
  display: inline-flex;
  align-items: center;
  min-height: 36px;
  padding: 0 12px;
  margin-bottom: -1px;
  border-bottom: 2px solid transparent;
  color: var(--soft);
  font-weight: 550;
  text-decoration: none;
}
.group-subnav-link:hover {
  background: var(--hover);
  color: var(--ink);
}
.group-subnav-link.is-current {
  border-bottom-color: var(--accent);
  color: var(--accent);
  font-weight: 650;
}
.group-subnav-link.is-current::after {
  content: '';
  position: absolute;
  left: 50%;
  bottom: -5px;
  width: 7px;
  height: 7px;
  margin-left: -3.5px;
  background: var(--bg);
  border: 1.5px solid var(--accent);
  transform: rotate(45deg);
  pointer-events: none;
}
</style>
