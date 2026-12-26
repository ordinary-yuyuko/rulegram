<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { NButton, NSpin } from 'naive-ui'
import { findExecutionRecordByTrace } from '../api/gen/sdk.gen'
import { statusOf, unwrap } from '../api/result'
import AppIcon from '../components/AppIcon.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const groupId = computed(() => Number(route.params.groupId))
const traceId = computed(() => String(route.params.traceId))
const listLink = computed(() => `/groups/${groupId.value}/records`)
const loadError = ref<number | null>(null)
const loading = ref(false)

async function load() {
  loadError.value = null
  loading.value = true
  try {
    const r = unwrap(await findExecutionRecordByTrace({ path: { group_id: groupId.value, trace_id: traceId.value } }))
    await router.replace(`/groups/${groupId.value}/records/${r.record_id}`)
  } catch (err) {
    loadError.value = statusOf(err)
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(traceId, load)
</script>

<template>
  <section
    v-if="loadError === 404 || loadError === 403"
    class="rg-state"
    data-testid="trace-record-not-found"
  >
    <AppIcon
      name="search"
      :size="22"
    />
    <h2>{{ t('recordByTrace.notFound') }}</h2>
    <p>{{ t('recordByTrace.notFoundDesc') }}</p>
    <RouterLink
      :to="listLink"
      class="rg-link"
      data-testid="trace-record-back"
    ><AppIcon
      name="arrow"
      :size="13"
      class="flip"
    />{{ t('recordByTrace.back') }}</RouterLink>
  </section>

  <section
    v-else-if="loadError !== null"
    class="rg-state tone-red"
    role="alert"
    data-testid="trace-record-error"
  >
    <AppIcon
      name="warn"
      :size="22"
    />
    <h2>{{ loadError === 503 ? t('common.unavailable') : t('records.loadFailed') }}</h2>
    <NButton
      size="small"
      :loading="loading"
      @click="load"
    >
      {{ t('common.retry') }}
    </NButton>
  </section>

  <section
    v-else
    class="rg-state"
    :aria-busy="true"
    data-testid="trace-record-loading"
  >
    <NSpin size="small" />
    <p>{{ t('recordByTrace.loading') }}</p>
  </section>
</template>

<style scoped>
.flip {
  transform: scaleX(-1);
}
</style>
