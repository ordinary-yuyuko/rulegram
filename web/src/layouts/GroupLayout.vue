<script setup lang="ts">
import { provide, ref, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import { NButton, NSpin } from 'naive-ui'
import { getGroup } from '../api/gen/sdk.gen'
import type { GroupBody } from '../api/gen/types.gen'
import { statusOf, unwrap } from '../api/result'
import { groupKey } from '../composables/useGroup'
import AppIcon from '../components/AppIcon.vue'

const { t } = useI18n()
const route = useRoute()

const group = ref<GroupBody | null>(null)
const loading = ref(false)
const errorStatus = ref<number | null>(null)

let generation = 0

async function load() {
  const gen = ++generation
  const id = Number(route.params.groupId)
  if (!Number.isSafeInteger(id) || id <= 0) {
    group.value = null
    errorStatus.value = 404
    return
  }
  loading.value = true
  try {
    const g = unwrap(await getGroup({ path: { group_id: id } }))
    if (gen !== generation) return
    group.value = g
    errorStatus.value = null
  } catch (err) {
    if (gen !== generation) return
    group.value = null
    errorStatus.value = statusOf(err)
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
</script>

<template>
  <RouterView v-if="group" />

  <section v-else-if="errorStatus === 404 || errorStatus === 403" class="rg-state" data-testid="not-found">
    <AppIcon name="search" :size="22" />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('group.notFoundDesc') }}</p>
    <RouterLink to="/groups" class="rg-link">{{ t('group.backToGroups') }}<AppIcon name="arrow" :size="13" /></RouterLink>
  </section>

  <section v-else-if="errorStatus === 503" class="rg-state tone-warning" role="alert" data-testid="unavailable">
    <AppIcon name="warn" :size="22" />
    <h2>{{ t('common.unavailable') }}</h2>
    <p>{{ t('group.unavailableDesc') }}</p>
    <NButton size="small" :loading="loading" data-testid="retry" @click="load">{{ t('common.retry') }}</NButton>
  </section>

  <section v-else-if="errorStatus !== null" class="rg-state tone-red" role="alert" data-testid="load-error">
    <AppIcon name="warn" :size="22" />
    <h2>{{ t('group.loadFailed') }}</h2>
    <NButton size="small" :loading="loading" data-testid="retry" @click="load">{{ t('common.retry') }}</NButton>
  </section>

  <section v-else class="rg-state" :aria-busy="true" data-testid="loading">
    <NSpin size="small" />
  </section>
</template>
