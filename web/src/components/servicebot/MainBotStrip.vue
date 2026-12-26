<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ServiceBotBody } from '../../api/gen/types.gen'

const props = defineProps<{ status: 'present' | 'left'; view: ServiceBotBody | null }>()

const { t } = useI18n()
const labelId = useId()

const username = computed(() => props.view?.candidates?.find((c) => c.kind === 'instance')?.username ?? null)
const asService = computed(() => (props.view?.current ? props.view.current.kind === 'instance' : !!props.view?.implicit))
const facts = computed(() => (props.view?.current?.kind === 'instance' ? props.view.current : null))
 
const initial = computed(() => Array.from(username.value || 'R')[0]?.toUpperCase() ?? 'R')
</script>

<template>
  <div
    class="mbs"
    data-testid="main-bot"
  >
    <span
      :id="labelId"
      class="mbs-label"
    >{{ t('serviceBot.mainBot') }}</span>
    <div
      class="rg-bot-box mbs-box"
      role="group"
      :aria-labelledby="labelId"
    >
      <span class="rg-bot-row">
        <span
          class="rg-avatar is-instance"
          aria-hidden="true"
        >{{ initial }}</span>
        <span class="rg-bot-who">
          <span class="rg-bot-line">
            <b
              v-if="username"
              data-testid="main-bot-username"
            >@{{ username }}</b>
            <b v-else>{{ t('serviceBot.mainBot') }}</b>
          </span>
          <span class="rg-bot-meta">
            <span
              class="badge compact"
              :class="status === 'present' ? 'tone-good' : 'tone-warning'"
              data-testid="main-bot-status"
            ><i class="dot" />{{
              status === 'present' ? t('serviceBot.present') : t('serviceBot.left')
            }}</span>
            <span
              v-if="asService"
              class="badge compact tone-accent"
              data-testid="main-bot-serving"
            >{{ t('serviceBot.mainBotServing') }}</span>
            <span
              v-if="facts?.is_admin === true"
              class="badge compact tone-good"
            >{{ t('serviceBot.isAdmin') }}</span>
            <span
              v-else-if="facts?.is_admin === false"
              class="badge compact tone-warning"
            >{{ t('serviceBot.notAdmin') }}</span>
            <span
              v-if="facts?.reads_all_messages === false"
              class="badge compact tone-warning"
            >{{ t('serviceBot.privacyOn') }}</span>
            <span class="rg-bot-note">{{ t('serviceBot.mainBotNote') }}</span>
          </span>
        </span>
      </span>
    </div>
  </div>
</template>

<style scoped>
.mbs {
  display: grid;
  gap: 7px;
  padding: 13px 15px 15px;
  border-top: 1px solid var(--edge);
  background: color-mix(in srgb, var(--surface-2) 45%, var(--surface));
  border-radius: 0 0 var(--radius) var(--radius);
}
.mbs-label {
  color: var(--muted);
  font-size: 11px;
}
.mbs-box {
  min-height: 0;
  padding: 0;
  border-color: transparent;
  background: none;
  cursor: default;
}
</style>
