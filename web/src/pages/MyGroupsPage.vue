<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { NButton } from 'naive-ui'
import { listMyGroups } from '../api/gen/sdk.gen'
import type { MyGroupItem } from '../api/gen/types.gen'
import { statusOf, unwrap } from '../api/result'
import AppIcon from '../components/AppIcon.vue'
import PageHead from '../components/PageHead.vue'
import LoadingLine from '../components/LoadingLine.vue'
import { useRowLink } from '../composables/useRowLink'

const { t } = useI18n()
const openRow = useRowLink()

const groups = ref<MyGroupItem[]>([])
const loading = ref(false)
const loaded = ref(false)
const error = ref<number | null>(null)
const hasData = ref(false)

async function load() {
  loading.value = true
  try {
    groups.value = unwrap(await listMyGroups()).items ?? []
    error.value = null
    hasData.value = true
  } catch (err) {
    error.value = statusOf(err)
  } finally {
    loading.value = false
    loaded.value = true
  }
}

onMounted(load)
</script>

<template>
  <PageHead
    index="04"
    :section="t('nav.workspace')"
    :title="t('myGroups.title')"
  >
    {{ t('myGroups.desc') }}
  </PageHead>

  <div
    v-if="error !== null && hasData"
    class="rg-notice tone-red"
    role="alert"
    data-testid="load-error"
  >
    <AppIcon
      name="warn"
      :size="16"
    />
    <span>{{ error === 503 ? t('common.unavailable') : t('myGroups.loadFailed') }}</span>
    <NButton
      size="small"
      :loading="loading"
      @click="load"
    >
      {{ t('common.retry') }}
    </NButton>
  </div>

  <section
    v-if="error !== null && !hasData"
    class="rg-state tone-red"
    role="alert"
    data-testid="load-error"
  >
    <AppIcon
      name="warn"
      :size="22"
    />
    <h2>{{ error === 503 ? t('common.unavailable') : t('myGroups.loadFailed') }}</h2>
    <NButton
      size="small"
      :loading="loading"
      @click="load"
    >
      {{ t('common.retry') }}
    </NButton>
  </section>

  <section
    v-else-if="loaded && error === null && groups.length === 0"
    class="rg-state"
    data-testid="empty"
  >
    <AppIcon
      name="groups"
      :size="22"
    />
    <h2>{{ t('myGroups.empty') }}</h2>
    <p>{{ t('myGroups.emptyHint') }}</p>
  </section>

  <section
    v-else
    class="rg-panel"
    :aria-busy="loading"
  >
    <div class="rg-panel-head">
      <h2 class="rg-panel-title">
        <AppIcon
          name="groups"
          :size="16"
        />{{ t('myGroups.title') }}
      </h2>
      <span class="mono muted count">{{ hasData ? t('myGroups.count', { n: groups.length }) : '--' }}</span>
    </div>
    <div class="rg-table-wrap">
      <table class="rg-table">
        <thead>
          <tr>
            <th scope="col">
              {{ t('groupTerms.title') }}
            </th>
            <th scope="col">
              {{ t('groupTerms.chatId') }}
            </th>
            <th scope="col">
              {{ t('groupTerms.adminType') }}
            </th>
            <th scope="col">
              {{ t('groupTerms.servingStatus') }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="g in groups"
            :key="g.id"
            :data-testid="`group-${g.id}`"
            :class="g.bot_status === 'left' ? 'is-left' : 'rg-row-link'"
            @click="g.bot_status !== 'left' && openRow($event, `/groups/${g.id}`)"
          >
            <td class="lead">
              <span
                v-if="g.bot_status === 'left'"
                class="group-link"
              >
                <span
                  class="rg-avatar is-group"
                  aria-hidden="true"
                >{{ Array.from(g.title || '#')[0] }}</span>
                <span>
                  <span class="title">{{ g.title || t('groupTerms.untitled') }}</span>
                  <small>{{ t(`groupTerms.${g.type}`) }}</small>
                </span>
              </span>
              <RouterLink
                v-else
                :to="`/groups/${g.id}`"
                class="group-link"
              >
                <span
                  class="rg-avatar is-group"
                  aria-hidden="true"
                >{{ Array.from(g.title || '#')[0] }}</span>
                <span>
                  <span class="title">{{ g.title || t('groupTerms.untitled') }}</span>
                  <small>{{ t(`groupTerms.${g.type}`) }}</small>
                </span>
              </RouterLink>
            </td>
            <td
              class="mono"
              :data-label="t('groupTerms.chatId')"
            >
              {{ g.chat_id }}
            </td>
            <td :data-label="t('groupTerms.adminType')">
              <span
                class="badge"
                :class="g.admin_type === 'owner' && g.bot_status !== 'left' ? 'tone-accent' : ''"
                data-testid="admin-type"
              >{{ t(`groupTerms.${g.admin_type}`) }}</span>
            </td>
            <td :data-label="t('groupTerms.servingStatus')">
              <template v-if="g.bot_status === 'left'">
                <span
                  class="badge"
                  data-testid="bot-left"
                ><i class="dot" />{{ t('myGroups.botLeft') }}</span>
              </template>
              <span
                v-else
                class="badge"
                :class="g.serving ? 'tone-good' : 'tone-warning'"
              ><i class="dot" />{{ g.serving ? t('groupTerms.serving') : t('groupTerms.notServing') }}</span>
            </td>
          </tr>
          <tr
            v-if="loading && !loaded"
            class="placeholder"
          >
            <td colspan="4">
              <LoadingLine />
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p
      v-if="hasData && groups.some((g) => g.bot_status === 'left')"
      class="left-hint"
      data-testid="left-hint"
    >
      <AppIcon
        name="lines"
        :size="12"
      />{{ t('myGroups.leftHint') }}
    </p>
  </section>
</template>

<style scoped>
.count {
  font-size: 11px;
}
.is-left {
  color: var(--muted);
}
.is-left .rg-avatar {
  filter: grayscale(1);
  opacity: 0.6;
}
.left-hint {
  display: flex;
  align-items: center;
  gap: 7px;
  margin: 0;
  padding: 10px 15px;
  border-top: 1px solid var(--edge);
  color: var(--muted);
  font-size: 11px;
}
.group-link {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.group-link:hover .title {
  color: var(--accent);
}
.group-link > .rg-avatar {
  width: 32px;
  height: 32px;
  font-size: 13px;
}
</style>
