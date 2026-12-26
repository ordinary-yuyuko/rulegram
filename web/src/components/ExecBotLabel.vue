<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ExecBot } from '../api/gen/types.gen'

const props = withDefaults(defineProps<{ bot: ExecBot; inline?: boolean; testid?: string }>(), { inline: false, testid: undefined })

const { t } = useI18n()

const name = computed(() => (props.bot.username ? `@${props.bot.username}` : t('execBot.botId', { id: props.bot.id })))
const registrant = computed(() => {
  const o = props.bot.owner
  if (!o) return ''
   
  return t('execBot.registrant', { name: o.display_name || String(o.telegram_id) })
})
</script>

<template>
  <span
    class="eb"
    :class="{ inline }"
    :data-testid="testid"
  >
    <span
      v-if="bot.is_instance"
      class="badge compact eb-instance"
      :data-testid="testid && `${testid}-instance`"
    >{{ t('execBot.instance') }}</span>
    <template v-else>
      <span
        class="mono eb-name"
        :class="{ gone: !bot.username }"
        :title="name"
        :data-testid="testid && `${testid}-name`"
      >{{ name }}</span>
      <small
        v-if="registrant"
        class="eb-owner"
        :title="registrant"
        :data-testid="testid && `${testid}-owner`"
      >{{ registrant }}</small>
    </template>
  </span>
</template>

<style scoped>
.eb {
  display: inline-flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  min-width: 0;
  max-width: 100%;
}
.eb.inline {
  flex-direction: row;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 2px 7px;
}
.eb-instance {
  --tone: var(--soft);
}
.eb-name {
  display: block;
  max-width: 200px;
  overflow: hidden;
  color: var(--ink);
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.eb-name.gone {
  color: var(--muted);
}
.eb-owner {
  display: block;
  max-width: 200px;
  overflow: hidden;
  color: var(--muted);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
@media (max-width: 650px) {
  .eb-name,
  .eb-owner {
    max-width: 100%;
  }
}
</style>
