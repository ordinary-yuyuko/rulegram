<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { ProfileUse } from '../api/gen/types.gen'
import { dateTimeSeconds } from '../format'
import AppIcon from '../components/AppIcon.vue'
import { PROFILE_TONE, useTraceText } from './trace'

defineProps<{ profiles: ProfileUse[] | null | undefined }>()

const { t } = useI18n()
const text = useTraceText()
</script>

<template>
  <p
    v-if="!profiles?.length"
    class="muted tv-note"
  >
    {{ t('trace.noProfiles') }}
  </p>
  <ul
    v-else
    class="tv-profiles"
  >
    <li
      v-for="(p, i) in profiles"
      :key="i"
      :data-testid="`profile-${i}`"
      :data-status="p.status"
    >
      <span class="tv-profile-what">{{ text.profileKind(p.kind) }} <code class="mono muted">{{ p.target }}</code></span>
      <span
        v-if="p.source"
        class="badge compact"
        data-testid="profile-source"
      >{{ text.profileSource(p.source) }}</span>
      <span
        class="badge compact tv-profile-status"
        :class="PROFILE_TONE[p.status]"
        data-testid="profile-status"
      ><AppIcon
        v-if="PROFILE_TONE[p.status] === 'tone-warning'"
        name="warn"
        :size="10"
      />{{ text.profileStatus(p.status, p.kind) }}</span>
      <span
        v-if="p.source"
        class="mono muted tv-profile-at"
      >{{ dateTimeSeconds(p.fetched_at) }}</span>
    </li>
  </ul>
</template>

<style scoped>
.tv-note {
  margin: 0;
  font-size: 12px;
}
.tv-profiles {
  display: grid;
  gap: 6px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.tv-profiles li {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 8px;
  font-size: 12px;
  color: var(--soft);
}
.tv-profile-what {
  min-width: 0;
  overflow-wrap: anywhere;
}
.tv-profile-status {
  display: inline-flex;
  align-items: center;
  gap: 3px;
}
.tv-profile-at {
  margin-left: auto;
  font-size: 10px;
}
</style>
