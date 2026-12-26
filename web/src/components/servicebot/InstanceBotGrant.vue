<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { NButton, NSpin, useMessage } from 'naive-ui'
import { getInstanceBotGrant, setInstanceBotGrant } from '../../api/gen/sdk.gen'
import type { InstanceBotGrantBody } from '../../api/gen/types.gen'
import { unwrap } from '../../api/result'
import AppIcon from '../AppIcon.vue'
import SegControl from '../SegControl.vue'

type Choice = 'default' | 'allow' | 'deny'

const props = defineProps<{ groupId: number }>()

const emit = defineEmits<{ changed: [grant: InstanceBotGrantBody] }>()

const CHOICES: { value: Choice; label: string }[] = [
  { value: 'default', label: 'serviceBot.grant.follow' },
  { value: 'allow', label: 'serviceBot.grant.allow' },
  { value: 'deny', label: 'serviceBot.grant.deny' },
]

const { t } = useI18n()
const message = useMessage()
const options = computed(() =>
  CHOICES.map((c) => ({
    value: c.value,
    label: t(c.label),
    testid: `instance-bot-grant-${c.value}`,
    note: c.value === 'default' && grant.value ? t('serviceBot.grant.followIs', { value: allowedText(grant.value.default) }) : undefined,
  })),
)

const grant = ref<InstanceBotGrantBody | null>(null)
const draft = ref<boolean | null | undefined>(undefined)
const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const saveFailed = ref(false)

const exception = computed(() => (draft.value !== undefined ? draft.value : (grant.value?.exception ?? null)))

function choiceOf(v: boolean | null) {
  return v === true ? 'allow' : v === false ? 'deny' : 'default'
}

function allowedText(v: boolean) {
  return v ? t('serviceBot.grant.allowed') : t('serviceBot.grant.denied')
}

async function load() {
  const id = props.groupId
  loading.value = true
  try {
    const g = unwrap(await getInstanceBotGrant({ path: { group_id: id } }))
    if (id !== props.groupId) return
    grant.value = g
    loadFailed.value = false
  } catch {
    if (id === props.groupId) loadFailed.value = true
  } finally {
    loading.value = false
  }
}

async function choose(c: Choice) {
  if (!grant.value || saving.value || choiceOf(exception.value) === c) return
  const next = c === 'default' ? null : c === 'allow'
  draft.value = next
  saveFailed.value = false
  saving.value = true
  try {
    grant.value = unwrap(await setInstanceBotGrant({ path: { group_id: props.groupId }, body: { exception: next } }))
    emit('changed', grant.value)
    message.success(t('serviceBot.grant.saved'))
  } catch {
    saveFailed.value = true
  } finally {
    draft.value = undefined
    saving.value = false
  }
}

watch(
  () => props.groupId,
  () => {
    grant.value = null
    void load()
  },
  { immediate: true },
)
</script>

<template>
  <div
    class="ibg"
    data-testid="instance-bot-grant"
    :aria-busy="loading || saving"
  >
    <div
      v-if="loadFailed"
      class="rg-notice tone-red"
      role="alert"
      data-testid="instance-bot-grant-load-failed"
    >
      <AppIcon
        name="warn"
        :size="16"
      /><span>{{ t('serviceBot.grant.loadFailed') }}</span>
      <NButton
        size="small"
        :loading="loading"
        @click="load"
      >
        {{ t('common.retry') }}
      </NButton>
    </div>
    <template v-else-if="grant">
      <div
        v-if="saveFailed"
        class="rg-notice tone-red"
        role="alert"
        data-testid="instance-bot-grant-save-failed"
      >
        <AppIcon
          name="warn"
          :size="16"
        /><span>{{ t('serviceBot.grant.saveFailed') }}</span>
      </div>
      <div class="ibg-row">
        <div class="ibg-name">
          <b id="ibg-title">{{ t('serviceBot.grant.title') }}</b>
          <small>{{ t('serviceBot.grant.desc') }}</small>
        </div>
        <SegControl
          :model-value="choiceOf(exception)"
          :options="options"
          :aria-label="t('serviceBot.grant.title')"
          :disabled="saving"
          size="small"
          @update:model-value="choose"
        />
        <span class="ibg-effective">
          <span class="ibg-effective-h">{{ t('serviceBot.grant.effective') }}</span>
          <span
            class="badge compact"
            :class="grant.effective ? 'tone-good' : ''"
            data-testid="instance-bot-grant-effective"
          >{{ allowedText(grant.effective) }}</span>
        </span>
      </div>
    </template>
    <div
      v-else
      class="rg-more"
    >
      <NSpin size="small" />
    </div>
  </div>
</template>

<style scoped>
.ibg {
  border-top: 1px solid var(--edge);
}
.ibg-row {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) auto minmax(92px, auto);
  align-items: center;
  gap: 10px 18px;
  padding: 11px 15px;
}
.ibg-name b {
  display: block;
  color: var(--ink);
}
.ibg-name small {
  display: block;
  margin-top: 2px;
  color: var(--muted);
}
.ibg-effective {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
}
.ibg-effective-h {
  color: var(--muted);
  font-size: 10px;
  letter-spacing: 0.03em;
}
@media (max-width: 650px) {
  .ibg-row {
    grid-template-columns: 1fr;
  }
  .ibg-effective {
    justify-content: flex-start;
  }
}
</style>
