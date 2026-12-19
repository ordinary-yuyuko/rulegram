<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { NButton, NSpin } from 'naive-ui'
import { listAllGroups } from '../api/gen/sdk.gen'
import type { RootGroupItem } from '../api/gen/types.gen'
import { statusOf, unwrap } from '../api/result'
import { useCursorList } from '../composables/useCursorList'
import { dateTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'

type BotFilter = 'all' | 'present' | 'left'
type ServingFilter = 'all' | 'true' | 'false'

const SEARCH_DELAY_MS = 300

const { t } = useI18n()

const query = ref('')
const applied = ref('')
const botStatus = ref<BotFilter>('all')
const serving = ref<ServingFilter>('all')

const list = useCursorList<RootGroupItem>(async (cursor) =>
  unwrap(
    await listAllGroups({
      query: {
        cursor,
        q: applied.value || undefined,
        bot_status: botStatus.value === 'all' ? undefined : botStatus.value,
        serving: serving.value === 'all' ? undefined : serving.value,
      },
    }),
  ),
)
const { items, loading, done, sentinel } = list

const errorStatus = computed(() => (list.error.value ? statusOf(list.error.value) : null))
const notFound = computed(() => errorStatus.value === 404)
const filtered = computed(() => applied.value !== '' || botStatus.value !== 'all' || serving.value !== 'all')

const botOptions: { value: BotFilter; label: string }[] = [
  { value: 'all', label: 'rootGroups.all' },
  { value: 'present', label: 'groupTerms.present' },
  { value: 'left', label: 'groupTerms.left' },
]
const servingOptions: { value: ServingFilter; label: string }[] = [
  { value: 'all', label: 'rootGroups.all' },
  { value: 'true', label: 'groupTerms.serving' },
  { value: 'false', label: 'groupTerms.notServing' },
]

let searchTimer: ReturnType<typeof setTimeout> | undefined

function applySearch() {
  clearTimeout(searchTimer)
  const q = query.value.trim()
  if (q !== applied.value) applied.value = q
}

watch(query, () => {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(applySearch, SEARCH_DELAY_MS)
})
watch([applied, botStatus, serving], () => void list.reset())

function servingTone(g: RootGroupItem) {
  if (g.serving) return 'tone-good'
  return g.bot_status === 'present' ? 'tone-warning' : ''
}

onMounted(() => void list.reset())
onBeforeUnmount(() => clearTimeout(searchTimer))
</script>

<template>
  <PageHead index="05" :section="t('nav.root')" :title="t('rootGroups.title')">
    {{ t('rootGroups.desc') }}
  </PageHead>

  <section v-if="notFound" class="rg-state" data-testid="not-found">
    <AppIcon name="search" :size="22" />
    <h2>{{ t('common.notFound') }}</h2>
    <p>{{ t('common.notFoundDesc') }}</p>
  </section>

  <template v-else>
    <div v-if="errorStatus !== null" class="rg-notice tone-red" role="alert" data-testid="load-error">
      <AppIcon name="warn" :size="16" />
      <span>{{ errorStatus === 503 ? t('common.unavailable') : t('rootGroups.loadFailed') }}</span>
      <NButton size="small" :loading="loading" @click="list.retry()">{{ t('common.retry') }}</NButton>
    </div>

    <section class="rg-panel" :aria-busy="loading">
      <div class="rg-panel-head">
        <label class="rg-search">
          <AppIcon name="search" :size="16" />
          <input
            v-model="query"
            type="search"
            :aria-label="t('rootGroups.search')"
            :placeholder="t('rootGroups.search')"
            data-testid="search"
            @keydown.enter="applySearch"
          />
        </label>
        <div class="rg-panel-tools">
          <div class="rg-seg" role="group" :aria-label="t('groupTerms.botStatus')">
            <span aria-hidden="true">{{ t('groupTerms.botStatus') }}</span>
            <button
              v-for="o in botOptions"
              :key="o.value"
              type="button"
              :aria-pressed="botStatus === o.value"
              :data-testid="`bot-${o.value}`"
              @click="botStatus = o.value"
            >
              {{ t(o.label) }}
            </button>
          </div>
          <div class="rg-seg" role="group" :aria-label="t('groupTerms.servingStatus')">
            <span aria-hidden="true">{{ t('groupTerms.servingStatus') }}</span>
            <button
              v-for="o in servingOptions"
              :key="o.value"
              type="button"
              :aria-pressed="serving === o.value"
              :data-testid="`serving-${o.value}`"
              @click="serving = o.value"
            >
              {{ t(o.label) }}
            </button>
          </div>
        </div>
      </div>
      <div class="rg-table-wrap">
        <table class="rg-table">
          <thead>
            <tr>
              <th scope="col">{{ t('groupTerms.title') }}</th>
              <th scope="col">{{ t('groupTerms.chatId') }}</th>
              <th scope="col">{{ t('groupTerms.botStatus') }}</th>
              <th scope="col">{{ t('groupTerms.servingStatus') }}</th>
              <th scope="col">{{ t('groupTerms.addedBy') }}</th>
              <th scope="col">{{ t('groupTerms.joinedAt') }}</th>
              <th scope="col" class="end">{{ t('rootGroups.actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="g in items" :key="g.id" :data-testid="`group-${g.id}`">
              <td class="lead">
                <span class="title">{{ g.title || t('groupTerms.untitled') }}</span>
                <small>{{ t(`groupTerms.${g.type}`) }}</small>
              </td>
              <td class="mono" :data-label="t('groupTerms.chatId')">{{ g.chat_id }}</td>
              <td :data-label="t('groupTerms.botStatus')">
                <span class="badge" :class="g.bot_status === 'present' ? 'tone-good' : ''">
                  <i class="dot" />{{ t(`groupTerms.${g.bot_status}`) }}
                </span>
              </td>
              <td :data-label="t('groupTerms.servingStatus')">
                <span class="badge" :class="servingTone(g)">{{ g.serving ? t('groupTerms.serving') : t('groupTerms.notServing') }}</span>
              </td>
              <td :data-label="t('groupTerms.addedBy')">
                <template v-if="g.added_by">
                  {{ g.added_by.display_name || g.added_by.telegram_id }}
                  <small class="mono">{{ g.added_by.telegram_id }}</small>
                </template>
                <span v-else class="muted">{{ t('common.unknown') }}</span>
              </td>
              <td class="mono" :data-label="t('groupTerms.joinedAt')">{{ dateTime(g.joined_at) }}</td>
              <td class="end">
                <RouterLink :to="`/groups/${g.id}`" class="rg-link" :data-testid="`open-${g.id}`">
                  {{ t('rootGroups.open') }}<AppIcon name="arrow" :size="13" />
                </RouterLink>
              </td>
            </tr>
            <tr v-if="done && items.length === 0" class="placeholder" data-testid="empty">
              <td colspan="7">{{ filtered ? t('rootGroups.noMatch') : t('rootGroups.empty') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="!done || items.length > 0" ref="sentinel" class="rg-more" data-testid="more">
        <template v-if="loading"><NSpin size="small" />{{ t('common.loading') }}</template>
        <template v-else-if="done">{{ t('rootGroups.loaded', { n: items.length }) }} · {{ t('common.loadedAll') }}</template>
        <NButton v-else-if="errorStatus === null" size="small" class="rg-subtle" @click="list.loadMore()">{{ t('common.loadMore') }}</NButton>
      </div>
    </section>
  </template>
</template>
